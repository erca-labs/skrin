package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	defaultInitialBackoff    = 1 * time.Second
	defaultMaxBackoff        = 30 * time.Second
	defaultHealthyResetAfter = 30 * time.Second
	defaultStartupTimeout    = 15 * time.Second
	defaultPingInterval      = 250 * time.Millisecond
	defaultStopGrace         = 5 * time.Second
	maxLogLineBytes          = 64 * 1024
	defaultSyncthingSyncPort = "22000"

	// Earlier versions served Syncthing here, open to every account on the Mac.
	openSyncthingURL = "http://127.0.0.1:8385"
	oldStopTimeout   = 10 * time.Second
)

type syncNetworkOptions struct {
	GlobalDiscovery bool `json:"global_discovery"`
	Relays          bool `json:"relays"`
	NAT             bool `json:"nat"`
}

var secretLogPattern = regexp.MustCompile(`(?i)(--gui-apikey[=\s]+|STGUIAPIKEY=|X-API-Key:\s*)("?)([^\s"']+)("?)`)

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	if w == nil || w.w == nil {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

type syncthingLogWriter struct {
	dst      io.Writer
	apiKey   string
	isStderr bool

	mu  sync.Mutex
	buf bytes.Buffer
}

func newSyncthingLogWriter(dst io.Writer, apiKey string, isStderr bool) *syncthingLogWriter {
	return &syncthingLogWriter{
		dst:      dst,
		apiKey:   apiKey,
		isStderr: isStderr,
	}
}

func (w *syncthingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	total := len(p)
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx >= 0 {
			w.buf.Write(p[:idx])
			w.emitLineLocked(w.buf.String())
			w.buf.Reset()
			p = p[idx+1:]
			continue
		}

		space := maxLogLineBytes - w.buf.Len()
		if len(p) >= space {
			w.buf.Write(p[:space])
			w.emitLineLocked(w.buf.String())
			w.buf.Reset()
			p = p[space:]
			continue
		}
		w.buf.Write(p)
		break
	}

	return total, nil
}

func (w *syncthingLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.buf.Len() == 0 {
		return
	}
	w.emitLineLocked(w.buf.String())
	w.buf.Reset()
}

func (w *syncthingLogWriter) emitLineLocked(raw string) {
	line := strings.TrimRight(raw, "\r\n")
	if !shouldLogSyncthingLine(line, w.isStderr) {
		return
	}
	line = redactSyncthingSecrets(strings.TrimSpace(line), w.apiKey)
	if line == "" {
		return
	}
	_, _ = fmt.Fprintf(w.dst, "[syncthing] %s\n", line)
}

func shouldLogSyncthingLine(line string, isStderr bool) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	fields := strings.Fields(trimmed)
	limit := min(len(fields), 5)
	for _, tok := range fields[:limit] {
		switch strings.ToUpper(tok) {
		case "WARNING", "WARNING:", "WARN", "WARN:", "WRN", "WRN:", "LEVEL=WARN", "LEVEL=WARNING",
			"ERROR", "ERROR:", "ERR", "ERR:", "LEVEL=ERROR",
			"FATAL", "FATAL:", "PANIC", "PANIC:":
			return true
		case "INFO", "INFO:", "INF", "INF:", "LEVEL=INFO",
			"DEBUG", "DEBUG:", "DBG", "DBG:", "LEVEL=DEBUG":
			return false
		}
	}
	return isStderr
}

func redactSyncthingSecrets(text, apiKey string) string {
	out := secretLogPattern.ReplaceAllString(text, "${1}${2}[REDACTED]${4}")
	if apiKey != "" {
		out = strings.ReplaceAll(out, apiKey, "[REDACTED]")
	}
	return out
}

type managedChild struct {
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
}

func (c *managedChild) running() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *managedChild) exitSummary() string {
	if c == nil {
		return "unknown"
	}
	if c.waitErr == nil {
		return "exit status 0"
	}
	return c.waitErr.Error()
}

type localSyncthing struct {
	baseURL string
	socket  string // set when Syncthing listens on a socket instead of baseURL
	oldURL  string // where an earlier version may have left Syncthing running
	apiKey  string
	homeDir string
	client  *http.Client
	logOut  *syncWriter

	initialBackoff    time.Duration
	maxBackoff        time.Duration
	healthyResetAfter time.Duration
	startupTimeout    time.Duration
	pingInterval      time.Duration
	stopGrace         time.Duration

	mu        sync.Mutex
	child     *managedChild
	stopping  bool
	supCancel context.CancelFunc
	supDone   chan struct{}
	configMu  sync.Mutex
}

