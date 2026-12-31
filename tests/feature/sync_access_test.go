package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/accounts"
	"app/models"
	"app/services"
	"app/tests"
)

type fakeSyncthing struct {
	mu               sync.Mutex
	serverID         string
	up               atomic.Bool
	failDeleteFolder atomic.Bool
	options          map[string]any
	optionPatches    int
	devices          map[string]map[string]any
	folders          map[string]map[string]any
	folderPuts       int
	onDeleteFolder   func(folderID string)
	watchError       string   // why folders can't be watched
	scanned          []string // folders asked to be scanned
	srv              *httptest.Server
}

func newFakeSyncthing(t *testing.T) *fakeSyncthing {
	t.Helper()
	fs := &fakeSyncthing{
		serverID: "SERVER-SYNCTHING-ID",
		options: map[string]any{
			"localAnnounceEnabled":  false,
			"globalAnnounceEnabled": true,
			"relaysEnabled":         true,
			"natEnabled":            true,
			"urAccepted":            0,
		},
		devices: map[string]map[string]any{
			"SERVER-SYNCTHING-ID": {"deviceID": "SERVER-SYNCTHING-ID", "name": "Skrin Server"},
		},
		folders: map[string]map[string]any{},
	}
	fs.up.Store(true)

	fs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !fs.up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/status":
			_ = json.NewEncoder(w).Encode(map[string]string{"myID": fs.serverID})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/system/connections":
			_, _ = w.Write([]byte(`{"connections":{}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/options":
			fs.mu.Lock()
			cp := make(map[string]any, len(fs.options))
			for k, v := range fs.options {
				cp[k] = v
			}
			fs.mu.Unlock()
			_ = json.NewEncoder(w).Encode(cp)
		case (r.Method == http.MethodPatch || r.Method == http.MethodPut) && r.URL.Path == "/rest/config/options":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fs.mu.Lock()
			if r.Method == http.MethodPut {
				fs.options = body
			} else {
				for k, v := range body {
					fs.options[k] = v
				}
			}
			fs.optionPatches++
			fs.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/devices":
			fs.mu.Lock()
			list := make([]map[string]any, 0, len(fs.devices))
			for _, d := range fs.devices {
				list = append(list, d)
			}
			fs.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fs.mu.Lock()
			fs.devices[id] = body
			fs.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/devices/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/devices/")
			fs.mu.Lock()
			if _, ok := fs.devices[id]; !ok {
				fs.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(fs.devices, id)
			fs.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/config/folders":
			fs.mu.Lock()
			list := make([]map[string]any, 0, len(fs.folders))
			for _, f := range fs.folders {
				list = append(list, f)
			}
			fs.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			fs.mu.Lock()
			f, ok := fs.folders[id]
			fs.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fs.mu.Lock()
			fs.folders[id] = body
			fs.folderPuts++
			fs.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/rest/config/folders/"):
			id := strings.TrimPrefix(r.URL.Path, "/rest/config/folders/")
			fs.mu.Lock()
			hook := fs.onDeleteFolder
			fs.mu.Unlock()
			if hook != nil {
				hook(id)
			}
			if fs.failDeleteFolder.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			fs.mu.Lock()
			if _, ok := fs.folders[id]; !ok {
				fs.mu.Unlock()
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(fs.folders, id)
			fs.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/db/status":
			fs.mu.Lock()
			defer fs.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "idle", "watchError": fs.watchError})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/db/scan":
			fs.mu.Lock()
			defer fs.mu.Unlock()
			fs.scanned = append(fs.scanned, r.URL.Query().Get("folder"))
		default:
			t.Errorf("unexpected syncthing request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fs.srv.Close)

	return fs
}

func (fs *fakeSyncthing) folderDeviceIDs(folderID string) []string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	f, ok := fs.folders[folderID]
	if !ok {
		return nil
	}
	raw, _ := f["devices"].([]any)
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if m, ok := entry.(map[string]any); ok {
			if id, _ := m["deviceID"].(string); id != "" && id != fs.serverID {
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}

func (fs *fakeSyncthing) folderType(folderID string) string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	f, ok := fs.folders[folderID]
	if !ok {
		return ""
	}
	typ, _ := f["type"].(string)
	return typ
}

func (fs *fakeSyncthing) hasFolder(folderID string) bool {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	_, ok := fs.folders[folderID]
	return ok
}

func (fs *fakeSyncthing) hasDevice(deviceID string) bool {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	_, ok := fs.devices[deviceID]
	return ok
}

func pairTestDevice(t *testing.T, owner, browser *laraveltest.Client, name, engineID string) (int64, string) {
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
		DeviceID    int64  `json:"device_id"`
		DeviceToken string `json:"device_token"`
	}]()
	return reply.DeviceID, reply.DeviceToken
}

func TestMemberRemovalUnsharesAllMemberDevicesImmediately(t *testing.T) {
	st := newFakeSyncthing(t)
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{
		"name": {"Familjen"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")

	// Invite Alex (Editor) and Sam (Viewer).
	alexInvite := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")
	alex := owner.NewBrowser()
	alex.Post(alexInvite, url.Values{"name": {"Alex"}, "password": {"another strong password"}}).
		AssertAuthenticated().AssertRedirect("/folders/2")

	samInvite := owner.Post("/folders/2/invites", url.Values{
		"email": {"sam@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")
	sam := owner.NewBrowser()
	sam.Post(samInvite, url.Values{"name": {"Sam"}, "password": {"yet another password"}}).
		AssertAuthenticated().AssertRedirect("/folders/2")

	ownerID := owner.Get("/").Prop[int64]("user.id")
	alexID := alex.Get("/").Prop[int64]("user.id")
	samID := sam.Get("/").Prop[int64]("user.id")

	// Demote owner to Viewer so Alex is the sole Editor on folder 2.
	owner.Get("/folders/2").AssertOK()
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(ownerID, 10)},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2")

	// Pair two Macs for Alex and one Mac for Sam (none for owner yet).
	pairTestDevice(t, owner, alex, "Alex MacBook", "ALEX-MAC-1")
	pairTestDevice(t, owner, alex, "Alex Mini", "ALEX-MAC-2")
	pairTestDevice(t, owner, sam, "Sam MacBook", "SAM-MAC-1")

	if got := st.folderDeviceIDs("skrin-2"); !slices.Equal(got, []string{"ALEX-MAC-1", "ALEX-MAC-2", "SAM-MAC-1"}) {
		t.Fatalf("initial skrin-2 devices = %v", got)
	}
	if got := st.folderType("skrin-2"); got != "sendreceive" {
		t.Fatalf("initial skrin-2 type = %q, want sendreceive", got)
	}

	// Remove Alex from the shared folder: BOTH of Alex's devices are removed right away,
	// and since no Editors remain (only Viewers), folder direction flips to sendonly immediately.
	owner.Delete("/folders/2/members/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/folders/2")

	if got := st.folderDeviceIDs("skrin-2"); !slices.Equal(got, []string{"SAM-MAC-1"}) {
		t.Fatalf("skrin-2 devices after removing Alex = %v, want [SAM-MAC-1]", got)
	}
	if got := st.folderType("skrin-2"); got != "sendonly" {
		t.Fatalf("skrin-2 type after removing last Editor = %q, want sendonly", got)
	}
	// Alex's devices must remain paired for Alex's personal folder.
	if !st.hasDevice("ALEX-MAC-1") || !st.hasDevice("ALEX-MAC-2") {
		t.Fatal("expected Alex's devices to remain registered for personal folders")
	}

	// Removing Sam leaves zero remaining members with paired devices, so skrin-2 is removed from Syncthing.
	owner.Delete("/folders/2/members/" + strconv.FormatInt(samID, 10)).AssertRedirect("/folders/2")
	if st.hasFolder("skrin-2") {
		t.Fatal("expected skrin-2 removed from Syncthing once no remaining members have paired devices")
	}
}

func TestFolderTrashAndRestoreSyncLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	st := newFakeSyncthing(t)
	owner := tests.NewWithDataDir(t, dataDir, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Create shared folder (ID 2) and personal folder (ID 3).
	owner.Post("/folders", url.Values{"name": {"Familjen"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	owner.Post("/folders", url.Values{"name": {"Projects"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")

	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")
	alex := owner.NewBrowser()
	alex.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {"another strong password"}}).
		AssertAuthenticated().AssertRedirect("/folders/2")

	ownerID := owner.Get("/").Prop[int64]("user.id")
	alexID := alex.Get("/").Prop[int64]("user.id")

	_, ownerToken := pairTestDevice(t, owner, owner, "Pat Mac", "PAT-MAC-1")
	pairTestDevice(t, owner, alex, "Alex Mac", "ALEX-MAC-1")

	if !st.hasFolder("skrin-2") || !st.hasFolder("skrin-3") {
		t.Fatal("expected both folders configured in Syncthing before trashing")
	}

	// Write a file into shared folder 2 so we verify trashing never deletes files on disk.
	sharedFile := filepath.Join(dataDir, "shared", "2", "photo.txt")
	if err := os.WriteFile(sharedFile, []byte("memories"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Demote owner to Viewer so folder 2 has 0 Editors (Viewer-only), then move folder 2 to Trash via web UI.
	owner.Get("/folders/2").AssertOK()
	owner.Post("/folders/2/members", url.Values{
		"user_id": {strconv.FormatInt(ownerID, 10)},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2")
	owner.Delete("/folders/2").AssertRedirect("/")

	if st.hasFolder("skrin-2") {
		t.Fatal("expected skrin-2 removed from Syncthing immediately on web Trash")
	}
	if _, err := os.Stat(sharedFile); err != nil {
		t.Fatalf("expected files on disk preserved when folder is trashed: %v", err)
	}

	// Move folder 3 to Trash via agent API (pair.DeleteFolder) and verify it also stops syncing immediately.
	delReq, _ := http.NewRequest(http.MethodDelete, "/api/agent/folders/3", nil)
	delReq.Header.Set("Authorization", "Bearer "+ownerToken)
	owner.NewBrowser().Do(delReq).AssertStatus(http.StatusNoContent)
	if st.hasFolder("skrin-3") {
		t.Fatal("expected skrin-3 removed from Syncthing immediately on agent DeleteFolder")
	}

	// Remove Alex's membership in DB before restoring folder 2 (e.g. only owner still has access).
	if _, err := db.Table("folder_members").
		WhereEq("folder_id", int64(2)).
		WhereEq("user_id", alexID).
		Delete(owner.Context()); err != nil {
		t.Fatal(err)
	}

	// Restore folder 2: only remaining member (owner) gets synced, and direction respects #38 (0 Editors -> sendonly).
	owner.Post("/trash/folders/2/restore", nil).AssertRedirect("/trash")
	if !st.hasFolder("skrin-2") {
		t.Fatal("expected skrin-2 re-added to Syncthing on RestoreFolder")
	}
	if got := st.folderDeviceIDs("skrin-2"); !slices.Equal(got, []string{"PAT-MAC-1"}) {
		t.Fatalf("restored skrin-2 devices = %v, want [PAT-MAC-1]", got)
	}
	if got := st.folderType("skrin-2"); got != "sendonly" {
		t.Fatalf("restored Viewer-only skrin-2 type = %q, want sendonly", got)
	}

	// Restore personal folder 3: resumes as sendreceive for owner's device.
	owner.Post("/trash/folders/3/restore", nil).AssertRedirect("/trash")
	if got := st.folderType("skrin-3"); got != "sendreceive" {
		t.Fatalf("restored personal skrin-3 type = %q, want sendreceive", got)
	}
	if got := st.folderDeviceIDs("skrin-3"); !slices.Equal(got, []string{"PAT-MAC-1"}) {
		t.Fatalf("restored skrin-3 devices = %v, want [PAT-MAC-1]", got)
	}
}

func TestPermanentFolderDeletionRemovesFromSyncthingBeforeDisk(t *testing.T) {
	dataDir := t.TempDir()
	st := newFakeSyncthing(t)
	owner := tests.NewWithDataDir(t, dataDir, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{"name": {"Old Web"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Old Expired"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")
	pairTestDevice(t, owner, owner, "Pat Mac", "PAT-MAC-1")

	webFolderFile := filepath.Join(dataDir, "users", "1-2", "doc.txt")
	purgeFolderFile := filepath.Join(dataDir, "users", "1-3", "doc.txt")
	if err := os.WriteFile(webFolderFile, []byte("web"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(purgeFolderFile, []byte("purge"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate Syncthing being down when both folders were trashed so Syncthing still has them configured.
	st.up.Store(false)
	owner.Delete("/folders/2").AssertRedirect("/")
	owner.Delete("/folders/3").AssertRedirect("/")
	st.up.Store(true)

	if !st.hasFolder("skrin-2") || !st.hasFolder("skrin-3") {
		t.Fatal("expected skrin-2 and skrin-3 still configured in Syncthing prior to permanent delete")
	}

	// 1. If Syncthing is reachable and RemoveFolder fails (500), web DestroyFolder must NOT delete disk files.
	st.failDeleteFolder.Store(true)
	owner.Delete("/trash/folders/2").AssertStatus(http.StatusInternalServerError)
	if _, err := os.Stat(webFolderFile); err != nil {
		t.Fatalf("expected disk files untouched when Syncthing RemoveFolder fails: %v", err)
	}
	st.failDeleteFolder.Store(false)

	// 2. Web DestroyFolder removes skrin-2 from Syncthing BEFORE touching files on disk.
	var fileExistedAtWebRemove bool
	st.mu.Lock()
	st.onDeleteFolder = func(folderID string) {
		if folderID == "skrin-2" {
			_, err := os.Stat(webFolderFile)
			fileExistedAtWebRemove = err == nil
		}
	}
	st.mu.Unlock()

	owner.Delete("/trash/folders/2").AssertRedirect("/trash")
	if !fileExistedAtWebRemove {
		t.Fatal("expected disk file to still exist when RemoveFolder was called by DestroyFolder")
	}
	if st.hasFolder("skrin-2") {
		t.Fatal("expected skrin-2 removed from Syncthing")
	}
	if _, err := os.Stat(filepath.Dir(webFolderFile)); !os.IsNotExist(err) {
		t.Fatalf("expected folder directory removed from disk, err=%v", err)
	}

	// 3. Age folder 3 past retention and verify PurgeExpiredTrash / trash:purge removes skrin-3 from Syncthing BEFORE disk.
	oldTime := time.Now().UTC().Add(-(accounts.TrashRetention + time.Hour))
	f3, err := model.Query[models.Folder]().Find(owner.Context(), int64(3))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(owner.Context(), &f3, db.Values{"deleted_at": oldTime}); err != nil {
		t.Fatal(err)
	}

	svc := services.From(owner.Context())

	// Failing RemoveFolder aborts PurgeExpiredTrash before deleting disk files.
	st.failDeleteFolder.Store(true)
	if _, err := accounts.PurgeExpiredTrash(owner.Context(), svc.Box, svc.Engine, accounts.TrashRetention); err == nil {
		t.Fatal("expected PurgeExpiredTrash to fail when RemoveFolder returns 500")
	}
	if _, err := os.Stat(purgeFolderFile); err != nil {
		t.Fatalf("expected disk file preserved when PurgeExpiredTrash RemoveFolder fails: %v", err)
	}
	st.failDeleteFolder.Store(false)

	var fileExistedAtPurgeRemove bool
	st.mu.Lock()
	st.onDeleteFolder = func(folderID string) {
		if folderID == "skrin-3" {
			_, err := os.Stat(purgeFolderFile)
			fileExistedAtPurgeRemove = err == nil
		}
	}
	st.mu.Unlock()

	owner.Command("trash:purge").AssertSuccessful().AssertOutputContains("1 expired folder(s)")
	if !fileExistedAtPurgeRemove {
		t.Fatal("expected disk file to still exist when RemoveFolder was called by PurgeExpiredTrash")
	}
	if st.hasFolder("skrin-3") {
		t.Fatal("expected skrin-3 removed from Syncthing by PurgeExpiredTrash")
	}
	if _, err := os.Stat(filepath.Dir(purgeFolderFile)); !os.IsNotExist(err) {
		t.Fatalf("expected folder 3 directory removed from disk, err=%v", err)
	}
}

func TestReconcileEngineHealsDowntimeDriftAndDeviceIDSwaps(t *testing.T) {
	st := newFakeSyncthing(t)
	// Seed an unrelated non-Skrin folder that reconciliation must leave alone.
	st.mu.Lock()
	st.folders["default"] = map[string]any{"id": "default", "path": "/tmp/sync"}
	st.mu.Unlock()

	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	}))
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{"name": {"Familjen"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	owner.Post("/folders", url.Values{"name": {"Temp"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")

	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")
	alex := owner.NewBrowser()
	alex.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {"another strong password"}}).
		AssertAuthenticated().AssertRedirect("/folders/2")
	alexID := alex.Get("/").Prop[int64]("user.id")

	patDev1ID, patToken := pairTestDevice(t, owner, owner, "Pat Mac 1", "PAT-OLD-1")
	patDev2ID, _ := pairTestDevice(t, owner, owner, "Pat Old Mac", "PAT-DELETED-2")
	_, _ = pairTestDevice(t, owner, alex, "Alex Mac", "ALEX-MAC-1")
	_ = patDev1ID

	// Verify live Heartbeat engine ID swap immediately removes the stale ID from Syncthing devices and folders.
	swapBody, _ := json.Marshal(map[string]string{"engine_device_id": "PAT-LIVE-1"})
	swapReq, _ := http.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(swapBody))
	swapReq.Header.Set("Authorization", "Bearer "+patToken)
	swapReq.Header.Set("Content-Type", "application/json")
	owner.NewBrowser().Do(swapReq).AssertStatus(http.StatusNoContent)

	if st.hasDevice("PAT-OLD-1") {
		t.Fatal("expected old device ID PAT-OLD-1 removed immediately on live Heartbeat swap")
	}
	if !st.hasDevice("PAT-LIVE-1") {
		t.Fatal("expected new device ID PAT-LIVE-1 added on live Heartbeat swap")
	}
	if got := st.folderDeviceIDs("skrin-2"); slices.Contains(got, "PAT-OLD-1") || !slices.Contains(got, "PAT-LIVE-1") {
		t.Fatalf("expected skrin-2 updated from PAT-OLD-1 to PAT-LIVE-1, got %v", got)
	}

	// Now take Syncthing DOWN and perform every kind of access revocation + device swap while it's down.
	st.up.Store(false)

	// 1. Remove Alex from shared folder 2.
	owner.Get("/folders/2").AssertOK()
	owner.Delete("/folders/2/members/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/folders/2")

	// 2. Move folder 3 to Trash.
	owner.Delete("/folders/3").AssertRedirect("/")

	// 3. Delete Pat's second device.
	owner.Delete("/devices/" + strconv.FormatInt(patDev2ID, 10)).AssertRedirect("/devices")

	// 4. Swap Pat's first device engine ID via Heartbeat while Syncthing is down.
	swapBody2, _ := json.Marshal(map[string]string{"engine_device_id": "PAT-FINAL-1"})
	swapReq2, _ := http.NewRequest(http.MethodPost, "/api/agent/heartbeat", bytes.NewReader(swapBody2))
	swapReq2.Header.Set("Authorization", "Bearer "+patToken)
	swapReq2.Header.Set("Content-Type", "application/json")
	owner.NewBrowser().Do(swapReq2).AssertStatus(http.StatusNoContent)

	svc := services.From(owner.Context())
	if !svc.SyncDirty() {
		t.Fatal("expected Services.SyncDirty() to be true after missed mutations while Syncthing was down")
	}

	// Running sync:reconcile while Syncthing is down exits cleanly without crashing.
	owner.Command("sync:reconcile").AssertSuccessful()

	// Bring Syncthing back UP. Next agent check-in triggers automatic dirty reconciliation!
	st.up.Store(true)
	statusReq, _ := http.NewRequest(http.MethodGet, "/api/agent/status", nil)
	statusReq.Header.Set("Authorization", "Bearer "+patToken)
	owner.NewBrowser().Do(statusReq).AssertOK()

	if svc.SyncDirty() {
		t.Fatal("expected Services.SyncDirty() cleared after successful reconciliation")
	}
	if !st.hasDevice("SERVER-SYNCTHING-ID") {
		t.Fatal("reconcile must never remove Syncthing's own server device ID")
	}
	if st.hasDevice("PAT-DELETED-2") {
		t.Fatal("expected deleted device PAT-DELETED-2 removed once Syncthing came back")
	}
	if st.hasDevice("PAT-LIVE-1") {
		t.Fatal("expected stale swapped device ID PAT-LIVE-1 removed once Syncthing came back")
	}
	if !st.hasDevice("PAT-FINAL-1") || !st.hasDevice("ALEX-MAC-1") {
		t.Fatal("expected current devices PAT-FINAL-1 and ALEX-MAC-1 present in Syncthing")
	}
	if st.hasFolder("skrin-3") {
		t.Fatal("expected trashed folder skrin-3 removed from Syncthing once back up")
	}
	if !st.hasFolder("default") {
		t.Fatal("expected unrelated non-Skrin folder default untouched")
	}
	if got := st.folderDeviceIDs("skrin-2"); !slices.Equal(got, []string{"PAT-FINAL-1"}) {
		t.Fatalf("expected skrin-2 healed to [PAT-FINAL-1], got %v", got)
	}
	if got := st.folderDeviceIDs("skrin-1"); !slices.Equal(got, []string{"PAT-FINAL-1"}) {
		t.Fatalf("expected skrin-1 healed to [PAT-FINAL-1], got %v", got)
	}

	// Running sync:reconcile on an already-synced engine emits zero folder PUTs.
	st.mu.Lock()
	putsBefore := st.folderPuts
	st.mu.Unlock()
	owner.Command("sync:reconcile").AssertSuccessful()
	st.mu.Lock()
	putsAfter := st.folderPuts
	st.mu.Unlock()
	if putsAfter != putsBefore {
		t.Fatalf("expected 0 folder PUTs on clean sync:reconcile run, got %d", putsAfter-putsBefore)
	}

	// Folders are only scanned each time when Syncthing can't watch them.
	st.mu.Lock()
	folders := 0
	for id := range st.folders {
		if strings.HasPrefix(id, "skrin-") {
			folders++
		}
	}
	if len(st.scanned) != 0 {
		t.Errorf("watched folders were scanned: %v", st.scanned)
	}
	st.watchError = "no space left on device"
	st.mu.Unlock()
	owner.Command("sync:reconcile").AssertSuccessful()
	st.mu.Lock()
	if folders == 0 || len(st.scanned) != folders {
		t.Errorf("scanned %v, want Skrin's %d folders", st.scanned, folders)
	}
	st.watchError = ""
	st.mu.Unlock()
}
