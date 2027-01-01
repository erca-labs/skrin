package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type threadSafeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *threadSafeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *threadSafeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSyncthingLogWriterFiltersAndRedacts(t *testing.T) {
	const secret = "skrin-super-secret-apikey-98765"

	var out threadSafeBuffer
	stdout := newSyncthingLogWriter(&out, secret, false)
	stderr := newSyncthingLogWriter(&out, secret, true)

	_, _ = stdout.Write([]byte("[ABCDE] 2026/04/01 12:00:00 INFO: Starting syncthing\n"))
	_, _ = stdout.Write([]byte("2026-04-01 12:00:00 INF Normal info line\n"))
	_, _ = stdout.Write([]byte("2026-04-01 12:00:00 DBG Verbose debug line\n"))
	_, _ = stdout.Write([]byte("unstructured stdout chatter\n"))
	_, _ = stdout.Write([]byte("[ABCDE] 2026/04/01 12:00:01 WARNING: slow disk with --gui-apikey=" + secret + "\n"))
	_, _ = stdout.Write([]byte("2026-04-01 12:00:02 WRN key leaked " + secret + " in warning\n"))
	// Partial write spanning two calls without newline until second write.
	_, _ = stdout.Write([]byte("2026-04-01 12:00:03 ERR partial "))
	_, _ = stdout.Write([]byte("STGUIAPIKEY=" + secret + " failure\n"))

	_, _ = stderr.Write([]byte("2026-04-01 12:00:04 INFO: stderr info should be dropped\n"))
	_, _ = stderr.Write([]byte("syncthing: error: failed with X-API-Key: " + secret + "\n"))
	_, _ = stderr.Write([]byte("panic: unexpected crash without newline"))
	stderr.Flush()

	got := out.String()
	for _, forbidden := range []string{
		secret,
		"Starting syncthing",
		"Normal info line",
		"Verbose debug line",
		"unstructured stdout chatter",
		"stderr info should be dropped",
	} {
		if strings.Contains(got, forbidden) {
			t.Errorf("log output unexpectedly contained %q:\n%s", forbidden, got)
		}
	}

	for _, want := range []string{
		"[syncthing] [ABCDE] 2026/04/01 12:00:01 WARNING: slow disk with --gui-apikey=[REDACTED]",
		"[syncthing] 2026-04-01 12:00:02 WRN key leaked [REDACTED] in warning",
		"[syncthing] 2026-04-01 12:00:03 ERR partial STGUIAPIKEY=[REDACTED] failure",
		"[syncthing] syncthing: error: failed with X-API-Key: [REDACTED]",
		"[syncthing] panic: unexpected crash without newline",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("log output missing %q:\n%s", want, got)
		}
	}
}

