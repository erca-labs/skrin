package uploads_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"app/internal/storage"
	"app/internal/uploads"
)

func TestFinalizeRejectsExhaustedNamesAndKeepsUpload(t *testing.T) {
	store, root := newFolderStore(t)
	up, err := store.Create(1, 1, root, "", "note.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < 1000; i++ {
		name := "note.txt"
		if i > 1 {
			name = fmt.Sprintf("note (%d).txt", i)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if rel, err := store.FinalizeWith(up, root, func() error {
		t.Error("commit ran without an available filename")
		return nil
	}); !errors.Is(err, storage.ErrNoFreeName) || rel != "" {
		t.Fatalf("FinalizeWith = (%q, %v), want ErrNoFreeName", rel, err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "note.txt")); err != nil || string(got) != "existing" {
		t.Fatalf("existing file = (%q, %v), want unchanged content", got, err)
	}
	if _, err := store.Get(up.ID); err != nil {
		t.Fatalf("failed finalization lost the staged upload: %v", err)
	}

	const freed = "note (999).txt"
	if err := os.Remove(filepath.Join(root, freed)); err != nil {
		t.Fatal(err)
	}
	if rel, err := store.Finalize(up, root); err != nil || rel != freed {
		t.Fatalf("retry Finalize = (%q, %v), want (%q, nil)", rel, err, freed)
	}
}

func newFolderStore(t *testing.T) (*uploads.Store, string) {
	t.Helper()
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

	return uploads.NewStore(box), root
}

func uploadFile(store *uploads.Store, root, dir, name string, body []byte) (string, error) {
	up, err := store.Create(1, 1, root, dir, name, int64(len(body)))
	if err != nil {
		return "", err
	}
	if len(body) > 0 {
		if up, err = store.Append(up.ID, 0, bytes.NewReader(body)); err != nil {
			return "", err
		}
	}

	return store.Finalize(up, root)
}

func TestFolderUploadMakesNestedDirectories(t *testing.T) {
	store, root := newFolderStore(t)

	rel, err := uploadFile(store, root, "Holiday/2026/Day one", "beach.jpg", []byte("sand"))
	if err != nil || rel != "Holiday/2026/Day one/beach.jpg" {
		t.Fatalf("upload = (%q, %v)", rel, err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "Holiday", "2026", "Day one", "beach.jpg")); err != nil || string(got) != "sand" {
		t.Fatalf("file = %q, %v", got, err)
	}

	// A zero-byte file makes its directories too.
	if _, err := uploadFile(store, root, "Holiday/Empty", "blank.txt", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Holiday", "Empty", "blank.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestFolderUploadsMakeTheSameDirectoryAtOnce(t *testing.T) {
	store, root := newFolderStore(t)

	const n = 24
	ups := make([]uploads.Upload, n)
	for i := range ups {
		up, err := store.Create(1, 1, root, "Scans/2026/March", "page-"+strconv.Itoa(i)+".pdf", 4)
		if err != nil {
			t.Fatal(err)
		}
		if ups[i], err = store.Append(up.ID, 0, bytes.NewReader([]byte("scan"))); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, n)
	start := make(chan struct{})
	for _, up := range ups {
		wg.Add(1)
		go func(up uploads.Upload) {
			defer wg.Done()
			<-start
			if _, err := store.Finalize(up, root); err != nil {
				errs <- err
			}
		}(up)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("Finalize: %v", err)
	}

	entries, err := os.ReadDir(filepath.Join(root, "Scans", "2026", "March"))
	if err != nil || len(entries) != n {
		t.Fatalf("March has %d entries, err %v; want %d", len(entries), err, n)
	}
}

func TestFolderUploadRefusesUnsafeAndHiddenParts(t *testing.T) {
	store, root := newFolderStore(t)

	for _, dir := range []string{
		"../outside",
		"Photos/../../outside",
		"Photos/.Trashes/501",
		".DS_Store",
		"Photos/._resource",
		".skrin-trash/old",
		"Photos/.stversions",
		"Photos/a\x00b",
	} {
		if _, err := store.Create(1, 1, root, dir, "x.txt", 1); !errors.Is(err, storage.ErrInvalidPath) {
			t.Errorf("Create(dir %q) err = %v, want ErrInvalidPath", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "outside")); !os.IsNotExist(err) {
		t.Fatalf("a directory appeared outside the folder: %v", err)
	}
}

func TestFolderUploadRefusesASymlinkLeadingOutside(t *testing.T) {
	store, root := newFolderStore(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "Escape")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	if _, err := store.Create(1, 1, root, "Escape/inner", "x.txt", 1); !errors.Is(err, storage.ErrInvalidPath) {
		t.Fatalf("Create through symlink err = %v, want ErrInvalidPath", err)
	}

	// A symlink planted after the upload began is caught when it finishes.
	up, err := store.Create(1, 1, root, "Later/inner", "x.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	if up, err = store.Append(up.ID, 0, bytes.NewReader([]byte("x"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "Later")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Finalize(up, root); !errors.Is(err, storage.ErrInvalidPath) {
		t.Fatalf("Finalize through symlink err = %v, want ErrInvalidPath", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("files landed outside the folder: %v", entries)
	}
}

func TestFolderUploadNameClashes(t *testing.T) {
	store, root := newFolderStore(t)

	// An existing directory is used as it is.
	if err := os.MkdirAll(filepath.Join(root, "Recipes"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Recipes", "bread.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	rel, err := uploadFile(store, root, "Recipes", "bread.txt", []byte("new"))
	if err != nil || rel != "Recipes/bread (2).txt" {
		t.Fatalf("clashing file = (%q, %v)", rel, err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "Recipes", "bread.txt")); string(got) != "old" {
		t.Fatalf("existing file was overwritten: %q", got)
	}

	// A file where a directory should be is a plain error, at the start and at the end.
	if err := os.WriteFile(filepath.Join(root, "Taxes"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = store.Create(1, 1, root, "Taxes/2026", "return.pdf", 1)
	var notDir *uploads.NotDirectoryError
	if !errors.As(err, &notDir) || notDir.Path != "Taxes" || notDir.Name() != "Taxes" {
		t.Fatalf("Create under a file err = %v, want NotDirectoryError for Taxes", err)
	}

	up, err := store.Create(1, 1, root, "Letters/Old", "a.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	if up, err = store.Append(up.ID, 0, bytes.NewReader([]byte("a"))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Letters"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Letters", "Old"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Finalize(up, root); !errors.As(err, &notDir) || notDir.Path != "Letters/Old" {
		t.Fatalf("Finalize under a file err = %v, want NotDirectoryError for Letters/Old", err)
	}
}

func TestFinalizeShortensLongNamesToFitASuffix(t *testing.T) {
	for name, want := range map[string]string{
		strings.Repeat("a", 251) + ".txt": strings.Repeat("a", 247) + " (2).txt",
		strings.Repeat("å", 124) + ".jpg": strings.Repeat("å", 123) + " (2).jpg",
	} {
		store, root := newFolderStore(t)
		for i, wantName := range []string{name, want} {
			up, err := store.Create(1, 1, root, "Trips", name, 0)
			if err != nil {
				t.Fatal(err)
			}
			if rel, err := store.Finalize(up, root); err != nil || rel != "Trips/"+wantName {
				t.Fatalf("upload %d = %q, %v; want %q", i+1, rel, err, wantName)
			}
		}
	}
}

func TestCreateRefusesAnUploadWithNoFreeName(t *testing.T) {
	store, root := newFolderStore(t)
	for i := 1; i < 1000; i++ {
		name := "note.txt"
		if i > 1 {
			name = fmt.Sprintf("note (%d).txt", i)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Create(1, 1, root, "", "note.txt", 10); !errors.Is(err, storage.ErrNoFreeName) {
		t.Fatalf("Create = %v, want ErrNoFreeName", err)
	}
	if count, _, err := store.Unfinished(); err != nil || count != 0 {
		t.Fatalf("Unfinished = %d, %v, want nothing staged", count, err)
	}
}

func TestFailedCommitKeepsTheUploadAndExistingFiles(t *testing.T) {
	store, root := newFolderStore(t)
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	up, err := store.Create(1, 1, root, "", "note.txt", 3)
	if err != nil {
		t.Fatal(err)
	}
	if up, err = store.Append(up.ID, 0, strings.NewReader("new")); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("no database")
	if _, err := store.FinalizeWith(up, root, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatalf("FinalizeWith = %v, want the commit's error", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "note (2).txt")); !os.IsNotExist(err) {
		t.Fatalf("the published copy wasn't rolled back: %v", err)
	}
	rel, err := store.Finalize(up, root)
	if err != nil || rel != "note (2).txt" {
		t.Fatalf("retry = %q, %v", rel, err)
	}
	for name, want := range map[string]string{"note.txt": "existing", rel: "new"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}
