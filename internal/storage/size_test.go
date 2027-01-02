package storage_test

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"app/internal/storage"
)

func folderBytes(t *testing.T, box *storage.Box, root string) int64 {
	t.Helper()
	stats, err := box.Stats(t.Context(), root)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	return stats.Bytes()
}

func TestStatsSkipHiddenFilesAndStayCachedUntilInvalidated(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rel, err := box.CreatePersonalDir(1)
	if err != nil {
		t.Fatalf("CreatePersonalDir: %v", err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatalf("FolderRoot: %v", err)
	}

	mustWrite := func(p string, n int) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, bytes.Repeat([]byte("a"), n), 0o640); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	mustWrite("a.txt", 100)
	mustWrite("sub/b.bin", 250)
	// Hidden and internal files must be ignored.
	mustWrite(".stversions/old.txt", 999)
	mustWrite(".stfolder/marker", 50)
	mustWrite(".stignore", 20)
	mustWrite(".DS_Store", 40)
	mustWrite("note.sync-conflict-20261226-120000-ABC.txt", 77)
	mustWrite(".syncthing.note.sync-conflict-20261226-120000-ABC.txt.tmp", 33)
	mustWrite(".skrin-thumbs/x.jpg", 88)

	// Symlink must be ignored.
	outside := filepath.Join(t.TempDir(), "big.bin")
	_ = os.WriteFile(outside, bytes.Repeat([]byte("z"), 500), 0o640)
	_ = os.Symlink(outside, filepath.Join(root, "escape.bin"))

	box.SetStatsTTL(time.Minute)
	if box.HasStats(root) {
		t.Fatal("expected no stats before the first read")
	}
	stats, err := box.Stats(t.Context(), root)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if !box.HasStats(root) {
		t.Fatal("expected stats after the first read")
	}
	total, dirs := stats.Sizes("")
	if total != 350 || len(dirs) != 1 || dirs["sub"] != 250 {
		t.Fatalf("expected 350 bytes with 250 in sub, got %d and %v", total, dirs)
	}
	if stats.Conflicts() != 1 {
		t.Fatalf("expected 1 conflict, got %d", stats.Conflicts())
	}

	// Writing externally hits the cache until invalidated.
	mustWrite("sub/c.bin", 50)
	cached := folderBytes(t, box, root)
	if cached != 350 {
		t.Fatalf("expected cached size 350, got %d", cached)
	}

	box.InvalidateSize(filepath.Join(root, "sub", "c.bin"))
	fresh := folderBytes(t, box, root)
	if fresh != 400 {
		t.Fatalf("expected invalidated size 400, got %d", fresh)
	}

	// Moving a file to Trash invalidates the cached folder size automatically.
	if _, _, _, _, err := box.MoveToTrash(root, "sub/c.bin"); err != nil {
		t.Fatalf("MoveToTrash: %v", err)
	}
	afterTrash := folderBytes(t, box, root)
	if afterTrash != 350 {
		t.Fatalf("expected size 350 after MoveToTrash, got %d", afterTrash)
	}
}