// newLocalSyncthing serves Syncthing on a socket in homeDir, which only the
// user can open, unless baseURL is an address of their own.
func newLocalSyncthing(homeDir, baseURL, apiKey string) *localSyncthing {
	baseURL = strings.TrimRight(baseURL, "/")
	var socket, oldURL string
	transport := http.DefaultTransport
	if baseURL == "" || baseURL == openSyncthingURL {
		// Syncthing only answers a local host name.
		baseURL = "http://localhost"
		socket = filepath.Join(homeDir, "gui.sock")
		oldURL = openSyncthingURL
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		}
	}
	return &localSyncthing{
		baseURL:           baseURL,
		socket:            socket,
		oldURL:            oldURL,
		apiKey:            apiKey,
		homeDir:           homeDir,
		client:            &http.Client{Timeout: 5 * time.Second, Transport: transport},
		logOut:            &syncWriter{w: os.Stderr},
		initialBackoff:    defaultInitialBackoff,
		maxBackoff:        defaultMaxBackoff,
		healthyResetAfter: defaultHealthyResetAfter,
		startupTimeout:    defaultStartupTimeout,
		pingInterval:      defaultPingInterval,
		stopGrace:         defaultStopGrace,
	}
}

func (s *localSyncthing) currentAPIKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.apiKey
}

func (s *localSyncthing) logf(format string, args ...any) {
	msg := redactSyncthingSecrets(fmt.Sprintf(format, args...), s.currentAPIKey())
	_, _ = fmt.Fprintf(s.logOut, "[syncthing] %s\n", msg)
}

func resolveSyncthingBinary(binary string) (string, error) {
	if binary != "" {
		return binary, nil
	}
	var candidates []string
	if exe, exeErr := os.Executable(); exeErr == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "syncthing"))
	}
	candidates = append(candidates, "/usr/local/bin/syncthing", "/opt/homebrew/bin/syncthing")

	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	found, err := exec.LookPath("syncthing")
	if err != nil {
		return "", errors.New("syncthing not found beside skrin-agent or on PATH (install with: brew install syncthing)")
	}
	return found, nil
}

func (s *localSyncthing) Ping(ctx context.Context) bool {
	req, err := s.req(ctx, http.MethodGet, "/rest/system/ping", nil)
	if err != nil {
		return false
	}
	res, err := s.client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	return res.StatusCode == http.StatusOK
}

func (s *localSyncthing) startChild(ctx context.Context, binary string) (*managedChild, error) {
	resolved, err := resolveSyncthingBinary(binary)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopping || ctx.Err() != nil {
		return nil, context.Canceled
	}
	if s.child != nil && s.child.running() {
		return s.child, nil
	}
	if err := os.MkdirAll(s.homeDir, 0o700); err != nil {
		return nil, err
	}
	if s.apiKey == "" {
		key, err := loadOrCreateKey(s.homeDir)
		if err != nil {
			return nil, err
		}
		s.apiKey = key
	}

	apiKey := s.apiKey
	addr := strings.TrimPrefix(strings.TrimPrefix(s.baseURL, "http://"), "https://")
	if s.socket != "" {
		// The folder is what keeps other accounts away from the socket.
		if err := os.Chmod(s.homeDir, 0o700); err != nil {
			return nil, err
		}
		stopOldSyncthing(ctx, s.oldURL, apiKey)
		addr = (&url.URL{Scheme: "unix", Path: s.socket}).String()
	}
	cmd := exec.Command(resolved,
		"serve",
		"--no-browser",
		"--no-upgrade",
		"--home="+s.homeDir,
		"--gui-address="+addr,
	)
	// Every account can read the command line, but not the environment.
	cmd.Env = append(os.Environ(), "STGUIAPIKEY="+apiKey)
	cmd.WaitDelay = 2 * time.Second

	stdoutW := newSyncthingLogWriter(s.logOut, apiKey, false)
	stderrW := newSyncthingLogWriter(s.logOut, apiKey, true)
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start local syncthing: %w", err)
	}

	child := &managedChild{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	s.child = child

	go func() {
		err := cmd.Wait()
		stdoutW.Flush()
		stderrW.Flush()
		child.waitErr = err
		close(child.done)
	}()

	return child, nil
}

