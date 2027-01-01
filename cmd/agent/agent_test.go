package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowBox is a Skrin server whose first status reply is written when asked for
// but held until release is closed, and a Syncthing that remembers its folders.
type slowBox struct {
	waiting chan struct{}
	release chan struct{}

	mu       sync.Mutex
	remote   []folderMapping
	synced   map[string]string // folder ID to path
	puts     []string
	statuses int
}

func (b *slowBox) serveSkrin(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case r.URL.Path == "/api/agent/status":
		reply, _ := json.Marshal(map[string]any{"server_device_id": "SRV-1", "folders": b.remote})
		b.statuses++
		if b.statuses == 1 {
			b.mu.Unlock()
			close(b.waiting)
			<-b.release
			b.mu.Lock()
		}
		_, _ = w.Write(reply)
	case r.Method == http.MethodPost && r.URL.Path == "/api/agent/folders":
		f := folderMapping{ID: 3, Name: "New", Role: "editor", FolderID: "skrin-3"}
		b.remote = append(b.remote, f)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f)
	case r.Method == http.MethodDelete:
		id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/api/agent/folders/"), 10, 64)
		var left []folderMapping
		for _, f := range b.remote {
			if f.ID != id {
				left = append(left, f)
			}
		}
		b.remote = left
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (b *slowBox) serveSyncthing(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
	switch {
	case r.URL.Path == "/rest/system/ping":
	case r.URL.Path == "/rest/config/folders":
		list := []map[string]string{}
		for id := range b.synced {
			list = append(list, map[string]string{"id": id})
		}
		_ = json.NewEncoder(w).Encode(list)
	case id != r.URL.Path && r.Method == http.MethodPut:
		var f struct {
			Path string `json:"path"`
		}
		_ = json.NewDecoder(r.Body).Decode(&f)
		b.synced[id] = f.Path
		b.puts = append(b.puts, id+" "+f.Path)
	case id != r.URL.Path && r.Method == http.MethodDelete:
		delete(b.synced, id)
	case r.Method == http.MethodPut:
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestFolderChangesDuringASlowCheckStay(t *testing.T) {
	dir := t.TempDir()
	one, two, moved, added := filepath.Join(dir, "one"), filepath.Join(dir, "two"), filepath.Join(dir, "moved"), filepath.Join(dir, "added")

	cases := []struct {
		name   string
		change func(a *agent) error
		want   map[int64]string // every folder in the configuration, with its path
		stale  string           // what the check must not set up in Syncthing
	}{
		{"link", func(a *agent) error { return a.mapFolder(t.Context(), 2, two) }, map[int64]string{1: one, 2: two}, ""},
		{"move", func(a *agent) error { return a.mapFolder(t.Context(), 1, moved) }, map[int64]string{1: moved, 2: ""}, "skrin-1 " + one},
		{"unlink", func(a *agent) error { return a.unmapFolder(t.Context(), 1) }, map[int64]string{1: "", 2: ""}, "skrin-1 " + one},
		{"create", func(a *agent) error { return a.createFolder(t.Context(), "New", "personal", added) }, map[int64]string{1: one, 2: "", 3: added}, ""},
		{"delete", func(a *agent) error { return a.deleteFolder(t.Context(), 1) }, map[int64]string{2: ""}, "skrin-1 " + one},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("HOME", t.TempDir())
			folders := []folderMapping{
				{ID: 1, Name: "One", Role: "editor", FolderID: "skrin-1", Path: one},
				{ID: 2, Name: "Two", Role: "editor", FolderID: "skrin-2"},
			}
			box := &slowBox{
				waiting: make(chan struct{}),
				release: make(chan struct{}),
				remote:  append([]folderMapping(nil), folders...),
				synced:  map[string]string{"skrin-1": one},
			}
			skrin := httptest.NewServer(http.HandlerFunc(box.serveSkrin))
			defer skrin.Close()
			syncthing := httptest.NewServer(http.HandlerFunc(box.serveSyncthing))
			defer syncthing.Close()

			a := &agent{
				cfg:   agentConfig{Server: skrin.URL, DeviceToken: "tok", ServerDeviceID: "SRV-1", Folders: folders},
				st:    newLocalSyncthing(t.TempDir(), syncthing.URL, "key"),
				state: &runtimeState{},
			}
			checked := make(chan error, 1)
			go func() { checked <- a.check(t.Context()) }()
			<-box.waiting

			changed := make(chan error, 1)
			go func() { changed <- tc.change(a) }()
			select {
			case err := <-changed:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("the change waited for the slow server")
			}
			close(box.release)
			if err := <-checked; err != nil {
				t.Fatal(err)
			}

			saved, err := loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			for where, got := range map[string][]folderMapping{"saved": saved.Folders, "running": a.folders(), "shown": a.state.folders} {
				if len(got) != len(tc.want) {
					t.Errorf("%s configuration has folders %+v, want %v", where, got, tc.want)
				}
				for _, f := range got {
					if path, ok := tc.want[f.ID]; !ok || f.Path != path {
						t.Errorf("%s configuration has folder %d at %q, want %v", where, f.ID, f.Path, tc.want)
					}
				}
			}

			linked := 0
			for id, path := range tc.want {
				if path == "" {
					continue
				}
				linked++
				if got := box.synced["skrin-"+strconv.FormatInt(id, 10)]; got != path {
					t.Errorf("Syncthing has folder %d at %q, want %q", id, got, path)
				}
			}
			if len(box.synced) != linked {
				t.Errorf("Syncthing has folders %v, want %v", box.synced, tc.want)
			}
			for _, put := range box.puts {
				if put == tc.stale {
					t.Errorf("the check set up %q again from an old copy", put)
				}
			}
		})
	}
}

// The server lists a new folder before the agent has its reply to the create.
func TestCreatedFolderIsNotListedTwice(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	created := folderMapping{ID: 3, Name: "New", Role: "editor", FolderID: "skrin-3"}
	var a *agent
	skrin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"folders": []folderMapping{created}})
		case "/api/agent/folders":
			if err := a.check(r.Context()); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(created)
		}
	}))
	defer skrin.Close()

	a = &agent{cfg: agentConfig{Server: skrin.URL}, state: &runtimeState{}}
	path := filepath.Join(t.TempDir(), "new")
	if err := a.createFolder(t.Context(), "New", "personal", path); err != nil {
		t.Fatal(err)
	}
	if got := a.folders(); len(got) != 1 || got[0].Path != path {
		t.Fatalf("folders = %+v, want the new one once at %s", got, path)
	}
}

// A check can drop the folder before the delete has its reply, and fail to
// remove it from Syncthing. The delete still removes it there.
func TestDeletedFolderLeavesSyncthingWhenACheckFailedTo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	removals := 0
	syncthing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/system/ping":
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/config/folders/skrin-1":
			removals++
			if removals == 1 {
				w.WriteHeader(http.StatusInternalServerError)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer syncthing.Close()

	var a *agent
	skrin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/agent/status":
			_, _ = w.Write([]byte(`{"folders":[]}`))
		case r.Method == http.MethodDelete:
			if err := a.check(r.Context()); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer skrin.Close()

	a = &agent{
		cfg:   agentConfig{Server: skrin.URL, Folders: []folderMapping{{ID: 1, FolderID: "skrin-1", Path: t.TempDir()}}},
		st:    newLocalSyncthing(t.TempDir(), syncthing.URL, "key"),
		state: &runtimeState{},
	}
	if err := a.deleteFolder(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if removals != 2 || len(a.folders()) != 0 {
		t.Fatalf("removals = %d, folders = %+v; want a second removal and no folders", removals, a.folders())
	}
}
