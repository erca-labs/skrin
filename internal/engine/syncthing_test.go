package engine_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"app/internal/engine"
)

func TestSyncthingAdapterTalksToRestAPI(t *testing.T) {
	var seenKey string
	var savedFolder map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("X-API-Key")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"SERVER-ID"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/devices/MAC-1":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders/f1":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/folders/f1":
			_ = json.NewDecoder(r.Body).Decode(&savedFolder)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/config/folders/f1":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/connections":
			_, _ = w.Write([]byte(`{"connections":{"MAC-1":{"connected":true,"paused":false}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/db/status":
			_, _ = w.Write([]byte(`{"state":"idle","needBytes":0,"sequence":42}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "secret"})
	if !st.Ping(t.Context()) {
		t.Fatal("expected Ping to return true")
	}
	if seenKey != "secret" {
		t.Fatalf("X-API-Key = %q, want secret", seenKey)
	}

	id, err := st.DeviceID(t.Context())
	if err != nil || id != "SERVER-ID" {
		t.Fatalf("DeviceID = (%q, %v)", id, err)
	}
	if err := st.AddDevice(t.Context(), "MAC-1", "Pat's Mac"); err != nil {
		t.Fatal(err)
	}
	if err := st.ShareFolder(t.Context(), "f1", "/data/users/1", "MAC-1", true); err != nil {
		t.Fatal(err)
	}
	ver, _ := savedFolder["versioning"].(map[string]any)
	if ver["type"] != "staggered" {
		t.Fatalf("expected staggered versioning, got %#v", savedFolder["versioning"])
	}
	if err := st.PauseFolder(t.Context(), "f1", true); err != nil {
		t.Fatal(err)
	}
	ds, err := st.DeviceStatus(t.Context(), "MAC-1")
	if err != nil || !ds.Connected {
		t.Fatalf("DeviceStatus = (%+v, %v)", ds, err)
	}
	fs, err := st.FolderStatus(t.Context(), "f1")
	if err != nil || fs.State != "idle" || fs.Sequence != 42 {
		t.Fatalf("FolderStatus = (%+v, %v)", fs, err)
	}
}

func TestSyncthingShareFolderStableAcrossDevicesAndHealsDirection(t *testing.T) {
	folders := map[string]map[string]any{}
	var putTypes []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders/skrin-2":
			f, ok := folders["skrin-2"]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPut && r.URL.Path == "/rest/config/folders/skrin-2":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode folder PUT: %v", err)
			}
			folders["skrin-2"] = body
			if typ, _ := body["type"].(string); typ != "" {
				putTypes = append(putTypes, typ)
			}
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "secret"})

	// Register Editor device, then Viewer device on the same sendreceive folder.
	if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-EDITOR", true); err != nil {
		t.Fatal(err)
	}
	if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-VIEWER", true); err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 2 {
		t.Fatalf("expected 2 initial PUTs, got %d (%v)", len(putTypes), putTypes)
	}

	// Repeated alternating check-ins must not rewrite the unchanged folder config.
	for range 4 {
		if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-EDITOR", true); err != nil {
			t.Fatal(err)
		}
		if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-VIEWER", true); err != nil {
			t.Fatal(err)
		}
	}
	if len(putTypes) != 2 {
		t.Fatalf("expected 0 extra PUTs on unchanged repeated check-ins, got total %d (%v)", len(putTypes), putTypes)
	}

	// Verify both devices remain attached and type stayed sendreceive.
	got := folders["skrin-2"]
	if got["type"] != "sendreceive" {
		t.Fatalf("folder type = %v, want sendreceive", got["type"])
	}
	devs, _ := got["devices"].([]any)
	if len(devs) != 2 {
		t.Fatalf("expected 2 devices on folder, got %#v", got["devices"])
	}

	// Simulate an existing folder previously flipped to sendonly: next check-in heals it once, then stays stable.
	folders["skrin-2"]["type"] = "sendonly"
	if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-VIEWER", true); err != nil {
		t.Fatal(err)
	}
	if err := st.ShareFolder(t.Context(), "skrin-2", "/data/shared/2", "DEV-EDITOR", true); err != nil {
		t.Fatal(err)
	}
	if len(putTypes) != 3 || putTypes[2] != "sendreceive" {
		t.Fatalf("expected single healing PUT to sendreceive, got %v", putTypes)
	}
}

