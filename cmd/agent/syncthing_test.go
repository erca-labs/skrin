package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func readAgentStartPIDs(path string) []int {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var pids []int
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func waitAgentCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestLocalSyncthingLogFilterAndRedaction(t *testing.T) {
	const secret = "mac-agent-secret-key-12345"

	var out safeBuffer
	stdout := newSyncthingLogWriter(&out, secret, false)
	stderr := newSyncthingLogWriter(&out, secret, true)

	_, _ = stdout.Write([]byte("2026-04-01 12:00:00 INF Routine info\n"))
	_, _ = stdout.Write([]byte("2026-04-01 12:00:01 WRN Watch error --gui-apikey=" + secret + "\n"))
	_, _ = stderr.Write([]byte("ERROR: failed auth with key " + secret))
	stderr.Flush()

	got := out.String()
	if strings.Contains(got, secret) {
		t.Fatalf("secret leaked into agent syncthing logs:\n%s", got)
	}
	if strings.Contains(got, "Routine info") {
		t.Fatalf("INFO line should not be logged:\n%s", got)
	}
	if !strings.Contains(got, "[syncthing] 2026-04-01 12:00:01 WRN Watch error --gui-apikey=[REDACTED]") {
		t.Fatalf("expected redacted warning line:\n%s", got)
	}
	if !strings.Contains(got, "[syncthing] ERROR: failed auth with key [REDACTED]") {
		t.Fatalf("expected redacted stderr line:\n%s", got)
	}
}

func TestLocalSyncthingSupervisorRestartsAndStopsCleanly(t *testing.T) {
	const secretKey = "agent-secret-apikey-777"

	tmp := t.TempDir()
	startsFile := filepath.Join(tmp, "starts.log")
	stoppedDir := filepath.Join(tmp, "stopped")
	if err := os.MkdirAll(stoppedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	scriptPath := filepath.Join(tmp, "fake-syncthing.sh")
	script := "#!/bin/sh\nset -eu\n" +
		fmt.Sprintf("STARTS_FILE=%q\n", startsFile) +
		fmt.Sprintf("STOPPED_DIR=%q\n", stoppedDir) +
		`
count=$(($(cat "$STARTS_FILE" 2>/dev/null | wc -l) + 1))
# Before the start is reported, since the test may stop it right after that.
trap 'touch "$STOPPED_DIR/stopped-$count"; exit 0' INT TERM
echo "$$" >> "$STARTS_FILE"
echo "[AGENT] 2026/04/01 12:00:00 INFO: normal info run=$count"
echo "[AGENT] 2026/04/01 12:00:00 WARNING: agent warn run=$count args=$*"
echo "ERROR: agent stderr run=$count secret=` + secretKey + `" >&2
if [ "$count" -eq 1 ]; then
	exit 1
fi
while :; do
	sleep 0.05
done
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	var pingOK atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/system/ping" {
			if r.Header.Get("X-API-Key") != secretKey {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if !pingOK.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	var logs safeBuffer
	st := newLocalSyncthing(filepath.Join(tmp, "st-home"), srv.URL, secretKey)
	st.logOut = &syncWriter{w: &logs}
	st.initialBackoff = 20 * time.Millisecond
	st.maxBackoff = 80 * time.Millisecond
	st.healthyResetAfter = 60 * time.Millisecond
	st.startupTimeout = 5 * time.Second
	st.pingInterval = 10 * time.Millisecond
	st.stopGrace = 2 * time.Second

	var readyCount atomic.Int32
	st.StartSupervisor(t.Context(), scriptPath, func(context.Context) {
		readyCount.Add(1)
	})
	defer st.Stop()

	// Run 1 crashes immediately; supervisor restarts as run 2.
	waitAgentCondition(t, 5*time.Second, "run 2 start after crash", func() bool {
		return len(readAgentStartPIDs(startsFile)) >= 2
	})
	pingOK.Store(true)
	waitAgentCondition(t, 5*time.Second, "first onReady", func() bool {
		return readyCount.Load() >= 1
	})

	// Kill healthy run 2 and confirm supervisor restarts as run 3.
	time.Sleep(80 * time.Millisecond)
	pids := readAgentStartPIDs(startsFile)
	pingOK.Store(false)
	if err := syscall.Kill(pids[1], syscall.SIGKILL); err != nil {
		t.Fatalf("kill run 2: %v", err)
	}

	waitAgentCondition(t, 5*time.Second, "run 3 start after SIGKILL", func() bool {
		return len(readAgentStartPIDs(startsFile)) >= 3
	})
	pingOK.Store(true)
	waitAgentCondition(t, 5*time.Second, "second onReady", func() bool {
		return readyCount.Load() >= 2
	})

	// Clean stop terminates run 3 with SIGINT and starts no run 4.
	st.Stop()
	if _, err := os.Stat(filepath.Join(stoppedDir, "stopped-3")); err != nil {
		t.Fatalf("expected run 3 to exit cleanly on SIGINT: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := len(readAgentStartPIDs(startsFile)); got != 3 {
		t.Fatalf("expected exactly 3 launches, got %d", got)
	}

	logText := logs.String()
	if strings.Contains(logText, secretKey) {
		t.Fatalf("API key leaked into logs:\n%s", logText)
	}
	if strings.Contains(logText, "normal info run=") {
		t.Fatalf("INFO line leaked into logs:\n%s", logText)
	}
	for _, want := range []string{
		"[syncthing] [AGENT] 2026/04/01 12:00:00 WARNING: agent warn run=1",
		"--gui-apikey=[REDACTED]",
		"[syncthing] ERROR: agent stderr run=1 secret=[REDACTED]",
		"[syncthing] syncthing exited unexpectedly",
		"[syncthing] restarting syncthing (attempt 2)",
		"[syncthing] restarting syncthing (attempt 3)",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("expected log output to contain %q:\n%s", want, logText)
		}
	}
}

func TestLocalSyncthingEnsureOptionsAndEnsureDeviceIdempotency(t *testing.T) {
	options := map[string]any{
		"localAnnounceEnabled":  false,
		"globalAnnounceEnabled": true,
		"relaysEnabled":         true,
		"natEnabled":            true,
		"urAccepted":            0,
		"startBrowser":          false,
	}
	devices := map[string]map[string]any{
		"SRV-EXISTING": {
			"deviceID":    "SRV-EXISTING",
			"name":        "Skrin Server",
			"addresses":   []string{"dynamic"},
			"compression": "metadata",
			"introducer":  false,
		},
	}
	optionPatches := 0
	devicePuts := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			_ = json.NewEncoder(w).Encode(options)
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/config/options":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode options PATCH: %v", err)
			}
			for k, v := range body {
				options[k] = v
			}
			optionPatches++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			d, ok := devices[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(d)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode device PUT: %v", err)
			}
			devices[id] = body
			devicePuts++
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := newLocalSyncthing(t.TempDir(), srv.URL, "secret")

	// 1. EnsureOptions converges stock Syncthing options in 1 PATCH, then emits 0 writes.
	if err := st.EnsureOptions(t.Context(), syncNetworkOptions{}); err != nil {
		t.Fatal(err)
	}
	if optionPatches != 1 {
		t.Fatalf("expected 1 options PATCH, got %d", optionPatches)
	}
	if options["localAnnounceEnabled"] != true ||
		options["globalAnnounceEnabled"] != false ||
		options["relaysEnabled"] != false ||
		options["natEnabled"] != false ||
		options["urAccepted"] != float64(-1) {
		t.Fatalf("unexpected agent options: %#v", options)
	}
	if err := st.EnsureOptions(t.Context(), syncNetworkOptions{}); err != nil {
		t.Fatal(err)
	}
	if optionPatches != 1 {
		t.Fatalf("expected 0 extra options PATCHes when matching, got %d", optionPatches)
	}

	// Server opt-in updates local agent options once, then stays stable.
	if err := st.EnsureOptions(t.Context(), syncNetworkOptions{Relays: true}); err != nil {
		t.Fatal(err)
	}
	if optionPatches != 2 || options["relaysEnabled"] != true {
		t.Fatalf("expected relaysEnabled=true after opt-in PATCH, patches=%d options=%#v", optionPatches, options)
	}
	if err := st.EnsureOptions(t.Context(), syncNetworkOptions{Relays: true}); err != nil {
		t.Fatal(err)
	}
	if optionPatches != 2 {
		t.Fatalf("expected 0 extra PATCHes after opt-in converged, got %d", optionPatches)
	}

	// 2. EnsureDevice heals an existing dynamic-only install to direct LAN addresses, preserving extra fields.
	lanAddrs := []string{"tcp://skrin.local:22000", "quic://skrin.local:22000", "dynamic"}
	if err := st.EnsureDevice(t.Context(), "SRV-EXISTING", "Skrin Server", lanAddrs); err != nil {
		t.Fatal(err)
	}
	if devicePuts != 1 {
		t.Fatalf("expected 1 PUT to heal existing device addresses, got %d", devicePuts)
	}
	if got := extractStringSlice(devices["SRV-EXISTING"]["addresses"]); !slices.Equal(got, lanAddrs) {
		t.Fatalf("addresses = %v, want %v", got, lanAddrs)
	}
	if devices["SRV-EXISTING"]["introducer"] != false {
		t.Fatalf("expected extra Syncthing device field preserved, got %#v", devices["SRV-EXISTING"])
	}

	// Repeated EnsureDevice with unchanged addresses produces 0 PUTs.
	for range 3 {
		if err := st.EnsureDevice(t.Context(), "SRV-EXISTING", "Skrin Server", lanAddrs); err != nil {
			t.Fatal(err)
		}
	}
	if devicePuts != 1 {
		t.Fatalf("expected 0 extra device PUTs when unchanged, got %d", devicePuts)
	}

	// Changing to Tailscale addresses updates cleanly in 1 PUT, then 0 PUTs.
	tsAddrs := []string{"tcp://skrin.tail1234.ts.net:22000", "quic://skrin.tail1234.ts.net:22000", "dynamic"}
	if err := st.EnsureDevice(t.Context(), "SRV-EXISTING", "Skrin Server", tsAddrs); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureDevice(t.Context(), "SRV-EXISTING", "Skrin Server", tsAddrs); err != nil {
		t.Fatal(err)
	}
	if devicePuts != 2 {
		t.Fatalf("expected 1 PUT for Tailscale address update (total 2), got %d", devicePuts)
	}
	if got := extractStringSlice(devices["SRV-EXISTING"]["addresses"]); !slices.Equal(got, tsAddrs) {
		t.Fatalf("updated addresses = %v, want %v", got, tsAddrs)
	}

	// Missing device (404) is created in 1 PUT.
	if err := st.EnsureDevice(t.Context(), "SRV-NEW", "Skrin Server", tsAddrs); err != nil {
		t.Fatal(err)
	}
	if devicePuts != 3 {
		t.Fatalf("expected 1 PUT for new device (total 3), got %d", devicePuts)
	}
}

func TestResolveServerAddressesFallback(t *testing.T) {
	if got := resolveServerAddresses(
		[]string{"tcp://custom.ts.net:22000", "quic://custom.ts.net:22000", "dynamic"},
		"http://other.local:8080",
	); !slices.Equal(got, []string{"tcp://custom.ts.net:22000", "quic://custom.ts.net:22000", "dynamic"}) {
		t.Fatalf("expected advertised addresses preferred, got %v", got)
	}

	if got := resolveServerAddresses(nil, "https://skrin.tail1234.ts.net:8443"); !slices.Equal(
		got,
		[]string{"tcp://skrin.tail1234.ts.net:22000", "quic://skrin.tail1234.ts.net:22000", "dynamic"},
	) {
		t.Fatalf("unexpected hostname fallback addresses: %v", got)
	}

	if got := resolveServerAddresses(nil, "http://[fd7a:115c:a1e0::5]:8080"); !slices.Equal(
		got,
		[]string{"tcp://[fd7a:115c:a1e0::5]:22000", "quic://[fd7a:115c:a1e0::5]:22000", "dynamic"},
	) {
		t.Fatalf("unexpected IPv6 fallback addresses: %v", got)
	}

	if got := resolveServerAddresses(nil, ""); !slices.Equal(got, []string{"dynamic"}) {
		t.Fatalf("expected dynamic fallback on empty server URL, got %v", got)
	}
}

// A Mac paired before the hourly scan moves to it by itself, once, and stays
// paused when it was. After that the folder isn't written again.
func TestEnsureFolderRescansHourlyAndMovesOldFoldersToIt(t *testing.T) {
	for name, tc := range map[string]struct {
		interval, want, puts int
	}{
		"new or unset":              {0, 3600, 1},
		"set by an earlier version": {60, 3600, 1},
		"already hourly":            {3600, 3600, 0},
		"someone's own choice":      {900, 900, 0},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			folder := map[string]any{
				"id": "skrin-1", "path": dir, "type": "sendreceive", "paused": true,
				"fsWatcherEnabled": true, "fsWatcherDelayS": 2, "rescanIntervalS": tc.interval,
				"devices": []map[string]string{{"deviceID": "MAC-1"}, {"deviceID": "SRV-1"}},
			}
			puts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					puts++
					folder = map[string]any{}
					_ = json.NewDecoder(r.Body).Decode(&folder)
					return
				}
				_ = json.NewEncoder(w).Encode(folder)
			}))
			defer srv.Close()
			st := newLocalSyncthing(t.TempDir(), srv.URL, "k")

			for range 2 {
				if err := st.EnsureFolder(t.Context(), "skrin-1", "My files", dir, "SRV-1", "editor", false); err != nil {
					t.Fatal(err)
				}
			}
			if got := fmt.Sprint(folder["rescanIntervalS"]); got != strconv.Itoa(tc.want) || puts != tc.puts {
				t.Fatalf("interval = %s after %d writes, want %d after %d", got, puts, tc.want, tc.puts)
			}
			if folder["paused"] != true {
				t.Fatal("a paused folder started syncing")
			}
		})
	}
}

func TestScanUnwatchedScansOnlyFoldersThatCannotBeWatched(t *testing.T) {
	status, body := http.StatusOK, ""
	var scans atomic.Int32
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("folder") != "skrin-1" {
			t.Errorf("folder = %q", r.URL.Query().Get("folder"))
		}
		if r.Method == http.MethodPost && r.URL.Path == "/rest/db/scan" {
			scans.Add(1)
			<-hang // a scan of a large folder takes minutes
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	defer close(hang)
	st := newLocalSyncthing(t.TempDir(), srv.URL, "k")

	for _, quiet := range []struct {
		status int
		body   string
	}{
		{http.StatusOK, `{"state":"idle","watchError":""}`},
		{http.StatusOK, `{"state":"scanning","watchError":"not supported"}`},
		{http.StatusOK, `{"state":"","watchError":"not supported"}`}, // paused
		{http.StatusNotFound, `no such folder`},
	} {
		status, body = quiet.status, quiet.body
		if err := st.ScanUnwatched(t.Context(), "skrin-1"); err != nil || scans.Load() != 0 {
			t.Fatalf("%s: err = %v, scans = %d", quiet.body, err, scans.Load())
		}
	}

	status, body = http.StatusOK, `{"state":"idle","watchError":"not supported"}`
	if err := st.ScanUnwatched(t.Context(), "skrin-1"); err != nil {
		t.Fatalf("a long scan is no error: %v", err)
	}
	if scans.Load() != 1 {
		t.Fatalf("scans = %d, want 1", scans.Load())
	}
}
