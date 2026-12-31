package feature_test

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	_ "modernc.org/sqlite"

	"app/bootstrap"
	"app/database/migrations"
	"app/health"
	"app/internal/alerts"
	"app/internal/storage"
	"app/models"
	"app/services"
	"app/tests"
)

const gib = int64(1) << 30

// fakeEngine is a Syncthing that answers only what the health check asks.
type fakeEngine struct {
	up      atomic.Bool
	mu      sync.Mutex
	conns   map[string]map[string]any
	failing map[string]bool
	// sequence is the change counter every folder reports.
	sequence int
	srv      *httptest.Server
}

func newFakeEngine(t *testing.T) *fakeEngine {
	t.Helper()
	e := &fakeEngine{conns: map[string]map[string]any{}, failing: map[string]bool{}}
	e.up.Store(true)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !e.up.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		switch r.URL.Path {
		case "/rest/system/ping":
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case "/rest/system/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{"connections": e.conns})
		case "/rest/config/folders":
			list := []map[string]any{{"id": "skrin-1", "path": "/data/users/1/Zebrafish"}, {"id": "skrin-2"}, {"id": "skrin-3"}}
			_ = json.NewEncoder(w).Encode(list)
		case "/rest/db/status":
			folder := r.URL.Query().Get("folder")
			if e.failing[folder] {
				_ = json.NewEncoder(w).Encode(map[string]any{"state": "error", "errors": 2, "pullErrors": 2, "error": "/data/users/1/Zebrafish/Quokka holiday.jpg: permission denied"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "idle", "sequence": e.sequence})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(e.srv.Close)

	return e
}

// hookRequest is one message the receiver got.
type hookRequest struct {
	Path   string
	Header http.Header
	Body   string
}

// receiver stands in for the owner's ntfy or webhook.
type receiver struct {
	status atomic.Int32
	mu     sync.Mutex
	got    []hookRequest
	srv    *httptest.Server
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	rc := &receiver{}
	rc.status.Store(http.StatusOK)
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rc.mu.Lock()
		rc.got = append(rc.got, hookRequest{Path: r.URL.Path, Header: r.Header.Clone(), Body: string(body)})
		rc.mu.Unlock()
		w.WriteHeader(int(rc.status.Load()))
	}))
	t.Cleanup(rc.srv.Close)

	return rc
}

func (rc *receiver) requests() []hookRequest {
	rc.mu.Lock()
	defer rc.mu.Unlock()

	return append([]hookRequest(nil), rc.got...)
}

// delivered returns the JSON bodies of the messages that went through, in order.
func (rc *receiver) delivered(t *testing.T) []map[string]string {
	t.Helper()
	var out []map[string]string
	for _, r := range rc.requests() {
		var body map[string]string
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			t.Fatalf("body %q: %v", r.Body, err)
		}
		out = append(out, body)
	}

	return out
}

type alertsEnv struct {
	t       *testing.T
	owner   *laraveltest.Client
	dataDir string
	engine  *fakeEngine
	hook    *receiver
	checker *health.Checker
	base    time.Time

	mu    sync.Mutex
	disks map[string]storage.DiskUsage
	same  bool
}

const hookSecret = "tk_s3cret-token-9f2"

func newAlertsEnv(t *testing.T, withSync bool, more ...map[string]string) *alertsEnv {
	t.Helper()
	env := &alertsEnv{t: t, dataDir: t.TempDir(), hook: newReceiver(t), base: time.Now().UTC(), same: true, disks: map[string]storage.DiskUsage{}}
	vars := map[string]string{"APP_KEY": passkeyAppKey, "APP_URL": "http://skrin.test"}
	for _, m := range more {
		for k, v := range m {
			vars[k] = v
		}
	}
	if withSync {
		env.engine = newFakeEngine(t)
		vars["SKRIN_SYNCTHING_URL"] = env.engine.srv.URL
		vars["SKRIN_SYNCTHING_API_KEY"] = "test-key"
	}
	env.owner = tests.NewWithDataDir(t, env.dataDir, laraveltest.Env(vars))
	setupOwner(t, env.owner)

	env.checker = health.NewChecker(services.From(env.owner.Context()))
	env.checker.Disk = func(path string) (storage.DiskUsage, bool) {
		env.mu.Lock()
		defer env.mu.Unlock()
		u, ok := env.disks[path]
		if !ok {
			return storage.DiskUsage{FreeBytes: 500 * gib, TotalBytes: 1000 * gib}, true
		}
		return u, u.TotalBytes > 0
	}
	env.checker.SameDisk = func(string, string) (bool, bool) {
		env.mu.Lock()
		defer env.mu.Unlock()
		return env.same, true
	}

	return env
}