func TestSyncthingUnshareSyncRemoveAndList(t *testing.T) {
	devices := map[string]map[string]any{
		"SERVER-ID": {"deviceID": "SERVER-ID", "name": "Server"},
		"DEV-A":     {"deviceID": "DEV-A", "name": "Mac A"},
		"DEV-B":     {"deviceID": "DEV-B", "name": "Mac B"},
	}
	folders := map[string]map[string]any{
		"skrin-1": {
			"id":               "skrin-1",
			"path":             "/data/shared/1",
			"type":             "sendreceive",
			"paused":           false,
			"fsWatcherEnabled": true,
			"fsWatcherDelayS":  2,
			"rescanIntervalS":  86400,
			"devices": []map[string]string{
				{"deviceID": "SERVER-ID"},
				{"deviceID": "DEV-A"},
				{"deviceID": "DEV-B"},
			},
		},
	}
	folderPuts := 0
	failDeleteFolder := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"SERVER-ID"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/devices":
			list := make([]map[string]any, 0, len(devices))
			for _, d := range devices {
				list = append(list, d)
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			if _, ok := devices[id]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(devices, id)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			list := make([]map[string]any, 0, len(folders))
			for _, f := range folders {
				list = append(list, f)
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			f, ok := folders[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode folder PUT: %v", err)
			}
			folders[id] = body
			folderPuts++
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			if failDeleteFolder {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			if _, ok := folders[id]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(folders, id)
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "secret"})

	// ListDevices and ListFolders return configured entries.
	gotDevs, err := st.ListDevices(t.Context())
	if err != nil || len(gotDevs) != 3 {
		t.Fatalf("ListDevices = (%v, %v), want 3 devices", gotDevs, err)
	}
	gotFolders, err := st.ListFolders(t.Context())
	if err != nil || len(gotFolders) != 1 || gotFolders[0] != "skrin-1" {
		t.Fatalf("ListFolders = (%v, %v), want [skrin-1]", gotFolders, err)
	}

	// SyncFolder with identical remote devices + direction ignores SERVER-ID and emits 0 PUTs.
	if err := st.SyncFolder(t.Context(), "skrin-1", "/data/shared/1", []string{"DEV-B", "DEV-A"}, true); err != nil {
		t.Fatal(err)
	}
	if folderPuts != 0 {
		t.Fatalf("expected 0 PUTs when SyncFolder matches existing config, got %d", folderPuts)
	}

	// UnshareFolder removes DEV-B and leaves SERVER-ID + DEV-A; repeating is a no-op.
	if err := st.UnshareFolder(t.Context(), "skrin-1", "DEV-B"); err != nil {
		t.Fatal(err)
	}
	if err := st.UnshareFolder(t.Context(), "skrin-1", "DEV-B"); err != nil {
		t.Fatal(err)
	}
	if err := st.UnshareFolder(t.Context(), "skrin-missing", "DEV-B"); err != nil {
		t.Fatal(err)
	}
	if folderPuts != 1 {
		t.Fatalf("expected 1 PUT from UnshareFolder, got %d", folderPuts)
	}

	// SyncFolder unpauses and switches direction to sendonly in a single PUT.
	folders["skrin-1"]["paused"] = true
	if err := st.SyncFolder(t.Context(), "skrin-1", "/data/shared/1", []string{"DEV-A"}, false); err != nil {
		t.Fatal(err)
	}
	if folderPuts != 2 {
		t.Fatalf("expected 2 total PUTs after direction+unpause heal, got %d", folderPuts)
	}
	if folders["skrin-1"]["type"] != "sendonly" || folders["skrin-1"]["paused"] != false {
		t.Fatalf("unexpected synced folder config: %#v", folders["skrin-1"])
	}

	// RemoveDevice and RemoveFolder are idempotent on 404, but propagate 500 errors.
	if err := st.RemoveDevice(t.Context(), "DEV-B"); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveDevice(t.Context(), "DEV-B"); err != nil {
		t.Fatalf("expected idempotent 404 on RemoveDevice, got %v", err)
	}

	failDeleteFolder = true
	if err := st.RemoveFolder(t.Context(), "skrin-1"); err == nil {
		t.Fatal("expected RemoveFolder to return error on HTTP 500")
	}
	failDeleteFolder = false

	if err := st.RemoveFolder(t.Context(), "skrin-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveFolder(t.Context(), "skrin-1"); err != nil {
		t.Fatalf("expected idempotent 404 on RemoveFolder, got %v", err)
	}
	if len(folders) != 0 {
		t.Fatalf("expected folders empty after RemoveFolder, got %#v", folders)
	}
}

func TestSyncthingEnsureOptionsDefaultsOptInsAndIdempotency(t *testing.T) {
	options := map[string]any{
		"localAnnounceEnabled":  false,
		"globalAnnounceEnabled": true,
		"relaysEnabled":         true,
		"natEnabled":            true,
		"urAccepted":            0,
		"reconnectionIntervalS": 60,
		"listenAddresses":       []string{"default"},
	}
	patches := 0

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
			patches++
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Default privacy-first config converges an existing stock Syncthing install in 1 PATCH.
	stDefault := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "secret"})
	if err := stDefault.EnsureOptions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if patches != 1 {
		t.Fatalf("expected 1 initial PATCH, got %d", patches)
	}
	if options["localAnnounceEnabled"] != true ||
		options["globalAnnounceEnabled"] != false ||
		options["relaysEnabled"] != false ||
		options["natEnabled"] != false ||
		options["urAccepted"] != float64(-1) {
		t.Fatalf("unexpected converged default options: %#v", options)
	}
	if options["reconnectionIntervalS"] != 60 {
		t.Fatalf("expected unrelated options preserved, got %#v", options)
	}

	// Repeated EnsureOptions calls when already matching perform zero writes.
	for range 3 {
		if err := stDefault.EnsureOptions(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if patches != 1 {
		t.Fatalf("expected 0 extra PATCHes when options match, got %d total", patches)
	}

	// Opting into global discovery and relays patches once, then stays idempotent.
	stOptIn := engine.NewSyncthing(engine.SyncthingConfig{
		BaseURL: srv.URL,
		APIKey:  "secret",
		Options: engine.NetworkOptions{
			GlobalDiscovery: true,
			Relays:          true,
			NAT:             false,
		},
	})
	if err := stOptIn.EnsureOptions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if patches != 2 {
		t.Fatalf("expected 1 PATCH for opt-in change (total 2), got %d", patches)
	}
	if options["globalAnnounceEnabled"] != true ||
		options["relaysEnabled"] != true ||
		options["natEnabled"] != false ||
		options["localAnnounceEnabled"] != true ||
		options["urAccepted"] != float64(-1) {
		t.Fatalf("unexpected opt-in options: %#v", options)
	}
	if err := stOptIn.EnsureOptions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if patches != 2 {
		t.Fatalf("expected 0 extra PATCHes after opt-in converged, got %d", patches)
	}

	// Partial response missing a managed field heals cleanly.
	delete(options, "urAccepted")
	if err := stOptIn.EnsureOptions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if patches != 3 || options["urAccepted"] != float64(-1) {
		t.Fatalf("expected missing urAccepted healed in 1 PATCH, patches=%d options=%#v", patches, options)
	}
}

func TestParseAndDeriveSyncthingAddresses(t *testing.T) {
	deriveCases := []struct {
		name    string
		sources []string
		want    []string
	}{
		{
			name:    "LAN host with HTTP port",
			sources: []string{"skrin.local:8080", "http://localhost:8080"},
			want:    []string{"tcp://skrin.local:22000", "quic://skrin.local:22000", "dynamic"},
		},
		{
			name:    "Tailscale MagicDNS host without port",
			sources: []string{"mini.tail1234.ts.net"},
			want:    []string{"tcp://mini.tail1234.ts.net:22000", "quic://mini.tail1234.ts.net:22000", "dynamic"},
		},
		{
			name:    "Tailscale IPv4 with port",
			sources: []string{"100.64.0.9:8080"},
			want:    []string{"tcp://100.64.0.9:22000", "quic://100.64.0.9:22000", "dynamic"},
		},
		{
			name:    "IPv6 bracketed host with HTTP port",
			sources: []string{"[fd7a:115c:a1e0::1]:8080"},
			want:    []string{"tcp://[fd7a:115c:a1e0::1]:22000", "quic://[fd7a:115c:a1e0::1]:22000", "dynamic"},
		},
		{
			name:    "IPv6 bracketed host without port",
			sources: []string{"[fd7a:115c:a1e0::1]"},
			want:    []string{"tcp://[fd7a:115c:a1e0::1]:22000", "quic://[fd7a:115c:a1e0::1]:22000", "dynamic"},
		},
		{
			name:    "fallback to APP_URL when request host is empty or wildcard",
			sources: []string{"0.0.0.0:8080", "https://skrin.tail1234.ts.net:8443"},
			want:    []string{"tcp://skrin.tail1234.ts.net:22000", "quic://skrin.tail1234.ts.net:22000", "dynamic"},
		},
		{
			name:    "fallback to IPv6 APP_URL",
			sources: []string{"", "http://[fd7a:115c:a1e0::7]:8080"},
			want:    []string{"tcp://[fd7a:115c:a1e0::7]:22000", "quic://[fd7a:115c:a1e0::7]:22000", "dynamic"},
		},
		{
			name:    "empty and wildcard sources fall back to dynamic only",
			sources: []string{"", ":8080", "[::]:8080"},
			want:    []string{"dynamic"},
		},
	}

	for _, tc := range deriveCases {
		t.Run(tc.name, func(t *testing.T) {
			got := engine.DeriveAddresses(tc.sources...)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("DeriveAddresses(%v) = %v, want %v", tc.sources, got, tc.want)
			}
		})
	}

	parseCases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "blank returns nil",
			raw:  " , ",
			want: nil,
		},
		{
			name: "explicit tcp and quic URIs",
			raw:  "tcp://skrin.local:22000, quic://skrin.local:22000",
			want: []string{"tcp://skrin.local:22000", "quic://skrin.local:22000"},
		},
		{
			name: "bare host and custom host:port normalized with dynamic and deduplicated",
			raw:  "skrin.local, 100.64.0.10:22100, tcp://skrin.local:22000, DYNAMIC",
			want: []string{
				"tcp://skrin.local:22000",
				"quic://skrin.local:22000",
				"tcp://100.64.0.10:22100",
				"quic://100.64.0.10:22100",
				"dynamic",
			},
		},
		{
			name: "bare and bracketed IPv6 entries",
			raw:  "fd7a:115c:a1e0::1, [fd7a:115c:a1e0::2]:22100",
			want: []string{
				"tcp://[fd7a:115c:a1e0::1]:22000",
				"quic://[fd7a:115c:a1e0::1]:22000",
				"tcp://[fd7a:115c:a1e0::2]:22100",
				"quic://[fd7a:115c:a1e0::2]:22100",
			},
		},
	}

	for _, tc := range parseCases {
		t.Run(tc.name, func(t *testing.T) {
			got := engine.ParseAddresses(tc.raw)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ParseAddresses(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}

	stOverride := engine.NewSyncthing(engine.SyncthingConfig{
		Addresses: "skrin.tail1234.ts.net, dynamic",
	})
	wantOverride := []string{"tcp://skrin.tail1234.ts.net:22000", "quic://skrin.tail1234.ts.net:22000", "dynamic"}
	if got := stOverride.AdvertisedAddresses("other.local:8080", "http://localhost:8080"); !slices.Equal(got, wantOverride) {
		t.Fatalf("AdvertisedAddresses with explicit override = %v, want %v", got, wantOverride)
	}
}

func TestSyncFolderRescansDailyAndMovesOldFoldersToIt(t *testing.T) {
	for name, tc := range map[string]struct {
		interval, want, puts int
	}{
		"new or unset":                  {0, 86400, 1},
		"a minute, from an old version": {60, 86400, 1},
		"an hour, from an old version":  {3600, 86400, 1},
		"already daily":                 {86400, 86400, 0},
		"someone's own choice":          {900, 900, 0},
	} {
		t.Run(name, func(t *testing.T) {
			folder := map[string]any{
				"id": "skrin-1", "path": "/data/1", "type": "sendreceive", "fsWatcherEnabled": true, "fsWatcherDelayS": 2,
				"rescanIntervalS": tc.interval, "devices": []map[string]string{{"deviceID": "SERVER-ID"}, {"deviceID": "DEV-A"}},
			}
			puts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/rest/system/status":
					_, _ = w.Write([]byte(`{"myID":"SERVER-ID"}`))
				case r.Method == http.MethodPut:
					puts++
					folder = map[string]any{}
					_ = json.NewDecoder(r.Body).Decode(&folder)
				default:
					_ = json.NewEncoder(w).Encode(folder)
				}
			}))
			defer srv.Close()
			st := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "k"})

			for range 2 {
				if err := st.SyncFolder(t.Context(), "skrin-1", "/data/1", []string{"DEV-A"}, true); err != nil {
					t.Fatal(err)
				}
			}
			if got := fmt.Sprint(folder["rescanIntervalS"]); got != strconv.Itoa(tc.want) || puts != tc.puts {
				t.Fatalf("interval = %s after %d writes, want %d after %d", got, puts, tc.want, tc.puts)
			}
		})
	}
}

