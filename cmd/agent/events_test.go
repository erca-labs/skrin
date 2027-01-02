package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestServerEventWatcherPushesFolderChangesImmediately(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	var stMu sync.Mutex
	stFolders := map[string]map[string]any{}
	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stMu.Lock()
		defer stMu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"MAC-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			_, _ = w.Write([]byte(`{"localAnnounceEnabled":true,"globalAnnounceEnabled":false,"relaysEnabled":false,"natEnabled":false,"urAccepted":-1}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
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
			delete(stFolders, id)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	var srvMu sync.Mutex
	remoteFolders := []folderMapping{
		{ID: 1, Name: "My files", Kind: "personal", Role: "editor", FolderID: "skrin-1"},
	}
	pushCh := make(chan string, 8)

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/agent/status":
			srvMu.Lock()
			list := append([]folderMapping(nil), remoteFolders...)
			srvMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"server_device_id": "SRV-1",
				"folders":          list,
			})
		case "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		case "/api/agent/events":
			flusher := w.(http.Flusher)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
			flusher.Flush()
			for {
				select {
				case <-r.Context().Done():
					return
				case ev := <-pushCh:
					_, _ = fmt.Fprintf(w, "event: %s\ndata: {}\n\n", ev)
					flusher.Flush()
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	syncDir := filepath.Join(t.TempDir(), "Skrin")
	mappedPath := filepath.Join(syncDir, "My files")
	if err := os.MkdirAll(mappedPath, 0o750); err != nil {
		t.Fatal(err)
	}
	precious := filepath.Join(mappedPath, "keep.txt")
	if err := os.WriteFile(precious, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := newLocalSyncthing(t.TempDir(), stSrv.URL, "key")
	a := newAgent(agentConfig{
		Server:      skrinSrv.URL,
		DeviceToken: "tok-1",
		SyncDir:     syncDir,
		Folders: []folderMapping{
			{ID: 1, Name: "My files", Kind: "personal", Role: "editor", FolderID: "skrin-1", Path: mappedPath},
		},
	}, st)
	if err := a.check(t.Context()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reconcileNow := make(chan struct{}, 1)
	trigger := func() {
		select {
		case reconcileNow <- struct{}{}:
		default:
		}
	}

	watcher := newServerEventWatcher(a.credentials)
	watcher.initialBackoff = 10 * time.Millisecond
	watcher.maxBackoff = 50 * time.Millisecond
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		watcher.Run(ctx, trigger)
	}()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		// Huge fallback intervals so only SSE pushes can trigger checks.
		runReconcileLoop(ctx, reconcileNow, watcher.Connected, time.Hour, time.Hour, func() bool {
			err, ok := a.runCheck(ctx)
			return err == nil && ok
		})
	}()

	waitFor(t, 2*time.Second, "SSE stream connected", watcher.Connected)

	// 1. Newly shared folder appears immediately.
	srvMu.Lock()
	remoteFolders = append(remoteFolders, folderMapping{
		ID: 2, Name: "Familjen", Kind: "shared", Role: "editor", FolderID: "skrin-2",
	})
	srvMu.Unlock()
	pushCh <- "folders-changed"

	waitFor(t, 2*time.Second, "shared folder synced to agent", func() bool {
		for _, f := range a.folders() {
			if f.ID == 2 && f.Name == "Familjen" {
				return true
			}
		}
		return false
	})

	// 2. Renamed folder and role change update immediately in agent config, popover state, and Syncthing.
	srvMu.Lock()
	remoteFolders[0].Name = "Personal Docs"
	remoteFolders[0].Role = "viewer"
	srvMu.Unlock()
	pushCh <- "folders-changed"

	waitFor(t, 2*time.Second, "renamed folder reflected in agent", func() bool {
		for _, f := range a.folders() {
			if f.ID == 1 && f.Name == "Personal Docs" && f.Role == "viewer" {
				return true
			}
		}
		return false
	})
	stMu.Lock()
	gotType := stFolders["skrin-1"]["type"]
	stMu.Unlock()
	if gotType != "receiveonly" {
		t.Fatalf("Syncthing folder type = %v, want receiveonly", gotType)
	}
	snapFolders, _ := a.state.snapshot()["folders"].([]folderStatus)
	if len(snapFolders) != 2 || snapFolders[0].Name != "Personal Docs" {
		t.Fatalf("popover snapshot folders = %+v, want Personal Docs", snapFolders)
	}

	// 3. Removed folder is dropped from agent and Syncthing while preserving local files.
	srvMu.Lock()
	remoteFolders = remoteFolders[1:]
	srvMu.Unlock()
	pushCh <- "folders-changed"

	waitFor(t, 2*time.Second, "removed folder dropped from agent", func() bool {
		return len(a.folders()) == 1 && a.folders()[0].ID == 2
	})
	stMu.Lock()
	_, stillSynced := stFolders["skrin-1"]
	stMu.Unlock()
	if stillSynced {
		t.Fatal("expected skrin-1 removed from Syncthing")
	}
	if data, err := os.ReadFile(precious); err != nil || string(data) != "precious" {
		t.Fatalf("local file lost on folder removal: %q err=%v", string(data), err)
	}

	cancel()
	<-watcherDone
	<-loopDone
}

func TestServerEventWatcherReconnectCatchesUpWithoutMissingChanges(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	var mu sync.Mutex
	remoteFolders := []folderMapping{
		{ID: 1, Name: "Initial", Kind: "personal", Role: "editor", FolderID: "skrin-1"},
	}
	dropFirst := make(chan struct{})
	var connections atomic.Int32

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/status":
			mu.Lock()
			list := append([]folderMapping(nil), remoteFolders...)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"folders": list})
		case "/api/agent/heartbeat":
			w.WriteHeader(http.StatusNoContent)
		case "/api/agent/events":
			n := connections.Add(1)
			flusher := w.(http.Flusher)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
			flusher.Flush()
			if n == 1 {
				// Simulate a temporary disconnect / server restart.
				select {
				case <-dropFirst:
				case <-r.Context().Done():
				}
				return
			}
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer skrinSrv.Close()

	a := newAgent(agentConfig{Server: skrinSrv.URL, DeviceToken: "tok"}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reconcileNow := make(chan struct{}, 1)
	watcher := newServerEventWatcher(a.credentials)
	watcher.initialBackoff = 15 * time.Millisecond
	watcher.maxBackoff = 60 * time.Millisecond
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		watcher.Run(ctx, func() {
			select {
			case reconcileNow <- struct{}{}:
			default:
			}
		})
	}()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runReconcileLoop(ctx, reconcileNow, watcher.Connected, time.Hour, time.Hour, func() bool {
			err, ok := a.runCheck(ctx)
			return err == nil && ok
		})
	}()

	waitFor(t, 2*time.Second, "initial folder loaded", func() bool {
		return len(a.folders()) == 1 && a.folders()[0].Name == "Initial"
	})

	// Make a folder change while dropping the SSE connection (no push event is sent!).
	mu.Lock()
	remoteFolders = []folderMapping{
		{ID: 1, Name: "Initial", Kind: "personal", Role: "editor", FolderID: "skrin-1"},
		{ID: 2, Name: "Added While Offline", Kind: "shared", Role: "viewer", FolderID: "skrin-2"},
	}
	mu.Unlock()
	close(dropFirst)

	// Reconnecting receives "connected" and catches up automatically.
	waitFor(t, 2*time.Second, "reconnected and caught up", func() bool {
		if connections.Load() < 2 {
			return false
		}
		for _, f := range a.folders() {
			if f.ID == 2 && f.Name == "Added While Offline" {
				return true
			}
		}
		return false
	})

	cancel()
	<-watcherDone
	<-loopDone
}