func (env *alertsEnv) hookURL() string {
	return env.hook.srv.URL + "/hook?token=" + hookSecret
}

func (env *alertsEnv) useHook() {
	env.t.Helper()
	env.owner.PutJSON("/settings/messages", map[string]any{
		"enabled": true, "format": "json", "webhook_url": env.hookURL(),
	}).AssertRedirect("/admin")
}

func (env *alertsEnv) setDisk(path string, free, total int64) {
	env.mu.Lock()
	defer env.mu.Unlock()
	env.disks[path] = storage.DiskUsage{FreeBytes: free, TotalBytes: total}
}

func (env *alertsEnv) check(at time.Duration) {
	env.t.Helper()
	if err := env.checker.Check(env.owner.Context(), env.base.Add(at)); err != nil {
		env.t.Fatalf("check at %v: %v", at, err)
	}
}

// assertMessages compares the kind and state of every delivered message.
func (env *alertsEnv) assertMessages(want ...string) []map[string]string {
	env.t.Helper()
	got := env.hook.delivered(env.t)
	var have []string
	for _, m := range got {
		have = append(have, m["kind"]+" "+m["state"])
	}
	if strings.Join(have, ", ") != strings.Join(want, ", ") {
		env.t.Fatalf("messages = %v, want %v", have, want)
	}

	return got
}

func (env *alertsEnv) addDevice(userID int64, name, engineID string, lastSeen time.Time) models.Device {
	env.t.Helper()
	d := models.Device{UserID: userID, Name: name, Kind: "mac", EngineDeviceID: engineID, TokenHash: "hash-" + engineID, LastSeenAt: &lastSeen}
	if err := model.Create(env.owner.Context(), &d); err != nil {
		env.t.Fatal(err)
	}

	return d
}