func TestStatsFollowChangesToNestedDirectories(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	root := filepath.Join(box.Root(), "shared", "1")
	write := func(rel string, n int) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, bytes.Repeat([]byte("a"), n), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	assertDirs := func(rel string, wantTotal int64, want map[string]int64) {
		t.Helper()
		stats, err := box.Stats(t.Context(), root)
		if err != nil {
			t.Fatalf("Stats: %v", err)
		}
		if total, dirs := stats.Sizes(rel); total != wantTotal || !maps.Equal(dirs, want) {
			t.Fatalf("expected %d and %v in %q, got %d and %v", wantTotal, want, rel, total, dirs)
		}
	}

	write("Photos/2025/a.jpg", 10)
	write("Photos/2025.old/b.jpg", 20)
	write("Photos/c.jpg", 5)
	assertDirs("", 35, map[string]int64{"Photos": 35})
	assertDirs("Photos", 35, map[string]int64{"Photos/2025": 10, "Photos/2025.old": 20})

	if _, err := box.Rename(root, "Photos/2025", "Summer"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	assertDirs("Photos", 35, map[string]int64{"Photos/Summer": 10, "Photos/2025.old": 20})

	if _, err := box.Move(root, "Photos/Summer", ""); err != nil {
		t.Fatalf("Move: %v", err)
	}
	assertDirs("", 35, map[string]int64{"Photos": 25, "Summer": 10})

	// An upload can create several directories at once.
	write("Docs/Taxes/2026/form.pdf", 7)
	box.InvalidateSize(filepath.Join(root, "Docs", "Taxes", "2026", "form.pdf"))
	assertDirs("", 42, map[string]int64{"Photos": 25, "Summer": 10, "Docs": 7})
	assertDirs("Docs/Taxes", 7, map[string]int64{"Docs/Taxes/2026": 7})

	write("Docs/note.sync-conflict-20261226-120000-ABC.txt", 9)
	box.InvalidateSize(filepath.Join(root, "Docs", "note.sync-conflict-20261226-120000-ABC.txt"))
	if stats, _ := box.Stats(t.Context(), root); stats.Conflicts() != 1 {
		t.Fatalf("expected 1 conflict, got %d", stats.Conflicts())
	}
	if _, _, _, _, err := box.ResolveConflict(root, "Docs/note.sync-conflict-20261226-120000-ABC.txt", storage.ConflictKeepConflict); err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}
	if stats, _ := box.Stats(t.Context(), root); stats.Conflicts() != 0 || stats.Bytes() != 51 {
		t.Fatalf("expected no conflicts and 51 bytes, got %d and %d", stats.Conflicts(), stats.Bytes())
	}
}

func TestOldStatsAreServedWhileTheyRefresh(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	box.SetStatsTTL(0)
	root := filepath.Join(box.Root(), "shared", "1")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if got := folderBytes(t, box, root); got != 0 {
		t.Fatalf("expected an empty folder, got %d bytes", got)
	}

	// Syncthing writes to the folder without telling the box.
	if err := os.WriteFile(filepath.Join(root, "synced.txt"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	if got := folderBytes(t, box, root); got != 0 {
		t.Fatalf("expected the last known size at once, got %d bytes", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for folderBytes(t, box, root) != 5 {
		if time.Now().After(deadline) {
			t.Fatal("the stats were never refreshed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAPollWalksAgainOnlyWhenTheSequenceChanged(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	box.SetStatsTTL(0)
	root := filepath.Join(box.Root(), "shared", "1")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	poll := func(sequence int64) int64 {
		t.Helper()
		stats, err := box.StatsAt(t.Context(), root, sequence)
		if err != nil {
			t.Fatal(err)
		}

		return stats.Bytes()
	}
	if got := poll(7); got != 0 {
		t.Fatalf("expected an empty folder, got %d bytes", got)
	}

	// Were the folder walked again, these bytes would show up.
	if err := os.WriteFile(filepath.Join(root, "synced.txt"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, sequence := range []int64{7, 0, 7} {
		for range 5 {
			if got := poll(sequence); got != 0 {
				t.Fatalf("a poll at sequence %d walked the folder: %d bytes", sequence, got)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// Skrin's own changes count without a walk of the folder.
	own := filepath.Join(root, "Trips")
	if err := os.MkdirAll(own, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "a.txt"), []byte("abc"), 0o640); err != nil {
		t.Fatal(err)
	}
	box.InvalidateSize(filepath.Join(own, "a.txt"))
	if got := poll(7); got != 8 {
		t.Fatalf("own change: %d bytes, want 8", got)
	}

	if err := os.WriteFile(filepath.Join(own, "b.txt"), []byte("de"), 0o640); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for poll(8) != 10 {
		if time.Now().After(deadline) {
			t.Fatal("a new sequence never refreshed the stats")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestStatsOfAMissingFolderFail(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	missing := filepath.Join(box.Root(), "shared", "9")
	if _, err := box.Stats(t.Context(), missing); err == nil {
		t.Fatal("expected an error for a missing folder")
	}
	if all := box.StatsAll(t.Context(), []string{missing}); len(all) != 0 {
		t.Fatalf("expected the missing folder to be left out, got %v", all)
	}
}
