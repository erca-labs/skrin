package uploads_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/storage"
	"app/internal/uploads"
)

func TestStoreCreateAppendResumeFinalizeAndCollision(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	payload := []byte("hello resumable world")

	up, err := store.Create(1, 1, root, "Trips", "note.txt", int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}

	// Wrong offset is rejected with ErrOffsetMismatch.
	if _, err := store.Append(up.ID, 5, bytes.NewReader(payload)); !errors.Is(err, uploads.ErrOffsetMismatch) {
		t.Fatalf("expected ErrOffsetMismatch, got %v", err)
	}

	// Upload in two chunks.
	up, err = store.Append(up.ID, 0, bytes.NewReader(payload[:10]))
	if err != nil || up.Offset != 10 {
		t.Fatalf("first append = (%+v, %v)", up, err)
	}
	up, err = store.Append(up.ID, 10, bytes.NewReader(payload[10:]))
	if err != nil || up.Offset != int64(len(payload)) {
		t.Fatalf("second append = (%+v, %v)", up, err)
	}

	// Finalize writes into Trips/note.txt.
	finalRel, err := store.Finalize(up, root)
	if err != nil || finalRel != "Trips/note.txt" {
		t.Fatalf("Finalize = (%q, %v)", finalRel, err)
	}
	got, err := os.ReadFile(filepath.Join(root, "Trips", "note.txt"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("file content = %q, err = %v", got, err)
	}

	// Uploading the same name again suffixes instead of overwriting.
	up2, err := store.Create(1, 1, root, "Trips", "note.txt", 3)
	if err != nil {
		t.Fatal(err)
	}
	up2, err = store.Append(up2.ID, 0, bytes.NewReader([]byte("two")))
	if err != nil {
		t.Fatal(err)
	}
	finalRel2, err := store.Finalize(up2, root)
	if err != nil || finalRel2 != "Trips/note (2).txt" {
		t.Fatalf("second Finalize = (%q, %v)", finalRel2, err)
	}
}

func TestStoreDeleteAndBadID(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := uploads.NewStore(box)

	if _, err := store.Get("../bad"); !errors.Is(err, uploads.ErrBadID) {
		t.Fatalf("expected ErrBadID, got %v", err)
	}

	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	up, err := store.Create(1, 1, root, "", "cancel.bin", 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(up.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(up.ID); !errors.Is(err, uploads.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestStorePurgeExpiredMissingRoot(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := uploads.NewStore(box)

	res, err := store.PurgeExpired(time.Now().UTC(), uploads.DefaultRetention)
	if err != nil {
		t.Fatalf("PurgeExpired on missing root returned error: %v", err)
	}
	if res.Uploads != 0 || res.Orphans != 0 {
		t.Fatalf("unexpected PurgeResult on missing root: %+v", res)
	}
}

func TestStorePurgeExpiredUploadsAndOrphans(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	stageDir := filepath.Join(box.Root(), uploads.DirName)
	now := time.Now().UTC()
	oldTime := now.Add(-8 * 24 * time.Hour)
	freshTime := now.Add(-2 * time.Hour)

	ageFile := func(name string, at time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(stageDir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	writeMetaTimes := func(up uploads.Upload, createdAt, updatedAt time.Time, fileTime time.Time) {
		t.Helper()
		up.CreatedAt = createdAt
		up.UpdatedAt = updatedAt
		data, err := json.Marshal(up)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stageDir, up.ID+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		ageFile(up.ID+".json", fileTime)
		ageFile(up.ID+".bin", fileTime)
	}

	// 1. Abandoned upload (no activity for 8 days) -> should be purged.
	abandoned, err := store.Create(1, 1, root, "", "abandoned.bin", 100)
	if err != nil {
		t.Fatal(err)
	}
	writeMetaTimes(abandoned, oldTime, oldTime, oldTime)

	// 2. Legacy metadata (zero UpdatedAt) with old CreatedAt and old mtimes -> should be purged.
	legacy, err := store.Create(1, 1, root, "", "legacy.bin", 100)
	if err != nil {
		t.Fatal(err)
	}
	writeMetaTimes(legacy, oldTime, time.Time{}, oldTime)

	// 3. Active upload: created 10 days ago, but appended recently -> should be kept.
	active, err := store.Create(1, 1, root, "", "active.bin", 100)
	if err != nil {
		t.Fatal(err)
	}
	active, err = store.Append(active.ID, 0, bytes.NewReader([]byte("chunk")))
	if err != nil {
		t.Fatal(err)
	}
	if active.UpdatedAt.IsZero() {
		t.Fatal("expected Append to set UpdatedAt")
	}
	writeMetaTimes(active, now.Add(-10*24*time.Hour), freshTime, freshTime)

	// 4. Orphaned .bin without .json (old vs fresh).
	oldOrphanBin := "0123456789abcdef0123456789abcdef.bin"
	freshOrphanBin := "fedcba9876543210fedcba9876543210.bin"
	for _, name := range []string{oldOrphanBin, freshOrphanBin} {
		if err := os.WriteFile(filepath.Join(stageDir, name), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ageFile(oldOrphanBin, oldTime)
	ageFile(freshOrphanBin, freshTime)

	// 5. Orphaned .json without .bin (old vs fresh).
	oldOrphanJSON := "11111111111111111111111111111111.json"
	freshOrphanJSON := "22222222222222222222222222222222.json"
	for _, name := range []string{oldOrphanJSON, freshOrphanJSON} {
		if err := os.WriteFile(filepath.Join(stageDir, name), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ageFile(oldOrphanJSON, oldTime)
	ageFile(freshOrphanJSON, freshTime)

	// 6. Corrupt .json + .bin (both old) -> both removed as orphans.
	corruptID := "33333333333333333333333333333333"
	if err := os.WriteFile(filepath.Join(stageDir, corruptID+".json"), []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stageDir, corruptID+".bin"), []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	ageFile(corruptID+".json", oldTime)
	ageFile(corruptID+".bin", oldTime)

	// 7. Leftover .tmp files (old vs fresh).
	oldTmp := active.ID + ".json.tmp"
	freshTmp := "44444444444444444444444444444444.json.tmp"
	for _, name := range []string{oldTmp, freshTmp} {
		if err := os.WriteFile(filepath.Join(stageDir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ageFile(oldTmp, oldTime)
	ageFile(freshTmp, freshTime)

	res, err := store.PurgeExpired(now, uploads.DefaultRetention)
	if err != nil {
		t.Fatalf("PurgeExpired failed: %v", err)
	}
	if res.Uploads != 2 || res.Orphans != 5 {
		t.Fatalf("PurgeResult = %+v, want {Uploads:2 Orphans:5}", res)
	}

	assertMissing := func(name string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(stageDir, name)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed, stat err = %v", name, err)
		}
	}
	assertExists := func(name string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(stageDir, name)); err != nil {
			t.Fatalf("expected %s to be kept, stat err = %v", name, err)
		}
	}

	assertMissing(abandoned.ID + ".json")
	assertMissing(abandoned.ID + ".bin")
	assertMissing(legacy.ID + ".json")
	assertMissing(legacy.ID + ".bin")
	assertMissing(oldOrphanBin)
	assertMissing(oldOrphanJSON)
	assertMissing(corruptID + ".json")
	assertMissing(corruptID + ".bin")
	assertMissing(oldTmp)

	assertExists(active.ID + ".json")
	assertExists(active.ID + ".bin")
	assertExists(freshOrphanBin)
	assertExists(freshOrphanJSON)
	assertExists(freshTmp)
}

func TestStorePurgeConcurrentAppend(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	const chunks = 20
	up, err := store.Create(1, 1, root, "", "concurrent.bin", chunks)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range chunks {
			if _, err := store.Append(up.ID, int64(i), bytes.NewReader([]byte("x"))); err != nil {
				t.Errorf("Append(%d) failed: %v", i, err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 10 {
			if _, err := store.PurgeExpired(time.Now().UTC(), uploads.DefaultRetention); err != nil {
				t.Errorf("PurgeExpired failed: %v", err)
				return
			}
		}
	}()
	wg.Wait()

	got, err := store.Get(up.ID)
	if err != nil {
		t.Fatalf("expected active upload to survive concurrent purge, got %v", err)
	}
	if got.Offset != chunks {
		t.Fatalf("Offset = %d, want %d", got.Offset, chunks)
	}
}

func TestParseMaxUploadSizeAndMinFreeSpace(t *testing.T) {
	cases := []struct {
		raw  string
		want int64
	}{
		{"", uploads.DefaultMaxUploadSize},
		{"1048576", 1048576},
		{"512B", 512},
		{"64K", 64 << 10},
		{"64KB", 64 << 10},
		{"64KiB", 64 << 10},
		{"500M", 500 << 20},
		{"500MiB", 500 << 20},
		{"10G", 10 << 30},
		{"20GiB", 20 << 30},
		{"25gb", 25 << 30},
		{" 2 TiB ", 2 << 40},
		{"0", uploads.DefaultMaxUploadSize},
		{"-5G", uploads.DefaultMaxUploadSize},
		{"invalid", uploads.DefaultMaxUploadSize},
		{"100Z", uploads.DefaultMaxUploadSize},
		{"9999999999T", uploads.DefaultMaxUploadSize},
	}
	for _, tc := range cases {
		if got := uploads.ParseMaxUploadSize(tc.raw); got != tc.want {
			t.Errorf("ParseMaxUploadSize(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	if got := uploads.ParseMinFreeSpace(""); got != uploads.DefaultMinFreeSpace {
		t.Fatalf("ParseMinFreeSpace(\"\") = %d, want %d", got, uploads.DefaultMinFreeSpace)
	}
	if got := uploads.ParseMinFreeSpace("1G"); got != 1<<30 {
		t.Fatalf("ParseMinFreeSpace(\"1G\") = %d, want %d", got, int64(1<<30))
	}
	if got := uploads.ParseMinFreeSpace("0"); got != 0 {
		t.Fatalf("ParseMinFreeSpace(\"0\") = %d, want 0", got)
	}
	if got := uploads.ParseMinFreeSpace("nope"); got != uploads.DefaultMinFreeSpace {
		t.Fatalf("ParseMinFreeSpace(\"nope\") = %d, want %d", got, uploads.DefaultMinFreeSpace)
	}

	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	store.SetFreeSpaceFunc(func() (int64, bool) { return 100 << 30, true })
	store.SetMaxUploadSize(20 << 30)
	if got := store.MaxUploadSize(); got != 20<<30 {
		t.Fatalf("MaxUploadSize() = %d, want %d", got, int64(20<<30))
	}

	// 15 GiB exceeds the 10 GiB default but is accepted with the 20 GiB limit.
	up, err := store.Create(1, 1, root, "", "long-video.mov", 15<<30)
	if err != nil {
		t.Fatalf("Create(15 GiB) with 20 GiB limit failed: %v", err)
	}
	if err := store.Delete(up.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(1, 1, root, "", "too-big.mov", (20<<30)+1); !errors.Is(err, uploads.ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge above custom MaxUploadSize, got %v", err)
	}
}

func TestStoreDropTotalLimitSequentialAndCancellation(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	store.SetFreeSpaceFunc(func() (int64, bool) { return 10 << 30, true })

	var completed atomic.Int64
	quota := func() uploads.DropQuota {
		return uploads.DropQuota{
			ShareID:  7,
			MaxBytes: 100,
			RefreshUploadedBytes: func() (int64, error) {
				return completed.Load(), nil
			},
		}
	}

	// First 60-byte file completes and increments completed bytes under FinalizeWith.
	up1, err := store.CreateDrop(1, 1, root, "", "one.bin", 60, quota())
	if err != nil {
		t.Fatal(err)
	}
	up1, err = store.Append(up1.ID, 0, bytes.NewReader(bytes.Repeat([]byte("a"), 60)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinalizeWith(up1, root, func() error {
		completed.Add(up1.Length)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Second 30-byte unfinished upload reserves space (60 + 30 = 90 <= 100).
	up2, err := store.CreateDrop(1, 1, root, "", "two.bin", 30, quota())
	if err != nil {
		t.Fatal(err)
	}
	if got := store.InFlightShareBytes(7); got != 30 {
		t.Fatalf("InFlightShareBytes(7) = %d, want 30", got)
	}

	// Third 20-byte upload exceeds 100 bytes while up2 is still unfinished.
	if _, err := store.CreateDrop(1, 1, root, "", "three.bin", 20, quota()); !errors.Is(err, uploads.ErrDropLimitExceeded) {
		t.Fatalf("expected ErrDropLimitExceeded, got %v", err)
	}

	// Another drop share has an independent quota.
	otherUp, err := store.CreateDrop(1, 1, root, "", "other.bin", 80, uploads.DropQuota{
		ShareID:  8,
		MaxBytes: 100,
	})
	if err != nil {
		t.Fatalf("expected independent drop share to succeed, got %v", err)
	}
	_ = store.Delete(otherUp.ID)

	// Cancelling up2 releases its 30-byte reservation so a 40-byte upload fits (60 + 40 == 100).
	if err := store.Delete(up2.ID); err != nil {
		t.Fatal(err)
	}
	if got := store.InFlightShareBytes(7); got != 0 {
		t.Fatalf("InFlightShareBytes(7) after Delete = %d, want 0", got)
	}

	up3, err := store.CreateDrop(1, 1, root, "", "four.bin", 40, quota())
	if err != nil {
		t.Fatalf("expected 40-byte upload after cancel to succeed, got %v", err)
	}
	up3, err = store.Append(up3.ID, 0, bytes.NewReader(bytes.Repeat([]byte("b"), 40)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinalizeWith(up3, root, func() error {
		completed.Add(up3.Length)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// At 100/100 bytes, even 1 more byte is refused.
	if _, err := store.CreateDrop(1, 1, root, "", "extra.bin", 1, quota()); !errors.Is(err, uploads.ErrDropLimitExceeded) {
		t.Fatalf("expected ErrDropLimitExceeded when full, got %v", err)
	}
}

func TestStoreDropTotalLimitParallelReservationsAndFinalizes(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	store.SetFreeSpaceFunc(func() (int64, bool) { return 200 << 30, true })

	// 8 parallel 2 GiB uploads racing against a 5 GiB drop link: only 2 may succeed.
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var succeeded atomic.Int32
	var rejected atomic.Int32
	created := make(chan uploads.Upload, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			up, err := store.CreateDrop(1, 1, root, "", "parallel-"+string(rune('a'+idx))+".bin", 2<<30, uploads.DropQuota{
				ShareID:  99,
				MaxBytes: 5 << 30,
			})
			if err == nil {
				succeeded.Add(1)
				created <- up
				return
			}
			if errors.Is(err, uploads.ErrDropLimitExceeded) {
				rejected.Add(1)
				return
			}
			t.Errorf("unexpected CreateDrop error: %v", err)
		}(i)
	}
	close(start)
	wg.Wait()
	close(created)

	if succeeded.Load() != 2 || rejected.Load() != workers-2 {
		t.Fatalf("parallel drop reservations: succeeded=%d rejected=%d, want 2 and %d", succeeded.Load(), rejected.Load(), workers-2)
	}
	for up := range created {
		if err := store.Delete(up.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Race FinalizeWith against concurrent CreateDrop calls to verify zero undercount window.
	var completedBytes atomic.Int64
	const limit = 100
	const fileSize = 25 // at most 4 files fit inside 100 bytes
	var acceptedTotal atomic.Int64

	var raceWG sync.WaitGroup
	raceStart := make(chan struct{})
	for i := range 12 {
		raceWG.Add(1)
		go func(idx int) {
			defer raceWG.Done()
			<-raceStart
			up, err := store.CreateDrop(1, 1, root, "", "race.bin", fileSize, uploads.DropQuota{
				ShareID:  100,
				MaxBytes: limit,
				RefreshUploadedBytes: func() (int64, error) {
					return completedBytes.Load(), nil
				},
			})
			if errors.Is(err, uploads.ErrDropLimitExceeded) {
				return
			}
			if err != nil {
				t.Errorf("CreateDrop(%d) error: %v", idx, err)
				return
			}
			acceptedTotal.Add(fileSize)
			up, err = store.Append(up.ID, 0, bytes.NewReader(bytes.Repeat([]byte("z"), fileSize)))
			if err != nil {
				t.Errorf("Append(%d) error: %v", idx, err)
				return
			}
			if _, err := store.FinalizeWith(up, root, func() error {
				completedBytes.Add(up.Length)
				return nil
			}); err != nil {
				t.Errorf("FinalizeWith(%d) error: %v", idx, err)
			}
		}(i)
	}
	close(raceStart)
	raceWG.Wait()

	if acceptedTotal.Load() != limit || completedBytes.Load() != limit {
		t.Fatalf("accepted=%d completed=%d, want %d", acceptedTotal.Load(), completedBytes.Load(), limit)
	}
}

func TestStoreInsufficientFreeSpaceAndParallelReservations(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	store := uploads.NewStore(box)
	store.SetMinFreeSpace(500)
	var osFree atomic.Int64
	osFree.Store(1000) // 500 bytes usable above the 500-byte reserve
	store.SetFreeSpaceFunc(func() (int64, bool) {
		return osFree.Load(), true
	})

	// 8 parallel 200-byte Create calls: only 2 fit (400 <= 500 usable).
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var okCount atomic.Int32
	var lowSpaceCount atomic.Int32
	kept := make(chan uploads.Upload, workers)

	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			up, err := store.Create(1, 1, root, "", "disk-"+string(rune('a'+idx))+".bin", 200)
			if err == nil {
				okCount.Add(1)
				kept <- up
				return
			}
			if errors.Is(err, uploads.ErrInsufficientSpace) {
				lowSpaceCount.Add(1)
				return
			}
			t.Errorf("unexpected Create error: %v", err)
		}(i)
	}
	close(start)
	wg.Wait()
	close(kept)

	if okCount.Load() != 2 || lowSpaceCount.Load() != workers-2 {
		t.Fatalf("parallel free-space check: ok=%d lowSpace=%d, want 2 and %d", okCount.Load(), lowSpaceCount.Load(), workers-2)
	}

	var active []uploads.Upload
	for up := range kept {
		active = append(active, up)
	}

	// Simulate writing 150 bytes of active[0] to disk (OS free drops by 150 -> 850;
	// remaining in-flight drops by 150 -> 50 + 200 = 250; remaining usable stays 850 - 250 - 500 = 100).
	if _, err := store.Append(active[0].ID, 0, bytes.NewReader(bytes.Repeat([]byte("d"), 150))); err != nil {
		t.Fatal(err)
	}
	osFree.Add(-150)

	if _, err := store.Create(1, 1, root, "", "over.bin", 101); !errors.Is(err, uploads.ErrInsufficientSpace) {
		t.Fatalf("expected ErrInsufficientSpace for 101 bytes, got %v", err)
	}
	exact, err := store.Create(1, 1, root, "", "exact.bin", 100)
	if err != nil {
		t.Fatalf("expected exact 100-byte upload to fit without double counting written bytes, got %v", err)
	}
	_ = store.Delete(exact.ID)
}