func writeBackup(t *testing.T, path string, modTime time.Time) {
	t.Helper()
	_ = os.Remove(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("CREATE TABLE t (x INTEGER)"); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(path + suffix)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func TestSyncDownSendsOneMessageAfterTenMinutesAndOneWhenSolved(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.useHook()
	env.engine.up.Store(false)

	for minute := range 10 {
		env.check(time.Duration(minute) * time.Minute)
	}
	env.assertMessages()

	env.check(10 * time.Minute)
	env.check(11 * time.Minute)
	env.check(30 * time.Minute)
	got := env.assertMessages("sync started")
	if got[0]["title"] != "Sync has stopped" || got[0]["url"] != "http://skrin.test/admin" {
		t.Fatalf("message = %v", got[0])
	}

	env.engine.up.Store(true)
	env.check(31 * time.Minute)
	env.check(32 * time.Minute)
	got = env.assertMessages("sync started", "sync solved")
	if got[1]["message"] != "Sync on your Skrin server is answering again." {
		t.Fatalf("solved = %v", got[1])
	}
	for _, r := range env.hook.requests() {
		if r.Path != "/hook" {
			t.Fatalf("path = %q", r.Path)
		}
	}

	// The start time survives the check's restarts, since it's stored.
	env.owner.AssertDatabaseHas("alerts", db.Values{"key": "sync", "start_delivery": "sent", "solve_delivery": "sent"})
}

func TestSyncThatComesBackBeforeItsWaitSendsNothing(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.useHook()
	env.engine.up.Store(false)
	env.check(0)
	env.check(9 * time.Minute)
	env.engine.up.Store(true)
	env.check(10 * time.Minute)
	env.engine.up.Store(false)
	env.check(11 * time.Minute)
	env.check(20 * time.Minute)
	env.assertMessages()
	env.check(21 * time.Minute)
	env.assertMessages("sync started")
}

func TestAServerWithoutSyncNeverReportsSync(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	for hour := range 3 {
		env.check(time.Duration(hour) * time.Hour)
	}
	env.assertMessages()
	env.owner.AssertDatabaseCount("alerts", 0)
	env.owner.Get("/admin").AssertOK().AssertInertia("Server").
		AssertProp("status.sync.configured", false).
		AssertPropCount("status.problems", 0)
}

func TestLowDiskOpensOnceAndClosesOnlyWellAboveTheLimit(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	root := services.From(env.owner.Context()).Box.Root()

	env.setDisk(root, 19*gib, 1000*gib) // limit 20 GB
	env.check(0)
	env.check(time.Minute)
	got := env.assertMessages("disk started")
	if got[0]["message"] != "The disk for your files and Skrin's database has less than 20 GB free. Uploads stop when it's full. Open Admin in Skrin to see more." {
		t.Fatalf("message = %q", got[0]["message"])
	}

	env.setDisk(root, 22*gib, 1000*gib)
	env.check(2 * time.Minute)
	env.setDisk(root, 0, 0) // Can't be read for a moment.
	env.check(3 * time.Minute)
	env.setDisk(root, 19*gib, 1000*gib)
	env.check(4 * time.Minute)
	env.assertMessages("disk started")

	env.setDisk(root, 25*gib, 1000*gib)
	env.check(5 * time.Minute)
	env.assertMessages("disk started", "disk solved")

	// An unreadable disk doesn't open a problem either.
	env.setDisk(root, 0, 0)
	env.check(6 * time.Minute)
	env.assertMessages("disk started", "disk solved")
}

func TestFilesAndStateOnTwoDisksAreTwoProblems(t *testing.T) {
	stateDir := t.TempDir()
	env := newAlertsEnv(t, false, map[string]string{"SKRIN_STATE_DIR": stateDir})
	env.useHook()
	box := services.From(env.owner.Context()).Box
	env.mu.Lock()
	env.same = false
	env.mu.Unlock()

	env.setDisk(box.StateRoot(), 2*gib, 100*gib) // limit 10 GB
	env.check(0)
	got := env.assertMessages("disk started")
	if got[0]["message"] != "The disk for Skrin's database has less than 10 GB free. Uploads stop when it's full. Open Admin in Skrin to see more." {
		t.Fatalf("message = %q", got[0]["message"])
	}
	env.setDisk(box.Root(), gib, 1000*gib)
	env.check(time.Minute)
	got = env.assertMessages("disk started", "disk started")
	if !strings.HasPrefix(got[1]["message"], "The disk for your files has less than 20 GB free.") {
		t.Fatalf("message = %q", got[1]["message"])
	}
	env.owner.Get("/admin").AssertOK().AssertPropCount("status.problems", 2)

	// SKRIN_MIN_FREE_SPACE raises the limit when it's higher.
	reserved := newAlertsEnv(t, false, map[string]string{"SKRIN_MIN_FREE_SPACE": "50G"})
	reserved.useHook()
	reserved.setDisk(services.From(reserved.owner.Context()).Box.Root(), 40*gib, 1000*gib)
	reserved.check(0)
	got = reserved.assertMessages("disk started")
	if !strings.Contains(got[0]["message"], "less than 50 GB free") {
		t.Fatalf("message = %q", got[0]["message"])
	}

	// It says nothing about the disk that only holds the database.
	split := newAlertsEnv(t, false, map[string]string{"SKRIN_MIN_FREE_SPACE": "50G", "SKRIN_STATE_DIR": t.TempDir()})
	split.useHook()
	split.mu.Lock()
	split.same = false
	split.mu.Unlock()
	split.setDisk(services.From(split.owner.Context()).Box.StateRoot(), 30*gib, 100*gib)
	split.check(0)
	split.assertMessages()
}

func TestDeviceAwayFourteenDaysAndRemovedWhileOpen(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.useHook()
	ownerID := userID(t, env.owner)
	away := env.addDevice(ownerID, "Narwhal MacBook", "ENGINE-AWAY", env.base.Add(-13*24*time.Hour))
	env.addDevice(ownerID, "Fresh Mac", "ENGINE-FRESH", env.base)

	env.check(0)
	env.assertMessages()
	env.check(24*time.Hour + time.Minute)
	got := env.assertMessages("device started")
	if got[0]["message"] != "A device hasn't been seen for 14 days. Open Admin in Skrin to see which one." {
		t.Fatalf("message = %q", got[0]["message"])
	}
	env.check(25 * time.Hour)
	env.assertMessages("device started")

	env.owner.Get("/admin").AssertOK().
		AssertProp("status.problems.0.title", "Narwhal MacBook hasn't been seen for a while")

	// Removing the device closes its problem without a message.
	if _, err := db.Table("devices").WhereEq("id", away.ID).Delete(env.owner.Context()); err != nil {
		t.Fatal(err)
	}
	env.check(26 * time.Hour)
	env.check(27 * time.Hour)
	env.assertMessages("device started")
	env.owner.AssertDatabaseHas("alerts", db.Values{"key": "device:" + strconv.FormatInt(away.ID, 10), "solve_delivery": "skipped"})
	env.owner.Get("/admin").AssertOK().AssertPropCount("status.problems", 0)
}

func TestADeviceThatConnectsAgainIsSolved(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.useHook()
	env.addDevice(userID(t, env.owner), "Narwhal MacBook", "ENGINE-AWAY", env.base.Add(-15*24*time.Hour))
	env.check(0)
	env.engine.mu.Lock()
	env.engine.conns["ENGINE-AWAY"] = map[string]any{"connected": true, "type": "relay-client"}
	env.engine.mu.Unlock()
	env.owner.Get("/admin").AssertOK().AssertProp("status.devices.0.connection", "relay")
	env.check(time.Minute)
	env.assertMessages("device started", "device solved")
}

func TestBlockingThePersonClosesTheirDeviceProblemQuietly(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.useHook()
	person := invitePerson(t, env.owner, "wombat@family.local", "Wombat Person", "wombat password 123")
	personID := userID(t, person)
	env.addDevice(personID, "Narwhal MacBook", "ENGINE-AWAY", env.base.Add(-15*24*time.Hour))
	env.check(0)
	env.assertMessages("device started")

	env.owner.Post("/people/block/"+itoa(personID), nil).AssertRedirect("/admin/people")
	env.check(time.Minute)
	env.assertMessages("device started")
	env.owner.Get("/admin").AssertOK().AssertPropCount("status.devices", 0)
}

func TestDatabaseBackupProblems(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	path := alerts.BackupPath(env.dataDir)

	// Never a backup: shown, but no message.
	env.check(0)
	env.assertMessages()
	env.owner.Get("/admin").AssertOK().AssertProp("status.backup.state", "never")

	// Too old.
	writeBackup(t, path, env.base.Add(-37*time.Hour))
	env.check(time.Minute)
	got := env.assertMessages("backup started")
	if got[0]["title"] != "Database backup is late" {
		t.Fatalf("title = %q", got[0]["title"])
	}

	// A fresh one that's still being written changes nothing yet; once it has
	// settled and passed its check, the problem is solved.
	writeBackup(t, path, env.base.Add(2*time.Minute))
	env.check(3 * time.Minute)
	env.assertMessages("backup started")
	env.check(8 * time.Minute)
	env.assertMessages("backup started", "backup solved")
	env.owner.Get("/admin").AssertOK().AssertProp("status.backup.state", "ok")
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); err == nil {
			t.Fatalf("the check made %s", suffix)
		}
	}

	// Damaged.
	if err := os.WriteFile(path, []byte(strings.Repeat("not sqlite ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	damagedAt := env.base.Add(10 * time.Minute)
	_ = os.Chtimes(path, damagedAt, damagedAt)
	env.check(16 * time.Minute)
	got = env.assertMessages("backup started", "backup solved", "backup started")
	if got[2]["title"] != "Database backup failed its check" {
		t.Fatalf("title = %q", got[2]["title"])
	}
	env.check(17 * time.Minute)
	env.assertMessages("backup started", "backup solved", "backup started")

	// A good one again, then gone.
	writeBackup(t, path, env.base.Add(20*time.Minute))
	env.check(26 * time.Minute)
	env.assertMessages("backup started", "backup solved", "backup started", "backup solved")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	env.check(27 * time.Minute)
	got = env.assertMessages("backup started", "backup solved", "backup started", "backup solved", "backup started")
	if got[4]["title"] != "Database backup is missing" {
		t.Fatalf("title = %q", got[4]["title"])
	}
	env.owner.Get("/admin").AssertOK().AssertProp("status.backup.state", "missing")
}

func TestFailedDeliveriesAreRetriedWithGrowingPauses(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	root := services.From(env.owner.Context()).Box.Root()
	env.hook.status.Store(http.StatusInternalServerError)
	env.setDisk(root, gib, 1000*gib)

	attempts := func() int { return len(env.hook.requests()) }
	env.check(0)
	if attempts() != 1 {
		t.Fatalf("attempts = %d", attempts())
	}
	env.check(30 * time.Second)
	env.check(59 * time.Second)
	if attempts() != 1 {
		t.Fatalf("retried before a minute: %d", attempts())
	}
	env.check(time.Minute) // second attempt; next pause 2 minutes
	env.check(2 * time.Minute)
	if attempts() != 2 {
		t.Fatalf("attempts = %d", attempts())
	}
	env.check(3 * time.Minute) // third; next pause 4 minutes
	env.check(6 * time.Minute)
	if attempts() != 3 {
		t.Fatalf("attempts = %d", attempts())
	}
	env.owner.Get("/admin").AssertOK().
		AssertProp("status.messages.last_delivery.ok", false).
		AssertProp("status.messages.last_delivery.reason", "The address answered with status 500.")

	env.hook.status.Store(http.StatusOK)
	env.check(7 * time.Minute)
	env.check(8 * time.Minute)
	if attempts() != 4 {
		t.Fatalf("attempts = %d", attempts())
	}
	env.owner.AssertDatabaseHas("alerts", db.Values{"kind": "disk", "start_delivery": "sent", "attempts": 0})
}

func TestAProblemSolvedBeforeItsMessageWentOutSendsNeither(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	root := services.From(env.owner.Context()).Box.Root()
	env.hook.status.Store(http.StatusBadGateway)
	env.setDisk(root, gib, 1000*gib)
	env.check(0)
	env.setDisk(root, 500*gib, 1000*gib)
	env.check(time.Minute)

	env.hook.status.Store(http.StatusOK)
	before := len(env.hook.requests())
	for minute := 2; minute < 200; minute += 10 {
		env.check(time.Duration(minute) * time.Minute)
	}
	if len(env.hook.requests()) != before {
		t.Fatalf("sent %d more", len(env.hook.requests())-before)
	}
	env.owner.AssertDatabaseHas("alerts", db.Values{"kind": "disk", "start_delivery": "skipped", "solve_delivery": "skipped"})
}

func TestWithoutAnAddressProblemsWaitOnThePage(t *testing.T) {
	env := newAlertsEnv(t, false)
	root := services.From(env.owner.Context()).Box.Root()
	path := alerts.BackupPath(env.dataDir)

	// One problem comes and goes while no address is set; another stays.
	writeBackup(t, path, env.base.Add(-40*time.Hour))
	env.check(0)
	writeBackup(t, path, env.base.Add(-10*time.Minute))
	env.check(time.Minute)
	env.setDisk(root, gib, 1000*gib)
	env.check(2 * time.Minute)
	env.assertMessages()
	env.owner.Get("/admin").AssertOK().
		AssertProp("status.messages.on", false).
		AssertPropCount("status.problems", 1).
		AssertProp("status.problems.0.title", "Disk space is low")

	// Turned off, nothing is sent either.
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": false, "format": "json", "webhook_url": env.hookURL()}).AssertRedirect("/admin")
	env.check(3 * time.Minute)
	env.assertMessages()

	// Once on, only the open problem goes out.
	env.useHook()
	env.check(4 * time.Minute)
	env.assertMessages("disk started")
}

func TestStatusAndMessageRoutesAreForTheOwnerOnly(t *testing.T) {
	env := newAlertsEnv(t, false)
	member := invitePerson(t, env.owner, "alex@family.local", "Alex", "alex password 123")

	member.Get("/admin").AssertForbidden()
	member.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": env.hookURL()}).AssertForbidden()
	member.PostJSON("/settings/messages/test", map[string]any{"format": "ntfy", "webhook_url": env.hookURL()}).AssertForbidden()
	if len(env.hook.requests()) != 0 {
		t.Fatal("a member sent a message")
	}
	env.owner.Get("/admin").AssertOK().AssertInertia("Server")

	guest := env.owner.NewBrowser()
	guest.Get("/admin").AssertRedirect("/login")
}

func TestTheAddressNeverLeavesTheServer(t *testing.T) {
	env := newAlertsEnv(t, false)
	secretURL := strings.Replace(env.hook.srv.URL, "http://", "http://owner:hunter2-pw@", 1) + "/topic-x7?auth=" + hookSecret
	secrets := []string{"hunter2-pw", hookSecret, "topic-x7"}
	assertClean := func(where, text string) {
		t.Helper()
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Fatalf("%s holds %q", where, s)
			}
		}
	}

	// A rejected address isn't flashed back.
	bad := strings.Replace(secretURL, "http://", "ftp://", 1)
	res := env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": bad})
	res.AssertUnprocessable()
	assertClean("the validation answer", res.Body)
	assertClean("the settings page after an error", env.owner.Get("/admin").Body)

	saved := env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": secretURL}).
		AssertRedirect("/admin").
		AssertProp("messages.enabled", true).
		AssertProp("messages.has_address", true).
		AssertProp("messages.host", strings.TrimPrefix(env.hook.srv.URL, "http://"))
	assertClean("the settings page", saved.Body)
	assertClean("the status page", env.owner.Get("/admin").Body)

	// Stored encrypted.
	stored, err := model.Query[models.Setting]().WhereEq("key", "webhook_address").First(env.owner.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertClean("the database", stored.Value)

	// A failed test, to the saved address, says why without it.
	env.hook.status.Store(http.StatusUnauthorized)
	test := env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "ntfy", "webhook_url": ""})
	test.AssertStatus(http.StatusBadGateway).
		AssertJSONPath("error", "The test message wasn't delivered. The address answered with status 401.")
	assertClean("the test answer", test.Body)
	if test.Cause != nil {
		assertClean("the test error", test.Cause.Error())
	}

	// An unreachable address doesn't appear in the answer either.
	unreachable := "http://owner:hunter2-pw@127.0.0.1:1/topic-x7?auth=" + hookSecret
	test = env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "json", "webhook_url": unreachable})
	test.AssertStatus(http.StatusBadGateway)
	assertClean("the unreachable answer", test.Body)

	// Delivery failures shown on the page are only reasons.
	env.setDisk(services.From(env.owner.Context()).Box.Root(), gib, 1000*gib)
	env.check(0)
	assertClean("the status page after a failure", env.owner.Get("/admin").Body)
	env.owner.Get("/admin").AssertProp("status.messages.last_delivery.reason", "The address answered with status 401.")
}

