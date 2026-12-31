// Package alerts decides when something on the server needs the owner's
// attention, and sends one message when a problem starts and one when it's
// solved. It knows nothing about the database or HTTP handlers: callers pass
// in what they measured and the time, and store what it returns.
//
// Nothing here may carry file or folder names, device or people's names,
// email addresses, Syncthing error texts or the webhook address.
package alerts

import "time"

// Every threshold lives here, so they're easy to find and to test.
const (
	// SyncDownAfter is how long sync must not answer before it's a problem.
	SyncDownAfter = 10 * time.Minute
	// DeviceAwayAfter is how long a device may go unseen before it's a problem.
	DeviceAwayAfter = 14 * 24 * time.Hour
	// BackupMaxAge is how old the newest database backup may get.
	BackupMaxAge = 36 * time.Hour
	// BackupSettle is how long a backup file must stay unchanged before it's
	// checked, so a file that's being written isn't reported.
	BackupSettle = 5 * time.Minute

	// DiskFreeShare and DiskFreeCap set the low-disk limit: free space below
	// the smaller of 10 % of the disk and 20 GB.
	DiskFreeShare = 0.10
	DiskFreeCap   = int64(20) << 30
	// DiskClearMargin is how far above the limit free space must climb
	// before a low-disk problem counts as solved, so it doesn't flap.
	DiskClearMargin = 1.2

	// RetryFirst and RetryMax bound the growing pause after a failed delivery.
	RetryFirst = time.Minute
	RetryMax   = time.Hour
)

// Kind is what a problem is about.
type Kind string

const (
	KindSync   Kind = "sync"
	KindDisk   Kind = "disk"
	KindDevice Kind = "device"
	KindBackup Kind = "backup"
	KindTest   Kind = "test"
)

// Reasons narrow a kind down, for the message's wording.
const (
	DiskFiles = "files"
	DiskState = "state"
	DiskBoth  = "both"

	BackupOld     = "old"
	BackupDamaged = "damaged"
	BackupMissing = "missing"
)

// Condition is one measurement of one thing that can go wrong.
type Condition int

const (
	// Unknown means it couldn't be measured this time. It neither opens nor
	// closes a problem.
	Unknown Condition = iota
	// Good means all is well.
	Good
	// Bad means something is wrong.
	Bad
	// Between means it's no longer bad but not clearly good either: an open
	// problem stays open and no new one opens.
	Between
)

// Delivery is where one message of a problem is on its way out.
type Delivery string

const (
	// Waiting means the problem hasn't lasted its waiting time yet.
	Waiting Delivery = "waiting"
	// Queued means the message should go out at the next chance.
	Queued Delivery = "queued"
	// Sent means the message was delivered.
	Sent Delivery = "sent"
	// Skipped means the message will never be sent.
	Skipped Delivery = "skipped"
)

// Reading is what one check found for one key, such as "sync" or "device:4".
type Reading struct {
	Key       string
	Kind      Kind
	Reason    string
	Condition Condition
	// Wait is how long it must stay bad before it counts as a problem.
	Wait time.Duration
	// Amount is a number for the message, such as the disk limit in bytes.
	Amount int64
}

// Problem is one stored problem. Solved ones are kept as history.
type Problem struct {
	ID          int64
	Key         string
	Kind        Kind
	Reason      string
	Amount      int64
	FirstSeenAt time.Time
	OpenedAt    *time.Time
	SolvedAt    *time.Time
	Start       Delivery
	// Solve is empty while the problem is open.
	Solve         Delivery
	Attempts      int
	NextAttemptAt *time.Time
}

// Open reports whether the problem has started and isn't solved.
func (p Problem) Open() bool { return p.OpenedAt != nil && p.SolvedAt == nil }

// Change is what Step decided for one key.
type Change int

const (
	NoChange Change = iota
	Created
	Updated
	Deleted
)

// Step applies one reading to the key's current problem, which is nil when
// there is none, and returns the problem as it should be stored.
func Step(current *Problem, r Reading, now time.Time) (Problem, Change) {
	if current == nil {
		if r.Condition != Bad {
			return Problem{}, NoChange
		}
		p := Problem{Key: r.Key, Kind: r.Kind, Reason: r.Reason, Amount: r.Amount, FirstSeenAt: now, Start: Waiting}
		openIfDue(&p, r, now)

		return p, Created
	}

	p := *current
	switch {
	case p.Start == Waiting:
		switch r.Condition {
		case Good:
			// It came and went before its waiting time: nothing to tell.
			return p, Deleted
		case Bad, Between:
			p.Reason, p.Amount = r.Reason, r.Amount
			if openIfDue(&p, r, now) {
				return p, Updated
			}
		}
	case p.Open():
		if r.Condition == Good {
			solve(&p, now, true)
			return p, Updated
		}
	}

	return p, NoChange
}

// Retire closes a problem whose thing is gone, such as a removed device,
// without telling anyone.
func Retire(current Problem, now time.Time) (Problem, Change) {
	if current.Start == Waiting {
		return current, Deleted
	}
	if !current.Open() {
		return current, NoChange
	}
	p := current
	solve(&p, now, false)

	return p, Updated
}

func openIfDue(p *Problem, r Reading, now time.Time) bool {
	if now.Sub(p.FirstSeenAt) < r.Wait {
		return false
	}
	opened := now
	p.OpenedAt = &opened
	p.Start = Queued
	p.Attempts, p.NextAttemptAt = 0, nil

	return true
}

func solve(p *Problem, now time.Time, tell bool) {
	solved := now
	p.SolvedAt = &solved
	p.Attempts, p.NextAttemptAt = 0, nil
	switch {
	case p.Start == Sent && tell:
		p.Solve = Queued
	case p.Start == Sent:
		p.Solve = Skipped
	default:
		// The start was never delivered, so the end isn't news either.
		p.Start, p.Solve = Skipped, Skipped
	}
}

// Due reports which message of p should go out now, if any.
func Due(p Problem, now time.Time) (State, bool) {
	if p.NextAttemptAt != nil && now.Before(*p.NextAttemptAt) {
		return "", false
	}
	switch {
	case p.Start == Queued:
		return Started, true
	case p.Start == Sent && p.Solve == Queued:
		return Solved, true
	}

	return "", false
}

// Delivered records that the message for state went out.
func Delivered(p Problem, state State) Problem {
	if state == Started {
		p.Start = Sent
	} else {
		p.Solve = Sent
	}
	p.Attempts, p.NextAttemptAt = 0, nil

	return p
}

// Failed records a failed delivery and when to try again.
func Failed(p Problem, now time.Time) Problem {
	p.Attempts++
	next := now.Add(RetryAfter(p.Attempts))
	p.NextAttemptAt = &next

	return p
}

// RetryAfter is the pause after the given number of failed attempts:
// one minute, then twice as long each time, up to an hour.
func RetryAfter(attempts int) time.Duration {
	wait := RetryFirst
	for i := 1; i < attempts && wait < RetryMax; i++ {
		wait *= 2
	}

	return min(wait, RetryMax)
}

// DiskLimit is the free space below which a disk counts as low: the smaller
// of 10 % and 20 GB, or the upload reserve when that's higher.
func DiskLimit(total, reserve int64) int64 {
	limit := min(int64(float64(total)*DiskFreeShare), DiskFreeCap)

	return max(limit, reserve)
}

// DiskCondition compares free space with the limit.
func DiskCondition(free, total, reserve int64) Condition {
	limit := DiskLimit(total, reserve)
	switch {
	case free < limit:
		return Bad
	case float64(free) >= float64(limit)*DiskClearMargin:
		return Good
	default:
		return Between
	}
}
