package engine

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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"app/internal/storage"
)

const (
	defaultSyncthingGUI = "http://127.0.0.1:8384"
	syncthingConfigDir  = ".skrin-syncthing"

	// DefaultSyncPort is Syncthing's TCP and QUIC sync listener port.
	DefaultSyncPort = "22000"
)

// NetworkOptions controls Syncthing's public discovery, relay, and NAT traversal settings.
// Local LAN discovery is always enabled and anonymous usage reporting is always disabled.
type NetworkOptions struct {
	GlobalDiscovery bool `json:"global_discovery"`
	Relays          bool `json:"relays"`
	NAT             bool `json:"nat"`
}

// SyncthingConfig configures the managed or external Syncthing instance.
type SyncthingConfig struct {
	BaseURL   string
	APIKey    string
	Binary    string         // optional path to syncthing binary to supervise locally
	HomeDir   string         // directory storing config.xml and device certs when supervised
	Addresses string         // optional comma-separated sync addresses (SKRIN_SYNCTHING_ADDRESSES)
	Options   NetworkOptions // public discovery, relay, and NAT settings (all false by default)
	LogOutput io.Writer      // destination for filtered warnings/errors and supervisor logs (defaults to os.Stderr)

	InitialBackoff    time.Duration // optional; defaults to 1s
	MaxBackoff        time.Duration // optional; defaults to 30s
	HealthyResetAfter time.Duration // optional; defaults to 30s
	StartupTimeout    time.Duration // optional; defaults to 15s
	PingInterval      time.Duration // optional; defaults to 250ms
	StopGrace         time.Duration // optional; defaults to 5s
}

// Syncthing implements SyncEngine against Syncthing's local REST API.
type Syncthing struct {
	baseURL   string
	apiKey    string
	binary    string
	homeDir   string
	addresses []string
	options   NetworkOptions
	client    *http.Client
	logOut    *syncWriter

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

func NewSyncthing(cfg SyncthingConfig) *Syncthing {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = defaultSyncthingGUI
	}
	home := strings.TrimSpace(cfg.HomeDir)
	if home == "" {
		home = syncthingConfigDir
	}
	logOutput := cfg.LogOutput
	if logOutput == nil {
		logOutput = os.Stderr
	}

	initialBackoff := cfg.InitialBackoff
	if initialBackoff <= 0 {
		initialBackoff = defaultInitialBackoff
	}
	maxBackoff := cfg.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = defaultMaxBackoff
	}
	if maxBackoff < initialBackoff {
		maxBackoff = initialBackoff
	}
	healthyResetAfter := cfg.HealthyResetAfter
	if healthyResetAfter <= 0 {
		healthyResetAfter = defaultHealthyResetAfter
	}
	startupTimeout := cfg.StartupTimeout
	if startupTimeout <= 0 {
		startupTimeout = defaultStartupTimeout
	}
	pingInterval := cfg.PingInterval
	if pingInterval <= 0 {
		pingInterval = defaultPingInterval
	}
	stopGrace := cfg.StopGrace
	if stopGrace <= 0 {
		stopGrace = defaultStopGrace
	}

	return &Syncthing{
		baseURL:           base,
		apiKey:            strings.TrimSpace(cfg.APIKey),
		binary:            strings.TrimSpace(cfg.Binary),
		homeDir:           home,
		addresses:         ParseAddresses(cfg.Addresses),
		options:           cfg.Options,
		client:            &http.Client{Timeout: 5 * time.Second},
		logOut:            &syncWriter{w: logOutput},
		initialBackoff:    initialBackoff,
		maxBackoff:        maxBackoff,
		healthyResetAfter: healthyResetAfter,
		startupTimeout:    startupTimeout,
		pingInterval:      pingInterval,
		stopGrace:         stopGrace,
	}
}

var _ SyncEngine = (*Syncthing)(nil)

// BaseURL returns the configured Syncthing API base URL.
func (s *Syncthing) BaseURL() string {
	return s.baseURL
}

// NetworkOptions returns the configured discovery, relay, and NAT settings.
func (s *Syncthing) NetworkOptions() NetworkOptions {
	if s == nil {
		return NetworkOptions{}
	}

	return s.options
}

