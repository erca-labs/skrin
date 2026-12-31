package alerts

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func syncReading(c Condition) Reading {
	return Reading{Key: "sync", Kind: KindSync, Condition: c, Wait: SyncDownAfter}
}

// run steps the key through readings a minute apart and returns the problem
// and the change of each step.
func run(t *testing.T, readings ...Reading) (*Problem, []Change) {
	t.Helper()
	var p *Problem
	var changes []Change
	for i, r := range readings {
		next, change := Step(p, r, t0.Add(time.Duration(i)*time.Minute))
		changes = append(changes, change)
		switch change {
		case Created, Updated:
			p = &next
		case Deleted:
			p = nil
		}
	}

	return p, changes
}

func repeat(r Reading, n int) []Reading {
	out := make([]Reading, n)
	for i := range out {
		out[i] = r
	}

	return out
}

func TestThresholds(t *testing.T) {
	if SyncDownAfter != 10*time.Minute || DeviceAwayAfter != 14*24*time.Hour || BackupMaxAge != 36*time.Hour {
		t.Fatal("thresholds changed")
	}
}

func TestSyncWaitsTenMinutesBeforeItsAProblem(t *testing.T) {
	p, changes := run(t, repeat(syncReading(Bad), 10)...)
	if changes[0] != Created || p.Start != Waiting || p.OpenedAt != nil {
		t.Fatalf("after 9 minutes: %+v %v", p, changes)
	}
	for _, c := range changes[1:] {
		if c != NoChange {
			t.Fatalf("changes before 10 minutes: %v", changes)
		}
	}

	p, changes = run(t, repeat(syncReading(Bad), 11)...)
	if changes[10] != Updated || !p.Open() || p.Start != Queued || !p.OpenedAt.Equal(t0.Add(10*time.Minute)) {
		t.Fatalf("at 10 minutes: %+v %v", p, changes)
	}
	if !p.FirstSeenAt.Equal(t0) {
		t.Fatalf("first seen = %v", p.FirstSeenAt)
	}
}

func TestAProblemThatComesAndGoesBeforeItsWaitSendsNothing(t *testing.T) {
	readings := append(repeat(syncReading(Bad), 5), syncReading(Good))
	p, changes := run(t, readings...)
	if p != nil || changes[5] != Deleted {
		t.Fatalf("problem = %+v, changes %v", p, changes)
	}
}

func TestAnUnknownReadingNeitherOpensNorCloses(t *testing.T) {
	disk := Reading{Key: "disk", Kind: KindDisk}
	if p, changes := run(t, disk); p != nil || changes[0] != NoChange {
		t.Fatal("unknown opened a problem")
	}

	bad := disk
	bad.Condition = Bad
	p, _ := run(t, bad, disk, disk)
	if p == nil || !p.Open() || p.SolvedAt != nil {
		t.Fatalf("unknown closed the problem: %+v", p)
	}
}

func TestStayingBadChangesNothing(t *testing.T) {
	p, _ := run(t, repeat(syncReading(Bad), 11)...)
	sent := Delivered(*p, Started)
	for i := range 30 {
		next, change := Step(&sent, syncReading(Bad), t0.Add(time.Duration(11+i)*time.Minute))
		if change != NoChange || next.Start != Sent || next.Solve != "" {
			t.Fatalf("minute %d: %v %+v", 11+i, change, next)
		}
	}
}

func TestSolvedAfterTheStartWasSentQueuesTheEnd(t *testing.T) {
	p, _ := run(t, repeat(syncReading(Bad), 11)...)
	sent := Delivered(*p, Started)
	solved, change := Step(&sent, syncReading(Good), t0.Add(time.Hour))
	if change != Updated || solved.Solve != Queued || solved.SolvedAt == nil {
		t.Fatalf("solved = %+v", solved)
	}
	if state, due := Due(solved, t0.Add(time.Hour)); !due || state != Solved {
		t.Fatalf("due = %v %v", state, due)
	}
	done := Delivered(solved, Solved)
	if _, due := Due(done, t0.Add(2*time.Hour)); due {
		t.Fatal("still due after delivery")
	}
}

func TestSolvedBeforeTheStartWasDeliveredSendsNeither(t *testing.T) {
	p, _ := run(t, repeat(syncReading(Bad), 11)...)
	failed := Failed(*p, t0.Add(10*time.Minute))
	solved, _ := Step(&failed, syncReading(Good), t0.Add(12*time.Minute))
	if solved.Start != Skipped || solved.Solve != Skipped {
		t.Fatalf("solved = %+v", solved)
	}
	if _, due := Due(solved, t0.Add(24*time.Hour)); due {
		t.Fatal("a message is still due")
	}
}