// stopOldSyncthing stops the Syncthing that an agent of an earlier version left
// running. It has the same database, so the new one can't start before it is gone.
// Another account's Syncthing refuses the key and is left alone.
func stopOldSyncthing(ctx context.Context, oldURL, apiKey string) {
	ctx, cancel := context.WithTimeout(ctx, oldStopTimeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	send := func(method, path string) bool {
		req, err := http.NewRequestWithContext(ctx, method, oldURL+path, nil)
		if err != nil {
			return false
		}
		req.Header.Set("X-API-Key", apiKey)
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	}
	if !send(http.MethodPost, "/rest/system/shutdown") {
		return
	}
	for send(http.MethodGet, "/rest/system/ping") {
		if !sleepContext(ctx, 100*time.Millisecond) {
			return
		}
	}
}

func (s *localSyncthing) stopChild(child *managedChild) {
	if child == nil || child.cmd == nil || child.cmd.Process == nil {
		return
	}
	select {
	case <-child.done:
		return
	default:
	}

	_ = child.cmd.Process.Signal(os.Interrupt)
	timer := time.NewTimer(s.stopGrace)
	defer timer.Stop()

	select {
	case <-child.done:
		return
	case <-timer.C:
	}

	_ = child.cmd.Process.Kill()
	<-child.done
}

func (s *localSyncthing) clearChild(child *managedChild) {
	s.mu.Lock()
	if s.child == child {
		s.child = nil
	}
	s.mu.Unlock()
}

func (s *localSyncthing) EnsureRunning(ctx context.Context, binary string) error {
	if s.Ping(ctx) {
		return nil
	}

	s.mu.Lock()
	s.stopping = false
	s.mu.Unlock()

	child, err := s.startChild(ctx, binary)
	if err != nil {
		return err
	}

	deadline := time.NewTimer(s.startupTimeout)
	defer deadline.Stop()

	ticker := time.NewTicker(s.pingInterval)
	defer ticker.Stop()

	for {
		if s.Ping(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-child.done:
			s.clearChild(child)
			return fmt.Errorf("local syncthing exited before ready (%s)", child.exitSummary())
		case <-deadline.C:
			return errors.New("local syncthing did not become ready in time")
		case <-ticker.C:
		}
	}
}

func (s *localSyncthing) StartSupervisor(ctx context.Context, binary string, onReady func(context.Context)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.supDone != nil {
		select {
		case <-s.supDone:
		default:
			return
		}
	}

	s.stopping = false
	supCtx, cancel := context.WithCancel(ctx)
	supDone := make(chan struct{})
	s.supCancel = cancel
	s.supDone = supDone

	go s.superviseLoop(supCtx, supDone, binary, onReady)
}

func (s *localSyncthing) superviseLoop(ctx context.Context, supDone chan struct{}, binary string, onReady func(context.Context)) {
	defer close(supDone)

	backoff := s.initialBackoff
	attempt := 0
	externalReady := false

	for {
		if ctx.Err() != nil {
			return
		}

		if s.Ping(ctx) {
			if !externalReady {
				externalReady = true
				if onReady != nil {
					go onReady(ctx)
				}
			}
			if !sleepContext(ctx, s.externalPollInterval()) {
				return
			}
			continue
		}
		externalReady = false

		attempt++
		if attempt > 1 {
			s.logf("restarting syncthing (attempt %d)", attempt)
		}

		child, err := s.startChild(ctx, binary)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logf("failed to start syncthing: %v; retrying in %s", err, backoff)
			if !sleepContext(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, s.maxBackoff)
			continue
		}

		ready, readyAt, exited := s.waitForChildReady(ctx, child)
		if ctx.Err() != nil {
			s.stopChild(child)
			s.clearChild(child)
			return
		}

		if ready {
			if attempt > 1 {
				s.logf("syncthing is ready after restart (attempt %d)", attempt)
			}
			if onReady != nil {
				go onReady(ctx)
			}

			select {
			case <-ctx.Done():
				s.stopChild(child)
				s.clearChild(child)
				return
			case <-child.done:
				exited = true
			}
		}

		if !exited {
			s.stopChild(child)
			s.clearChild(child)
			return
		}

		s.clearChild(child)
		if ctx.Err() != nil {
			return
		}

		if ready && time.Since(readyAt) >= s.healthyResetAfter {
			backoff = s.initialBackoff
		}

		s.logf("syncthing exited unexpectedly (%s); restarting in %s", child.exitSummary(), backoff)

		if !sleepContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, s.maxBackoff)
	}
}

