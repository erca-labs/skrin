package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/internal/engine"
	"app/models"
	"app/tests"
)

func TestDevicePairingStatusHeartbeatAndRemoval(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	code := owner.Post("/devices/pairings", url.Values{}).
		AssertRedirect("/devices").AssertInertia("Devices").Prop[string]("pairingCode")

	if code == "" {
		t.Fatal("expected pairing code")
	}

	// Agent exchanges the one-time code over /api/pair.
	body, _ := json.Marshal(map[string]string{
		"code":             code,
		"name":             "Pat's MacBook",
		"engine_device_id": "MAC-TEST-1",
	})
	req, err := http.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	paired := owner.NewBrowser().Do(req).AssertStatus(http.StatusCreated)
	reply := paired.JSON[struct {
		DeviceID    int64  `json:"device_id"`
		DeviceToken string `json:"device_token"`
		Folders     []any  `json:"folders"`
	}]()
	if reply.DeviceToken == "" || len(reply.Folders) != 1 {
		t.Fatalf("unexpected pair reply: %+v", reply)
	}

	// Code cannot be reused.
	req2, _ := http.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	owner.NewBrowser().Do(req2).AssertStatus(http.StatusUnauthorized)

	// Agent reads status and posts heartbeat with bearer token.
	statusReq, _ := http.NewRequest(http.MethodGet, "/api/agent/status", nil)
	statusReq.Header.Set("Authorization", "Bearer "+reply.DeviceToken)
	owner.NewBrowser().Do(statusReq).AssertOK()

	beatReq, _ := http.NewRequest(http.MethodPost, "/api/agent/heartbeat", nil)
	beatReq.Header.Set("Authorization", "Bearer "+reply.DeviceToken)
	owner.NewBrowser().Do(beatReq).AssertStatus(http.StatusNoContent)

	// Heartbeat with a real Syncthing device ID updates the paired device cleanly.
	healBody, _ := json.Marshal(map[string]string{"engine_device_id": "REAL123-DEVICE4-ID56789-ABCDEFG-HIJKLMN-OPQRSTU-VWXYZ12-3456789"})
	healReq, _ := http.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(healBody))
	healReq.Header.Set("Authorization", "Bearer "+reply.DeviceToken)
	healReq.Header.Set("Content-Type", "application/json")
	owner.NewBrowser().Do(healReq).AssertStatus(http.StatusNoContent)

	// Owner removes the device; token stops working.
	owner.Delete("/devices/" + strconv.FormatInt(reply.DeviceID, 10)).AssertRedirect("/devices")
	statusReq2, _ := http.NewRequest(http.MethodGet, "/api/agent/status", nil)
	statusReq2.Header.Set("Authorization", "Bearer "+reply.DeviceToken)
	owner.NewBrowser().Do(statusReq2).AssertStatus(http.StatusUnauthorized)
}

