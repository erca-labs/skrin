package storage_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"

	"app/internal/storage"
)

func TestResolveBlocksTraversalAndAbsolutePaths(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{
		"../secret.txt",
		"sub/../../secret.txt",
		"/etc/passwd",
		"foo\x00bar",
		`..\escape`,
	} {
		if _, err := box.Resolve(box.Root(), bad); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("Resolve(%q) = %v, want ErrInvalidPath", bad, err)
		}
	}
}

func TestResolveBlocksSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	box, err := storage.New(root)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := box.Resolve(box.Root(), "escape/secret.txt"); !errors.Is(err, storage.ErrInvalidPath) {
		t.Fatalf("Resolve symlink escape = %v, want ErrInvalidPath", err)
	}
	if _, err := box.Resolve(box.Root(), "escape/nested/newfile.txt"); !errors.Is(err, storage.ErrInvalidPath) {
		t.Fatalf("Resolve future file under symlink escape = %v, want ErrInvalidPath", err)
	}
}

func TestResolveNormalizesMacOSNFDToNFC(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	nfd := norm.NFD.String("Sommarbild åäö.jpg")
	got, err := box.Resolve(box.Root(), nfd)
	if err != nil {
		t.Fatalf("Resolve returned error: %v", err)
	}

	want := filepath.Join(box.Root(), norm.NFC.String("Sommarbild åäö.jpg"))
	if got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}
}

func TestEnsureDirsAndIsHidden(t *testing.T) {
	root := t.TempDir()
	box, err := storage.New(root)
	if err != nil {
		t.Fatal(err)
	}

	personal, err := box.CreatePersonalDir(7)
	if err != nil || personal != "users/7" {
		t.Fatalf("CreatePersonalDir = (%q, %v)", personal, err)
	}
	shared, err := box.CreateSharedDir(3)
	if err != nil || shared != "shared/3" {
		t.Fatalf("CreateSharedDir = (%q, %v)", shared, err)
	}

	for _, hidden := range []string{".stversions", ".stfolder", ".stignore", ".DS_Store", "Budget.sync-conflict-20261225-120000-ABCD.xlsx", ".syncthing.Budget.xlsx.tmp"} {
		if !storage.IsHidden(hidden) {
			t.Errorf("expected %q to be hidden", hidden)
		}
	}
	for _, visible := range []string{"Summer 2026", "Passport scan.pdf", "notes.txt", "syncthing.Budget.xlsx.tmp", ".syncthing.md", "Budget.tmp"} {
		if storage.IsHidden(visible) {
			t.Errorf("expected %q to be visible", visible)
		}
	}
}

func TestNewDirsAreNeverOnesAlreadyThere(t *testing.T) {
	root := t.TempDir()
	box, err := storage.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if used, err := box.UsedIDs(); err != nil || len(used.Users)+len(used.Folders) != 0 {
		t.Fatalf("UsedIDs of an empty box = (%v, %v)", used, err)
	}
	for _, dir := range []string{"users/2", "users/3-8", "users/notes", "shared/5"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	used, err := box.UsedIDs()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]bool{2: true, 3: true}; !maps.Equal(used.Users, want) {
		t.Errorf("used account IDs = %v, want %v", used.Users, want)
	}
	if want := map[int64]bool{5: true, 8: true}; !maps.Equal(used.Folders, want) {
		t.Errorf("used folder IDs = %v, want %v", used.Folders, want)
	}

	_, personalErr := box.CreatePersonalDir(2)
	_, extraErr := box.CreatePersonalFolderDir(3, 8)
	_, sharedErr := box.CreateSharedDir(5)
	for _, err := range []error{personalErr, extraErr, sharedErr} {
		if !errors.Is(err, storage.ErrDirExists) {
			t.Errorf("creating a directory that's there = %v, want ErrDirExists", err)
		}
	}
}