func (s *localSyncthing) waitForChildReady(ctx context.Context, child *managedChild) (ready bool, readyAt time.Time, exited bool) {
	if s.Ping(ctx) {
		return true, time.Now(), false
	}

	pingTicker := time.NewTicker(s.pingInterval)
	defer pingTicker.Stop()

	startupTimer := time.NewTimer(s.startupTimeout)
	defer startupTimer.Stop()
	warnedSlow := false

	for {
		select {
		case <-ctx.Done():
			return false, time.Time{}, false
		case <-child.done:
			return false, time.Time{}, true
		case <-startupTimer.C:
			if !warnedSlow {
				warnedSlow = true
				s.logf("syncthing not ready after %s; continuing to wait", s.startupTimeout)
			}
		case <-pingTicker.C:
			if s.Ping(ctx) {
				return true, time.Now(), false
			}
		}
	}
}

func (s *localSyncthing) externalPollInterval() time.Duration {
	return min(5*time.Second, max(s.pingInterval*8, s.pingInterval))
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextBackoff(current, limit time.Duration) time.Duration {
	next := current * 2
	if next <= 0 || next > limit {
		return limit
	}
	return next
}

func (s *localSyncthing) Stop() {
	s.mu.Lock()
	s.stopping = true
	cancel := s.supCancel
	supDone := s.supDone
	child := s.child
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if supDone != nil {
		<-supDone
		return
	}
	if child != nil {
		s.stopChild(child)
		s.clearChild(child)
	}
}

func (s *localSyncthing) DeviceID(ctx context.Context) (string, error) {
	var body struct {
		MyID string `json:"myID"`
	}
	if err := s.getJSON(ctx, "/rest/system/status", &body); err != nil {
		return "", err
	}
	if body.MyID == "" {
		return "", errors.New("syncthing returned empty device ID")
	}
	return body.MyID, nil
}

func (s *localSyncthing) EnsureOptions(ctx context.Context, opts syncNetworkOptions) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	var current struct {
		LocalAnnounceEnabled  *bool `json:"localAnnounceEnabled"`
		GlobalAnnounceEnabled *bool `json:"globalAnnounceEnabled"`
		RelaysEnabled         *bool `json:"relaysEnabled"`
		NATEnabled            *bool `json:"natEnabled"`
		URAccepted            *int  `json:"urAccepted"`
	}
	if err := s.getJSON(ctx, "/rest/config/options", &current); err != nil {
		return err
	}

	if current.LocalAnnounceEnabled != nil && *current.LocalAnnounceEnabled &&
		current.GlobalAnnounceEnabled != nil && *current.GlobalAnnounceEnabled == opts.GlobalDiscovery &&
		current.RelaysEnabled != nil && *current.RelaysEnabled == opts.Relays &&
		current.NATEnabled != nil && *current.NATEnabled == opts.NAT &&
		current.URAccepted != nil && *current.URAccepted == -1 {
		return nil
	}

	payload := map[string]any{
		"localAnnounceEnabled":  true,
		"globalAnnounceEnabled": opts.GlobalDiscovery,
		"relaysEnabled":         opts.Relays,
		"natEnabled":            opts.NAT,
		"urAccepted":            -1,
	}
	return s.sendJSON(ctx, http.MethodPatch, "/rest/config/options", payload)
}

func (s *localSyncthing) EnsureDevice(ctx context.Context, deviceID, label string, addresses []string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil
	}

	wantAddresses := cleanDeviceAddresses(addresses)
	if len(wantAddresses) == 0 {
		wantAddresses = []string{"dynamic"}
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	path := "/rest/config/devices/" + url.PathEscape(deviceID)
	var existing map[string]any
	err := s.getJSON(ctx, path, &existing)
	if err != nil && !isAgentNotFound(err) {
		return err
	}
	if err == nil && existing != nil {
		gotID, _ := existing["deviceID"].(string)
		gotName, _ := existing["name"].(string)
		gotComp, _ := existing["compression"].(string)
		gotAddrs := extractStringSlice(existing["addresses"])
		if gotID == deviceID &&
			(label == "" || gotName == label) &&
			gotComp == "metadata" &&
			slices.Equal(gotAddrs, wantAddresses) {
			return nil
		}
		existing["deviceID"] = deviceID
		existing["name"] = label
		existing["addresses"] = wantAddresses
		existing["compression"] = "metadata"
		return s.sendJSON(ctx, http.MethodPut, path, existing)
	}

	payload := map[string]any{
		"deviceID":    deviceID,
		"name":        label,
		"addresses":   wantAddresses,
		"compression": "metadata",
	}
	return s.sendJSON(ctx, http.MethodPut, path, payload)
}