func writeFakeSyncthingScript(t *testing.T, dir, startsFile, stoppedDir, body string) string {
	t.Helper()
	scriptPath := filepath.Join(dir, "fake-syncthing.sh")
	content := "#!/bin/sh\nset -eu\n" +
		fmt.Sprintf("STARTS_FILE=%q\n", startsFile) +
		fmt.Sprintf("STOPPED_DIR=%q\n", stoppedDir) +
		body
	if err := os.WriteFile(scriptPath, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

func readStartPIDs(path string) []int {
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

func waitForCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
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

func TestSyncthingSupervisorRestartsOnExitRedactsLogsAndStopsCleanly(t *testing.T) {
	const secretKey = "top-secret-syncthing-api-key-42"

	tmp := t.TempDir()
	startsFile := filepath.Join(tmp, "starts.log")
	stoppedDir := filepath.Join(tmp, "stopped")
	if err := os.MkdirAll(stoppedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Start 1 crashes immediately; start 2+ stay alive until SIGINT (clean stop).
	script := writeFakeSyncthingScript(t, tmp, startsFile, stoppedDir, `
count=$(($(cat "$STARTS_FILE" 2>/dev/null | wc -l) + 1))
# Before the start is reported, since the test may stop it right after that.
trap 'touch "$STOPPED_DIR/stopped-$count"; exit 0' INT TERM
echo "$$" >> "$STARTS_FILE"
echo "[ABCDE] 2026/04/01 12:00:00 INFO: routine startup message run=$count"
echo "[ABCDE] 2026/04/01 12:00:00 WARNING: run=$count args=$*"
echo "ERROR: stderr diagnostic run=$count key=`+secretKey+`" >&2
if [ "$count" -eq 1 ]; then
	exit 1
fi
while :; do
	sleep 0.05
done
`)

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

	var logs threadSafeBuffer
	st := NewSyncthing(SyncthingConfig{
		BaseURL:           srv.URL,
		APIKey:            secretKey,
		Binary:            script,
		HomeDir:           filepath.Join(tmp, "st-home"),
		LogOutput:         &logs,
		InitialBackoff:    20 * time.Millisecond,
		MaxBackoff:        80 * time.Millisecond,
		HealthyResetAfter: 60 * time.Millisecond,
		StartupTimeout:    5 * time.Second,
		PingInterval:      10 * time.Millisecond,
		StopGrace:         2 * time.Second,
	})

	var readyCount atomic.Int32
	if err := st.StartSupervisor(t.Context(), func(context.Context) {
		readyCount.Add(1)
	}); err != nil {
		t.Fatal(err)
	}
	defer st.Stop()

	// Child 1 crashes immediately; supervisor restarts it as child 2.
	waitForCondition(t, 5*time.Second, "second launch after crash", func() bool {
		return len(readStartPIDs(startsFile)) >= 2
	})

	// Allow child 2 to pass readiness check and verify onReady fires.
	pingOK.Store(true)
	waitForCondition(t, 5*time.Second, "first onReady callback", func() bool {
		return readyCount.Load() >= 1
	})

	// Let child 2 stay healthy past HealthyResetAfter, then kill it unexpectedly.
	time.Sleep(80 * time.Millisecond)
	pids := readStartPIDs(startsFile)
	if len(pids) < 2 {
		t.Fatalf("expected at least 2 starts, got %v", pids)
	}
	pingOK.Store(false)
	if err := syscall.Kill(pids[1], syscall.SIGKILL); err != nil {
		t.Fatalf("kill child 2: %v", err)
	}

	// Supervisor should start child 3 automatically.
	waitForCondition(t, 5*time.Second, "third launch after SIGKILL", func() bool {
		return len(readStartPIDs(startsFile)) >= 3
	})
	pingOK.Store(true)
	waitForCondition(t, 5*time.Second, "second onReady callback after restart", func() bool {
		return readyCount.Load() >= 2
	})

	// Stop cleanly: child 3 should receive SIGINT and no child 4 should ever start.
	st.Stop()
	if _, err := os.Stat(filepath.Join(stoppedDir, "stopped-3")); err != nil {
		t.Fatalf("expected child 3 to stop cleanly on SIGINT: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := len(readStartPIDs(startsFile)); got != 3 {
		t.Fatalf("expected exactly 3 launches (no restart after Stop), got %d", got)
	}

	logText := logs.String()
	if strings.Contains(logText, secretKey) {
		t.Fatalf("API key leaked into logs:\n%s", logText)
	}
	if strings.Contains(logText, "routine startup message") {
		t.Fatalf("INFO line should not appear in logs:\n%s", logText)
	}
	for _, want := range []string{
		"[syncthing] [ABCDE] 2026/04/01 12:00:00 WARNING: run=1",
		"--gui-apikey=[REDACTED]",
		"[syncthing] ERROR: stderr diagnostic run=1 key=[REDACTED]",
		"[syncthing] syncthing exited unexpectedly",
		"[syncthing] restarting syncthing (attempt 2)",
		"[syncthing] syncthing is ready after restart (attempt 2)",
		"[syncthing] restarting syncthing (attempt 3)",
		"[syncthing] syncthing is ready after restart (attempt 3)",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("expected log output to contain %q:\n%s", want, logText)
		}
	}
	if got := strings.Count(logText, "restarting in 20ms"); got != 2 {
		t.Errorf("expected backoff reset back to initial 20ms after healthy period (count=%d):\n%s", got, logText)
	}
}

func TestSyncthingSupervisorExponentialBackoffCap(t *testing.T) {
	tmp := t.TempDir()
	startsFile := filepath.Join(tmp, "starts.log")
	script := writeFakeSyncthingScript(t, tmp, startsFile, tmp, `
echo "$$" >> "$STARTS_FILE"
exit 1
`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	var logs threadSafeBuffer
	st := NewSyncthing(SyncthingConfig{
		BaseURL:        srv.URL,
		APIKey:         "backoff-secret",
		Binary:         script,
		HomeDir:        filepath.Join(tmp, "st-home"),
		LogOutput:      &logs,
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     60 * time.Millisecond,
		PingInterval:   10 * time.Millisecond,
	})

	if err := st.StartSupervisor(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 5*time.Second, "4 rapid crash restarts", func() bool {
		return len(readStartPIDs(startsFile)) >= 4
	})
	st.Stop()

	logText := logs.String()
	for _, want := range []string{
		"restarting in 20ms",
		"restarting in 40ms",
		"restarting in 60ms",
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("expected exponential backoff %q in logs:\n%s", want, logText)
		}
	}
	if strings.Contains(logText, "restarting in 80ms") {
		t.Errorf("expected backoff capped at 60ms:\n%s", logText)
	}
}

func TestSyncthingEnsureRunningFailsFastOnEarlyExit(t *testing.T) {
	const secretKey = "ensure-running-secret-99"
	tmp := t.TempDir()
	startsFile := filepath.Join(tmp, "starts.log")
	script := writeFakeSyncthingScript(t, tmp, startsFile, tmp, `
echo "ERROR: startup boom with --gui-apikey=`+secretKey+`" >&2
exit 2
`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	var logs threadSafeBuffer
	st := NewSyncthing(SyncthingConfig{
		BaseURL:        srv.URL,
		APIKey:         secretKey,
		Binary:         script,
		HomeDir:        filepath.Join(tmp, "st-home"),
		LogOutput:      &logs,
		StartupTimeout: 5 * time.Second,
		PingInterval:   10 * time.Millisecond,
	})

	start := time.Now()
	err := st.EnsureRunning(t.Context())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected EnsureRunning to fail when child exits immediately")
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected EnsureRunning to fail fast on child exit, took %s", elapsed)
	}

	logText := logs.String()
	if strings.Contains(logText, secretKey) {
		t.Fatalf("API key leaked into logs:\n%s", logText)
	}
	if !strings.Contains(logText, "[syncthing] ERROR: startup boom with --gui-apikey=[REDACTED]") {
		t.Fatalf("expected redacted stderr error in logs:\n%s", logText)
	}
}