// AdvertisedAddresses returns the explicit sync addresses when SKRIN_SYNCTHING_ADDRESSES
// is configured, or derives tcp://<host>:22000, quic://<host>:22000, "dynamic" from
// requestHost (falling back to appURL).
func (s *Syncthing) AdvertisedAddresses(requestHost, appURL string) []string {
	if s != nil && len(s.addresses) > 0 {
		out := make([]string, len(s.addresses))
		copy(out, s.addresses)
		return out
	}

	return DeriveAddresses(requestHost, appURL)
}

type stOptions struct {
	LocalAnnounceEnabled  *bool `json:"localAnnounceEnabled"`
	GlobalAnnounceEnabled *bool `json:"globalAnnounceEnabled"`
	RelaysEnabled         *bool `json:"relaysEnabled"`
	NATEnabled            *bool `json:"natEnabled"`
	URAccepted            *int  `json:"urAccepted"`
}

// EnsureOptions converges Syncthing's /rest/config/options idempotently so existing
// and fresh installs apply Skrin's network and usage-reporting settings without
// redundant config writes when already matching.
func (s *Syncthing) EnsureOptions(ctx context.Context) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	var current stOptions
	if err := s.getJSON(ctx, "/rest/config/options", &current); err != nil {
		return err
	}

	if current.LocalAnnounceEnabled != nil && *current.LocalAnnounceEnabled &&
		current.GlobalAnnounceEnabled != nil && *current.GlobalAnnounceEnabled == s.options.GlobalDiscovery &&
		current.RelaysEnabled != nil && *current.RelaysEnabled == s.options.Relays &&
		current.NATEnabled != nil && *current.NATEnabled == s.options.NAT &&
		current.URAccepted != nil && *current.URAccepted == -1 {
		return nil
	}

	payload := map[string]any{
		"localAnnounceEnabled":  true,
		"globalAnnounceEnabled": s.options.GlobalDiscovery,
		"relaysEnabled":         s.options.Relays,
		"natEnabled":            s.options.NAT,
		"urAccepted":            -1,
	}

	return s.sendJSON(ctx, http.MethodPatch, "/rest/config/options", payload)
}

// ParseAddresses parses a comma-separated SKRIN_SYNCTHING_ADDRESSES list, normalizing
// bare host or host:port entries into tcp://<host>:<port> and quic://<host>:<port>.
func ParseAddresses(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	var out []string
	seen := make(map[string]struct{})
	add := func(addr string) {
		if addr == "" {
			return
		}
		if _, dup := seen[addr]; dup {
			return
		}
		seen[addr] = struct{}{}
		out = append(out, addr)
	}

	for _, part := range strings.Split(raw, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if strings.EqualFold(tok, "dynamic") {
			add("dynamic")
			continue
		}
		if scheme, rest, hasScheme := strings.Cut(tok, "://"); hasScheme {
			schemeLower := strings.ToLower(strings.TrimSpace(scheme))
			switch schemeLower {
			case "tcp", "tcp4", "tcp6", "quic", "quic4", "quic6":
				if host, port, ok := splitHostOptionalPort(rest, DefaultSyncPort); ok {
					add(schemeLower + "://" + net.JoinHostPort(host, port))
				}
			case "http", "https":
				if host := extractDialHost(tok); host != "" {
					hp := net.JoinHostPort(host, DefaultSyncPort)
					add("tcp://" + hp)
					add("quic://" + hp)
				}
			default:
				add(tok)
			}
			continue
		}

		if host, port, ok := splitHostOptionalPort(tok, DefaultSyncPort); ok {
			hp := net.JoinHostPort(host, port)
			add("tcp://" + hp)
			add("quic://" + hp)
		}
	}

	return out
}

// DeriveAddresses extracts the first dialable hostname from sources (e.g. HTTP Host
// header falling back to APP_URL), strips any HTTP port, and returns direct TCP and
// QUIC sync addresses on port 22000 followed by "dynamic".
func DeriveAddresses(sources ...string) []string {
	for _, src := range sources {
		if host := extractDialHost(src); host != "" {
			hp := net.JoinHostPort(host, DefaultSyncPort)
			return []string{"tcp://" + hp, "quic://" + hp, "dynamic"}
		}
	}

	return []string{"dynamic"}
}

func extractDialHost(raw string) string {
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
		if isUnusableDialHost(host) {
			return ""
		}
		return host
	}

	host, _, ok := splitHostOptionalPort(s, DefaultSyncPort)
	if !ok {
		return ""
	}

	return host
}

