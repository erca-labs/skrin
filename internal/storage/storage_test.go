package storage_test

import (
	"errors"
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

	personal, err := box.EnsurePersonalDir(7)
	if err != nil || personal != "users/7" {
		t.Fatalf("EnsurePersonalDir = (%q, %v)", personal, err)
	}
	shared, err := box.EnsureSharedDir(3)
	if err != nil || shared != "shared/3" {
		t.Fatalf("EnsureSharedDir = (%q, %v)", shared, err)
	}

	for _, hidden := range []string{".stversions", ".stfolder", ".stignore", ".DS_Store", "Budget.sync-conflict-20261225-120000-ABCD.xlsx"} {
		if !storage.IsHidden(hidden) {
			t.Errorf("expected %q to be hidden", hidden)
		}
	}
	for _, visible := range []string{"Summer 2026", "Passport scan.pdf", "notes.txt"} {
		if storage.IsHidden(visible) {
			t.Errorf("expected %q to be visible", visible)
		}
	}
}
