package storage_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"app/internal/storage"
)

// versionsFolder is a folder as Syncthing leaves it: its copies keep the size and modification time of the file.
type versionsFolder struct {
	t    *testing.T
	box  *storage.Box
	root string
}

func newVersionsFolder(t *testing.T) versionsFolder {
	t.Helper()
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.CreatePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	return versionsFolder{t, box, root}
}

func (f versionsFolder) put(rel, data string, modified int64) {
	f.t.Helper()
	full := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		f.t.Fatal(err)
	}
	mustWrite(f.t, full, data)
	at := time.Unix(1_790_000_000+modified, 123)
	if err := os.Chtimes(full, at, at); err != nil {
		f.t.Fatal(err)
	}
}

func (f versionsFolder) split(trashed ...storage.TrashedPath) (deleted, earlier []string) {
	f.t.Helper()
	stats, err := f.box.Stats(f.t.Context(), f.root)
	if err != nil {
		f.t.Fatal(err)
	}

	return f.splitWith(stats, trashed...)
}

func (f versionsFolder) splitWith(stats storage.FolderStats, trashed ...storage.TrashedPath) (deleted, earlier []string) {
	f.t.Helper()
	gone, rest, err := storage.SplitVersions(f.root, stats, trashed)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, e := range gone {
		deleted = append(deleted, e.VersionPath)
	}
	for _, e := range rest {
		earlier = append(earlier, e.VersionPath)
	}
	slices.Sort(deleted)
	slices.Sort(earlier)

	return deleted, earlier
}

func expectPaths(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s = %q, want %q", what, got, want)
	}
}

func TestSplitVersionsTellsDeletedFilesFromMovedAndReplacedOnes(t *testing.T) {
	f := newVersionsFolder(t)
	f.put(".stversions/Gone~20261224-100000.txt", "old", 1)
	f.put(".stversions/Gone~20261224-110000.txt", "newer", 2)
	f.put(".stversions/Empty~20261224-100000.txt", "", 3)
	f.put("Other empty.txt", "", 3)
	f.put(".stversions/Replaced~20261224-100000.txt", "before", 4)
	f.put("Replaced.txt", "after", 5)
	f.put(".stversions/Renamed~20261224-100000.txt", "renamed", 6)
	f.put("New name.txt", "renamed", 6)
	f.put(".stversions/Moved~20261224-100000.txt", "moved", 7)
	f.put("Sub/Moved.txt", "moved", 7)
	// Moved, and then replaced where it is now.
	f.put(".stversions/Both~20261224-100000.txt", "both", 8)
	f.put(".stversions/Sub/Both~20261224-110000.txt", "both", 8)
	f.put("Sub/Both.txt", "both, changed", 9)
	// The same size at another time is another file.
	f.put(".stversions/Twin~20261224-100000.txt", "twin", 10)
	f.put("Twin 2.txt", "twin", 11)
	// So is one with the same size and time but something else in it.
	f.put(".stversions/Burst 1~20261224-100000.jpg", "photo 1", 12)
	f.put("Burst 2.jpg", "photo 2", 12)

	deleted, earlier := f.split()
	expectPaths(t, "deleted", deleted,
		"Burst 1~20261224-100000.jpg", "Empty~20261224-100000.txt", "Gone~20261224-110000.txt", "Twin~20261224-100000.txt")
	expectPaths(t, "earlier", earlier,
		"Both~20261224-100000.txt", "Moved~20261224-100000.txt", "Renamed~20261224-100000.txt",
		"Replaced~20261224-100000.txt", "Sub/Both~20261224-110000.txt")
}