func splitHostOptionalPort(raw, defaultPort string) (host, port string, ok bool) {
	s := strings.TrimSpace(raw)
	s, _, _ = strings.Cut(s, "/")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}

	if ip := net.ParseIP(s); ip != nil {
		h := ip.String()
		if isUnusableDialHost(h) {
			return "", "", false
		}
		return h, defaultPort, true
	}

	if h, p, err := net.SplitHostPort(s); err == nil {
		h = strings.TrimSpace(h)
		p = strings.TrimSpace(p)
		if p == "" || isUnusableDialHost(h) {
			return "", "", false
		}
		return h, p, true
	}

	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		addrPart, _, _ := strings.Cut(inner, "%")
		if net.ParseIP(addrPart) == nil || isUnusableDialHost(inner) {
			return "", "", false
		}
		return inner, defaultPort, true
	}

	if strings.Contains(s, ":") {
		addrPart, _, hasZone := strings.Cut(s, "%")
		if hasZone && net.ParseIP(addrPart) != nil && !isUnusableDialHost(s) {
			return s, defaultPort, true
		}
		return "", "", false
	}

	if isUnusableDialHost(s) {
		return "", "", false
	}

	return s, defaultPort, true
}

func isUnusableDialHost(host string) bool {
	return host == "" || host == "0.0.0.0" || host == "::" || strings.ContainsAny(host, " \t\r\n/@?#")
}

// Ping reports whether Syncthing answers /rest/system/ping.
func (s *Syncthing) Ping(ctx context.Context) bool {
	if s == nil {
		return false
	}
	req, err := s.newRequest(ctx, http.MethodGet, "/rest/system/ping", nil)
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

// DeviceID returns the server Syncthing device ID for pairing flows.
func (s *Syncthing) DeviceID(ctx context.Context) (string, error) {
	var body struct {
		MyID string `json:"myID"`
	}
	if err := s.getJSON(ctx, "/rest/system/status", &body); err != nil {
		return "", err
	}
	if body.MyID == "" {
		return "", errors.New("syncthing did not return myID")
	}

	return body.MyID, nil
}

// EnsureRunning pings Syncthing and, when Binary is configured, starts it locally and waits until ready.
func (s *Syncthing) EnsureRunning(ctx context.Context) error {
	if s.Ping(ctx) {
		return nil
	}
	if s.binary == "" {
		return errors.New("syncthing is not running and no binary is configured")
	}

	s.mu.Lock()
	s.stopping = false
	s.mu.Unlock()

	child, err := s.startChild(ctx)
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
			return fmt.Errorf("syncthing exited before ready (%s)", child.exitSummary())
		case <-deadline.C:
			return errors.New("syncthing did not become ready in time")
		case <-ticker.C:
		}
	}
}

// Stop terminates the supervisor loop (if running) and any managed local Syncthing process cleanly.
func (s *Syncthing) Stop() {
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

type stDevice struct {
	DeviceID    string   `json:"deviceID"`
	Name        string   `json:"name"`
	Addresses   []string `json:"addresses"`
	Compression string   `json:"compression"`
}

func (s *Syncthing) AddDevice(ctx context.Context, externalID, label string) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	payload := stDevice{
		DeviceID:    externalID,
		Name:        label,
		Addresses:   []string{"dynamic"},
		Compression: "metadata",
	}

	return s.sendJSON(ctx, http.MethodPut, "/rest/config/devices/"+url.PathEscape(externalID), payload)
}

func (s *Syncthing) RemoveDevice(ctx context.Context, externalID string) error {
	if strings.TrimSpace(externalID) == "" {
		return nil
	}
	s.configMu.Lock()
	defer s.configMu.Unlock()

	err := s.sendJSON(ctx, http.MethodDelete, "/rest/config/devices/"+url.PathEscape(externalID), nil)
	if isNotFound(err) {
		return nil
	}

	return err
}

// ListDevices returns all device IDs currently configured in Syncthing (including the local server ID).
func (s *Syncthing) ListDevices(ctx context.Context) ([]string, error) {
	var devices []stDevice
	if err := s.getJSON(ctx, "/rest/config/devices", &devices); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(devices))
	for _, d := range devices {
		if d.DeviceID != "" {
			ids = append(ids, d.DeviceID)
		}
	}

	return ids, nil
}

type stVersioning struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params"`
}

type stFolderDevice struct {
	DeviceID string `json:"deviceID"`
}