func TestRetireClosesWithoutAMessage(t *testing.T) {
	device := Reading{Key: "device:1", Kind: KindDevice, Condition: Bad}
	p, _ := run(t, device)
	sent := Delivered(*p, Started)
	retired, change := Retire(sent, t0.Add(time.Hour))
	if change != Updated || retired.SolvedAt == nil || retired.Solve != Skipped {
		t.Fatalf("retired = %+v", retired)
	}

	queued, _ := Retire(*p, t0.Add(time.Hour))
	if queued.Start != Skipped || queued.Solve != Skipped {
		t.Fatalf("retired before delivery = %+v", queued)
	}

	waiting, _ := run(t, syncReading(Bad))
	if _, change := Retire(*waiting, t0.Add(time.Minute)); change != Deleted {
		t.Fatalf("waiting problem: %v", change)
	}
}

func TestRetriesWaitLongerEachTime(t *testing.T) {
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour}
	for i, w := range want {
		if got := RetryAfter(i + 1); got != w {
			t.Fatalf("attempt %d: %v, want %v", i+1, got, w)
		}
	}

	p := Problem{Start: Queued}
	p = Failed(p, t0)
	if _, due := Due(p, t0.Add(59*time.Second)); due {
		t.Fatal("retried before its pause")
	}
	if _, due := Due(p, t0.Add(time.Minute)); !due {
		t.Fatal("not retried after its pause")
	}
	p = Failed(p, t0.Add(time.Minute))
	if _, due := Due(p, t0.Add(2*time.Minute)); due {
		t.Fatal("second pause isn't longer")
	}
	if _, due := Due(p, t0.Add(3*time.Minute)); !due {
		t.Fatal("not retried after the second pause")
	}
}

func TestDiskLimit(t *testing.T) {
	const gb = int64(1) << 30
	cases := []struct {
		total, reserve, want int64
	}{
		{1000 * gb, 0, 20 * gb},         // 10 % would be 100 GB: the cap wins.
		{100 * gb, 0, 10 * gb},          // 10 % is smaller.
		{100 * gb, 50 * gb, 50 * gb},    // SKRIN_MIN_FREE_SPACE is higher.
		{1000 * gb, 512 << 20, 20 * gb}, // The default reserve is lower.
	}
	for _, c := range cases {
		if got := DiskLimit(c.total, c.reserve); got != c.want {
			t.Errorf("DiskLimit(%d, %d) = %d, want %d", c.total, c.reserve, got, c.want)
		}
	}
}

func TestLowDiskDoesntFlap(t *testing.T) {
	const gb = int64(1) << 30
	total := int64(1000) * gb // limit 20 GB, solved from 24 GB
	reading := func(free int64) Reading {
		return Reading{Key: "disk", Kind: KindDisk, Condition: DiskCondition(free, total, 0)}
	}
	p, changes := run(t, reading(19*gb), reading(21*gb), reading(19*gb), reading(23*gb))
	if !p.Open() || changes[0] != Created || changes[1] != NoChange || changes[2] != NoChange || changes[3] != NoChange {
		t.Fatalf("flapped: %+v %v", p, changes)
	}
	if _, changes := run(t, reading(21*gb)); changes[0] != NoChange {
		t.Fatal("opened above the limit")
	}
	p, changes = run(t, reading(19*gb), reading(24*gb))
	if changes[1] != Updated || p.SolvedAt == nil {
		t.Fatalf("not solved well above the limit: %+v", p)
	}
}

func TestMessagesNameNothing(t *testing.T) {
	kinds := []Problem{
		{Kind: KindSync},
		{Kind: KindDisk, Reason: DiskFiles, Amount: 20 << 30},
		{Kind: KindDisk, Reason: DiskState, Amount: 20 << 30},
		{Kind: KindDisk, Reason: DiskBoth, Amount: 20 << 30},
		{Kind: KindDevice},
		{Kind: KindBackup, Reason: BackupOld},
		{Kind: KindBackup, Reason: BackupDamaged},
		{Kind: KindBackup, Reason: BackupMissing},
	}
	for _, p := range kinds {
		for _, state := range []State{Started, Solved} {
			m := MessageFor(p, state, t0, "https://skrin.example/admin")
			if m.Title == "" || m.Text == "" || m.Title == "Something needs attention" {
				t.Errorf("%s %s %s: no wording", p.Kind, p.Reason, state)
			}
		}
	}
	if got := MessageFor(Problem{Kind: KindDevice}, Started, t0, "").Text; got != "A device hasn't been seen for 14 days. Open Admin in Skrin to see which one." {
		t.Fatalf("device text = %q", got)
	}
	if got := MessageFor(Problem{Kind: KindDisk, Reason: DiskFiles, Amount: 20 << 30}, Started, t0, "").Text; got != "The disk for your files has less than 20 GB free. Uploads stop when it's full. Open Admin in Skrin to see more." {
		t.Fatalf("disk text = %q", got)
	}
}
