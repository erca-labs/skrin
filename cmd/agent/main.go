// Command skrin-agent pairs a Mac with a Skrin box, supervises local Syncthing,
// syncs folders into ~/Skrin (or custom local paths), and serves a lightweight
// status popover on 127.0.0.1:47190.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Version is injected at build time via -ldflags.
var Version = "dev"

const defaultPopoverAddr = "127.0.0.1:47190"

type folderMapping struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Role      string `json:"role"`
	FolderID  string `json:"folder_id"`
	Path      string `json:"path"`
	CanDelete bool   `json:"can_delete"`
}

type agentConfig struct {
	Server          string             `json:"server"`
	DeviceID        int64              `json:"device_id"`
	DeviceName      string             `json:"device_name"`
	DeviceToken     string             `json:"device_token"`
	EngineDeviceID  string             `json:"engine_device_id"`
	ServerDeviceID  string             `json:"server_device_id"`
	ServerAddresses []string           `json:"server_addresses,omitempty"`
	SyncOptions     syncNetworkOptions `json:"sync_options"`
	SyncDir         string             `json:"sync_dir"`
	SyncthingURL    string             `json:"syncthing_url"`
	SyncthingKey    string             `json:"syncthing_key"`
	Folders         []folderMapping    `json:"folders"`
	// Paused is missing until it is known: older agents only paused Syncthing.
	Paused *bool `json:"paused,omitempty"`
}

func (c agentConfig) paused() bool { return c.Paused != nil && *c.Paused }

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "pair":
		err = cmdPair(os.Args[2:])
	case "run":
		err = cmdRun(os.Args[2:])
	case "add-folder":
		err = cmdAddFolder(os.Args[2:])
	case "status":
		err = cmdStatus()
	case "launch-agent":
		err = cmdLaunchAgent()
	case "version":
		fmt.Println(Version)
	default:
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "skrin-agent: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "usage: skrin-agent <pair|run|add-folder|status|launch-agent|version>")
}

func defaultSyncDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Skrin"
	}
	return filepath.Join(home, "Skrin")
}

func syncthingHome() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "skrin", "syncthing"), nil
}

