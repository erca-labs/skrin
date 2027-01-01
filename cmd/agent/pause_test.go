package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// pauseBox stands in for a Skrin server and a Syncthing that remembers which
// folders are paused. Either can be taken down.
type pauseBox struct {
	mu            sync.Mutex
	remote        []folderMapping
	paused        map[string]bool // Syncthing's folders
	skrinDown     bool
	syncthingDown bool
	failPatch     string
	skrin         *httptest.Server
	syncthing     *httptest.Server
}

func newPauseBox(t *testing.T, remote ...folderMapping) *pauseBox {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	b := &pauseBox{remote: remote, paused: map[string]bool{}}
	b.skrin = httptest.NewServer(http.HandlerFunc(b.serveSkrin))
	t.Cleanup(b.skrin.Close)
	b.syncthing = httptest.NewServer(http.HandlerFunc(b.serveSyncthing))
	t.Cleanup(b.syncthing.Close)
	return b
}

func (b *pauseBox) serveSkrin(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.skrinDown {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if r.URL.Path == "/api/agent/status" {
		_ = json.NewEncoder(w).Encode(map[string]any{"server_device_id": "SRV-1", "folders": b.remote})
	}
}

func (b *pauseBox) serveSyncthing(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.syncthingDown {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == "/rest/system/ping" {
		return
	}
	if r.URL.Path == "/rest/config/folders" {
		list := []map[string]any{}
		for id, paused := range b.paused {
			list = append(list, map[string]any{"id": id, "paused": paused})
		}
		_ = json.NewEncoder(w).Encode(list)
		return
	}
	id, ok := strings.CutPrefix(r.URL.Path, "/rest/config/folders/")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	paused, exists := b.paused[id]
	switch r.Method {
	case http.MethodDelete:
		delete(b.paused, id)
	case http.MethodPut, http.MethodPatch:
		if r.Method == http.MethodPatch && !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPatch && id == b.failPatch {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body struct {
			Paused bool `json:"paused"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		b.paused[id] = body.Paused
	default:
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "paused": paused})
	}
}

func (b *pauseBox) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
}

// start runs an agent with cfg, as opening the app does.
func (b *pauseBox) start(t *testing.T, cfg agentConfig) *agent {
	t.Helper()
	cfg.Server = b.skrin.URL
	a := newAgent(cfg, newLocalSyncthing(t.TempDir(), b.syncthing.URL, "key"))
	_ = a.check(t.Context())
	return a
}

func (b *pauseBox) restart(t *testing.T) *agent {
	t.Helper()
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return b.start(t, cfg)
}

// wantPaused checks what the app shows and what Syncthing does.
func (b *pauseBox) wantPaused(t *testing.T, a *agent, want bool, folderIDs ...string) {
	t.Helper()
	if got := a.state.snapshot()["paused"]; got != want {
		t.Errorf("the app shows paused = %v, want %v", got, want)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range folderIDs {
		if got, ok := b.paused[id]; !ok || got != want {
			t.Errorf("Syncthing has %s paused = %v (set up: %v), want %v", id, got, ok, want)
		}
	}
}

func pausedFolder(t *testing.T, id int64, folderID string) folderMapping {
	t.Helper()
	return folderMapping{ID: id, Name: folderID, Role: "editor", FolderID: folderID, Path: filepath.Join(t.TempDir(), folderID)}
}

func TestPauseSurvivesARestart(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	b := newPauseBox(t, one)
	a := b.start(t, agentConfig{Folders: []folderMapping{one}})
	if err := a.pause(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	b.wantPaused(t, a, true, "skrin-1")

	a = b.restart(t)
	b.wantPaused(t, a, true, "skrin-1")

	if err := a.pause(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	b.wantPaused(t, a, false, "skrin-1")
	b.wantPaused(t, b.restart(t), false, "skrin-1")
}

func TestFoldersAddedWhilePausedArePaused(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	two := pausedFolder(t, 2, "skrin-2")
	path := two.Path
	two.Path = ""
	b := newPauseBox(t, one, two)
	a := b.start(t, agentConfig{Folders: []folderMapping{one, two}})
	if err := a.pause(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if err := a.mapFolder(t.Context(), 2, path); err != nil {
		t.Fatal(err)
	}
	b.wantPaused(t, a, true, "skrin-1", "skrin-2")

	// Syncthing lost its folders: the check sets them up paused.
	b.set(func() { clear(b.paused) })
	a = b.restart(t)
	b.wantPaused(t, a, true, "skrin-1", "skrin-2")

	if err := a.pause(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	b.wantPaused(t, a, false, "skrin-1", "skrin-2")
}

// Agents before this one paused Syncthing without saving it.
func TestAPauseFromAnOlderAgentIsShown(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	two := pausedFolder(t, 2, "skrin-2")
	b := newPauseBox(t, one, two)
	b.paused = map[string]bool{"skrin-1": true, "skrin-2": false}
	b.skrinDown = true

	a := b.start(t, agentConfig{Folders: []folderMapping{one, two}})
	b.wantPaused(t, a, true, "skrin-1", "skrin-2")
	if err := a.pause(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	b.wantPaused(t, a, false, "skrin-1", "skrin-2")
}

// Right after the app opens, Syncthing may not answer yet.
func TestResumeBeforeSyncthingIsReady(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	b := newPauseBox(t, one)
	paused := true
	b.paused["skrin-1"] = true
	b.syncthingDown, b.skrinDown = true, true

	a := b.start(t, agentConfig{Folders: []folderMapping{one}, Paused: &paused})
	if err := a.pause(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	b.set(func() { b.syncthingDown = false })
	_ = a.check(t.Context())
	b.wantPaused(t, a, false, "skrin-1")
}

func TestAFailedPauseChangesNothing(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	two := pausedFolder(t, 2, "skrin-2")
	b := newPauseBox(t, one, two)
	a := b.start(t, agentConfig{Folders: []folderMapping{one, two}})
	b.set(func() { b.failPatch = "skrin-2" })
	if err := a.pause(t.Context(), true); err == nil {
		t.Fatal("the pause reported no error")
	}
	b.wantPaused(t, a, false, "skrin-1")
	_ = a.check(t.Context())
	b.wantPaused(t, a, false, "skrin-1", "skrin-2")
}

// The agent hasn't seen an older agent's pause yet when the save fails.
func TestAPauseThatCannotBeSavedChangesNothing(t *testing.T) {
	one := pausedFolder(t, 1, "skrin-1")
	b := newPauseBox(t, one)
	b.paused["skrin-1"] = false
	b.syncthingDown, b.skrinDown = true, true
	a := b.start(t, agentConfig{Folders: []folderMapping{one}})
	b.set(func() { b.syncthingDown = false })

	// A file where the configuration folder should be.
	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", notADir)
	t.Setenv("HOME", notADir)
	if err := a.pause(t.Context(), true); err == nil {
		t.Fatal("the pause reported no error")
	}
	b.wantPaused(t, a, false, "skrin-1")
}