func cleanDeviceAddresses(addresses []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(addresses))
	for _, raw := range addresses {
		addr := strings.TrimSpace(raw)
		if addr == "" {
			continue
		}
		if strings.EqualFold(addr, "dynamic") {
			addr = "dynamic"
		}
		if _, dup := seen[addr]; dup {
			continue
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}
	return out
}

func extractStringSlice(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil
			}
			out = append(out, s)
		}
		return out
	default:
		return nil
	}
}

func resolveServerAddresses(advertised []string, serverURL string) []string {
	if cleaned := cleanDeviceAddresses(advertised); len(cleaned) > 0 {
		return cleaned
	}
	return deriveServerAddresses(serverURL)
}

func deriveServerAddresses(serverURL string) []string {
	if host := extractServerHost(serverURL); host != "" {
		hp := net.JoinHostPort(host, defaultSyncthingSyncPort)
		return []string{"tcp://" + hp, "quic://" + hp, "dynamic"}
	}
	return []string{"dynamic"}
}

func extractServerHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		host := strings.TrimSpace(u.Hostname())
		if isUnusableAgentDialHost(host) {
			return ""
		}
		return host
	}

	s, _, _ = strings.Cut(s, "/")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if ip := net.ParseIP(s); ip != nil {
		h := ip.String()
		if isUnusableAgentDialHost(h) {
			return ""
		}
		return h
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		h = strings.TrimSpace(h)
		if isUnusableAgentDialHost(h) {
			return ""
		}
		return h
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		addrPart, _, _ := strings.Cut(inner, "%")
		if net.ParseIP(addrPart) == nil || isUnusableAgentDialHost(inner) {
			return ""
		}
		return inner
	}
	if strings.Contains(s, ":") {
		addrPart, _, hasZone := strings.Cut(s, "%")
		if hasZone && net.ParseIP(addrPart) != nil && !isUnusableAgentDialHost(s) {
			return s
		}
		return ""
	}
	if isUnusableAgentDialHost(s) {
		return ""
	}
	return s
}

func isUnusableAgentDialHost(host string) bool {
	return host == "" || host == "0.0.0.0" || host == "::" || strings.ContainsAny(host, " \t\r\n/@?#")
}

// The server hides the same names: keep IsHidden in internal/storage/storage.go in step.
const defaultMacIgnorePatterns = `.DS_Store
._*
.localized
.Spotlight-V100
.Trashes
`