type stFolder struct {
	ID               string           `json:"id"`
	Label            string           `json:"label"`
	Path             string           `json:"path"`
	Type             string           `json:"type"`
	Paused           bool             `json:"paused"`
	Devices          []stFolderDevice `json:"devices"`
	Versioning       stVersioning     `json:"versioning"`
	FSWatcherEnabled bool             `json:"fsWatcherEnabled"`
	FSWatcherDelayS  int              `json:"fsWatcherDelayS"`
	RescanIntervalS  int              `json:"rescanIntervalS"`
}

// rescanInterval is how often Syncthing reads every file of a folder, in
// seconds. Its watcher reports changes within seconds, so this only finds what
// the watcher can't see, such as files put straight on a network disk. Skrin
// used to set a minute and then an hour, which is too often for a NAS to let its
// disks sleep.
func rescanInterval(current int) int {
	if current <= 0 || current == 60 || current == 3600 {
		return 86400
	}

	return current
}

// ShareFolder creates or updates a folder with staggered versioning enabled and shares it with externalDeviceID.
func (s *Syncthing) ShareFolder(ctx context.Context, folderID, diskPath, externalDeviceID string, sendReceive bool) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	var existing stFolder
	err := s.getJSON(ctx, "/rest/config/folders/"+url.PathEscape(folderID), &existing)
	if err != nil && !isNotFound(err) {
		return err
	}
	hadExisting := err == nil
	if !hadExisting {
		existing = newDefaultFolder(folderID, diskPath)
	}
	wantType := folderDirection(sendReceive)
	wantPath := existing.Path
	if diskPath != "" {
		wantPath = diskPath
	}

	seen := false
	for _, d := range existing.Devices {
		if d.DeviceID == externalDeviceID {
			seen = true
			break
		}
	}

	// Avoid rewriting the folder config every heartbeat if nothing changed (rewriting restarts Syncthing's watcher).
	if hadExisting &&
		existing.Type == wantType &&
		existing.Path == wantPath &&
		(seen || externalDeviceID == "") &&
		existing.FSWatcherEnabled &&
		existing.FSWatcherDelayS > 0 &&
		existing.RescanIntervalS == rescanInterval(existing.RescanIntervalS) {
		return nil
	}

	existing.Type = wantType
	existing.Path = wantPath
	existing.FSWatcherEnabled = true
	existing.FSWatcherDelayS = 2
	existing.RescanIntervalS = rescanInterval(existing.RescanIntervalS)
	if !seen && externalDeviceID != "" {
		existing.Devices = append(existing.Devices, stFolderDevice{DeviceID: externalDeviceID})
	}

	return s.sendJSON(ctx, http.MethodPut, "/rest/config/folders/"+url.PathEscape(folderID), existing)
}

// UnshareFolder removes externalDeviceID from a folder's device list without affecting other devices.
func (s *Syncthing) UnshareFolder(ctx context.Context, folderID, externalDeviceID string) error {
	if strings.TrimSpace(folderID) == "" || strings.TrimSpace(externalDeviceID) == "" {
		return nil
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	var existing stFolder
	err := s.getJSON(ctx, "/rest/config/folders/"+url.PathEscape(folderID), &existing)
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}

	filtered := make([]stFolderDevice, 0, len(existing.Devices))
	removed := false
	for _, d := range existing.Devices {
		if d.DeviceID == externalDeviceID {
			removed = true
			continue
		}
		filtered = append(filtered, d)
	}
	if !removed {
		return nil
	}
	existing.Devices = filtered

	return s.sendJSON(ctx, http.MethodPut, "/rest/config/folders/"+url.PathEscape(folderID), existing)
}