func TestTestMessagesUseTheFormOrTheSavedAddressAndAreLimited(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "ntfy", "webhook_url": ""}).
		AssertUnprocessable().AssertJSONPath("error", "Enter the address to send messages to.")

	// Typed but not saved.
	env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "ntfy", "webhook_url": env.hook.srv.URL + "/typed"}).
		AssertOK().AssertJSONPath("ok", true)
	got := env.hook.requests()
	if len(got) != 1 || got[0].Path != "/typed" || got[0].Header.Get("Title") != "Test message from Skrin" || got[0].Header.Get("Click") != "http://skrin.test/admin" {
		t.Fatalf("test = %+v", got)
	}
	env.owner.AssertDatabaseMissing("settings", db.Values{"key": "webhook_address"})

	// Saved, with the field left blank.
	env.useHook()
	env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "json", "webhook_url": ""}).AssertOK()
	got = env.hook.requests()
	if got[1].Path != "/hook" || !strings.Contains(got[1].Body, `"state":"test"`) {
		t.Fatalf("test = %+v", got[1])
	}

	// Five tries in ten minutes, the one without an address included.
	for range 2 {
		env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "json"}).AssertOK()
	}
	env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "json"}).AssertTooManyRequests()
	if len(env.hook.requests()) != 4 {
		t.Fatalf("sent %d", len(env.hook.requests()))
	}
}

