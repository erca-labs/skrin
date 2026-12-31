package storage_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"app/internal/storage"
)

func TestListAndSearchPutFoldersFirstAndNamesInOrder(t *testing.T) {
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

	for _, dir := range []string{"Photos 10", "Photos 2", "Photos åäö"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"photo 10.jpg", "Photo 2.jpg", "photo ö.jpg", "photo ä.jpg", "photo å.jpg", "photo z.jpg"} {
		mustWrite(t, filepath.Join(root, file), "x")
	}
	mustWrite(t, filepath.Join(root, "Photos 10", "photo 3.jpg"), "x")

	list, err := box.List(root, "")
	if err != nil {
		t.Fatal(err)
	}
	wantList := []string{
		"Photos 2", "Photos 10", "Photos åäö",
		"Photo 2.jpg", "photo 10.jpg", "photo z.jpg", "photo å.jpg", "photo ä.jpg", "photo ö.jpg",
	}
	if got := entryPaths(list); !slices.Equal(got, wantList) {
		t.Errorf("list: got %q, want %q", got, wantList)
	}

	hits, err := box.Search(root, "photo")
	if err != nil {
		t.Fatal(err)
	}
	// By name, whichever folder a match is in.
	wantHits := slices.Insert(slices.Clone(wantList), 4, "Photos 10/photo 3.jpg")
	if got := entryPaths(hits); !slices.Equal(got, wantHits) {
		t.Errorf("search: got %q, want %q", got, wantHits)
	}
}

func entryPaths(entries []storage.Entry) []string {
	paths := make([]string, len(entries))
	for i, entry := range entries {
		paths[i] = entry.Path
	}

	return paths
}