func TestSplitVersionsDoesNotTrustOldStats(t *testing.T) {
	f := newVersionsFolder(t)
	f.put("Sub/Plan.txt", "plan", 1)
	f.put("Sub/Notes.txt", "notes", 2)
	old, err := f.box.Stats(t.Context(), f.root)
	if err != nil {
		t.Fatal(err)
	}

	// The stats still hold the deleted file, and don't know the new name of the other one.
	for _, name := range []string{"Plan", "Notes"} {
		if err := os.Remove(filepath.Join(f.root, "Sub", name+".txt")); err != nil {
			t.Fatal(err)
		}
	}
	f.put(".stversions/Sub/Plan~20261224-100000.txt", "plan", 1)
	f.put(".stversions/Sub/Notes~20261224-100000.txt", "notes", 2)
	f.put("Sub/Notes 2.txt", "notes", 2)

	deleted, earlier := f.splitWith(old)
	expectPaths(t, "deleted", deleted, "Sub/Plan~20261224-100000.txt")
	expectPaths(t, "earlier", earlier, "Sub/Notes~20261224-100000.txt")
}

func TestSplitVersionsLeavesWhatIsInTrashAlready(t *testing.T) {
	f := newVersionsFolder(t)
	f.put(".stversions/Trip/Map~20261224-100000.txt", "map", 1)
	f.put(".stversions/Trip 2/Map~20261224-100000.txt", "map2", 2)
	saved := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)

	deleted, earlier := f.split(storage.TrashedPath{Path: "Trip", At: saved.Add(time.Hour)})
	expectPaths(t, "deleted", deleted, "Trip 2/Map~20261224-100000.txt")
	expectPaths(t, "earlier", earlier, "Trip/Map~20261224-100000.txt")

	// A new file at the same path was deleted on a Mac after that.
	deleted, _ = f.split(storage.TrashedPath{Path: "Trip", At: saved.Add(-time.Hour)})
	expectPaths(t, "deleted", deleted, "Trip 2/Map~20261224-100000.txt", "Trip/Map~20261224-100000.txt")
}

func TestEarlierCopiesFollowAFileMovedInSkrin(t *testing.T) {
	f := newVersionsFolder(t)
	f.put("Docs/Budget.xlsx", "now", 1)
	f.put(".stversions/Docs/Budget~20261224-100000.xlsx", "before", 2)
	f.put(".stversions/Docs/Old~20261224-100000.txt", "deleted", 3)
	f.put(".stversions/Papers/Docs/Older~20261224-100000.txt", "was here", 4)

	if _, err := f.box.Rename(f.root, "Docs/Budget.xlsx", "Money.v2.numbers"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.box.MakeDir(f.root, "", "Papers"); err != nil {
		t.Fatal(err)
	}
	// Copies from a directory that had the same path before are in the way.
	if _, err := f.box.Move(f.root, "Docs", "Papers"); err != nil {
		t.Fatal(err)
	}

	versions, err := f.box.FileVersions(f.root, "Papers/Docs/Money.v2.numbers")
	if err != nil || len(versions) != 1 || versions[0].Size != int64(len("before")) {
		t.Fatalf("versions = %+v, %v", versions, err)
	}
	deleted, earlier := f.split()
	expectPaths(t, "deleted", deleted, "Papers/Docs/Older~20261224-100000.txt", "Papers/Docs/Old~20261224-100000.txt")
	expectPaths(t, "earlier", earlier, "Papers/Docs/Money.v2~20261224-100000.numbers")

	// Without copies in the way, the directory of copies moves as it is.
	if _, err := f.box.Rename(f.root, "Papers", "Archive"); err != nil {
		t.Fatal(err)
	}
	_, earlier = f.split()
	expectPaths(t, "earlier", earlier, "Archive/Docs/Money.v2~20261224-100000.numbers")
}

func TestEarlierCopiesOfWhatIsInTrashStayWhenTheirDirectoryMoves(t *testing.T) {
	f := newVersionsFolder(t)
	f.put("Docs/Plan.txt", "now", 1)
	f.put(".stversions/Docs/Plan~20261224-100000.txt", "before", 2)
	f.put(".stversions/Docs/Note~20261224-100000.txt", "trashed", 3)
	note := storage.TrashedPath{Path: "Docs/Note.txt", At: time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)}

	if _, err := f.box.Rename(f.root, "Docs", "Papers", note); err != nil {
		t.Fatal(err)
	}
	deleted, earlier := f.split(note)
	expectPaths(t, "deleted", deleted)
	expectPaths(t, "earlier", earlier, "Docs/Note~20261224-100000.txt", "Papers/Plan~20261224-100000.txt")

	if err := f.box.DeleteVersionsInTrash(f.root, note); err != nil {
		t.Fatal(err)
	}
	_, earlier = f.split()
	expectPaths(t, "earlier", earlier, "Papers/Plan~20261224-100000.txt")
}

