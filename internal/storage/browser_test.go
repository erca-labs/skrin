package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"app/internal/storage"
)

func TestListHidesSyncthingArtifactsAndSymlinks(t *testing.T) {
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

	mustWrite(t, filepath.Join(root, "photo.png"), "png")
	mustWrite(t, filepath.Join(root, ".DS_Store"), "mac")
	mustWrite(t, filepath.Join(root, ".stignore"), "ignore")
	mustWrite(t, filepath.Join(root, "notes.sync-conflict-20261225-120000-ABCD.txt"), "conflict")
	if err := os.Mkdir(filepath.Join(root, ".stversions"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Trips"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(root, "sneaky")); err != nil {
		t.Fatal(err)
	}

	entries, err := box.List(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries: %+v, want 2", len(entries), entries)
	}
	if entries[0].Name != "Trips" || entries[0].Kind != "dir" {
		t.Fatalf("expected Trips dir first, got %+v", entries[0])
	}
	if entries[1].Name != "photo.png" || entries[1].PreviewKind != "image" {
		t.Fatalf("expected photo.png image second, got %+v", entries[1])
	}
}

func TestMakeDirRenameMoveAndTrashRoundTrip(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.EnsurePersonalDir(2)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := box.MakeDir(root, "", "Archive"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, "draft.txt"), "hello")

	// Rename
	if _, err := box.Rename(root, "draft.txt", "final.txt"); err != nil {
		t.Fatal(err)
	}
	// Move into Archive
	if _, err := box.Move(root, "final.txt", "Archive"); err != nil {
		t.Fatal(err)
	}
	// Moving a directory into itself is rejected.
	if _, err := box.Move(root, "Archive", "Archive/sub"); !errors.Is(err, storage.ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath moving dir into descendant, got %v", err)
	}

	// Move to Trash
	key, name, kind, size, err := box.MoveToTrash(root, "Archive/final.txt")
	if err != nil {
		t.Fatal(err)
	}
	if name != "final.txt" || kind != "file" || size != 5 {
		t.Fatalf("unexpected trash metadata: %q %q %d", name, kind, size)
	}

	// Put a colliding file at the original path, then restore: should suffix cleanly.
	mustWrite(t, filepath.Join(root, "Archive", "final.txt"), "new")
	restoredRel, err := box.RestoreFromTrash(root, key, "Archive/final.txt")
	if err != nil {
		t.Fatal(err)
	}
	if restoredRel != "Archive/final (restored).txt" {
		t.Fatalf("restoredRel = %q, want Archive/final (restored).txt", restoredRel)
	}

	// Trash again and delete permanently.
	key2, _, _, _, err := box.MoveToTrash(root, restoredRel)
	if err != nil {
		t.Fatal(err)
	}
	if err := box.DeleteTrashed(key2); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewKindBlocksExecutableTypes(t *testing.T) {
	for _, safe := range []struct {
		name string
		want string
	}{
		{"a.PNG", "image"},
		{"b.jpg", "image"},
		{"doc.pdf", "pdf"},
		{"clip.mp4", "video"},
		{"song.MP3", "audio"},
		{"notes.txt", "text"},
		{"README.md", "text"},
	} {
		if got := storage.PreviewKind(safe.name); got != safe.want {
			t.Errorf("PreviewKind(%q) = %q, want %q", safe.name, got, safe.want)
		}
	}

	for _, unsafe := range []string{"xss.svg", "page.html", "script.js", "data.xml", "page.md.html", "txt"} {
		if got := storage.PreviewKind(unsafe); got != "" {
			t.Errorf("PreviewKind(%q) = %q, want empty", unsafe, got)
		}
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