func TestScanUnwatchedScansOnlyFoldersThatCannotBeWatched(t *testing.T) {
	status := http.StatusOK
	body := ""
	scans := 0
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("folder") != "skrin-1" {
			t.Errorf("folder = %q", r.URL.Query().Get("folder"))
		}
		if r.Method == http.MethodPost && r.URL.Path == "/rest/db/scan" {
			scans++
			<-hang // a scan of a large folder takes minutes
			return
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	defer close(hang)
	st := engine.NewSyncthing(engine.SyncthingConfig{BaseURL: srv.URL, APIKey: "k"})

	for _, quiet := range []struct {
		status int
		body   string
	}{
		{http.StatusOK, `{"state":"idle","watchError":""}`},
		{http.StatusOK, `{"state":"scanning","watchError":"no space left on device"}`},
		{http.StatusNotFound, `no such folder`},
	} {
		status, body = quiet.status, quiet.body
		if err := st.ScanUnwatched(t.Context(), "skrin-1"); err != nil || scans != 0 {
			t.Fatalf("%s: err = %v, scans = %d", quiet.body, err, scans)
		}
	}

	status, body = http.StatusOK, `{"state":"idle","watchError":"no space left on device"}`
	if err := st.ScanUnwatched(t.Context(), "skrin-1"); err != nil {
		t.Fatalf("a long scan is no error: %v", err)
	}
	if scans != 1 {
		t.Fatalf("scans = %d, want 1", scans)
	}
}