func TestEarlierCopiesFollowTheFileWithTheSameSpaces(t *testing.T) {
	for _, rel := range []string{" note.txt", "./ note.txt"} {
		f := newVersionsFolder(t)
		f.put("note.txt", "plain", 1)
		f.put(" note.txt", "spaced", 2)
		f.put(".stversions/note~20261224-100000.txt", "plain before", 3)
		f.put(".stversions/ note~20261224-100000.txt", "spaced before", 4)

		if _, err := f.box.Rename(f.root, rel, "moved.txt"); err != nil {
			t.Fatal(err)
		}
		_, earlier := f.split()
		expectPaths(t, "earlier", earlier, "moved~20261224-100000.txt", "note~20261224-100000.txt")
		if moved, err := f.box.FileVersions(f.root, "moved.txt"); err != nil || len(moved) != 1 || moved[0].Size != int64(len("spaced before")) {
			t.Fatalf("%q: moved = %+v, %v", rel, moved, err)
		}
	}
}

func TestDeletingCopiesFailsWhenTheyCantBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read everything")
	}
	f := newVersionsFolder(t)
	f.put(".stversions/Docs/Sub/Note~20261224-100000.txt", "before", 1)
	f.put(".stversions/Other/Note~20261224-100000.txt", "before", 2)
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.Local)
	closed := filepath.Join(f.root, ".stversions", "Docs", "Sub")
	t.Cleanup(func() { _ = os.Chmod(closed, 0o750) })

	// With 0400 the names can be read, but nothing about the files.
	for _, mode := range []os.FileMode{0, 0o400} {
		if err := os.Chmod(closed, mode); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{"Docs", "Docs/Sub/Note.txt"} {
			if err := f.box.DeleteVersionsInTrash(f.root, storage.TrashedPath{Path: rel, At: at}); err == nil {
				t.Fatalf("deleting the copies of %s said nothing with mode %o", rel, mode)
			}
		}
	}
	// It's only in the way of what is in there.
	if err := f.box.DeleteVersionsInTrash(f.root, storage.TrashedPath{Path: "Other", At: at}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(closed, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := f.box.DeleteVersionsInTrash(f.root, storage.TrashedPath{Path: "Docs", At: at}); err != nil {
		t.Fatal(err)
	}
	deleted, earlier := f.split()
	expectPaths(t, "deleted", deleted)
	expectPaths(t, "earlier", earlier)
}

func TestEarlierCopiesKeepUnusualNames(t *testing.T) {
	for _, name := range []string{"note.", ".hidden", "no extension", "two\nlines.txt", "a~b.tar.gz"} {
		f := newVersionsFolder(t)
		f.put("Plan.txt", "now", 1)
		f.put(".stversions/Plan~20261224-100000.txt", "before", 2)
		if _, err := f.box.Rename(f.root, "Plan.txt", name); err != nil {
			t.Fatal(err)
		}
		if versions, err := f.box.FileVersions(f.root, name); err != nil || len(versions) != 1 {
			t.Fatalf("%q: versions = %+v, %v", name, versions, err)
		}
		deleted, _ := f.split()
		expectPaths(t, "deleted", deleted)
	}
}