func TestServerEventWatcherBackoffAndHealthyReset(t *testing.T) {
	var mu sync.Mutex
	var attempts []time.Time
	var closedAt time.Time
	var mode atomic.Int32 // 0 = fail 503, 1 = healthy stream then close

	releaseHealthy := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts = append(attempts, time.Now())
		n := len(attempts)
		mu.Unlock()

		if mode.Load() == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if n == 4 {
			flusher := w.(http.Flusher)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
			flusher.Flush()
			select {
			case <-releaseHealthy:
			case <-r.Context().Done():
			}
			mu.Lock()
			closedAt = time.Now()
			mu.Unlock()
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	watcher := newServerEventWatcher(func() (string, string) { return srv.URL, "tok" })
	watcher.initialBackoff = 20 * time.Millisecond
	watcher.maxBackoff = 200 * time.Millisecond
	watcher.healthyResetAfter = 40 * time.Millisecond

	done := make(chan struct{})
	go func() {
		defer close(done)
		watcher.Run(ctx, nil)
	}()

	// Wait for 3 failed attempts -> delays grow (~20ms, ~40ms, then ~80ms before #4;
	// after #3 backoff is 160ms unless reset by the healthy session on #4).
	waitFor(t, 2*time.Second, "3 failed attempts", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(attempts) >= 3
	})
	mode.Store(1)

	// Wait for attempt #4 to connect and stay healthy past healthyResetAfter.
	waitFor(t, 2*time.Second, "attempt 4 connected", watcher.Connected)
	time.Sleep(55 * time.Millisecond)
	close(releaseHealthy)

	// After a healthy stream drops, backoff resets to initialBackoff (~20ms, not 160ms).
	waitFor(t, 2*time.Second, "attempt 5 after reset", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(attempts) >= 5
	})

	cancel()
	<-done

	mu.Lock()
	defer mu.Unlock()
	gap1 := attempts[1].Sub(attempts[0])
	gap2 := attempts[2].Sub(attempts[1])
	if gap2 < gap1 {
		t.Fatalf("expected growing backoff: gap1=%s gap2=%s", gap1, gap2)
	}
	delayAfterHealthy := attempts[4].Sub(closedAt)
	if delayAfterHealthy < watcher.initialBackoff/2 || delayAfterHealthy >= 100*time.Millisecond {
		t.Fatalf("delay after healthy session = %s, want near initialBackoff (%s) and well under un-reset backoff (160ms)", delayAfterHealthy, watcher.initialBackoff)
	}
}