// SyncFolder reconciles a folder's exact path, direction, paused=false state, and remote device set.
// If the existing Syncthing folder already matches, no PUT is issued so the filesystem watcher is not restarted.
func (s *Syncthing) SyncFolder(ctx context.Context, folderID, diskPath string, externalDeviceIDs []string, sendReceive bool) error {
	if strings.TrimSpace(folderID) == "" {
		return nil
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	var existing stFolder
	err := s.getJSON(ctx, "/rest/config/folders/"+url.PathEscape(folderID), &existing)
	if err != nil && !isNotFound(err) {
		return err
	}
	hadExisting := err == nil
	if !hadExisting {
		existing = newDefaultFolder(folderID, diskPath)
	}

	// Syncthing includes the local server's own device ID in every folder's device list.
	// Ignore it when comparing desired remote devices so unchanged folders do not trigger rewrites.
	myID, _ := s.DeviceID(ctx)

	desiredSet := make(map[string]struct{}, len(externalDeviceIDs))
	desiredList := make([]string, 0, len(externalDeviceIDs))
	for _, raw := range externalDeviceIDs {
		id := strings.TrimSpace(raw)
		if id == "" || id == myID {
			continue
		}
		if _, dup := desiredSet[id]; dup {
			continue
		}
		desiredSet[id] = struct{}{}
		desiredList = append(desiredList, id)
	}
	sort.Strings(desiredList)

	wantType := folderDirection(sendReceive)
	wantPath := existing.Path
	if diskPath != "" {
		wantPath = diskPath
	}

	hasMyID := false
	existingRemote := make(map[string]struct{}, len(existing.Devices))
	for _, d := range existing.Devices {
		if d.DeviceID == "" {
			continue
		}
		if myID != "" && d.DeviceID == myID {
			hasMyID = true
			continue
		}
		existingRemote[d.DeviceID] = struct{}{}
	}

	devicesMatch := len(existingRemote) == len(desiredSet)
	if devicesMatch {
		for id := range desiredSet {
			if _, ok := existingRemote[id]; !ok {
				devicesMatch = false
				break
			}
		}
	}

	if hadExisting &&
		existing.Type == wantType &&
		existing.Path == wantPath &&
		!existing.Paused &&
		devicesMatch &&
		existing.FSWatcherEnabled &&
		existing.FSWatcherDelayS > 0 &&
		existing.RescanIntervalS == rescanInterval(existing.RescanIntervalS) {
		return nil
	}

	existing.Type = wantType
	existing.Path = wantPath
	existing.Paused = false
	existing.FSWatcherEnabled = true
	existing.FSWatcherDelayS = 2
	existing.RescanIntervalS = rescanInterval(existing.RescanIntervalS)
	if existing.Versioning.Type == "" {
		existing.Versioning = defaultVersioning()
	}

	devices := make([]stFolderDevice, 0, len(desiredList)+1)
	if hasMyID {
		devices = append(devices, stFolderDevice{DeviceID: myID})
	}
	for _, id := range desiredList {
		devices = append(devices, stFolderDevice{DeviceID: id})
	}
	existing.Devices = devices

	return s.sendJSON(ctx, http.MethodPut, "/rest/config/folders/"+url.PathEscape(folderID), existing)
}

// ScanUnwatched asks Syncthing to look for changes in a folder it can't watch,
// for example because the system is out of file watches. Without it, changes
// there would wait for the hourly scan. It doesn't wait for the scan to finish.
func (s *Syncthing) ScanUnwatched(ctx context.Context, folderID string) error {
	folder := "?folder=" + url.QueryEscape(folderID)
	var body struct {
		State      string `json:"state"`
		WatchError string `json:"watchError"`
	}
	if err := s.getJSON(ctx, "/rest/db/status"+folder, &body); err != nil {
		if isNotFound(err) {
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

// RemoveFolder deletes a folder configuration from Syncthing without touching files on disk.
func (s *Syncthing) RemoveFolder(ctx context.Context, folderID string) error {
	if strings.TrimSpace(folderID) == "" {
		return nil
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	err := s.sendJSON(ctx, http.MethodDelete, "/rest/config/folders/"+url.PathEscape(folderID), nil)
	if isNotFound(err) {
		return nil
	}

	return err
}

// ListFolders returns all folder IDs currently configured in Syncthing.
func (s *Syncthing) ListFolders(ctx context.Context) ([]string, error) {
	var folders []stFolder
	if err := s.getJSON(ctx, "/rest/config/folders", &folders); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(folders))
	for _, f := range folders {
		if f.ID != "" {
			ids = append(ids, f.ID)
		}
	}

	return ids, nil
}

func (s *Syncthing) PauseFolder(ctx context.Context, folderID string, paused bool) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	return s.sendJSON(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(folderID), map[string]bool{
		"paused": paused,
	})
}

func newDefaultFolder(folderID, diskPath string) stFolder {
	return stFolder{
		ID:         folderID,
		Label:      folderID,
		Path:       diskPath,
		Type:       "sendreceive",
		Versioning: defaultVersioning(),
	}
}

func defaultVersioning() stVersioning {
	return stVersioning{
		Type:   "staggered",
		Params: map[string]string{"maxAge": "2592000"}, // 30 days default history
	}
}

func folderDirection(sendReceive bool) string {
	if sendReceive {
		return "sendreceive"
	}

	return "sendonly"
}

func (s *Syncthing) DeviceStatus(ctx context.Context, externalID string) (DeviceStatus, error) {
	var conns struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
			Paused    bool `json:"paused"`
		} `json:"connections"`
	}
	if err := s.getJSON(ctx, "/rest/system/connections", &conns); err != nil {
		return DeviceStatus{}, err
	}
	entry := conns.Connections[externalID]

	return DeviceStatus{
		DeviceID:  externalID,
		Connected: entry.Connected,
		Paused:    entry.Paused,
	}, nil
}

// Connection is how the server reaches one device right now.
type Connection struct {
	Connected bool
	// Relayed is true when the connection goes through a relay instead of directly.
	Relayed bool
}

// Connections returns how each device is connected, keyed by its engine ID.
func (s *Syncthing) Connections(ctx context.Context) (map[string]Connection, error) {
	var conns struct {
		Connections map[string]struct {
			Connected bool   `json:"connected"`
			Type      string `json:"type"`
		} `json:"connections"`
	}
	if err := s.getJSON(ctx, "/rest/system/connections", &conns); err != nil {
		return nil, err
	}
	out := make(map[string]Connection, len(conns.Connections))
	for id, c := range conns.Connections {
		out[id] = Connection{Connected: c.Connected, Relayed: c.Connected && strings.HasPrefix(c.Type, "relay")}
	}

	return out, nil
}

func (s *Syncthing) FolderStatus(ctx context.Context, folderID string) (FolderStatus, error) {
	var body struct {
		State      string `json:"state"`
		NeedBytes  int64  `json:"needBytes"`
		Errors     int    `json:"errors"`
		PullErrors int    `json:"pullErrors"`
		Sequence   int64  `json:"sequence"`
	}
	if err := s.getJSON(ctx, "/rest/db/status?folder="+url.QueryEscape(folderID), &body); err != nil {
		return FolderStatus{}, err
	}

	return FolderStatus{
		FolderID:  folderID,
		State:     body.State,
		NeedBytes: body.NeedBytes,
		Errors:    max(body.Errors, body.PullErrors),
		Sequence:  body.Sequence,
	}, nil
}

func (s *Syncthing) ListConflicts(ctx context.Context, folderID string) ([]string, error) {
	_ = ctx
	var folder stFolder
	if err := s.getJSON(ctx, "/rest/config/folders/"+url.PathEscape(folderID), &folder); err != nil {
		return nil, err
	}
	conflicts, err := storage.ListConflicts(folder.Path)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(conflicts))
	for _, c := range conflicts {
		paths = append(paths, c.ConflictPath)
	}

	return paths, nil
}

