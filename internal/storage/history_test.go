package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"app/internal/storage"
)

func TestListAndRestoreVersions(t *testing.T) {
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

	verDir := filepath.Join(root, ".stversions", "Docs")
	if err := os.MkdirAll(verDir, 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(verDir, "Budget~20261224-093000.xlsx"), "old-v1")
	if err := os.MkdirAll(filepath.Join(root, "Docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "Docs", "Budget.xlsx"), "current")

	versions, err := storage.ListVersions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 1 || versions[0].OriginalPath != "Docs/Budget.xlsx" || versions[0].Name != "Budget.xlsx" {
		t.Fatalf("unexpected versions: %+v", versions)
	}

	// Restoring does not overwrite the existing Budget.xlsx.
	restored, err := box.RestoreVersion(root, versions[0].VersionPath)
	if err != nil {
		t.Fatal(err)
	}
	if restored != "Docs/Budget (restored).xlsx" {
		t.Fatalf("restored = %q, want Docs/Budget (restored).xlsx", restored)
	}
}

func TestFileVersionsOfOneFile(t *testing.T) {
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
	dir := filepath.Join(root, ".stversions", "Docs")
	if err := os.MkdirAll(filepath.Join(dir, "Budget.xlsx"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, "Budget~20261221-204500.xlsx"), "older")
	mustWrite(t, filepath.Join(dir, "Budget~20261224-093000.xlsx"), "newer!")
	mustWrite(t, filepath.Join(dir, "Budget 2~20261225-093000.xlsx"), "another file")
	mustWrite(t, filepath.Join(root, ".stversions", "Budget~20261226-093000.xlsx"), "another directory")
	changed := time.Date(2026, 12, 20, 8, 15, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, "Budget~20261224-093000.xlsx"), changed, changed); err != nil {
		t.Fatal(err)
	}

	versions, err := box.FileVersions(root, "Docs/Budget.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].Size != 6 || versions[1].VersionPath != "Docs/Budget~20261221-204500.xlsx" {
		t.Fatalf("unexpected versions: %+v", versions)
	}
	if !versions[0].ModifiedAt.Equal(changed) {
		t.Fatalf("modified at %v, want %v", versions[0].ModifiedAt, changed)
	}

	for _, path := range []string{"Docs/Other.xlsx", "Nowhere/Budget.xlsx", "Docs/Budget~20261221-204500.xlsx/in.txt"} {
		if versions, err := box.FileVersions(root, path); err != nil || len(versions) != 0 {
			t.Fatalf("FileVersions(%q) = %+v, %v", path, versions, err)
		}
	}
	for _, path := range []string{"", "../2/Budget.xlsx", ".stversions/Budget.xlsx"} {
		if _, err := box.FileVersions(root, path); !errors.Is(err, storage.ErrInvalidPath) {
			t.Fatalf("FileVersions(%q) gave %v, want ErrInvalidPath", path, err)
		}
	}
}

func TestListAndResolveConflictsSafely(t *testing.T) {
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

	mustWrite(t, filepath.Join(root, "Notes.txt"), "orig")
	conflictName := "Notes.sync-conflict-20261225-120000-MACABC.txt"
	mustWrite(t, filepath.Join(root, conflictName), "mac")
	mustWrite(t, filepath.Join(root, ".syncthing."+conflictName+".tmp"), "m") // not here yet

	conflicts, err := storage.ListConflicts(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].OriginalPath != "Notes.txt" || !conflicts[0].OriginalExists {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}

	// Keep conflict moves the original safely to Trash and promotes the conflict copy.
	key, origPath, name, _, err := box.ResolveConflict(root, conflictName, storage.ConflictKeepConflict)
	if err != nil {
		t.Fatal(err)
	}
	if key == "" || origPath != "Notes.txt" || name != "Notes.txt" {
		t.Fatalf("unexpected trashed original: key=%q origPath=%q name=%q", key, origPath, name)
	}
	got, err := os.ReadFile(filepath.Join(root, "Notes.txt"))
	if err != nil || string(got) != "mac" {
		t.Fatalf("promoted file = %q, err = %v", got, err)
	}

	// Keep both renames cleanly without touching Trash.
	conflict2 := "Notes.sync-conflict-20261225-130000-MACABC.txt"
	mustWrite(t, filepath.Join(root, conflict2), "other")
	key2, _, _, _, err := box.ResolveConflict(root, conflict2, storage.ConflictKeepBoth)
	if err != nil || key2 != "" {
		t.Fatalf("keep_both = (key=%q, err=%v)", key2, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Notes (conflict copy 25 Dec).txt")); err != nil {
		t.Fatalf("expected conflict copy file: %v", err)
	}
}