func ensureDefaultIgnore(diskPath string) error {
	ignorePath := filepath.Join(diskPath, ".stignore")
	if _, err := os.Stat(ignorePath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return os.WriteFile(ignorePath, []byte(defaultMacIgnorePatterns), 0o644)
}

// rescanInterval is how often Syncthing reads every file of a folder, in
// seconds. macOS tells its watcher about changes within seconds, so this only
// catches what the watcher missed. The agent used to set a minute, which kept
// the disk and processor of a laptop busy all day.
func rescanInterval(current int) int {
	if current <= 0 || current == 60 {
		return 3600
	}

	return current
}

// EnsureFolder sets up a folder. A new one starts paused or not as given, and
// one that Syncthing already has keeps its own state.
//
// A folder that moved is removed and added again. Syncthing's index belongs to
// the old location: with it, the folder stops because its marker is missing, and
// an empty new location would look as if every file had been deleted.
func (s *localSyncthing) EnsureFolder(ctx context.Context, folderID, label, diskPath, serverDeviceID, role string, paused bool) error {
	if err := os.MkdirAll(diskPath, 0o750); err != nil {
		return err
	}
	if err := ensureDefaultIgnore(diskPath); err != nil {
		return err
	}
	folderType := "sendreceive"
	if role == "viewer" {
		folderType = "receiveonly"
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	var existing struct {
		ID               string `json:"id"`
		Path             string `json:"path"`
		Type             string `json:"type"`
		Paused           bool   `json:"paused"`
		FSWatcherEnabled bool   `json:"fsWatcherEnabled"`
		FSWatcherDelayS  int    `json:"fsWatcherDelayS"`
		RescanIntervalS  int    `json:"rescanIntervalS"`
		Devices          []struct {
			DeviceID string `json:"deviceID"`
		} `json:"devices"`
	}
	existing.Paused = paused
	folderURL := "/rest/config/folders/" + url.PathEscape(folderID)
	err := s.getJSON(ctx, folderURL, &existing)
	if err != nil && !isAgentNotFound(err) {
		return err
	}
	moved := false
	if err == nil {
		moved = existing.Path != "" && filepath.Clean(existing.Path) != filepath.Clean(diskPath)
		hasServer := false
		for _, d := range existing.Devices {
			if d.DeviceID == serverDeviceID {
				hasServer = true
				break
			}
		}
		if existing.Path == diskPath &&
			existing.Type == folderType &&
			hasServer &&
			existing.FSWatcherEnabled &&
			existing.FSWatcherDelayS > 0 &&
			existing.RescanIntervalS == rescanInterval(existing.RescanIntervalS) {
			return nil
		}
	}

	payload := map[string]any{
		"id":               folderID,
		"label":            label,
		"path":             diskPath,
		"type":             folderType,
		"paused":           existing.Paused,
		"fsWatcherEnabled": true,
		"fsWatcherDelayS":  2,
		"rescanIntervalS":  rescanInterval(existing.RescanIntervalS),
		"versioning": map[string]any{
			"type":   "staggered",
			"params": map[string]string{"maxAge": "2592000"},
		},
		"devices": []map[string]string{
			{"deviceID": serverDeviceID},
		},
	}

	if moved {
		// If adding it again fails, the next check does it.
		if err := s.sendJSON(ctx, http.MethodDelete, folderURL, nil); err != nil && !isAgentNotFound(err) {
			return err
		}
	}

	return s.sendJSON(ctx, http.MethodPut, folderURL, payload)
}

// ScanUnwatched asks Syncthing to look for changes in a folder it can't watch,
// such as one on a drive without change notifications. Without it, changes
// there would wait for the hourly scan. It doesn't wait for the scan to finish.
func (s *localSyncthing) ScanUnwatched(ctx context.Context, folderID string) error {
	folder := "?folder=" + url.QueryEscape(folderID)
	var body struct {
		State      string `json:"state"`
		WatchError string `json:"watchError"`
	}
	if err := s.getJSON(ctx, "/rest/db/status"+folder, &body); err != nil {
		if isAgentNotFound(err) {
			return nil // just added, and not running yet: it scans when it starts
		}
		return err
	}
	if body.WatchError == "" || body.State != "idle" {
		return nil
	}

	// Syncthing answers when the scan is done, and goes on without us.
	scanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := s.sendJSON(scanCtx, http.MethodPost, "/rest/db/scan"+folder, nil)
	if err != nil && scanCtx.Err() != nil && ctx.Err() == nil {
		return nil
	}
	return err
}

func (s *localSyncthing) SetPaused(ctx context.Context, folderID string, paused bool) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	return s.sendJSON(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(folderID), map[string]bool{
		"paused": paused,
	})
}

func (s *localSyncthing) RemoveFolder(ctx context.Context, folderID string) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	err := s.sendJSON(ctx, http.MethodDelete, "/rest/config/folders/"+url.PathEscape(folderID), nil)
	if isAgentNotFound(err) {
		return nil
	}
	return err
}

type syncthingFolder struct {
	ID     string `json:"id"`
	Paused bool   `json:"paused"`
}

func (s *localSyncthing) ListFolders(ctx context.Context) ([]syncthingFolder, error) {
	var folders []syncthingFolder
	if err := s.getJSON(ctx, "/rest/config/folders", &folders); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(folders, func(f syncthingFolder) bool { return f.ID == "" }), nil
}

type folderProgress struct {
	State      string          `json:"state"`
	Progress   int             `json:"progress"`
	NeedBytes  int64           `json:"need_bytes"`
	NeedFiles  int64           `json:"need_files"`
	SyncErrors int64           `json:"sync_errors"`
	Problems   []folderProblem `json:"problems"`
}

