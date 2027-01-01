package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startFakeSyncthing starts a stand-in for Syncthing and returns what it was
// given: the command line, which every account can read, and the environment.
func startFakeSyncthing(t *testing.T, st *localSyncthing) (args, env string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "syncthing")
	body := fmt.Sprintf("#!/bin/sh\necho \"$*\" > %[1]q/args\nenv > %[1]q/env\ntouch %[1]q/done\nexec sleep 30\n", dir)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	st.logOut = &syncWriter{}
	st.pingInterval = 10 * time.Millisecond
	st.StartSupervisor(t.Context(), script, nil)
	t.Cleanup(st.Stop)
	waitAgentCondition(t, 5*time.Second, "syncthing to start", func() bool {
		_, err := os.Stat(filepath.Join(dir, "done"))
		return err == nil
	})
	a, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	return string(a), string(e)
}

func TestSyncthingKeyStaysOutOfTheProcessList(t *testing.T) {
	const key = "agent-secret-apikey-777"
	args, env := startFakeSyncthing(t, newLocalSyncthing(t.TempDir(), "http://127.0.0.1:1", key))
	if strings.Contains(args, key) {
		t.Fatalf("the key is on the command line: %s", args)
	}
	if !strings.Contains(env, "STGUIAPIKEY="+key+"\n") {
		t.Fatal("Syncthing did not get the key in its environment")
	}
}

// Macs paired before the socket have the old open port in their settings.
func TestSyncthingIsOnlyReachableByItsOwnAccount(t *testing.T) {
	for name, saved := range map[string]string{
		"new install":      "",
		"existing install": "http://127.0.0.1:8385",
	} {
		t.Run(name, func(t *testing.T) {
			// t.TempDir is too long for a socket on a Mac.
			tmp, err := os.MkdirTemp("/tmp", "skrin")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.RemoveAll(tmp) }()
			home := filepath.Join(tmp, "Application Support")
			if err := os.Mkdir(home, 0o755); err != nil {
				t.Fatal(err)
			}
			st := newLocalSyncthing(home, saved, "k")
			st.oldURL = "http://127.0.0.1:1"
			args, _ := startFakeSyncthing(t, st)
			if strings.Contains(args, "127.0.0.1") || !strings.Contains(args, "--gui-address=unix://") {
				t.Fatalf("Syncthing was not told to use a socket: %s", args)
			}
			info, err := os.Stat(home)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o700 {
				t.Fatalf("other accounts can get to the socket: %v", info.Mode())
			}

			l, err := net.Listen("unix", filepath.Join(home, "gui.sock"))
			if err != nil {
				t.Fatal(err)
			}
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/rest/system/status":
					_, _ = w.Write([]byte(`{"myID":"MAC-1"}`))
				case "/rest/events":
					_, _ = w.Write([]byte(`[{"id":7,"type":"StateChanged"}]`))
				}
			})}
			go func() { _ = srv.Serve(l) }()
			defer func() { _ = srv.Close() }()

			if id, err := st.DeviceID(t.Context()); err != nil || id != "MAC-1" {
				t.Fatalf("DeviceID = %q, %v", id, err)
			}
			if events, err := st.Events(t.Context(), 0); err != nil || len(events) != 1 {
				t.Fatalf("Events = %v, %v", events, err)
			}
		})
	}
}

// An agent that was killed leaves its Syncthing running on the open port, where
// it also keeps the new one from starting.
func TestSyncthingLeftOnTheOldPortIsStopped(t *testing.T) {
	stopped := make(chan string, 1)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case stopped <- r.Method + " " + r.URL.Path + " " + r.Header.Get("X-API-Key"):
		default:
			w.WriteHeader(http.StatusServiceUnavailable) // gone
		}
	}))
	defer old.Close()

	st := newLocalSyncthing(t.TempDir(), "", "k")
	st.oldURL = old.URL
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	startFakeSyncthing(t, st)
	select {
	case got := <-stopped:
		if got != "POST /rest/system/shutdown k" {
			t.Fatalf("unexpected request %q", got)
		}
	case <-ctx.Done():
		t.Fatal("the old Syncthing was left running")
	}
}
