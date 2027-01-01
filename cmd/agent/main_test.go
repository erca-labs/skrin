package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// syncWithServer runs one check and returns the configuration after it.
func syncWithServer(ctx context.Context, cfg *agentConfig, st *localSyncthing) (agentConfig, error) {
	a := &agent{cfg: *cfg, st: st, state: &runtimeState{}}
	err := a.check(ctx)
	return a.cfg, err
}

func TestSyncWithServerRegistersSyncthingFoldersAndMapsPaths(t *testing.T) {
	var addedDevice bool
	var addedFolder bool

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/devices/SRV-1":
			addedDevice = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/folders/skrin-1":
			addedFolder = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_name":      "My Mac",
				"server_device_id": "SRV-1",
				"folders": []map[string]any{
					{"id": 1, "name": "My files", "kind": "personal", "role": "editor", "folder_id": "skrin-1"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	syncDir := filepath.Join(tmp, "Skrin")
	mappedPath := filepath.Join(syncDir, "My files")

	cfg := agentConfig{
		Server:      skrinSrv.URL,
		DeviceName:  "My Mac",
		DeviceToken: "tok",
		SyncDir:     syncDir,
		Folders: []folderMapping{
			{ID: 1, Name: "My files", Kind: "personal", Role: "editor", FolderID: "skrin-1", Path: mappedPath},
		},
	}
	st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

	next, err := syncWithServer(t.Context(), &cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if !addedDevice || !addedFolder {
		t.Fatalf("expected device and folder synced to Syncthing: device=%v folder=%v", addedDevice, addedFolder)
	}
	if len(next.Folders) != 1 || next.Folders[0].Path != mappedPath {
		t.Fatalf("unexpected mapped folders: %+v", next.Folders)
	}
	if _, err := os.Stat(mappedPath); err != nil {
		t.Fatalf("expected local folder created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mappedPath, ".stignore")); err != nil {
		t.Fatalf("expected default .stignore seeded: %v", err)
	}
}

func TestSyncWithServerLeavesUnmappedVolumesSelective(t *testing.T) {
	var addedFolder bool
	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/devices/SRV-1":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/folders/skrin-2":
			addedFolder = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_name":      "My Mac",
				"server_device_id": "SRV-1",
				"folders": []map[string]any{
					{"id": 2, "name": "Familjen", "kind": "shared", "role": "editor", "folder_id": "skrin-2", "can_delete": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))

	cfg := agentConfig{Server: skrinSrv.URL, DeviceName: "My Mac", DeviceToken: "tok", SyncDir: filepath.Join(tmp, "Skrin")}
	st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

	next, err := syncWithServer(t.Context(), &cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if addedFolder {
		t.Fatal("expected unmapped volume to stay selective and not auto-sync")
	}
	if len(next.Folders) != 1 || next.Folders[0].Path != "" || !next.Folders[0].CanDelete {
		t.Fatalf("unexpected unmapped folder state: %+v", next.Folders)
	}
}

func TestPopoverStatusAndPause(t *testing.T) {
	pausedVal := false
	state := &runtimeState{
		serverURL:  "http://box.local:8080",
		deviceName: "MacBook",
		syncDir:    "/Users/pat/Skrin",
		connected:  true,
		folders:    []folderMapping{{ID: 1, Name: "My files", Role: "editor"}},
	}
	h := newPopoverHandler(state, folderActions{
		OnPause: func(p bool) error {
			pausedVal = p
			return nil
		},
	}, "example.com", "test-password")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("skrin", "test-password")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("MacBook")) {
		t.Fatalf("unexpected popover HTML: %d", rec.Code)
	}

	preq := httptest.NewRequest(http.MethodPost, "/api/pause", bytes.NewReader([]byte(`{"paused":true}`)))
	preq.SetBasicAuth("skrin", "test-password")
	preq.Header.Set("Origin", "http://example.com")
	preq.Header.Set("X-Skrin-Request", "1")
	prec := httptest.NewRecorder()
	h.ServeHTTP(prec, preq)
	if prec.Code != http.StatusOK || !pausedVal {
		t.Fatalf("expected pause=true, code=%d paused=%v", prec.Code, pausedVal)
	}
}

func TestFolderProgressAndEnrichedSnapshot(t *testing.T) {
	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/db/status" && r.URL.Query().Get("folder") == "skrin-1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"state":       "syncing",
				"globalBytes": 1000,
				"inSyncBytes": 420,
				"needBytes":   580,
				"needFiles":   3,
				"errors":      0,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer stSrv.Close()

	st := newLocalSyncthing(t.TempDir(), stSrv.URL, "key")
	p, err := st.FolderProgress(t.Context(), "skrin-1")
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "syncing" || p.Progress != 42 || p.NeedBytes != 580 || p.NeedFiles != 3 {
		t.Fatalf("unexpected progress: %+v", p)
	}

	state := &runtimeState{
		connected: true,
		folders:   []folderMapping{{ID: 1, Name: "Desktop", FolderID: "skrin-1", Path: "/Users/pat/Desktop"}},
		progress:  map[string]folderProgress{"skrin-1": p},
	}
	snap := state.snapshot()
	folders, ok := snap["folders"].([]folderStatus)
	if !ok || len(folders) != 1 || folders[0].State != "syncing" || folders[0].Progress != 42 {
		t.Fatalf("unexpected enriched snapshot: %#v", snap["folders"])
	}
}

func TestSyncthingEventsAndSSEBroadcast(t *testing.T) {
	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/events" {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 7, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "syncing"}},
				{"id": 8, "type": "FolderCompletion", "data": map[string]any{"folder": "skrin-1", "completion": 55, "needBytes": 100, "needItems": 2}},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer stSrv.Close()

	st := newLocalSyncthing(t.TempDir(), stSrv.URL, "key")
	events, err := st.Events(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Type != "StateChanged" || events[1].ID != 8 {
		t.Fatalf("unexpected events: %+v", events)
	}

	state := &runtimeState{
		connected: true,
		folders:   []folderMapping{{ID: 1, Name: "Desktop", FolderID: "skrin-1", Path: "/Users/pat/Desktop"}},
		progress:  map[string]folderProgress{"skrin-1": {State: "scanning", Progress: 10}},
	}
	srv := httptest.NewServer(newPopoverHandler(state, folderActions{}, defaultPopoverAddr, "test-password"))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = defaultPopoverAddr
	req.SetBasicAuth("skrin", "test-password")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	reader := bufio.NewReader(res.Body)
	first, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(first, `"scanning"`) {
		t.Fatalf("expected initial scanning event, got %q err=%v", first, err)
	}
	// Consume blank SSE frame separator.
	_, _ = reader.ReadString('\n')

	state.mu.Lock()
	state.progress["skrin-1"] = folderProgress{State: "syncing", Progress: 55}
	state.mu.Unlock()
	state.notify()

	second, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(second, `"syncing"`) || !strings.Contains(second, `"progress":55`) {
		t.Fatalf("expected pushed syncing 55%% event, got %q err=%v", second, err)
	}
}

func TestSyncWithServerHandlesViewerAndRoleChanges(t *testing.T) {
	var folderCfg map[string]any
	var putTypes []string

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"MAC-VIEWER-1"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/devices/SRV-1":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders/skrin-2":
			if folderCfg == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(folderCfg)
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/folders/skrin-2":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode PUT folder: %v", err)
			}
			folderCfg = body
			if typ, _ := body["type"].(string); typ != "" {
				putTypes = append(putTypes, typ)
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	currentRole := "viewer"
	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_name":      "Alex's Mac",
				"server_device_id": "SRV-1",
				"folders": []map[string]any{
					{"id": 2, "name": "Familjen", "kind": "shared", "role": currentRole, "folder_id": "skrin-2"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	syncDir := filepath.Join(tmp, "Skrin")
	mappedPath := filepath.Join(syncDir, "Familjen")

	cfg := agentConfig{
		Server:      skrinSrv.URL,
		DeviceName:  "Alex's Mac",
		DeviceToken: "tok",
		SyncDir:     syncDir,
		Folders: []folderMapping{
			{ID: 2, Name: "Familjen", Kind: "shared", Role: "viewer", FolderID: "skrin-2", Path: mappedPath},
		},
	}
	st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

	// Initial sync as Viewer configures local Syncthing folder as receiveonly.
	next, err := syncWithServer(t.Context(), &cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 1 || putTypes[0] != "receiveonly" {
		t.Fatalf("expected initial receiveonly PUT, got %v", putTypes)
	}
	if next.Folders[0].Role != "viewer" {
		t.Fatalf("folder role = %q, want viewer", next.Folders[0].Role)
	}

	// Repeating sync with the same role must not rewrite local Syncthing folder config.
	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 1 {
		t.Fatalf("expected 0 extra PUTs on unchanged role, got %v", putTypes)
	}

	// Promote Viewer -> Editor on server: agent updates local Syncthing folder to sendreceive.
	currentRole = "editor"
	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 2 || putTypes[1] != "sendreceive" {
		t.Fatalf("expected promotion to sendreceive, got %v", putTypes)
	}
	if next.Folders[0].Role != "editor" {
		t.Fatalf("folder role = %q, want editor", next.Folders[0].Role)
	}

	// Create a local file and pause the folder, then demote Editor -> Viewer:
	// agent switches back to receiveonly, preserves paused state, and keeps local files intact.
	localNote := filepath.Join(mappedPath, "draft.txt")
	if err := os.WriteFile(localNote, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	folderCfg["paused"] = true
	currentRole = "viewer"

	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 3 || putTypes[2] != "receiveonly" {
		t.Fatalf("expected demotion to receiveonly, got %v", putTypes)
	}
	if next.Folders[0].Role != "viewer" {
		t.Fatalf("folder role = %q, want viewer", next.Folders[0].Role)
	}
	if paused, _ := folderCfg["paused"].(bool); !paused {
		t.Fatalf("expected paused=true preserved across role change, got %#v", folderCfg["paused"])
	}
	if data, err := os.ReadFile(localNote); err != nil || string(data) != "keep me" {
		t.Fatalf("expected local file preserved on role downgrade, got %q err=%v", string(data), err)
	}

	// Repeating sync as Viewer produces no further PUTs.
	if _, err := syncWithServer(t.Context(), &next, st); err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 3 {
		t.Fatalf("expected 0 extra PUTs after demotion settled, got %v", putTypes)
	}
}

func TestSyncWithServerRemovesMissingAndUnmappedFoldersPreservingFiles(t *testing.T) {
	stFolders := map[string]map[string]any{
		"skrin-1": {"id": "skrin-1", "path": "/tmp/one"},
		"skrin-2": {"id": "skrin-2", "path": "/tmp/two"},
		"skrin-3": {"id": "skrin-3", "path": "/tmp/three"},
		"default": {"id": "default", "path": "/tmp/unrelated"},
	}
	var deleted []string

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"MAC-1"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/devices/SRV-1":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			list := make([]map[string]any, 0, len(stFolders))
			for _, f := range stFolders {
				list = append(list, f)
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			f, ok := stFolders[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stFolders[id] = body
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			deleted = append(deleted, id)
			delete(stFolders, id)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	// Server lists skrin-1 (mapped) and skrin-3 (unmapped), and no longer lists skrin-2.
	remoteFolders := []map[string]any{
		{"id": 1, "name": "My files", "kind": "personal", "role": "editor", "folder_id": "skrin-1"},
		{"id": 3, "name": "Archive", "kind": "shared", "role": "viewer", "folder_id": "skrin-3"},
	}
	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/status":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_name":      "Alex's Mac",
				"server_device_id": "SRV-1",
				"folders":          remoteFolders,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	syncDir := filepath.Join(tmp, "Skrin")
	path1 := filepath.Join(syncDir, "My files")
	path2 := filepath.Join(syncDir, "Familjen")
	if err := os.MkdirAll(path2, 0o750); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(path2, "precious.txt")
	if err := os.WriteFile(keepFile, []byte("do not delete"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := agentConfig{
		Server:      skrinSrv.URL,
		DeviceName:  "Alex's Mac",
		DeviceToken: "tok",
		SyncDir:     syncDir,
		Folders: []folderMapping{
			{ID: 1, Name: "My files", Kind: "personal", Role: "editor", FolderID: "skrin-1", Path: path1},
			{ID: 2, Name: "Familjen", Kind: "shared", Role: "editor", FolderID: "skrin-2", Path: path2},
			{ID: 3, Name: "Archive", Kind: "shared", Role: "viewer", FolderID: "skrin-3", Path: ""},
		},
	}
	st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

	next, err := syncWithServer(t.Context(), &cfg, st)
	if err != nil {
		t.Fatal(err)
	}

	// skrin-2 (missing from server) and skrin-3 (unmapped locally) must both be removed from Syncthing.
	if _, stillThere := stFolders["skrin-2"]; stillThere {
		t.Fatalf("expected missing folder skrin-2 removed from Syncthing, remaining=%v", stFolders)
	}
	if _, stillThere := stFolders["skrin-3"]; stillThere {
		t.Fatalf("expected unmapped folder skrin-3 removed from Syncthing, remaining=%v", stFolders)
	}
	// skrin-1 (active mapped) and default (non-Skrin) must remain intact.
	if _, ok := stFolders["skrin-1"]; !ok {
		t.Fatal("expected mapped folder skrin-1 to remain in Syncthing")
	}
	if _, ok := stFolders["default"]; !ok {
		t.Fatal("expected non-Skrin folder default to remain untouched")
	}
	// Local files on disk for skrin-2 must stay untouched.
	if data, err := os.ReadFile(keepFile); err != nil || string(data) != "do not delete" {
		t.Fatalf("expected local files preserved after folder removal, got %q err=%v", string(data), err)
	}
	if len(next.Folders) != 2 {
		t.Fatalf("expected 2 folders in updated config, got %+v", next.Folders)
	}

	// A valid empty folders list ([]) removes skrin-1 as well, while keeping its local files.
	keep1 := filepath.Join(path1, "notes.txt")
	if err := os.WriteFile(keep1, []byte("my notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	remoteFolders = []map[string]any{}
	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if _, stillThere := stFolders["skrin-1"]; stillThere {
		t.Fatalf("expected skrin-1 removed when server returns empty folders list, deleted=%v", deleted)
	}
	if data, err := os.ReadFile(keep1); err != nil || string(data) != "my notes" {
		t.Fatalf("expected skrin-1 local files preserved, got %q err=%v", string(data), err)
	}
	if len(next.Folders) != 0 {
		t.Fatalf("expected 0 folders in config, got %+v", next.Folders)
	}
}

func TestSyncWithServerIgnoresFailedAndPartialReplies(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http 500", status: http.StatusInternalServerError, body: `{"error":"boom"}`},
		{name: "http 401", status: http.StatusUnauthorized, body: `{"error":"invalid token"}`},
		{name: "invalid json", status: http.StatusOK, body: `{"device_name":"My Mac","folders":[`},
		{name: "missing folders field", status: http.StatusOK, body: `{"device_name":"My Mac","server_device_id":"SRV-1"}`},
		{name: "null folders field", status: http.StatusOK, body: `{"device_name":"My Mac","server_device_id":"SRV-1","folders":null}`},
		{name: "malformed folder entry", status: http.StatusOK, body: `{"device_name":"My Mac","server_device_id":"SRV-1","folders":[{"id":0}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var removed []string
			stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
					_, _ = w.Write([]byte(`{"ping":"pong"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
					_, _ = w.Write([]byte(`[{"id":"skrin-1"}]`))
				case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
					removed = append(removed, strings.TrimPrefix(r.URL.Path, "/rest/config/folders/"))
					w.WriteHeader(http.StatusOK)
				default:
					w.WriteHeader(http.StatusOK)
				}
			}))
			defer stSrv.Close()

			skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/agent/status" {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer skrinSrv.Close()

			tmp := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
			mappedPath := filepath.Join(tmp, "Skrin", "My files")

			cfg := agentConfig{
				Server:         skrinSrv.URL,
				DeviceName:     "My Mac",
				DeviceToken:    "tok",
				ServerDeviceID: "SRV-1",
				SyncDir:        filepath.Join(tmp, "Skrin"),
				Folders: []folderMapping{
					{ID: 1, Name: "My files", Kind: "personal", Role: "editor", FolderID: "skrin-1", Path: mappedPath},
				},
			}
			st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

			next, err := syncWithServer(t.Context(), &cfg, st)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if len(removed) != 0 {
				t.Fatalf("expected 0 RemoveFolder calls on %s, got %v", tc.name, removed)
			}
			if len(next.Folders) != 1 || next.Folders[0].FolderID != "skrin-1" || next.Folders[0].Path != mappedPath {
				t.Fatalf("expected existing folders preserved on %s, got %+v", tc.name, next.Folders)
			}
		})
	}
}

func TestSyncWithServerAppliesAdvertisedAndFallbackAddressesAndOptions(t *testing.T) {
	stOptions := map[string]any{
		"localAnnounceEnabled":  false,
		"globalAnnounceEnabled": true,
		"relaysEnabled":         true,
		"natEnabled":            true,
		"urAccepted":            0,
	}
	stDevices := map[string]map[string]any{}
	optionPatches := 0
	devicePuts := 0

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"MAC-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			_ = json.NewEncoder(w).Encode(stOptions)
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/config/options":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			for k, v := range body {
				stOptions[k] = v
			}
			optionPatches++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			d, ok := stDevices[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(d)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			stDevices[id] = body
			devicePuts++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	var advertisedAddrs []string
	var advertisedOpts any
	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/status":
			resp := map[string]any{
				"device_name":      "My Mac",
				"server_device_id": "SRV-1",
				"folders": []map[string]any{
					{"id": 1, "name": "My files", "kind": "personal", "role": "editor", "folder_id": "skrin-1"},
				},
			}
			if advertisedAddrs != nil {
				resp["server_addresses"] = advertisedAddrs
			}
			if advertisedOpts != nil {
				resp["sync_options"] = advertisedOpts
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))

	// 1. Older server omitting server_addresses and sync_options:
	// agent derives direct addresses from cfg.Server and converges local Syncthing to privacy-first defaults.
	u, err := url.Parse(skrinSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	hp := net.JoinHostPort(u.Hostname(), "22000")
	wantFallbackAddrs := []string{"tcp://" + hp, "quic://" + hp, "dynamic"}

	cfg := agentConfig{
		Server:      skrinSrv.URL,
		DeviceName:  "My Mac",
		DeviceToken: "tok",
		SyncDir:     filepath.Join(tmp, "Skrin"),
	}
	st := newLocalSyncthing(filepath.Join(tmp, "st"), stSrv.URL, "key")

	next, err := syncWithServer(t.Context(), &cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(next.ServerAddresses, wantFallbackAddrs) {
		t.Fatalf("fallback ServerAddresses = %v, want %v", next.ServerAddresses, wantFallbackAddrs)
	}
	if got := extractStringSlice(stDevices["SRV-1"]["addresses"]); !slices.Equal(got, wantFallbackAddrs) {
		t.Fatalf("Syncthing SRV-1 addresses = %v, want %v", got, wantFallbackAddrs)
	}
	if optionPatches != 1 || devicePuts != 1 {
		t.Fatalf("expected 1 option PATCH and 1 device PUT, got patches=%d puts=%d", optionPatches, devicePuts)
	}
	if stOptions["globalAnnounceEnabled"] != false || stOptions["relaysEnabled"] != false || stOptions["natEnabled"] != false || stOptions["urAccepted"] != float64(-1) {
		t.Fatalf("unexpected converged options: %#v", stOptions)
	}

	// Repeating sync emits 0 config writes.
	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if optionPatches != 1 || devicePuts != 1 {
		t.Fatalf("expected 0 extra writes on repeat sync, got patches=%d puts=%d", optionPatches, devicePuts)
	}

	// 2. Updated server advertising Tailscale addresses and opt-in sync_options updates both cleanly and persists to disk.
	advertisedAddrs = []string{"tcp://skrin.tail1234.ts.net:22000", "quic://skrin.tail1234.ts.net:22000", "dynamic"}
	advertisedOpts = map[string]bool{"global_discovery": false, "relays": true, "nat": false}

	next, err = syncWithServer(t.Context(), &next, st)
	if err != nil {
		t.Fatal(err)
	}
	if optionPatches != 2 || devicePuts != 2 {
		t.Fatalf("expected 1 option PATCH + 1 device PUT after server update, got patches=%d puts=%d", optionPatches, devicePuts)
	}
	if !next.SyncOptions.Relays || next.SyncOptions.GlobalDiscovery || next.SyncOptions.NAT {
		t.Fatalf("unexpected SyncOptions: %+v", next.SyncOptions)
	}
	if !slices.Equal(next.ServerAddresses, advertisedAddrs) {
		t.Fatalf("ServerAddresses = %v, want %v", next.ServerAddresses, advertisedAddrs)
	}

	saved, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.ServerAddresses, advertisedAddrs) || !saved.SyncOptions.Relays {
		t.Fatalf("persisted config mismatch: addresses=%v options=%+v", saved.ServerAddresses, saved.SyncOptions)
	}
}

func TestCmdPairPersistsAddressesOptionsAndLegacyFallback(t *testing.T) {
	var advertisedAddrs []string
	var advertisedOpts any

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/pair" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		resp := map[string]any{
			"device_id":        7,
			"device_name":      "Pat's Mac",
			"device_token":     "skrin_tok_123",
			"server_device_id": "SRV-PAIR-1",
			"folders": []map[string]any{
				{"id": 1, "name": "My files", "kind": "personal", "role": "editor", "folder_id": "skrin-1"},
			},
		}
		if advertisedAddrs != nil {
			resp["server_addresses"] = advertisedAddrs
		}
		if advertisedOpts != nil {
			resp["sync_options"] = advertisedOpts
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer skrinSrv.Close()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	syncDir := filepath.Join(tmp, "Skrin")

	// 1. Server returns explicit server_addresses and sync_options.
	advertisedAddrs = []string{"tcp://mini.tail1234.ts.net:22000", "quic://mini.tail1234.ts.net:22000", "dynamic"}
	advertisedOpts = map[string]bool{"global_discovery": true, "relays": false, "nat": true}
	if err := cmdPair([]string{
		"--server", skrinSrv.URL,
		"--code", "ABCD-1234",
		"--name", "Pat's Mac",
		"--sync-dir", syncDir,
		"--device-id", "MAC-PAIR-1",
	}); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.ServerAddresses, advertisedAddrs) {
		t.Fatalf("paired ServerAddresses = %v, want %v", cfg.ServerAddresses, advertisedAddrs)
	}
	if !cfg.SyncOptions.GlobalDiscovery || cfg.SyncOptions.Relays || !cfg.SyncOptions.NAT {
		t.Fatalf("paired SyncOptions = %+v", cfg.SyncOptions)
	}

	// 2. Legacy server omits server_addresses and sync_options -> fallback derives from server URL.
	advertisedAddrs = nil
	advertisedOpts = nil
	if err := cmdPair([]string{
		"--server", skrinSrv.URL,
		"--code", "EFGH-5678",
		"--name", "Pat's Mac",
		"--sync-dir", syncDir,
		"--device-id", "MAC-PAIR-1",
	}); err != nil {
		t.Fatal(err)
	}

	cfgLegacy, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(skrinSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	hp := net.JoinHostPort(u.Hostname(), "22000")
	wantFallback := []string{"tcp://" + hp, "quic://" + hp, "dynamic"}
	if !slices.Equal(cfgLegacy.ServerAddresses, wantFallback) {
		t.Fatalf("legacy fallback ServerAddresses = %v, want %v", cfgLegacy.ServerAddresses, wantFallback)
	}
	if cfgLegacy.SyncOptions != (syncNetworkOptions{}) {
		t.Fatalf("legacy fallback SyncOptions = %+v, want all false", cfgLegacy.SyncOptions)
	}
}

func TestCmdPairShowsTheServersMessage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	status, body := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	for _, tt := range []struct {
		status     int
		body, want string
	}{
		{http.StatusConflict, `{"error":"This Mac is paired to someone else."}`, "This Mac is paired to someone else."},
		{http.StatusBadGateway, "Bad gateway\n", "pairing failed (502): Bad gateway"},
	} {
		status, body = tt.status, tt.body
		err := cmdPair([]string{"--server", srv.URL, "--code", "ABCD-1234", "--device-id", "MAC-PAIR-1"})
		if err == nil || err.Error() != tt.want {
			t.Errorf("pairing error = %v, want %q", err, tt.want)
		}
	}
}

func TestPairingAgainKeepsTheFolderPaths(t *testing.T) {
	deviceID, serverDeviceID := 7, "SRV-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_id":        deviceID,
			"device_token":     "skrin_new",
			"server_device_id": serverDeviceID,
			"folders":          []map[string]any{{"id": 1, "name": "My files", "folder_id": "skrin-1"}},
		})
	}))
	defer srv.Close()

	for _, tt := range []struct {
		name           string
		deviceID       int
		serverDeviceID string
		want           string
	}{
		{"same device", 7, "SRV-1", "/Users/pat/Files"},
		{"server's Syncthing is down", 7, "", "/Users/pat/Files"},
		{"another device", 8, "SRV-1", ""},
		{"new server at the same address", 7, "SRV-2", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			if err := saveConfig(agentConfig{
				Server: srv.URL, DeviceID: 7, DeviceToken: "skrin_old", ServerDeviceID: "SRV-1",
				Folders: []folderMapping{{ID: 1, FolderID: "skrin-1", Path: "/Users/pat/Files"}},
			}); err != nil {
				t.Fatal(err)
			}
			deviceID, serverDeviceID = tt.deviceID, tt.serverDeviceID
			if err := cmdPair([]string{"--server", srv.URL, "--code", "ABCD-1234", "--device-id", "MAC-1", "--sync-dir", t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.DeviceToken != "skrin_new" || len(cfg.Folders) != 1 || cfg.Folders[0].Path != tt.want {
				t.Fatalf("token = %q, folders = %+v, want path %q", cfg.DeviceToken, cfg.Folders, tt.want)
			}
		})
	}
}

func TestPopoverAccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "password")
	old, err := writePopoverPassword(path)
	if err != nil {
		t.Fatal(err)
	}
	password, err := writePopoverPassword(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("expected private password file: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != password || old == password {
		t.Fatal("expected fresh password")
	}

	h := newPopoverHandler(&runtimeState{}, folderActions{
		OnDelete: func(id int64) error { t.Fatal("unexpected delete"); return nil },
	}, defaultPopoverAddr, password)
	for _, path := range []string{"/", "/api/status", "/api/events", "/api/folders/inspect", "/api/pause", "/api/folders/map", "/api/folders/create", "/api/folders/unmap", "/api/folders/delete"} {
		method := "POST"
		switch path {
		case "/", "/api/status", "/api/events", "/api/folders/inspect":
			method = "GET"
		}
		for _, pass := range []string{"", old} {
			req := httptest.NewRequest(method, "http://"+defaultPopoverAddr+path, nil)
			req.Header.Set("X-Skrin-Request", "1")
			if pass != "" {
				req.SetBasicAuth("skrin", pass)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s: got %d", path, rec.Code)
			}
		}
	}
	for _, tc := range []struct{ host, origin, header string }{
		{defaultPopoverAddr, "http://example.org", "1"},
		{"example.org", "http://example.org", "1"},
		{defaultPopoverAddr, "", ""},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/api/folders/delete", strings.NewReader(`{"id":1}`))
		req.SetBasicAuth("skrin", password)
		req.Header.Set("X-Skrin-Request", tc.header)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%+v: got %d", tc, rec.Code)
		}
	}
}

func TestServePopover(t *testing.T) {
	loopback := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	dir := t.TempDir()
	p, err := servePopover(loopback, dir, &runtimeState{}, folderActions{})
	if err != nil {
		t.Fatal(err)
	}
	password, err := os.ReadFile(p.passwordPath)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+p.host+"/api/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("skrin", string(password))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("got %d", res.StatusCode)
	}

	// A second agent on the same port leaves the first one's password alone.
	taken, err := net.ResolveTCPAddr("tcp", p.host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := servePopover(taken, dir, &runtimeState{}, folderActions{}); err == nil {
		t.Fatal("expected a busy port to fail")
	}
	if after, err := os.ReadFile(p.passwordPath); err != nil || !bytes.Equal(after, password) {
		t.Fatalf("password changed: %v", err)
	}

	p.Close()
	if _, err := os.Stat(p.passwordPath); !os.IsNotExist(err) {
		t.Fatalf("password file left behind: %v", err)
	}

	// With nowhere to write the password, the port is let go.
	if _, err := servePopover(taken, filepath.Join(dir, "missing"), &runtimeState{}, folderActions{}); err == nil {
		t.Fatal("expected an unwritable password to fail")
	}
	l, err := net.ListenTCP("tcp", taken)
	if err != nil {
		t.Fatalf("port still held: %v", err)
	}
	_ = l.Close()
}

func TestCmdRunSyncsWhenThePortIsBusy(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()

	beat := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/heartbeat" {
			select {
			case beat <- struct{}{}:
			default:
			}
			return
		}
		_, _ = w.Write([]byte(`{"folders":[]}`))
	}))
	defer server.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	// Port 1 and a missing binary keep the test away from a real Syncthing.
	if err := saveConfig(agentConfig{Server: server.URL, SyncthingURL: "http://127.0.0.1:1"}); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmdRun([]string{"--listen", busy.Addr().String(), "--syncthing-bin", filepath.Join(home, "none")})
	}()

	select {
	case <-beat:
	case err := <-done:
		t.Fatalf("agent stopped: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("no heartbeat")
	}
	select {
	case err := <-done:
		t.Fatalf("agent stopped: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not stop")
	}
}

func TestCmdRunRefusesAPublicAddress(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := saveConfig(agentConfig{}); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"0.0.0.0:0", ":0", "192.0.2.1:0"} {
		if err := cmdRun([]string{"--listen", addr}); err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("%s: got %v", addr, err)
		}
	}
}
