package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// agent owns the configuration while the agent runs. The check against the
// server and the folder actions both change it, and Syncthing with it, so each
// makes its changes while holding mu. Nothing waits for the server with mu
// held: a slow server must not block the folder actions.
type agent struct {
	st    *localSyncthing
	state *runtimeState

	mu  sync.Mutex
	cfg agentConfig
	// listChanges counts the folders created and deleted here. A server reply
	// requested before such a change has an outdated folder list.
	listChanges int
}

func newAgent(cfg agentConfig, st *localSyncthing) *agent {
	return &agent{cfg: cfg, st: st, state: &runtimeState{
		serverURL:  cfg.Server,
		deviceName: cfg.DeviceName,
		syncDir:    cfg.SyncDir,
		paused:     cfg.paused(),
		folders:    append([]folderMapping(nil), cfg.Folders...),
	}}
}

type serverStatus struct {
	ServerDeviceID  string              `json:"server_device_id"`
	ServerAddresses []string            `json:"server_addresses"`
	SyncOptions     *syncNetworkOptions `json:"sync_options"`
	Folders         []folderMapping     `json:"folders"`
}

func (a *agent) folders() []folderMapping {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]folderMapping(nil), a.cfg.Folders...)
}

func (a *agent) credentials() (string, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Server, a.cfg.DeviceToken
}

// check brings the configuration and Syncthing in line with the server, and
// keeps the folder choices made while it waited for the reply.
func (a *agent) check(ctx context.Context) error {
	err, _ := a.runCheck(ctx)
	return err
}

// runCheck runs a check against the server and reports both any server error
// and whether every local Syncthing update applied cleanly (false means the
// caller should retry on the shorter interval while keeping applied changes).
func (a *agent) runCheck(ctx context.Context) (error, bool) {
	allApplied := true
	if err := a.checkPaused(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "skrin-agent: check pause: %v\n", err)
		allApplied = false
	}
	next, scan, applyOK, err := a.update(ctx)
	if err != nil {
		a.state.mu.Lock()
		a.state.connected = false
		a.state.lastError = err.Error()
		a.state.mu.Unlock()
		a.state.notify()
		return err, false
	}
	if !applyOK {
		allApplied = false
	}

	for _, folderID := range scan {
		if err := a.st.ScanUnwatched(ctx, folderID); err != nil {
			fmt.Fprintf(os.Stderr, "skrin-agent: scan folder %s: %v\n", folderID, err)
		}
	}
	sendHeartbeat(ctx, next)
	return nil, allApplied
}

// update fetches the server's status and applies it. It returns the new
// configuration, the folders that Syncthing should look for changes in, and
// whether all Syncthing updates applied without error.
func (a *agent) update(ctx context.Context) (agentConfig, []string, bool, error) {
	for {
		a.mu.Lock()
		server, token, listChanges := a.cfg.Server, a.cfg.DeviceToken, a.listChanges
		a.mu.Unlock()

		status, err := fetchServerStatus(ctx, server, token)
		if err != nil {
			return agentConfig{}, nil, false, err
		}

		a.mu.Lock()
		if a.listChanges != listChanges {
			a.mu.Unlock()
			continue
		}
		defer a.mu.Unlock()

		scan, applyOK := a.applyLocked(ctx, status)
		_ = saveConfig(a.cfg)
		a.showCheckedLocked()
		return a.cfg, scan, applyOK, nil
	}
}

