package feature_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/bootstrap"
	"app/models"
	"app/services"
	"app/tests"
)

type liveApp struct {
	app     *laravel.App
	srv     *httptest.Server
	browser *webtest.Client
	svc     *services.Services
}

func newLiveApp(t *testing.T, extraEnv map[string]string) *liveApp {
	t.Helper()

	dir := t.TempDir()
	envMap := map[string]string{
		"APP_ENV":           "testing",
		"APP_DEBUG":         "true",
		"APP_KEY":           crypt.GenerateKey(crypt.AES256CBC),
		"BCRYPT_ROUNDS":     "4",
		"CACHE_STORE":       "memory",
		"DATABASE_URL":      "sqlite:" + filepath.Join(dir, "skrin.sqlite"),
		"OTEL_SDK_DISABLED": "true",
		"QUEUE_CONNECTION":  "sync",
		"SESSION_DRIVER":    "memory",
		"SKRIN_DATA_DIR":    filepath.Join(dir, "data"),
	}
	maps.Copy(envMap, extraEnv)

	opts := bootstrap.Options()
	opts.Env = config.NewEnv(envMap)
	opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))

	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	if err := app.Call(t.Context(), console.New(nil, io.Discard, io.Discard), "migrate", "--force"); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)

	return &liveApp{
		app:     app,
		srv:     srv,
		browser: webtest.New(t, app),
		svc:     services.From(app.Context(t.Context())),
	}
}