func TestServerEventWatcherDoesNotHangOnStalledRejectedBody(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		switch attempts.Add(1) {
		case 1:
			// Proxy sends 503 headers and stalls the body indefinitely.
			w.WriteHeader(http.StatusServiceUnavailable)
			flusher.Flush()
			<-r.Context().Done()
		case 2:
			// Proxy sends 200 HTML headers and stalls the body indefinitely.
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			flusher.Flush()
			<-r.Context().Done()
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
			flusher.Flush()
			<-r.Context().Done()
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	watcher := newServerEventWatcher(func() (string, string) { return srv.URL, "tok" })
	watcher.initialBackoff = 10 * time.Millisecond
	watcher.maxBackoff = 40 * time.Millisecond
	watcher.idleTimeout = 2 * time.Second

	done := make(chan struct{})
	go func() {
		defer close(done)
		watcher.Run(ctx, nil)
	}()

	// Must reject both stalled bodies immediately and connect on attempt 3 well before idleTimeout.
	waitFor(t, 500*time.Millisecond, "connected after stalled rejected bodies", func() bool {
		return attempts.Load() >= 3 && watcher.Connected()
	})

	cancel()
	<-done
}

func TestServerEventWatcherIdleDisconnectAndKeepAliveWithoutLeaks(t *testing.T) {
	var connections atomic.Int32
	var activeHandlers atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		activeHandlers.Add(1)
		defer activeHandlers.Add(-1)

		n := connections.Add(1)
		flusher := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
		flusher.Flush()

		if n == 1 {
			// Connection 1: send keepalive comments to verify it stays alive past idleTimeout.
			ticker := time.NewTicker(15 * time.Millisecond)
			defer ticker.Stop()
			for range 5 {
				select {
				case <-r.Context().Done():
					return
				case <-ticker.C:
					_, _ = fmt.Fprint(w, ":\n\n")
					flusher.Flush()
				}
			}
			// Now simulate a silent proxy blackhole: stop writing and wait until client drops.
			<-r.Context().Done()
			return
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	baseGoroutines := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	watcher := newServerEventWatcher(func() (string, string) { return srv.URL, "tok" })
	watcher.initialBackoff = 10 * time.Millisecond
	watcher.maxBackoff = 40 * time.Millisecond
	watcher.idleTimeout = 45 * time.Millisecond

	done := make(chan struct{})
	go func() {
		defer close(done)
		watcher.Run(ctx, nil)
	}()

	waitFor(t, 2*time.Second, "initial connection", func() bool { return connections.Load() == 1 && watcher.Connected() })

	// While keepalives are arriving (~75ms > 45ms idleTimeout), it must NOT reconnect yet.
	time.Sleep(60 * time.Millisecond)
	if got := connections.Load(); got != 1 {
		t.Fatalf("connections during keepalive = %d, want 1", got)
	}

	// Once keepalives stop, idleTimeout cuts the silent connection and reconnects.
	waitFor(t, 2*time.Second, "idle timeout reconnect", func() bool { return connections.Load() >= 2 && watcher.Connected() })

	cancel()
	<-done

	waitFor(t, 2*time.Second, "all server handlers exited", func() bool { return activeHandlers.Load() == 0 })

	// Verify goroutine count settles back near baseline (no leaked timers/readers).
	waitFor(t, 2*time.Second, "goroutines settled", func() bool {
		return runtime.NumGoroutine() <= baseGoroutines+4
	})
}

func TestReconcileLoopFallbackAndConnectedIntervals(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reconcileNow := make(chan struct{}, 1)
	var connected atomic.Bool
	var failNext atomic.Bool
	var runs atomic.Int32
	reconciled := make(chan int32, 32)
	switchedToConnected := make(chan struct{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		runReconcileLoop(ctx, reconcileNow, connected.Load, 25*time.Millisecond, 160*time.Millisecond, func() bool {
			n := runs.Add(1)
			// Transition to connected inside the 2nd disconnected fallback check so
			// no 3rd disconnected tick can race with the push-trigger phase.
			if n == 2 {
				connected.Store(true)
				close(switchedToConnected)
			}
			ok := !failNext.CompareAndSwap(true, false)
			reconciled <- n
			return ok
		})
	}()

	// Phase 1: while disconnected, fallback ticks run every ~25ms.
	select {
	case <-switchedToConnected:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for 2 disconnected fallback checks")
	}
	<-reconciled // run 1
	<-reconciled // run 2

	// Phase 2: connected push trigger runs immediately, and quiet periods wait for connectedEvery (~160ms).
	reconcileNow <- struct{}{}
	var afterPush int32
	select {
	case afterPush = <-reconciled:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for pushed reconciliation")
	}
	pushFinished := time.Now()

	select {
	case extra := <-reconciled:
		t.Fatalf("unexpected fallback check %d during connected quiet period (after push %d)", extra, afterPush)
	case <-time.After(80 * time.Millisecond):
	}

	// Phase 3: after connectedEvery (~160ms) elapses, safety-net check runs.
	// Make that check fail to verify Phase 4 retries on disconnectedEvery (~25ms).
	failNext.Store(true)
	select {
	case <-reconciled:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for connected safety-net check")
	}
	failedAt := time.Now()
	if elapsed := failedAt.Sub(pushFinished); elapsed < 120*time.Millisecond {
		t.Fatalf("connected safety-net check ran too early: %s", elapsed)
	}

	// Phase 4: after a failed check while connected, retry happens on disconnectedEvery (~25ms),
	// not connectedEvery (~160ms).
	select {
	case <-reconciled:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("failed check while connected did not retry on the shorter interval")
	}

	cancel()
	<-done
}

func TestRunCheckSignalsRetryOnSyncthingApplicationFailures(t *testing.T) {
	cases := []struct {
		name     string
		failPath string
		method   string
	}{
		{name: "EnsureFolder", failPath: "/rest/config/folders/skrin-1", method: http.MethodPut},
		{name: "RemoveFolder", failPath: "/rest/config/folders/skrin-old", method: http.MethodDelete},
		{name: "EnsureDevice", failPath: "/rest/config/devices/SRV-1", method: http.MethodPut},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("HOME", t.TempDir())

			var failOnce atomic.Bool
			failOnce.Store(true)
			var applied atomic.Bool

			stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == tc.method && r.URL.Path == tc.failPath {
					if failOnce.CompareAndSwap(true, false) {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					applied.Store(true)
					w.WriteHeader(http.StatusOK)
					return
				}
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
					_, _ = w.Write([]byte(`{"ping":"pong"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
					_, _ = w.Write([]byte(`{"myID":"MAC-1"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
					_, _ = w.Write([]byte(`{"localAnnounceEnabled":true,"globalAnnounceEnabled":false,"relaysEnabled":false,"natEnabled":false,"urAccepted":-1}`))
				case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
					if tc.name == "RemoveFolder" && !applied.Load() {
						_, _ = w.Write([]byte(`[{"id":"skrin-old"}]`))
					} else {
						_, _ = w.Write([]byte(`[]`))
					}
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/"):
					w.WriteHeader(http.StatusNotFound)
				case r.Method == http.MethodPut || r.Method == http.MethodDelete:
					w.WriteHeader(http.StatusOK)
				case r.URL.Path == "/rest/db/status":
					_, _ = w.Write([]byte(`{"state":"idle"}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer stSrv.Close()

			skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/agent/status":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"server_device_id": "SRV-1",
						"folders": []folderMapping{
							{ID: 1, Name: "Docs", Kind: "personal", Role: "editor", FolderID: "skrin-1"},
						},
					})
				default:
					w.WriteHeader(http.StatusNoContent)
				}
			}))
			defer skrinSrv.Close()

			mapped := filepath.Join(t.TempDir(), "Docs")
			a := newAgent(agentConfig{
				Server:         skrinSrv.URL,
				DeviceToken:    "tok",
				ServerDeviceID: "SRV-1",
				Folders: []folderMapping{
					{ID: 1, Name: "Docs", Kind: "personal", Role: "editor", FolderID: "skrin-1", Path: mapped},
				},
			}, newLocalSyncthing(t.TempDir(), stSrv.URL, "key"))

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			reconcileNow := make(chan struct{}, 1)
			reconcileNow <- struct{}{}

			done := make(chan struct{})
			go func() {
				defer close(done)
				// Stream is healthy/connected, connectedEvery is huge, disconnectedEvery is 25ms.
				// A Syncthing apply failure must trigger the 25ms retry and succeed on attempt 2.
				runReconcileLoop(ctx, reconcileNow, func() bool { return true }, 25*time.Millisecond, time.Hour, func() bool {
					err, ok := a.runCheck(ctx)
					return err == nil && ok
				})
			}()

			waitFor(t, 500*time.Millisecond, "shorter-interval retry applied "+tc.name, applied.Load)
			cancel()
			<-done
		})
	}
}

// Verify that a pushed SSE event triggering a slow check while the user creates
// or deletes a local folder preserves listChanges conflict protection.
func TestPushedEventPreservesConcurrentLocalFolderActions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	dir := t.TempDir()
	one := filepath.Join(dir, "one")
	added := filepath.Join(dir, "added")

	var mu sync.Mutex
	remote := []folderMapping{
		{ID: 1, Name: "One", Role: "editor", FolderID: "skrin-1"},
	}
	synced := map[string]string{"skrin-1": one}
	waiting := make(chan struct{})
	release := make(chan struct{})
	var statusCalls atomic.Int32
	pushCh := make(chan string, 4)

	skrinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/agent/events":
			flusher := w.(http.Flusher)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: connected\ndata: {}\n\n")
			flusher.Flush()
			for {
				select {
				case <-r.Context().Done():
					return
				case ev := <-pushCh:
					_, _ = fmt.Fprintf(w, "event: %s\ndata: {}\n\n", ev)
					flusher.Flush()
				}
			}
		case r.URL.Path == "/api/agent/status":
			mu.Lock()
			reply, _ := json.Marshal(map[string]any{"server_device_id": "SRV-1", "folders": remote})
			mu.Unlock()
			if statusCalls.Add(1) == 2 {
				// Hold the pushed check's status reply while createFolder runs.
				close(waiting)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			_, _ = w.Write(reply)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/folders":
			mu.Lock()
			f := folderMapping{ID: 3, Name: "Created", Role: "editor", FolderID: "skrin-3"}
			remote = append(remote, f)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(f)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer skrinSrv.Close()

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
		switch {
		case r.URL.Path == "/rest/system/ping":
		case r.URL.Path == "/rest/db/status":
			_, _ = w.Write([]byte(`{"state":"idle","watchError":""}`))
		case r.URL.Path == "/rest/config/folders":
			list := make([]map[string]string, 0, len(synced))
			for fid := range synced {
				list = append(list, map[string]string{"id": fid})
			}
			_ = json.NewEncoder(w).Encode(list)
		case id != r.URL.Path && r.Method == http.MethodPut:
			var f struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&f)
			synced[id] = f.Path
		case id != r.URL.Path && r.Method == http.MethodDelete:
			delete(synced, id)
		case r.Method == http.MethodPut:
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	a := newAgent(agentConfig{
		Server:         skrinSrv.URL,
		DeviceToken:    "tok",
		ServerDeviceID: "SRV-1",
		Folders: []folderMapping{
			{ID: 1, Name: "One", Role: "editor", FolderID: "skrin-1", Path: one},
		},
	}, newLocalSyncthing(t.TempDir(), stSrv.URL, "key"))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	reconcileNow := make(chan struct{}, 1)
	watcher := newServerEventWatcher(a.credentials)
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		watcher.Run(ctx, func() {
			select {
			case reconcileNow <- struct{}{}:
			default:
			}
		})
	}()

	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		runReconcileLoop(ctx, reconcileNow, watcher.Connected, time.Hour, time.Hour, func() bool {
			err, ok := a.runCheck(ctx)
			return err == nil && ok
		})
	}()

	// Wait for the initial "connected" check (status call #1) to finish.
	waitFor(t, 2*time.Second, "initial connected check", func() bool { return statusCalls.Load() >= 1 })

	// Push an event -> triggers status call #2 which pauses mid-flight with the stale folder list.
	pushCh <- "folders-changed"
	select {
	case <-waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for pushed status check")
	}

	// Concurrently create a local folder while the pushed check is mid-flight.
	if err := a.createFolder(ctx, "Created", "personal", added); err != nil {
		t.Fatal(err)
	}
	close(release)

	// Wait for the retry (status call #3 triggered by listChanges mismatch) to complete.
	waitFor(t, 2*time.Second, "listChanges retry completed", func() bool { return statusCalls.Load() >= 3 })

	var gotIDs []string
	for _, f := range a.folders() {
		gotIDs = append(gotIDs, strconv.FormatInt(f.ID, 10)+":"+f.Path)
	}
	if len(a.folders()) != 2 {
		t.Fatalf("folders = %v, want both folder 1 and newly created folder 3", gotIDs)
	}
	mu.Lock()
	gotAdded := synced["skrin-3"]
	mu.Unlock()
	if gotAdded != added {
		t.Fatalf("Syncthing skrin-3 path = %q, want %q", gotAdded, added)
	}

	cancel()
	<-watcherDone
	<-loopDone
}