func cmdPair(args []string) error {
	fs := flag.NewFlagSet("pair", flag.ContinueOnError)
	server := fs.String("server", "", "Skrin server URL (e.g. http://skrin.local:8080)")
	code := fs.String("code", "", "One-time pairing code from Devices page")
	name := fs.String("name", "", "Display name for this Mac")
	syncDir := fs.String("sync-dir", defaultSyncDir(), "Root folder where synced Skrin folders live")
	deviceID := fs.String("device-id", "", "Local Syncthing device ID override")
	if err := fs.Parse(args); err != nil {
		return err
	}

	srv := strings.TrimRight(strings.TrimSpace(*server), "/")
	if srv == "" || strings.TrimSpace(*code) == "" {
		return errors.New("both --server and --code are required")
	}

	host := strings.TrimSpace(*name)
	if host == "" {
		host, _ = os.Hostname()
		if host == "" {
			host = "Mac"
		}
	}

	stHome, err := syncthingHome()
	if err != nil {
		return err
	}
	st := newLocalSyncthing(stHome, "", "")

	engID := strings.TrimSpace(*deviceID)
	if engID == "" {
		// Ensure local Syncthing is started so we register its real device ID instead of a placeholder.
		startedHere := !st.Ping(context.Background())
		if startedHere {
			if err := st.EnsureRunning(context.Background(), ""); err != nil {
				fmt.Fprintf(os.Stderr, "skrin-agent: syncthing standby during pair: %v\n", err)
			}
			defer st.Stop()
		}
		if st.Ping(context.Background()) {
			_ = st.EnsureOptions(context.Background(), syncNetworkOptions{})
			if id, err := st.DeviceID(context.Background()); err == nil {
				engID = id
			}
		}
		if engID == "" {
			engID = "MAC-" + strings.ToUpper(strings.ReplaceAll(host, " ", "-"))
		}
	}

	payload, _ := json.Marshal(map[string]string{
		"code":             strings.TrimSpace(*code),
		"name":             host,
		"engine_device_id": engID,
	})

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Post(srv+"/api/pair", "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()

	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusCreated {
		var refused struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &refused) == nil && refused.Error != "" {
			return errors.New(refused.Error)
		}
		return fmt.Errorf("pairing failed (%d): %s", res.StatusCode, strings.TrimSpace(string(body)))
	}

	var reply struct {
		DeviceID        int64               `json:"device_id"`
		DeviceName      string              `json:"device_name"`
		DeviceToken     string              `json:"device_token"`
		ServerDeviceID  string              `json:"server_device_id"`
		ServerAddresses []string            `json:"server_addresses"`
		SyncOptions     *syncNetworkOptions `json:"sync_options"`
		Folders         []folderMapping     `json:"folders"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return err
	}

	absSyncDir, err := filepath.Abs(*syncDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absSyncDir, 0o750); err != nil {
		return err
	}

	var syncOpts syncNetworkOptions
	if reply.SyncOptions != nil {
		syncOpts = *reply.SyncOptions
	}
	serverAddrs := resolveServerAddresses(reply.ServerAddresses, srv)
	if st.Ping(context.Background()) {
		_ = st.EnsureOptions(context.Background(), syncOpts)
		if reply.ServerDeviceID != "" {
			_ = st.EnsureDevice(context.Background(), reply.ServerDeviceID, "Skrin Server", serverAddrs)
		}
	}

	// The same Mac on the same server goes on syncing the folders it had.
	var previous []folderMapping
	if old, err := loadConfig(); err == nil && old.Server == srv && old.DeviceID == reply.DeviceID &&
		(old.ServerDeviceID == reply.ServerDeviceID || old.ServerDeviceID == "" || reply.ServerDeviceID == "") {
		previous = old.Folders
	}
	mapped := mergeFolderPaths(previous, reply.Folders)
	cfg := agentConfig{
		Server:          srv,
		DeviceID:        reply.DeviceID,
		DeviceName:      reply.DeviceName,
		DeviceToken:     reply.DeviceToken,
		EngineDeviceID:  engID,
		ServerDeviceID:  reply.ServerDeviceID,
		ServerAddresses: serverAddrs,
		SyncOptions:     syncOpts,
		SyncDir:         absSyncDir,
		Folders:         mapped,
	}
	if err := saveConfig(cfg); err != nil {
		return err
	}

	fmt.Printf("Connected %s to %s (%d folders mapped under %s).\n", cfg.DeviceName, cfg.Server, len(cfg.Folders), cfg.SyncDir)
	fmt.Println("Run `skrin-agent run` to start syncing. It prints how to open the status page.")
	return nil
}

func cmdAddFolder(args []string) error {
	fs := flag.NewFlagSet("add-folder", flag.ContinueOnError)
	localPath := fs.String("local", "", "Existing local folder path (e.g. ~/Documents)")
	name := fs.String("name", "", "Skrin folder name to map")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*localPath) == "" || strings.TrimSpace(*name) == "" {
		return errors.New("both --local and --name are required")
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	absPath, err := filepath.Abs(*localPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absPath, 0o750); err != nil {
		return err
	}

	found := false
	for i := range cfg.Folders {
		if strings.EqualFold(cfg.Folders[i].Name, strings.TrimSpace(*name)) {
			cfg.Folders[i].Path = absPath
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("folder %q not found on this account (run skrin-agent status first)", *name)
	}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	fmt.Printf("Mapped %s -> %s\n", *name, absPath)
	return nil
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	popoverAddr := fs.String("listen", defaultPopoverAddr, "Loopback status popover address")
	stBin := fs.String("syncthing-bin", "", "Path to syncthing binary (defaults to PATH)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	addr, err := net.ResolveTCPAddr("tcp", *popoverAddr)
	if err != nil || !addr.IP.IsLoopback() {
		return errors.New("listen address must be loopback")
	}
	config, err := configPath()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	stHome, err := syncthingHome()
	if err != nil {
		return err
	}
	st := newLocalSyncthing(stHome, cfg.SyncthingURL, cfg.SyncthingKey)
	reconcileNow := make(chan struct{}, 1)
	triggerReconcile := func() {
		select {
		case reconcileNow <- struct{}{}:
		default:
		}
	}
	st.StartSupervisor(ctx, *stBin, func(context.Context) {
		triggerReconcile()
	})
	defer st.Stop()

	a := newAgent(cfg, st)
	state := a.state

	// A failed check is shown in the status and tried again a minute later.
	_ = a.check(ctx)

	actions := folderActions{
		OnPause:  func(paused bool) error { return a.pause(ctx, paused) },
		OnMap:    func(id int64, path string) error { return a.mapFolder(ctx, id, path) },
		OnCreate: func(name, kind, path string) error { return a.createFolder(ctx, name, kind, path) },
		OnUnmap:  func(id int64) error { return a.unmapFolder(ctx, id) },
		OnDelete: func(id int64) error { return a.deleteFolder(ctx, id) },
		OnRetry:  func(id int64) error { return a.retryFolder(ctx, id) },
	}

	// The status API is optional: a busy port must not stop the backup.
	popover, err := servePopover(addr, filepath.Dir(config), state, actions)
	if err != nil {
		fmt.Fprintf(os.Stderr, "skrin-agent: syncing without the status API on %s: %v\n", addr, err)
		fmt.Printf("skrin-agent running for %s (no status UI)\n", cfg.DeviceName)
	} else {
		defer popover.Close()
		fmt.Printf("skrin-agent running for %s (status UI at http://%s)\n", cfg.DeviceName, popover.host)
		fmt.Printf("Status login: skrin (password in %s)\n", popover.passwordPath)
	}

	refreshProgress := func(onlyFolder string) {
		if st == nil || !st.Ping(ctx) {
			return
		}
		folders := a.folders()

		updates := make(map[string]folderProgress)
		for _, f := range folders {
			if f.Path == "" {
				continue
			}
			if onlyFolder != "" && f.FolderID != onlyFolder {
				continue
			}
			if p, err := st.FolderProgress(ctx, f.FolderID); err == nil {
				updates[f.FolderID] = p
			}
		}
		if len(updates) == 0 {
			return
		}

		state.mu.Lock()
		if state.progress == nil {
			state.progress = make(map[string]folderProgress, len(updates))
		}
		for id, p := range updates {
			state.progress[id] = p
		}
		state.mu.Unlock()
		state.notify()
	}

	refreshProgress("")

	// Stream state and completion updates from Syncthing instead of polling.
	go func() {
		var since int64
		for ctx.Err() == nil {
			if st == nil {
				return
			}
			events, err := st.Events(ctx, since)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				// Reset cursor on disconnect so a restarted Syncthing streams fresh events.
				since = 0
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
				continue
			}
			changed := false
			resyncFolders := make(map[string]struct{})
			state.mu.Lock()
			if state.progress == nil {
				state.progress = make(map[string]folderProgress)
			}
			for _, ev := range events {
				if ev.ID > since {
					since = ev.ID
				}
				switch ev.Type {
				case "StateChanged":
					var d struct {
						Folder string `json:"folder"`
						To     string `json:"to"`
					}
					if json.Unmarshal(ev.Data, &d) == nil && d.Folder != "" {
						p := state.progress[d.Folder]
						p.State = normalizeSyncthingState(d.To)
						state.progress[d.Folder] = p
						changed = true
						if p.State == "error" {
							resyncFolders[d.Folder] = struct{}{} // to say why
						}
					}
				case "FolderCompletion":
					var d struct {
						Folder     string  `json:"folder"`
						Completion float64 `json:"completion"`
						NeedBytes  int64   `json:"needBytes"`
						NeedItems  int64   `json:"needItems"`
					}
					if json.Unmarshal(ev.Data, &d) == nil && d.Folder != "" {
						p := state.progress[d.Folder]
						pct := int(d.Completion)
						if pct < 0 {
							pct = 0
						}
						if pct > 100 {
							pct = 100
						}
						p.Progress = pct
						p.NeedBytes = d.NeedBytes
						p.NeedFiles = d.NeedItems
						state.progress[d.Folder] = p
						changed = true
					}
				case "FolderSummary", "FolderErrors":
					var d struct {
						Folder string `json:"folder"`
					}
					if json.Unmarshal(ev.Data, &d) == nil && d.Folder != "" {
						resyncFolders[d.Folder] = struct{}{}
					}
				}
			}
			state.mu.Unlock()

			if changed {
				state.notify()
			}
			for folderID := range resyncFolders {
				refreshProgress(folderID)
			}
		}
	}()

	// Watch server-side folder changes over SSE so updates arrive immediately.
	serverEvents := newServerEventWatcher(a.credentials)
	go serverEvents.Run(ctx, triggerReconcile)

	runReconcileLoop(
		ctx,
		reconcileNow,
		serverEvents.Connected,
		disconnectedCheckInterval,
		connectedCheckInterval,
		func() bool {
			err, ok := a.runCheck(ctx)
			refreshProgress("")
			return err == nil && ok
		},
	)
	return nil
}

func mergeFolderPaths(existing, remote []folderMapping) []folderMapping {
	byID := make(map[int64]string, len(existing))
	for _, f := range existing {
		if f.Path != "" {
			byID[f.ID] = f.Path
		}
	}
	out := make([]folderMapping, 0, len(remote))
	for _, f := range remote {
		f.Path = byID[f.ID]
		out = append(out, f)
	}
	return out
}

func expandHome(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(trimmed, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

func createRemoteFolder(ctx context.Context, server, token, name, kind string) (folderMapping, error) {
	if kind == "" {
		kind = "personal"
	}
	payload, _ := json.Marshal(map[string]string{
		"name": strings.TrimSpace(name),
		"kind": kind,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/api/agent/folders", bytes.NewReader(payload))
	if err != nil {
		return folderMapping{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return folderMapping{}, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(res.Body)
		return folderMapping{}, fmt.Errorf("create folder failed (%d): %s", res.StatusCode, strings.TrimSpace(string(body)))
	}

	var created folderMapping
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		return folderMapping{}, err
	}
	return created, nil
}

func deleteRemoteFolder(ctx context.Context, server, token string, id int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/api/agent/folders/%d", server, id), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(res.Body)
		return fmt.Errorf("delete folder failed (%d): %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func cmdStatus() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodGet, cfg.Server+"/api/agent/status", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.DeviceToken)

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status returned %d", res.StatusCode)
	}

	var body struct {
		DeviceName string          `json:"device_name"`
		Folders    []folderMapping `json:"folders"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return err
	}

	fmt.Printf("%s connected to %s\n", body.DeviceName, cfg.Server)
	for _, f := range body.Folders {
		fmt.Printf("  - %s (%s)\n", f.Name, f.Role)
	}

	return nil
}

func cmdLaunchAgent() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Printf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>dev.ercalabs.skrin</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
        <string>run</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
</dict>
</plist>
`, exe)

	return nil
}

func configPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(base, "skrin", "agent.json"), nil
}

func saveConfig(cfg agentConfig) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(p, data, 0o600)
}

func loadConfig() (agentConfig, error) {
	p, err := configPath()
	if err != nil {
		return agentConfig{}, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return agentConfig{}, fmt.Errorf("not paired yet (run skrin-agent pair): %w", err)
	}

	var cfg agentConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return agentConfig{}, err
	}

	return cfg, nil
}