func TestSharedFolderMixedRoleCheckInsAndRoleChanges(t *testing.T) {
	var mu sync.Mutex
	stOptions := map[string]any{
		"localAnnounceEnabled":  true,
		"globalAnnounceEnabled": false,
		"relaysEnabled":         false,
		"natEnabled":            false,
		"urAccepted":            -1,
	}
	stFolders := map[string]map[string]any{}
	putTypesByFolder := map[string][]string{}

	stSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_, _ = w.Write([]byte(`{"myID":"SERVER-SYNCTHING-ID"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/connections":
			_, _ = w.Write([]byte(`{"connections":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			mu.Lock()
			cp := make(map[string]any, len(stOptions))
			for k, v := range stOptions {
				cp[k] = v
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(cp)
		case r.Method == http.MethodPatch && r.URL.Path == "/rest/config/options":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			for k, v := range body {
				stOptions[k] = v
			}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			mu.Lock()
			f, ok := stFolders[id]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode folder PUT %s: %v", id, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			stFolders[id] = body
			if typ, _ := body["type"].(string); typ != "" {
				putTypesByFolder[id] = append(putTypesByFolder[id], typ)
			}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected syncthing request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer stSrv.Close()

	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     stSrv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Owner creates a shared folder and invites Alex as a Viewer.
	owner.Post("/folders", url.Values{
		"name": {"Familjen"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")

	sharedFolderID := int64(2)
	sharedKey := "skrin-" + strconv.FormatInt(sharedFolderID, 10)

	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")

	viewer := owner.NewBrowser()
	viewer.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong password"},
	}).AssertAuthenticated().AssertRedirect("/folders/2")

	ownerUserID := owner.Get("/").Prop[int64]("user.id")
	viewerUserID := viewer.Get("/").Prop[int64]("user.id")

	pairDevice := func(browser *laraveltest.Client, name, engineID string) string {
		t.Helper()
		code := browser.Post("/devices/pairings", url.Values{"name": {name}}).
			AssertRedirect("/devices").AssertInertia("Devices").Prop[string]("pairingCode")
		payload, _ := json.Marshal(map[string]string{
			"code":             code,
			"name":             name,
			"engine_device_id": engineID,
		})
		req, err := http.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res := owner.NewBrowser().Do(req).AssertStatus(http.StatusCreated)
		reply := res.JSON[struct {
			DeviceToken string `json:"device_token"`
		}]()
		return reply.DeviceToken
	}

	type agentFolder struct {
		ID       int64  `json:"id"`
		Role     string `json:"role"`
		FolderID string `json:"folder_id"`
	}
	getAgentStatus := func(token string) []agentFolder {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, "/api/agent/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := owner.NewBrowser().Do(req).AssertOK()
		reply := res.JSON[struct {
			Folders []agentFolder `json:"folders"`
		}]()
		return reply.Folders
	}
	postHeartbeat := func(token string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, "/api/agent/heartbeat", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		owner.NewBrowser().Do(req).AssertStatus(http.StatusNoContent)
	}
	roleFor := func(folders []agentFolder, id int64) string {
		for _, f := range folders {
			if f.ID == id {
				return f.Role
			}
		}
		return ""
	}

	// Pair both the Editor's Mac and the Viewer's Mac.
	editorToken := pairDevice(owner, "Pat's Mac", "DEV-EDITOR-1")
	viewerToken := pairDevice(viewer, "Alex's Mac", "DEV-VIEWER-1")

	mu.Lock()
	initialPuts := append([]string(nil), putTypesByFolder[sharedKey]...)
	mu.Unlock()
	if len(initialPuts) != 2 || initialPuts[0] != "sendreceive" || initialPuts[1] != "sendreceive" {
		t.Fatalf("expected 2 sendreceive PUTs after pairing Editor and Viewer, got %v", initialPuts)
	}

	// Repeated alternating status + heartbeat check-ins between Viewer and Editor must:
	// 1. Report each member's own role ("editor" vs "viewer") in /api/agent/status.
	// 2. Keep the server's Syncthing folder in sendreceive (never sendonly).
	// 3. Produce zero additional PUT rewrites of the unchanged folder config.
	for range 4 {
		vFolders := getAgentStatus(viewerToken)
		if got := roleFor(vFolders, sharedFolderID); got != models.MemberRoleViewer {
			t.Fatalf("viewer status role = %q, want viewer", got)
		}
		postHeartbeat(viewerToken)

		eFolders := getAgentStatus(editorToken)
		if got := roleFor(eFolders, sharedFolderID); got != models.MemberRoleEditor {
			t.Fatalf("editor status role = %q, want editor", got)
		}
		postHeartbeat(editorToken)
	}

	mu.Lock()
	putsAfterAlternating := append([]string(nil), putTypesByFolder[sharedKey]...)
	sharedCfg := stFolders[sharedKey]
	mu.Unlock()

	if len(putsAfterAlternating) != 2 {
		t.Fatalf("expected no folder config rewrites on repeated mixed-role check-ins, got %d PUTs (%v)", len(putsAfterAlternating), putsAfterAlternating)
	}
	if sharedCfg["type"] != "sendreceive" {
		t.Fatalf("server folder type = %v, want sendreceive", sharedCfg["type"])
	}
	devs, _ := sharedCfg["devices"].([]any)
	if len(devs) != 2 {
		t.Fatalf("expected both Editor and Viewer devices on shared folder, got %#v", sharedCfg["devices"])
	}

	// Promote Alex from Viewer -> Editor: Alex's agent sees "editor", server config stays untouched.
	owner.Get("/folders/2").AssertOK()
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(viewerUserID, 10)},
		"role":    {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2")

	if got := roleFor(getAgentStatus(viewerToken), sharedFolderID); got != models.MemberRoleEditor {
		t.Fatalf("promoted member status role = %q, want editor", got)
	}

	// Demote Alex back from Editor -> Viewer: Alex's agent sees "viewer", server stays sendreceive (Pat is still Editor).
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(viewerUserID, 10)},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2")

	if got := roleFor(getAgentStatus(viewerToken), sharedFolderID); got != models.MemberRoleViewer {
		t.Fatalf("demoted member status role = %q, want viewer", got)
	}

	mu.Lock()
	putsAfterRoleToggle := len(putTypesByFolder[sharedKey])
	folderType := stFolders[sharedKey]["type"]
	mu.Unlock()
	if putsAfterRoleToggle != 2 || folderType != "sendreceive" {
		t.Fatalf("expected server folder to stay sendreceive without rewrites while an Editor remains: puts=%d type=%v", putsAfterRoleToggle, folderType)
	}

	// If all Editors are demoted to Viewers (0 Editors left), the server transitions the folder to sendonly.
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(ownerUserID, 10)},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2")

	_ = getAgentStatus(viewerToken)
	_ = getAgentStatus(editorToken)

	mu.Lock()
	putsViewerOnly := append([]string(nil), putTypesByFolder[sharedKey]...)
	mu.Unlock()
	if len(putsViewerOnly) != 3 || putsViewerOnly[2] != "sendonly" {
		t.Fatalf("expected single transition to sendonly when no Editors remain, got %v", putsViewerOnly)
	}

	// Re-promoting Pat to Editor restores sendreceive even if Viewer checks in first.
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(ownerUserID, 10)},
		"role":    {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2")

	_ = getAgentStatus(viewerToken)
	_ = getAgentStatus(editorToken)

	mu.Lock()
	putsRestored := append([]string(nil), putTypesByFolder[sharedKey]...)
	mu.Unlock()
	if len(putsRestored) != 4 || putsRestored[3] != "sendreceive" {
		t.Fatalf("expected single transition back to sendreceive when an Editor is restored, got %v", putsRestored)
	}
}

func TestPairingAndStatusAdvertiseDirectAddressesAndConvergeSyncthingOptions(t *testing.T) {
	st := newFakeSyncthing(t)
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL":                 "http://box.home.arpa:8080",
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Existing install converges Syncthing options on sync:reconcile even before any Mac connects.
	owner.Command("sync:reconcile").AssertSuccessful()
	st.mu.Lock()
	firstPatches := st.optionPatches
	gotOpts := map[string]any{
		"local":  st.options["localAnnounceEnabled"],
		"global": st.options["globalAnnounceEnabled"],
		"relays": st.options["relaysEnabled"],
		"nat":    st.options["natEnabled"],
		"ur":     st.options["urAccepted"],
	}
	st.mu.Unlock()
	if firstPatches != 1 {
		t.Fatalf("expected 1 options PATCH on initial reconcile, got %d", firstPatches)
	}
	if gotOpts["local"] != true || gotOpts["global"] != false || gotOpts["relays"] != false || gotOpts["nat"] != false || gotOpts["ur"] != float64(-1) {
		t.Fatalf("unexpected converged server Syncthing options: %#v", gotOpts)
	}

	// Second reconcile performs zero option patches.
	owner.Command("sync:reconcile").AssertSuccessful()
	st.mu.Lock()
	if st.optionPatches != 1 {
		t.Fatalf("expected 0 extra options PATCHes on repeat reconcile, got %d", st.optionPatches)
	}
	st.mu.Unlock()

	// Pair a Mac reaching Skrin via a LAN hostname.
	code := owner.Post("/devices/pairings", url.Values{}).
		AssertRedirect("/devices").AssertInertia("Devices").Prop[string]("pairingCode")
	pairBody, _ := json.Marshal(map[string]string{
		"code":             code,
		"name":             "Pat's MacBook",
		"engine_device_id": "MAC-LAN-1",
	})
	pairReq, _ := http.NewRequest(http.MethodPost, "http://mini.local:8080/api/pair", bytes.NewReader(pairBody))
	pairReq.Host = "mini.local:8080"
	pairReq.Header.Set("Content-Type", "application/json")
	paired := owner.NewBrowser().Do(pairReq).AssertStatus(http.StatusCreated).JSON[struct {
		DeviceToken     string                `json:"device_token"`
		ServerDeviceID  string                `json:"server_device_id"`
		ServerAddresses []string              `json:"server_addresses"`
		SyncOptions     engine.NetworkOptions `json:"sync_options"`
	}]()

	wantLAN := []string{"tcp://mini.local:22000", "quic://mini.local:22000", "dynamic"}
	if !slices.Equal(paired.ServerAddresses, wantLAN) {
		t.Fatalf("pair server_addresses = %v, want %v", paired.ServerAddresses, wantLAN)
	}
	if paired.SyncOptions != (engine.NetworkOptions{}) {
		t.Fatalf("pair sync_options = %+v, want all false defaults", paired.SyncOptions)
	}

	// Status check over Tailscale MagicDNS and Tailscale IPv6 returns reachable direct addresses for that path.
	tsReq, _ := http.NewRequest(http.MethodGet, "https://mini.tail1234.ts.net/api/agent/status", nil)
	tsReq.Host = "mini.tail1234.ts.net"
	tsReq.Header.Set("Authorization", "Bearer "+paired.DeviceToken)
	tsStatus := owner.NewBrowser().Do(tsReq).AssertOK().JSON[struct {
		ServerAddresses []string              `json:"server_addresses"`
		SyncOptions     engine.NetworkOptions `json:"sync_options"`
	}]()
	wantTS := []string{"tcp://mini.tail1234.ts.net:22000", "quic://mini.tail1234.ts.net:22000", "dynamic"}
	if !slices.Equal(tsStatus.ServerAddresses, wantTS) {
		t.Fatalf("tailscale status server_addresses = %v, want %v", tsStatus.ServerAddresses, wantTS)
	}

	v6Req, _ := http.NewRequest(http.MethodGet, "http://[fd7a:115c:a1e0::9]:8080/api/agent/status", nil)
	v6Req.Host = "[fd7a:115c:a1e0::9]:8080"
	v6Req.Header.Set("Authorization", "Bearer "+paired.DeviceToken)
	v6Status := owner.NewBrowser().Do(v6Req).AssertOK().JSON[struct {
		ServerAddresses []string `json:"server_addresses"`
	}]()
	wantV6 := []string{"tcp://[fd7a:115c:a1e0::9]:22000", "quic://[fd7a:115c:a1e0::9]:22000", "dynamic"}
	if !slices.Equal(v6Status.ServerAddresses, wantV6) {
		t.Fatalf("ipv6 status server_addresses = %v, want %v", v6Status.ServerAddresses, wantV6)
	}

	st.mu.Lock()
	patchesAfterTraffic := st.optionPatches
	st.mu.Unlock()
	if patchesAfterTraffic != 1 {
		t.Fatalf("expected 0 extra options PATCHes during pair and status traffic, got %d", patchesAfterTraffic)
	}
}

func TestExplicitSyncthingAddressAndNetworkEnvOverrides(t *testing.T) {
	st := newFakeSyncthing(t)
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":              st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY":          "test-key",
		"SKRIN_SYNCTHING_ADDRESSES":        "skrin.tail1234.ts.net, 192.168.1.20:22100, dynamic",
		"SKRIN_SYNCTHING_GLOBAL_DISCOVERY": "true",
		"SKRIN_SYNCTHING_RELAYS":           "true",
		"SKRIN_SYNCTHING_NAT":              "true",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	code := owner.Post("/devices/pairings", url.Values{}).
		AssertRedirect("/devices").AssertInertia("Devices").Prop[string]("pairingCode")
	pairBody, _ := json.Marshal(map[string]string{
		"code":             code,
		"name":             "Pat's MacBook",
		"engine_device_id": "MAC-OPTIN-1",
	})
	pairReq, _ := http.NewRequest(http.MethodPost, "/api/pair", bytes.NewReader(pairBody))
	pairReq.Header.Set("Content-Type", "application/json")
	paired := owner.NewBrowser().Do(pairReq).AssertStatus(http.StatusCreated).JSON[struct {
		ServerAddresses []string              `json:"server_addresses"`
		SyncOptions     engine.NetworkOptions `json:"sync_options"`
	}]()

	wantAddrs := []string{
		"tcp://skrin.tail1234.ts.net:22000",
		"quic://skrin.tail1234.ts.net:22000",
		"tcp://192.168.1.20:22100",
		"quic://192.168.1.20:22100",
		"dynamic",
	}
	if !slices.Equal(paired.ServerAddresses, wantAddrs) {
		t.Fatalf("explicit server_addresses = %v, want %v", paired.ServerAddresses, wantAddrs)
	}
	wantOpts := engine.NetworkOptions{GlobalDiscovery: true, Relays: true, NAT: true}
	if paired.SyncOptions != wantOpts {
		t.Fatalf("explicit sync_options = %+v, want %+v", paired.SyncOptions, wantOpts)
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.options["localAnnounceEnabled"] != true ||
		st.options["globalAnnounceEnabled"] != true ||
		st.options["relaysEnabled"] != true ||
		st.options["natEnabled"] != true ||
		st.options["urAccepted"] != float64(-1) {
		t.Fatalf("unexpected server Syncthing options after opt-in: %#v", st.options)
	}
}

func TestPairingTheSameMacAgainReplacesItsToken(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	api := owner.NewBrowser()

	_, oldToken := pairTestDevice(t, owner, owner, "Pat MacBook", "PAT-MAC-1")
	_, newToken := pairTestDevice(t, owner, owner, "Pat Studio", "PAT-MAC-1")

	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", oldToken, nil)).AssertStatus(http.StatusUnauthorized)
	status := api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", newToken, nil)).AssertOK().JSON[struct {
		DeviceName string `json:"device_name"`
	}]()
	if status.DeviceName != "Pat Studio" {
		t.Fatalf("device name = %q, want the one from the last pairing", status.DeviceName)
	}
	owner.AssertDatabaseCount("devices", 1)
}

func TestPairingAMacThatBelongsToSomeoneElseIsRefused(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	api := owner.NewBrowser()
	alexDevice, alexToken := pairTestDevice(t, owner, alex, "Family Mac", "FAMILY-MAC-1")

	code := owner.Post("/devices/pairings", url.Values{}).Prop[string]("pairingCode")
	pair := map[string]string{"code": code, "name": "Family Mac", "engine_device_id": "FAMILY-MAC-1"}
	reply := api.Do(agentRequest(t, api, http.MethodPost, "/api/pair", "", pair)).
		AssertStatus(http.StatusConflict).JSON[struct {
		Error string `json:"error"`
	}]()
	if want := "This Mac is paired to someone else. Remove it from their Devices page, then pair again."; reply.Error != want {
		t.Fatalf("error = %q, want %q", reply.Error, want)
	}
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", alexToken, nil)).AssertOK()

	// The code still works once the Mac has been removed.
	alex.Delete("/devices/" + itoa(alexDevice)).AssertRedirect("/devices")
	api.Do(agentRequest(t, api, http.MethodPost, "/api/pair", "", pair)).AssertStatus(http.StatusCreated)
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", alexToken, nil)).AssertStatus(http.StatusUnauthorized)
}

func TestAFailedRepairingKeepsTheOldToken(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	api := owner.NewBrowser()
	_, token := pairTestDevice(t, owner, owner, "Pat MacBook", "PAT-MAC-1")
	code := owner.Post("/devices/pairings", url.Values{}).Prop[string]("pairingCode")

	if _, err := db.Unprepared(owner.Context(), `create trigger refuse_used before update of used_at on pairing_tokens begin select raise(abort, 'disk full'); end`); err != nil {
		t.Fatal(err)
	}
	pair := map[string]string{"code": code, "engine_device_id": "PAT-MAC-1"}
	res := api.Do(agentRequest(t, api, http.MethodPost, "/api/pair", "", pair))
	res.AssertStatus(http.StatusInternalServerError)
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", token, nil)).AssertOK()
}