func normalizeSyncthingState(state string) string {
	switch state {
	case "scan-waiting", "scanning":
		return "scanning"
	case "sync-waiting", "sync-preparing", "syncing":
		return "syncing"
	case "error":
		return "error"
	case "idle":
		return "idle"
	default:
		if state == "" {
			return "idle"
		}
		return state
	}
}

type syncthingEvent struct {
	ID   int64           `json:"id"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// Events long-polls Syncthing's /rest/events stream so idle folders generate zero polling traffic.
func (s *localSyncthing) Events(ctx context.Context, since int64) ([]syncthingEvent, error) {
	path := fmt.Sprintf("/rest/events?since=%d&events=StateChanged,FolderCompletion,FolderSummary,FolderErrors&timeout=60", since)
	req, err := s.req(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 75 * time.Second, Transport: s.client.Transport}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("syncthing GET %s: %d", path, res.StatusCode)
	}
	var events []syncthingEvent
	if err := json.NewDecoder(res.Body).Decode(&events); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *localSyncthing) FolderProgress(ctx context.Context, folderID string) (folderProgress, error) {
	var body struct {
		State       string `json:"state"`
		GlobalBytes int64  `json:"globalBytes"`
		InSyncBytes int64  `json:"inSyncBytes"`
		NeedBytes   int64  `json:"needBytes"`
		NeedFiles   int64  `json:"needFiles"`
		Errors      int64  `json:"errors"` // pullErrors is the same number under its old name
		Error       string `json:"error"`  // why the whole folder stopped
	}
	if err := s.getJSON(ctx, "/rest/db/status?folder="+url.QueryEscape(folderID), &body); err != nil {
		return folderProgress{}, err
	}

	state := normalizeSyncthingState(body.State)

	progress := 100
	if body.GlobalBytes > 0 {
		pct := int((body.InSyncBytes * 100) / body.GlobalBytes)
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		progress = pct
	} else if body.NeedBytes > 0 {
		progress = 0
	}

	var problems []folderProblem
	if body.Errors > 0 {
		// Without the names, the count still says that something is wrong.
		problems, body.Errors, _ = s.fileProblems(ctx, folderID, body.Errors)
	}
	if body.Error != "" {
		stopped := folderProblem{Message: explainFolderError(body.Error), Detail: body.Error}
		problems = append([]folderProblem{stopped}, problems...)
	}

	return folderProgress{
		State:      state,
		Progress:   progress,
		NeedBytes:  body.NeedBytes,
		NeedFiles:  body.NeedFiles,
		SyncErrors: body.Errors,
		Problems:   problems,
	}, nil
}

func (s *localSyncthing) req(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	key := s.currentAPIKey()
	if key == "" && s.homeDir != "" {
		if data, err := os.ReadFile(filepath.Join(s.homeDir, "api.key")); err == nil {
			key = strings.TrimSpace(string(data))
		}
	}
	if key != "" {
		r.Header.Set("X-API-Key", key)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r, nil
}

type agentStatusError struct {
	method string
	path   string
	status int
}

func (e *agentStatusError) Error() string {
	return fmt.Sprintf("syncthing %s %s: %d", e.method, e.path, e.status)
}

func isAgentNotFound(err error) bool {
	var se *agentStatusError
	return errors.As(err, &se) && se.status == http.StatusNotFound
}

func (s *localSyncthing) getJSON(ctx context.Context, path string, out any) error {
	r, err := s.req(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	res, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return &agentStatusError{method: http.MethodGet, path: path, status: res.StatusCode}
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (s *localSyncthing) sendJSON(ctx context.Context, method, path string, payload any) error {
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(buf)
	}
	r, err := s.req(ctx, method, path, body)
	if err != nil {
		return err
	}
	res, err := s.client.Do(r)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return &agentStatusError{method: method, path: path, status: res.StatusCode}
	}
	return nil
}

func loadOrCreateKey(homeDir string) (string, error) {
	p := filepath.Join(homeDir, "api.key")
	if data, err := os.ReadFile(p); err == nil {
		if k := strings.TrimSpace(string(data)); k != "" {
			return k, nil
		}
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	if err := os.WriteFile(p, []byte(key), 0o600); err != nil {
		return "", err
	}
	return key, nil
}
