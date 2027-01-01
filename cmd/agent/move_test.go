package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// indexedSyncthing has one folder, and like the real one it keeps the folder's
// index until the folder is removed. A folder whose index is from another path
// stops with "folder marker missing".
type indexedSyncthing struct {
	folder    map[string]any
	indexPath string
	adds      int
	failGet   bool
	failPut   bool
}

func (s *indexedSyncthing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/rest/config/folders/skrin-1" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch {
	case r.Method == http.MethodGet && s.failGet, r.Method == http.MethodPut && s.failPut:
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodDelete:
		s.folder, s.indexPath = nil, ""
	case r.Method == http.MethodPut:
		s.folder = nil
		_ = json.NewDecoder(r.Body).Decode(&s.folder)
		if s.indexPath == "" {
			s.indexPath, _ = s.folder["path"].(string)
			s.adds++
		}
	case s.folder == nil:
		w.WriteHeader(http.StatusNotFound)
	default:
		_ = json.NewEncoder(w).Encode(s.folder)
	}
}

func (s *indexedSyncthing) wantSyncing(t *testing.T, path string) {
	t.Helper()
	if s.folder == nil || s.folder["path"] != path || s.indexPath != path {
		t.Fatalf("folder = %v with the index of %q, want both at %q", s.folder, s.indexPath, path)
	}
}

func TestEnsureFolderStartsAfreshInANewLocation(t *testing.T) {
	fake := &indexedSyncthing{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	st := newLocalSyncthing(t.TempDir(), srv.URL, "k")
	before, after := filepath.Join(t.TempDir(), "before"), filepath.Join(t.TempDir(), "after")
	// The agent's choice is only for new folders, so a move must keep the folder paused.
	ensure := func(path, role string, paused bool) error {
		return st.EnsureFolder(t.Context(), "skrin-1", "My files", path, "SRV-1", role, paused)
	}

	if err := ensure(before, "editor", true); err != nil {
		t.Fatal(err)
	}
	if err := ensure(after, "editor", false); err != nil {
		t.Fatal(err)
	}
	fake.wantSyncing(t, after)
	if fake.folder["paused"] != true {
		t.Fatal("a paused folder started syncing when it moved")
	}

	// Other changes keep the index: only a move reads every file again.
	if err := ensure(after, "viewer", false); err != nil {
		t.Fatal(err)
	}
	if fake.adds != 2 {
		t.Fatalf("the folder was added %d times, want 2", fake.adds)
	}
}

func TestEnsureFolderFinishesAMoveThatFailed(t *testing.T) {
	for name, fail := range map[string]func(s *indexedSyncthing, failing bool){
		"reading the folder": func(s *indexedSyncthing, failing bool) { s.failGet = failing },
		"adding it again":    func(s *indexedSyncthing, failing bool) { s.failPut = failing },
	} {
		t.Run(name, func(t *testing.T) {
			fake := &indexedSyncthing{}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			st := newLocalSyncthing(t.TempDir(), srv.URL, "k")
			before, after := filepath.Join(t.TempDir(), "before"), filepath.Join(t.TempDir(), "after")
			ensure := func(path string) error {
				return st.EnsureFolder(t.Context(), "skrin-1", "My files", path, "SRV-1", "editor", false)
			}
			if err := ensure(before); err != nil {
				t.Fatal(err)
			}

			fail(fake, true)
			if err := ensure(after); err == nil {
				t.Fatal("a failed move was reported as done")
			}
			fail(fake, false)
			if err := ensure(after); err != nil {
				t.Fatal(err)
			}
			fake.wantSyncing(t, after)
		})
	}
}