func (s *Syncthing) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, body)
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
		req.Header.Set("X-API-Key", key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return req, nil
}

type statusError struct {
	method string
	path   string
	status int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("syncthing %s %s returned %d", e.method, e.path, e.status)
}

func isNotFound(err error) bool {
	var se *statusError
	return errors.As(err, &se) && se.status == http.StatusNotFound
}

func (s *Syncthing) getJSON(ctx context.Context, path string, out any) error {
	req, err := s.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return &statusError{method: http.MethodGet, path: path, status: res.StatusCode}
	}

	return json.NewDecoder(res.Body).Decode(out)
}

func (s *Syncthing) sendJSON(ctx context.Context, method, path string, payload any) error {
	var body io.Reader
	if payload != nil {
		buf, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(buf)
	}

	req, err := s.newRequest(ctx, method, path, body)
	if err != nil {
		return err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		return &statusError{method: method, path: path, status: res.StatusCode}
	}

	return nil
}

func loadOrCreateAPIKey(homeDir string) (string, error) {
	keyPath := filepath.Join(homeDir, "api.key")
	if data, err := os.ReadFile(keyPath); err == nil {
		if k := strings.TrimSpace(string(data)); k != "" {
			return k, nil
		}
	}

	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	key := hex.EncodeToString(buf)
	if err := os.WriteFile(keyPath, []byte(key), 0o600); err != nil {
		return "", err
	}

	return key, nil
}