func fetchServerStatus(ctx context.Context, server, token string) (serverStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server+"/api/agent/status", nil)
	if err != nil {
		return serverStatus{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return serverStatus{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return serverStatus{}, fmt.Errorf("status returned %d", res.StatusCode)
	}

	rawBody, err := io.ReadAll(res.Body)
	if err != nil {
		return serverStatus{}, err
	}
	var status serverStatus
	if err := json.Unmarshal(rawBody, &status); err != nil {
		return serverStatus{}, err
	}
	if status.Folders == nil {
		return serverStatus{}, errors.New("status response missing folders list")
	}
	for _, f := range status.Folders {
		if f.ID <= 0 || strings.TrimSpace(f.FolderID) == "" {
			return serverStatus{}, errors.New("status response contained invalid folder entry")
		}
	}
	return status, nil
}

func sendHeartbeat(ctx context.Context, cfg agentConfig) {
	payload, _ := json.Marshal(map[string]string{"engine_device_id": cfg.EngineDeviceID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Server+"/api/agent/heartbeat", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+cfg.DeviceToken)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	if res, err := client.Do(req); err == nil {
		_ = res.Body.Close()
	}
}

// applyLocked merges the server's status into the current configuration and
// sets up Syncthing to match. It returns the folders it set up and whether
// every Syncthing update succeeded.
func (a *agent) applyLocked(ctx context.Context, status serverStatus) ([]string, bool) {
	st := a.st
	prevFolders := a.cfg.Folders
	if status.ServerDeviceID != "" {
		a.cfg.ServerDeviceID = status.ServerDeviceID
	}
	a.cfg.ServerAddresses = resolveServerAddresses(status.ServerAddresses, a.cfg.Server)
	if status.SyncOptions != nil {
		a.cfg.SyncOptions = *status.SyncOptions
	}
	a.cfg.Folders = mergeFolderPaths(prevFolders, status.Folders)

	if st == nil {
		return nil, true
	}
	if !st.Ping(ctx) {
		return nil, false
	}
	allOK := true
	if err := st.EnsureOptions(ctx, a.cfg.SyncOptions); err != nil && !isAgentNotFound(err) {
		fmt.Fprintf(os.Stderr, "skrin-agent: ensure syncthing options: %v\n", err)
		allOK = false
	}
	if id, err := st.DeviceID(ctx); err == nil && id != "" {
		a.cfg.EngineDeviceID = id
	}

	activeMapped := mappedFolderIDs(a.cfg.Folders)
	prevMapped := mappedFolderIDs(prevFolders)
	var remove []string
	if configured, err := st.ListFolders(ctx); err == nil {
		for _, f := range configured {
			fid := f.ID
			if (strings.HasPrefix(fid, "skrin-") || prevMapped[fid]) && !activeMapped[fid] {
				remove = append(remove, fid)
			}
		}
	} else {
		for fid := range prevMapped {
			if !activeMapped[fid] {
				remove = append(remove, fid)
			}
		}
	}
	for _, fid := range remove {
		if err := st.RemoveFolder(ctx, fid); err != nil {
			fmt.Fprintf(os.Stderr, "skrin-agent: remove folder %s: %v\n", fid, err)
			allOK = false
		}
	}

	if a.cfg.ServerDeviceID == "" {
		return nil, allOK
	}
	if err := st.EnsureDevice(ctx, a.cfg.ServerDeviceID, "Skrin Server", a.cfg.ServerAddresses); err != nil {
		fmt.Fprintf(os.Stderr, "skrin-agent: ensure server device: %v\n", err)
		allOK = false
	}
	var ready []string
	for _, f := range a.cfg.Folders {
		if f.Path == "" {
			continue
		}
		if err := st.EnsureFolder(ctx, f.FolderID, f.Name, f.Path, a.cfg.ServerDeviceID, f.Role, a.cfg.paused()); err != nil {
			fmt.Fprintf(os.Stderr, "skrin-agent: ensure folder %s: %v\n", f.FolderID, err)
			allOK = false
			continue
		}
		ready = append(ready, f.FolderID)
	}
	return ready, allOK
}

func mappedFolderIDs(folders []folderMapping) map[string]bool {
	ids := make(map[string]bool, len(folders))
	for _, f := range folders {
		if f.Path != "" && f.FolderID != "" {
			ids[f.FolderID] = true
		}
	}
	return ids
}

func (a *agent) showCheckedLocked() {
	active := mappedFolderIDs(a.cfg.Folders)

	a.state.mu.Lock()
	a.state.connected = true
	a.state.lastError = ""
	a.state.lastSyncedAt = time.Now().UTC()
	a.state.folders = append([]folderMapping(nil), a.cfg.Folders...)
	for fid := range a.state.progress {
		if !active[fid] {
			delete(a.state.progress, fid)
		}
	}
	a.state.mu.Unlock()
	a.state.notify()
}

func (a *agent) showFoldersLocked() {
	a.state.mu.Lock()
	a.state.folders = append([]folderMapping(nil), a.cfg.Folders...)
	a.state.mu.Unlock()
	a.state.notify()
}

func (a *agent) folderIndexLocked(id int64) int {
	for i := range a.cfg.Folders {
		if a.cfg.Folders[i].ID == id {
			return i
		}
	}
	return -1
}

// syncFolderLocked sets up one folder in Syncthing. When Syncthing isn't
// running, the check does it once it is.
func (a *agent) syncFolderLocked(ctx context.Context, f folderMapping) error {
	if a.st == nil || !a.st.Ping(ctx) || a.cfg.ServerDeviceID == "" {
		return nil
	}
	_ = a.st.EnsureDevice(ctx, a.cfg.ServerDeviceID, "Skrin Server", resolveServerAddresses(a.cfg.ServerAddresses, a.cfg.Server))
	return a.st.EnsureFolder(ctx, f.FolderID, f.Name, f.Path, a.cfg.ServerDeviceID, f.Role, a.cfg.paused())
}

// pause changes Syncthing before it saves the choice, so that a failed pause or
// resume leaves the old one in place. When Syncthing isn't running, the check
// pauses or resumes it once it is.
func (a *agent) pause(ctx context.Context, paused bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.findPausedLocked(ctx); err != nil {
		return err
	}
	err := a.pauseFoldersLocked(ctx, paused)
	if err == nil {
		err = a.savePausedLocked(paused)
	}
	if err != nil && a.cfg.Paused != nil {
		_ = a.pauseFoldersLocked(ctx, *a.cfg.Paused)
	}
	return err
}

// checkPaused brings Syncthing in line with the saved choice. It doesn't need
// the server.
func (a *agent) checkPaused(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.findPausedLocked(ctx); err != nil || a.cfg.Paused == nil {
		return err
	}
	return a.pauseFoldersLocked(ctx, *a.cfg.Paused)
}

// findPausedLocked takes a missing choice from Syncthing, if it is running. One
// paused folder means it was paused: older agents left folders added during a
// pause running.
func (a *agent) findPausedLocked(ctx context.Context) error {
	if a.cfg.Paused != nil || a.st == nil || !a.st.Ping(ctx) {
		return nil
	}
	folders, err := a.st.ListFolders(ctx)
	if err != nil {
		return err
	}
	mapped := mappedFolderIDs(a.cfg.Folders)
	return a.savePausedLocked(slices.ContainsFunc(folders, func(f syncthingFolder) bool {
		return f.Paused && mapped[f.ID]
	}))
}

// pauseFoldersLocked skips folders that Syncthing doesn't have yet: they get
// the saved choice when they are set up.
func (a *agent) pauseFoldersLocked(ctx context.Context, paused bool) error {
	if a.st == nil || !a.st.Ping(ctx) {
		return nil
	}
	folders, err := a.st.ListFolders(ctx)
	if err != nil {
		return err
	}
	mapped := mappedFolderIDs(a.cfg.Folders)
	var failed error
	for _, f := range folders {
		if mapped[f.ID] && f.Paused != paused {
			failed = errors.Join(failed, a.st.SetPaused(ctx, f.ID, paused))
		}
	}
	return failed
}

func (a *agent) savePausedLocked(paused bool) error {
	next := a.cfg
	next.Paused = &paused
	if err := saveConfig(next); err != nil {
		return err
	}
	a.cfg = next

	a.state.mu.Lock()
	a.state.paused = paused
	a.state.mu.Unlock()
	a.state.notify()
	return nil
}

func prepareLocalFolder(rawPath string) (string, error) {
	absPath, err := filepath.Abs(expandHome(rawPath))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absPath, 0o750); err != nil {
		return "", err
	}
	return absPath, ensureDefaultIgnore(absPath)
}

func (a *agent) mapFolder(ctx context.Context, id int64, rawPath string) error {
	absPath, err := prepareLocalFolder(rawPath)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.folderIndexLocked(id)
	if idx < 0 {
		return fmt.Errorf("folder %d not found on this account", id)
	}
	a.cfg.Folders[idx].Path = absPath
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if err := a.syncFolderLocked(ctx, a.cfg.Folders[idx]); err != nil {
		return err
	}
	a.showFoldersLocked()
	return nil
}

func (a *agent) createFolder(ctx context.Context, name, kind, rawPath string) error {
	absPath, err := prepareLocalFolder(rawPath)
	if err != nil {
		return err
	}

	a.mu.Lock()
	server, token := a.cfg.Server, a.cfg.DeviceToken
	a.mu.Unlock()

	created, err := createRemoteFolder(ctx, server, token, name, kind)
	if err != nil {
		return err
	}
	created.Path = absPath

	a.mu.Lock()
	defer a.mu.Unlock()

	a.listChanges++
	// A check may have picked up the new folder from the server already.
	if idx := a.folderIndexLocked(created.ID); idx >= 0 {
		a.cfg.Folders[idx] = created
	} else {
		a.cfg.Folders = append(a.cfg.Folders, created)
	}
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if err := a.syncFolderLocked(ctx, created); err != nil {
		return err
	}
	a.showFoldersLocked()
	return nil
}

func (a *agent) unmapFolder(ctx context.Context, id int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.folderIndexLocked(id)
	if idx < 0 {
		return fmt.Errorf("folder %d not found on this account", id)
	}
	a.cfg.Folders[idx].Path = ""
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	if a.st != nil && a.st.Ping(ctx) {
		if err := a.st.RemoveFolder(ctx, a.cfg.Folders[idx].FolderID); err != nil {
			return err
		}
	}
	a.showFoldersLocked()
	return nil
}

// retryFolder tries again with what didn't sync. The problems stay in the status
// until Syncthing has gone through the folder.
func (a *agent) retryFolder(ctx context.Context, id int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	idx := a.folderIndexLocked(id)
	if idx < 0 || a.cfg.Folders[idx].Path == "" {
		return errors.New("This folder isn’t synced on this Mac.")
	}
	if a.cfg.paused() {
		return errors.New("Sync is paused. Turn it on, then try again.")
	}
	if a.st == nil || !a.st.Ping(ctx) {
		return errors.New("Sync is still starting. Try again in a moment.")
	}
	return a.st.RetryFolder(ctx, a.cfg.Folders[idx].FolderID)
}

func (a *agent) deleteFolder(ctx context.Context, id int64) error {
	a.mu.Lock()
	server, token := a.cfg.Server, a.cfg.DeviceToken
	folderID := ""
	if idx := a.folderIndexLocked(id); idx >= 0 {
		folderID = a.cfg.Folders[idx].FolderID
	}
	a.mu.Unlock()

	if err := deleteRemoteFolder(ctx, server, token, id); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.listChanges++
	if a.st != nil && folderID != "" && a.st.Ping(ctx) {
		if err := a.st.RemoveFolder(ctx, folderID); err != nil {
			return err
		}
	}
	// A check may have dropped the folder already.
	if idx := a.folderIndexLocked(id); idx >= 0 {
		a.cfg.Folders = append(a.cfg.Folders[:idx:idx], a.cfg.Folders[idx+1:]...)
	}
	if err := saveConfig(a.cfg); err != nil {
		return err
	}
	a.showFoldersLocked()
	return nil
}