func (l *liveApp) pairDevice(t *testing.T, browser *webtest.Client, name, engineID string) (int64, string) {
	t.Helper()
	code := browser.Post("/devices/pairings", url.Values{"name": {name}}).
		AssertRedirect("/devices").AssertInertia("Devices").Prop[string]("pairingCode")
	payload, _ := json.Marshal(map[string]string{
		"code":             code,
		"name":             name,
		"engine_device_id": engineID,
	})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, l.srv.URL+"/api/pair", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := l.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("pair failed (%d): %s", res.StatusCode, string(body))
	}
	var reply struct {
		DeviceID    int64  `json:"device_id"`
		DeviceToken string `json:"device_token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return reply.DeviceID, reply.DeviceToken
}

func (l *liveApp) agentFolders(t *testing.T, token string) []struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	FolderID string `json:"folder_id"`
} {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, l.srv.URL+"/api/agent/status", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := l.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status returned %d", res.StatusCode)
	}
	var reply struct {
		Folders []struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Role     string `json:"role"`
			FolderID string `json:"folder_id"`
		} `json:"folders"`
	}
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return reply.Folders
}

type sseClient struct {
	events   chan string
	comments chan string
	done     chan struct{}
	cancel   context.CancelFunc
}

func (l *liveApp) openEventStream(t *testing.T, token string) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.srv.URL+"/api/agent/events", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")

	res, err := l.srv.Client().Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		cancel()
		t.Fatalf("GET /api/agent/events status = %d, want 200", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		_ = res.Body.Close()
		cancel()
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	c := &sseClient{
		events:   make(chan string, 32),
		comments: make(chan string, 32),
		done:     make(chan struct{}),
		cancel:   cancel,
	}
	t.Cleanup(c.close)

	go func() {
		defer close(c.done)
		defer func() { _ = res.Body.Close() }()

		scanner := bufio.NewScanner(res.Body)
		var name string
		var hasData bool
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if hasData {
					if name == "" {
						name = "message"
					}
					c.events <- name
				}
				name = ""
				hasData = false
				continue
			}
			if strings.HasPrefix(line, ":") {
				select {
				case c.comments <- line:
				default:
				}
				continue
			}
			field, val, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			val = strings.TrimPrefix(val, " ")
			switch field {
			case "event":
				name = val
			case "data":
				hasData = true
			}
		}
	}()

	return c
}

func (c *sseClient) close() {
	c.cancel()
	<-c.done
}

func (c *sseClient) expectEvent(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-c.events:
		if got != want {
			t.Fatalf("got SSE event %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for SSE event %q", want)
	}
}

func (c *sseClient) assertNoEvent(t *testing.T, wait time.Duration) {
	t.Helper()
	select {
	case got := <-c.events:
		t.Fatalf("unexpected SSE event %q", got)
	case <-time.After(wait):
	}
}

func (c *sseClient) expectClosed(t *testing.T) {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE stream to close")
	}
}

func waitSubscriberCount(t *testing.T, svc *services.Services, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.AgentSubscriberCount() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("AgentSubscriberCount() = %d, want %d", svc.AgentSubscriberCount(), want)
}

func TestAgentEventsAuthAndQuietLogging(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	logger := slog.New(slog.NewJSONHandler(&log, nil))

	owner := tests.New(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Logger = logger
	}))
	slog.SetDefault(logger)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	_ = requestLines(t, &log)

	// Missing and invalid bearer tokens are rejected with 401 and logged.
	owner.Get("/api/agent/events").AssertStatus(http.StatusUnauthorized)
	badReq, _ := http.NewRequest(http.MethodGet, "/api/agent/events", nil)
	badReq.Header.Set("Authorization", "Bearer bogus-token")
	owner.NewBrowser().Do(badReq).AssertStatus(http.StatusUnauthorized)

	lines := requestLines(t, &log)
	if len(lines) != 2 || lines[0]["route"] != "/api/agent/events" || lines[1]["route"] != "/api/agent/events" {
		t.Fatalf("expected 2 logged 401 lines for /api/agent/events, got %v", lines)
	}

	// HEAD against /api/agent/events succeeds without leaking a subscriber and stays quiet in logs.
	_, token := pairTestDevice(t, owner, owner, "Pat Mac", "PAT-HEAD-1")
	_ = requestLines(t, &log)

	headReq, _ := http.NewRequest(http.MethodHead, "/api/agent/events", nil)
	headReq.Header.Set("Authorization", "Bearer "+token)
	owner.NewBrowser().Do(headReq).AssertOK()

	if got := services.From(owner.Context()).AgentSubscriberCount(); got != 0 {
		t.Fatalf("AgentSubscriberCount() after HEAD = %d, want 0", got)
	}
	if lines := requestLines(t, &log); len(lines) != 0 {
		t.Fatalf("expected healthy /api/agent/events to be quiet in logs, got %v", lines)
	}
}

func TestAgentEventsPushFolderChangesToAffectedUsers(t *testing.T) {
	live := newLiveApp(t, nil)

	owner := live.browser
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Invite a family member (Alex).
	inviteURL := owner.Post("/people/invites", url.Values{
		"email": {"alex@family.local"},
	}).AssertRedirect("/admin/people").AssertInertia("People").Prop[string]("inviteUrl")

	alex := owner.NewBrowser()
	alex.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"alex password 123"},
	}).AssertRedirect("/")
	alexID := alex.Get("/").Prop[int64]("user.id")

	// Pair two Macs for Pat and one for Alex.
	_, patToken1 := live.pairDevice(t, owner, "Pat MacBook", "PAT-MAC-1")
	_, patToken2 := live.pairDevice(t, owner, "Pat Studio", "PAT-MAC-2")
	_, alexToken := live.pairDevice(t, alex, "Alex Mac", "ALEX-MAC-1")

	patStream := live.openEventStream(t, patToken1)
	patStream.expectEvent(t, "connected")
	alexStream := live.openEventStream(t, alexToken)
	alexStream.expectEvent(t, "connected")
	waitSubscriberCount(t, live.svc, 2)

	// 1. Creating a personal folder notifies Pat only.
	owner.Post("/folders", url.Values{
		"name": {"Notes"},
		"kind": {models.FolderKindPersonal},
	}).AssertRedirect("/")
	patStream.expectEvent(t, "folders-changed")
	alexStream.assertNoEvent(t, 60*time.Millisecond)

	// 2. Creating a shared folder notifies Pat only.
	owner.Post("/folders", url.Values{
		"name": {"Familjen"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/4")
	patStream.expectEvent(t, "folders-changed")
	alexStream.assertNoEvent(t, 60*time.Millisecond)

	// 3. Sharing the folder with Alex as Viewer notifies Alex immediately.
	owner.Get("/folders/4").AssertOK()
	owner.Post("/folders/4/members", url.Values{
		"user_id": {strconv.FormatInt(alexID, 10)},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/4")
	alexStream.expectEvent(t, "folders-changed")

	found := false
	for _, f := range live.agentFolders(t, alexToken) {
		if f.ID == 4 && f.Name == "Familjen" && f.Role == models.MemberRoleViewer {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected Alex to see shared folder 4 as viewer, got %+v", live.agentFolders(t, alexToken))
	}

	// 4. Promoting Alex to Editor notifies Alex immediately.
	owner.Post("/folders/4/members", url.Values{
		"user_id": {strconv.FormatInt(alexID, 10)},
		"role":    {models.MemberRoleEditor},
	}).AssertRedirect("/folders/4")
	alexStream.expectEvent(t, "folders-changed")

	// 5. Soft-deleting the shared folder notifies BOTH Pat and Alex.
	owner.Delete("/folders/4").AssertRedirect("/")
	patStream.expectEvent(t, "folders-changed")
	alexStream.expectEvent(t, "folders-changed")

	// 6. Restoring the shared folder from Trash notifies BOTH Pat and Alex.
	owner.Post("/trash/folders/4/restore", url.Values{}).AssertRedirect("/trash")
	patStream.expectEvent(t, "folders-changed")
	alexStream.expectEvent(t, "folders-changed")

	// 7. Folder metadata change (e.g. rename) pushes to all folder members.
	ctx := live.app.Context(t.Context())
	folder, err := model.Query[models.Folder]().Find(ctx, int64(4))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &folder, db.Values{"name": "Family Archive"}); err != nil {
		t.Fatal(err)
	}
	live.svc.NotifyAgentFolder(ctx, folder)
	patStream.expectEvent(t, "folders-changed")
	alexStream.expectEvent(t, "folders-changed")

	// 8. Removing Alex from the shared folder notifies Alex immediately.
	owner.From("/folders/4").Delete("/folders/4/members/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/folders/4")
	alexStream.expectEvent(t, "folders-changed")

	// 9. Creating and deleting a folder via agent API on Pat's second Mac notifies Pat's first Mac.
	createBody, _ := json.Marshal(map[string]string{"name": "From Mac 2", "kind": "personal"})
	createReq, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, live.srv.URL+"/api/agent/folders", bytes.NewReader(createBody))
	createReq.Header.Set("Authorization", "Bearer "+patToken2)
	createReq.Header.Set("Content-Type", "application/json")
	createRes, err := live.srv.Client().Do(createReq)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(createRes.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	_ = createRes.Body.Close()
	if createRes.StatusCode != http.StatusCreated {
		t.Fatalf("agent create folder status = %d", createRes.StatusCode)
	}
	patStream.expectEvent(t, "folders-changed")

	delReq, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, live.srv.URL+"/api/agent/folders/"+strconv.FormatInt(created.ID, 10), nil)
	delReq.Header.Set("Authorization", "Bearer "+patToken2)
	delRes, err := live.srv.Client().Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = delRes.Body.Close()
	if delRes.StatusCode != http.StatusNoContent {
		t.Fatalf("agent delete folder status = %d", delRes.StatusCode)
	}
	patStream.expectEvent(t, "folders-changed")

	// Closing client connections cleans up all subscribers.
	patStream.close()
	alexStream.close()
	waitSubscriberCount(t, live.svc, 0)
}

func TestAgentEventsDisconnectsOnRevocationAndSendsKeepAlives(t *testing.T) {
	live := newLiveApp(t, nil)
	live.svc.AgentEventKeepAlive = 25 * time.Millisecond

	owner := live.browser
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	inviteURL := owner.Post("/people/invites", url.Values{
		"email": {"alex@family.local"},
	}).AssertRedirect("/admin/people").AssertInertia("People").Prop[string]("inviteUrl")
	alex := owner.NewBrowser()
	alex.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"alex password 123"},
	}).AssertRedirect("/")
	alexID := alex.Get("/").Prop[int64]("user.id")

	patDevID, patToken := live.pairDevice(t, owner, "Pat Mac", "PAT-KEEP-1")
	stream := live.openEventStream(t, patToken)
	stream.expectEvent(t, "connected")

	// Keepalive comments arrive when quiet.
	select {
	case <-stream.comments:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE keepalive comment")
	}

	// Re-pairing the same Mac closes the old token's stream cleanly.
	_, newPatToken := live.pairDevice(t, owner, "Pat Mac", "PAT-KEEP-1")
	stream.expectClosed(t)
	waitSubscriberCount(t, live.svc, 0)

	// Old token is rejected; new token connects.
	oldReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, live.srv.URL+"/api/agent/events", nil)
	oldReq.Header.Set("Authorization", "Bearer "+patToken)
	oldRes, err := live.srv.Client().Do(oldReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = oldRes.Body.Close()
	if oldRes.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want 401", oldRes.StatusCode)
	}

	stream2 := live.openEventStream(t, newPatToken)
	stream2.expectEvent(t, "connected")
	waitSubscriberCount(t, live.svc, 1)

	// Deleting the device closes its stream immediately.
	owner.Delete("/devices/" + strconv.FormatInt(patDevID, 10)).AssertRedirect("/devices")
	stream2.expectClosed(t)
	waitSubscriberCount(t, live.svc, 0)

	// Blocking Alex closes Alex's stream immediately and refuses reconnect with 403.
	_, alexToken := live.pairDevice(t, alex, "Alex Mac", "ALEX-BLOCK-1")
	alexStream := live.openEventStream(t, alexToken)
	alexStream.expectEvent(t, "connected")
	waitSubscriberCount(t, live.svc, 1)

	owner.Post("/people/block/"+strconv.FormatInt(alexID, 10), url.Values{}).AssertRedirect("/admin/people")
	alexStream.expectClosed(t)
	waitSubscriberCount(t, live.svc, 0)

	blockedReq, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, live.srv.URL+"/api/agent/events", nil)
	blockedReq.Header.Set("Authorization", "Bearer "+alexToken)
	blockedRes, err := live.srv.Client().Do(blockedReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = blockedRes.Body.Close()
	if blockedRes.StatusCode != http.StatusForbidden {
		t.Fatalf("blocked user events status = %d, want 403", blockedRes.StatusCode)
	}

	// Unblocking lets Alex reconnect, and removing Alex disconnects the stream again.
	owner.Delete("/people/block/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/admin/people")
	alexStream2 := live.openEventStream(t, alexToken)
	alexStream2.expectEvent(t, "connected")
	waitSubscriberCount(t, live.svc, 1)

	owner.Delete("/people/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/admin/people")
	alexStream2.expectClosed(t)
	waitSubscriberCount(t, live.svc, 0)
}