func TestSavingMessagesValidatesAndCanTurnThemOff(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": ""}).
		AssertInvalidMessage("webhook_url", "Enter the address to send messages to.")
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": "ntfy.example/topic"}).
		AssertInvalidMessage("webhook_url", "Enter an address that starts with http:// or https://.")
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "carrier-pigeon", "webhook_url": env.hookURL()}).
		AssertInvalid("format")

	env.useHook()
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": false, "format": "json", "webhook_url": ""}).
		AssertRedirect("/admin").AssertProp("messages.enabled", false).AssertProp("messages.has_address", true)
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": false, "format": "json", "clear_address": true}).
		AssertRedirect("/admin").AssertProp("messages.has_address", false)
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "json", "webhook_url": "http://192.168.1.20:8080/skrin"}).
		AssertRedirect("/admin").AssertProp("messages.host", "192.168.1.20:8080")
}

func TestMessagesAndStoredProblemsNameNoFilesFoldersDevicesOrPeople(t *testing.T) {
	env := newAlertsEnv(t, true)
	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": true, "format": "ntfy", "webhook_url": env.hook.srv.URL + "/ntfy"}).AssertRedirect("/admin")
	ctx := env.owner.Context()
	person := invitePerson(t, env.owner, "wombat@family.local", "Wombat Person", "wombat password 123")
	personID := userID(t, person)
	folder := models.Folder{OwnerID: &personID, Kind: models.FolderKindPersonal, Name: "Zebrafish Secrets", DiskPath: "users/" + itoa(personID) + "-zebrafish"}
	if err := model.Create(ctx, &folder); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(env.dataDir, folder.DiskPath, "Quokka holiday.jpg"), 10)
	env.addDevice(personID, "Narwhal MacBook", "ENGINE-NARWHAL", env.base.Add(-20*24*time.Hour))
	env.engine.mu.Lock()
	env.engine.failing["skrin-1"] = true
	env.engine.mu.Unlock()
	root := services.From(ctx).Box.Root()
	path := alerts.BackupPath(env.dataDir)
	writeBackup(t, path, env.base.Add(-40*time.Hour))

	// Every kind starts...
	env.setDisk(root, gib, 1000*gib)
	env.check(0)
	env.engine.up.Store(false)
	env.check(time.Minute)
	env.check(11 * time.Minute)
	// ...and is solved.
	env.engine.up.Store(true)
	env.engine.mu.Lock()
	env.engine.conns["ENGINE-NARWHAL"] = map[string]any{"connected": true, "type": "tcp-server", "address": "203.0.113.9:22000"}
	env.engine.mu.Unlock()
	env.setDisk(root, 500*gib, 1000*gib)
	writeBackup(t, path, env.base)
	env.check(20 * time.Minute)
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := env.base.Add(21 * time.Minute)
	_ = os.Chtimes(path, broken, broken)
	env.check(30 * time.Minute)
	env.owner.PostJSON("/settings/messages/test", map[string]any{"format": "ntfy"}).AssertOK()

	kinds := map[string]int{}
	for _, r := range env.hook.requests() {
		kinds[r.Header.Get("Title")]++
	}
	for _, want := range []string{"Disk space is low", "Disk space is fine again", "A device has been away", "A device is back", "Sync has stopped", "Sync is working again", "Database backup is late", "Database backup is fine again", "Database backup failed its check", "Test message from Skrin"} {
		if kinds[want] != 1 {
			t.Errorf("%q sent %d times; all: %v", want, kinds[want], kinds)
		}
	}

	names := []string{"Wombat", "wombat@", "Pat", "pat@", "Zebrafish", "Quokka", "Narwhal", "ENGINE-NARWHAL", "203.0.113.9", "22000", "permission denied", "/data/"}
	for _, r := range env.hook.requests() {
		all := r.Body
		for k, v := range r.Header {
			all += "\n" + k + ": " + strings.Join(v, ",")
		}
		for _, name := range names {
			if strings.Contains(all, name) {
				t.Fatalf("message %q holds %q", all, name)
			}
		}
	}
	rows, err := model.Query[models.Alert]().Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := json.Marshal(rows)
	snapshot, _ := model.Query[models.Setting]().WhereEq("key", "status_snapshot").First(ctx)
	for _, name := range names {
		if strings.Contains(string(stored), name) || strings.Contains(snapshot.Value, name) {
			t.Fatalf("stored problems hold %q", name)
		}
	}

	// The owner's page names the device and its person, but never paths,
	// IDs, addresses or Syncthing's texts.
	page := env.owner.Get("/admin").AssertOK().AssertProp("status.devices.0.name", "Narwhal MacBook").AssertProp("status.devices.0.connection", "direct")
	for _, hidden := range []string{"Zebrafish", "Quokka", "ENGINE-NARWHAL", "203.0.113.9", "permission denied", "/data/"} {
		if strings.Contains(page.Body, hidden) {
			t.Fatalf("status page holds %q", hidden)
		}
	}
	page.AssertProp("status.sync.folders_failing", 1)
}

