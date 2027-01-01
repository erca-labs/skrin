package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"app/internal/storage"
)

// macSystemNames mirrors the Mac agent's default .stignore (cmd/agent/syncthing.go).
var macSystemNames = []string{".DS_Store", "._photo.jpg", ".localized", ".Spotlight-V100", ".Trashes"}

func TestIsHiddenCoversMacSystemNames(t *testing.T) {
	for _, name := range macSystemNames {
		if !storage.IsHidden(name) {
			t.Errorf("IsHidden(%q) = false, want true", name)
		}
		if _, err := storage.ValidateName(name); !errors.Is(err, storage.ErrInvalidName) {
			t.Errorf("ValidateName(%q) = %v, want ErrInvalidName", name, err)
		}
	}
	for _, name := range []string{".env", ".gitignore", "_photo.jpg", "photo.jpg", ".Trashes-notes", "DS_Store"} {
		if storage.IsHidden(name) {
			t.Errorf("IsHidden(%q) = true, want false", name)
		}
	}
}

func TestHasHiddenPartChecksEverySegment(t *testing.T) {
	for _, name := range macSystemNames {
		for _, rel := range []string{name, name + "/501/x.txt", "Trips/" + name, "Trips/" + name + "/x.txt"} {
			if !storage.HasHiddenPart(rel) {
				t.Errorf("HasHiddenPart(%q) = false, want true", rel)
			}
		}
	}
	for _, rel := range []string{"", ".env", "Trips/.env", "Trips/photo.jpg", ".config/app.toml"} {
		if storage.HasHiddenPart(rel) {
			t.Errorf("HasHiddenPart(%q) = true, want false", rel)
		}
	}
}

func TestMacSystemFilesStayHiddenButTravelWithTheirFolder(t *testing.T) {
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

	write := func(p string, n int) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, n), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write("Trips/photo.jpg", 10)
	write("Trips/.env", 5)
	for _, name := range macSystemNames {
		write("Trips/"+name+"/photo.jpg", 1000) // as a directory
		write("Trips/Loose/"+name, 1000)        // and as a file
	}

	entries, err := box.List(root, "Trips")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Name] = true
		if storage.HasHiddenPart(e.Path) {
			t.Errorf("List shows hidden entry %q", e.Path)
		}
	}
	if !seen["photo.jpg"] || !seen[".env"] {
		t.Fatalf("List lost ordinary files: %v", seen)
	}

	for _, name := range macSystemNames {
		if _, err := box.List(root, "Trips/"+name); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("List inside %q = %v, want ErrInvalidPath", name, err)
		}
		if _, err := box.Thumbnail(t.Context(), root, "Trips/"+name+"/photo.jpg"); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("Thumbnail inside %q = %v, want ErrInvalidPath", name, err)
		}
		if _, err := box.Move(root, "Trips/"+name, ""); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("Move of %q = %v, want ErrInvalidPath", name, err)
		}
		if _, err := box.Move(root, "Trips/photo.jpg", "Trips/"+name); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("Move into %q = %v, want ErrInvalidPath", name, err)
		}
	}

	hits, err := box.Search(root, "photo")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "Trips/photo.jpg" {
		t.Fatalf("Search = %+v, want only Trips/photo.jpg", hits)
	}

	loose, err := box.List(root, "Trips/Loose")
	if err != nil || len(loose) != 0 {
		t.Fatalf("List Trips/Loose = %+v, %v, want empty", loose, err)
	}

	want := int64(10 + 5) // photo.jpg and .env

	if got := folderBytes(t, box, root); got != want {
		t.Fatalf("Stats bytes = %d, want %d", got, want)
	}

	// Renaming, moving, trashing and restoring the folder carries the system files along.
	if _, err := box.Rename(root, "Trips", "Holiday"); err != nil {
		t.Fatal(err)
	}
	if _, err := box.MakeDir(root, "", "Archive"); err != nil {
		t.Fatal(err)
	}
	if _, err := box.Move(root, "Holiday", "Archive"); err != nil {
		t.Fatal(err)
	}
	key, _, _, size, err := box.MoveToTrash(root, "Archive")
	if err != nil {
		t.Fatal(err)
	}
	if size != want {
		t.Fatalf("trashed size = %d, want %d", size, want)
	}
	if _, err := box.RestoreFromTrash(root, key, "Archive"); err != nil {
		t.Fatal(err)
	}
	for _, name := range macSystemNames {
		if _, err := os.Stat(filepath.Join(root, "Archive", "Holiday", name, "photo.jpg")); err != nil {
			t.Errorf("%s did not travel with its folder: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, "Archive", "Holiday", "Loose", name)); err != nil {
			t.Errorf("%s file did not travel with its folder: %v", name, err)
		}
	}
}