func TestTheAlertsMigrationWorksWithTheVersionBefore(t *testing.T) {
	before := migrations.All[:len(migrations.All)-1]
	if before[len(before)-1].Name != "2026_12_27_190000_add_removed_at_to_users" {
		t.Fatal("the alerts migration isn't the newest")
	}
	opts := bootstrap.Options()
	opts.Migrations = before
	dataDir := t.TempDir()
	// A database file, migrated by the version before, as a deploy finds it.
	old := laraveltest.New(t, opts, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "APP_KEY": passkeyAppKey, "BCRYPT_ROUNDS": "4", "CACHE_STORE": "memory",
		"DATABASE_URL": "sqlite:" + filepath.Join(dataDir, "skrin.sqlite"), "OTEL_SDK_DISABLED": "true",
		"QUEUE_CONNECTION": "sync", "SESSION_DRIVER": "memory", "SKRIN_DATA_DIR": dataDir,
	}))
	conn := db.From(old.Context())
	if _, err := (db.Migrator{DB: conn, Migrations: before}).Migrate(old.Context()); err != nil {
		t.Fatal(err)
	}
	setupOwner(t, old)
	old.Get("/admin/people").AssertOK()

	ran, err := db.Migrator{DB: conn, Migrations: migrations.All}.Migrate(old.Context())
	if err != nil || ran != 1 {
		t.Fatalf("migrate = %d, %v", ran, err)
	}
	// The version before finds nothing to do and keeps working.
	if ran, err := (db.Migrator{DB: conn, Migrations: before}).Migrate(old.Context()); err != nil || ran != 0 {
		t.Fatalf("old migrate = %d, %v", ran, err)
	}
	old.Get("/admin/people").AssertOK()
	old.Get("/devices").AssertOK()
	old.Get("/admin").AssertOK()

	// The new check works on the migrated database.
	checker := health.NewChecker(services.From(old.Context()))
	if err := checker.Check(old.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	old.Get("/admin").AssertOK().AssertInertia("Server")
}

// The page answers quickly even when Syncthing hangs.
func TestTheStatusPageDoesntWaitForAHungEngine(t *testing.T) {
	block := make(chan struct{})
	hung := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	t.Cleanup(func() { close(block); hung.Close() })
	owner := tests.New(t, laraveltest.Env(map[string]string{"SKRIN_SYNCTHING_URL": hung.URL, "SKRIN_SYNCTHING_API_KEY": "k"}))
	setupOwner(t, owner)
	start := time.Now()
	owner.Get("/admin").AssertOK().
		AssertProp("status.sync.running", false).
		AssertProp("status.problems.0.title", "Sync isn't answering")
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestAProblemSolvedWhileMessagesAreOffIsntSentLater(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.useHook()
	root := services.From(env.owner.Context()).Box.Root()
	env.setDisk(root, gib, 1000*gib)
	env.check(0)
	env.assertMessages("disk started")

	env.owner.PutJSON("/settings/messages", map[string]any{"enabled": false, "format": "json"}).AssertRedirect("/admin")
	env.setDisk(root, 500*gib, 1000*gib)
	env.check(time.Minute)
	env.useHook()
	env.check(2 * time.Minute)
	env.assertMessages("disk started")
}

func TestStatusSaysWhenTheChecksHaveStopped(t *testing.T) {
	env := newAlertsEnv(t, false)
	env.check(-5 * time.Minute)
	env.owner.Get("/admin").AssertOK().AssertPropCount("status.problems", 0)
	env.check(-11 * time.Minute)
	env.owner.Get("/admin").AssertOK().
		AssertPropCount("status.problems", 1).
		AssertProp("status.problems.0.title", "Skrin has stopped checking the server")
}

func TestAnAwayDeviceSaysWhoCanRemoveIt(t *testing.T) {
	env := newAlertsEnv(t, false)
	person := invitePerson(t, env.owner, "wombat@family.local", "Wombat Person", "wombat password 123")
	env.addDevice(userID(t, env.owner), "A Mac", "ENGINE-MINE", env.base.Add(-15*24*time.Hour))
	env.addDevice(userID(t, person), "B Mac", "ENGINE-THEIRS", env.base.Add(-15*24*time.Hour))
	env.check(0)
	env.owner.Get("/admin").AssertOK().
		AssertProp("status.problems.0.detail", "Open Skrin on it, or remove it in Devices if it's gone.").
		AssertProp("status.problems.1.detail", "It belongs to Wombat Person. Ask them to open Skrin on it, or to remove it in Devices if it's gone.")
}
