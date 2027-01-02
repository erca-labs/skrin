package feature_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/internal/engine"
	"app/internal/realtime"
	"app/models"
	"app/services"
)

func wsURL(srv *httptest.Server, path string) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + path
}

func dialWS(t *testing.T, srv *httptest.Server, path string, cookies []*http.Cookie, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	hdr := http.Header{}
	if origin != "" {
		hdr.Set("Origin", origin)
	}
	if len(cookies) > 0 {
		parts := make([]string, 0, len(cookies))
		for _, c := range cookies {
			parts = append(parts, c.Name+"="+c.Value)
		}
		hdr.Set("Cookie", strings.Join(parts, "; "))
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, wsURL(srv, path), &websocket.DialOptions{HTTPHeader: hdr})
}

type wsClient struct {
	conn   *websocket.Conn
	frames chan map[string]any
	done   chan struct{}
	cancel context.CancelFunc
}

func newWSClient(conn *websocket.Conn) *wsClient {
	ctx, cancel := context.WithCancel(context.Background())
	c := &wsClient{
		conn:   conn,
		frames: make(chan map[string]any, 64),
		done:   make(chan struct{}),
		cancel: cancel,
	}
	go func() {
		defer close(c.done)
		for {
			var msg map[string]any
			if err := wsjson.Read(ctx, conn, &msg); err != nil {
				return
			}
			c.frames <- msg
		}
	}()
	return c
}

func (c *wsClient) close() {
	c.cancel()
	_ = c.conn.CloseNow()
	<-c.done
}

func (c *wsClient) next(t *testing.T, timeout time.Duration) map[string]any {
	t.Helper()
	// Drain any buffered frame before treating closure as an error (the server
	// sends a final revoked frame right before closing the WebSocket).
	select {
	case msg := <-c.frames:
		return msg
	default:
	}

	select {
	case msg := <-c.frames:
		return msg
	case <-c.done:
		select {
		case msg := <-c.frames:
			return msg
		default:
			t.Fatal("WebSocket closed while waiting for frame")
			return nil
		}
	case <-time.After(timeout):
		t.Fatalf("timed out after %s waiting for WS frame", timeout)
		return nil
	}
}

func (c *wsClient) nextOfType(t *testing.T, wantType string, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out waiting for WS frame type %q", wantType)
		}
		msg := c.next(t, remaining)
		if msg["type"] == wantType {
			return msg
		}
	}
}

func (c *wsClient) assertQuiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case msg := <-c.frames:
		t.Fatalf("expected no WS frame within %s, got: %+v", d, msg)
	case <-time.After(d):
	}
}

// signInLive creates a real HTTP cookie jar by posting through the live httptest.Server
// (needed when we want real Set-Cookie headers for WebSocket dials).
func setupOwnerLive(t *testing.T, live *liveApp, name, email, password string) []*http.Cookie {
	t.Helper()
	live.browser.Post("/setup", url.Values{
		"name":     {name},
		"email":    {email},
		"password": {password},
	}).AssertRedirect("/")

	return loginCookiesLive(t, live, email, password)
}

func loginCookiesLive(t *testing.T, live *liveApp, email, password string) []*http.Cookie {
	t.Helper()
	jarClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	// GET /login to grab CSRF token + initial session cookie.
	getRes, err := jarClient.Get(live.srv.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(getRes.Body)
	_ = getRes.Body.Close()

	csrf := extractCSRF(string(bodyBytes))
	cookies := getRes.Cookies()

	form := url.Values{"email": {email}, "password": {password}}
	req, err := http.NewRequest(http.MethodPost, live.srv.URL+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if csrf != "" {
		req.Header.Set("X-CSRF-TOKEN", csrf)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	postRes, err := jarClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = postRes.Body.Close()
	if postRes.StatusCode != http.StatusFound && postRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status = %d, want redirect", postRes.StatusCode)
	}

	merged := mergeCookies(cookies, postRes.Cookies())
	return merged
}

func extractCSRF(html string) string {
	marker := `name="csrf-token" content="`
	_, rest, ok := strings.Cut(html, marker)
	if !ok {
		return ""
	}
	token, _, _ := strings.Cut(rest, `"`)
	return token
}

func mergeCookies(base, updates []*http.Cookie) []*http.Cookie {
	byName := make(map[string]*http.Cookie, len(base)+len(updates))
	for _, c := range base {
		byName[c.Name] = c
	}
	for _, c := range updates {
		byName[c.Name] = c
	}
	out := make([]*http.Cookie, 0, len(byName))
	for _, c := range byName {
		out = append(out, c)
	}
	return out
}

func newFastRealtimeApp(t *testing.T, extraEnv map[string]string) *liveApp {
	t.Helper()
	live := newLiveApp(t, extraEnv)
	live.svc.Realtime.Close()
	live.svc.Realtime = realtime.NewHub(realtime.Options{
		DebounceWindow:  15 * time.Millisecond,
		MaxCoalesceWait: 50 * time.Millisecond,
	})
	t.Cleanup(func() { live.svc.Realtime.Close() })
	return live
}

func TestWebSocketAuthAndStrictOriginValidation(t *testing.T) {
	live := newFastRealtimeApp(t, nil)
	cookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	// 1. Unauthenticated /ws must be rejected (no upgrade).
	if conn, resp, err := dialWS(t, live.srv, "/ws", nil, live.srv.URL); err == nil {
		_ = conn.CloseNow()
		t.Fatal("expected unauthenticated /ws upgrade to fail")
	} else if resp != nil && resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatalf("unexpected 101 for unauthenticated /ws")
	}

	// 2. Cross-origin /ws must be rejected with 403 Forbidden.
	if conn, resp, err := dialWS(t, live.srv, "/ws", cookies, "https://evil.example"); err == nil {
		_ = conn.CloseNow()
		t.Fatal("expected cross-origin /ws upgrade to fail")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %v, want 403", resp)
	}

	// 3. Missing Origin header must be rejected with 403 Forbidden.
	if conn, resp, err := dialWS(t, live.srv, "/ws", cookies, ""); err == nil {
		_ = conn.CloseNow()
		t.Fatal("expected missing-origin /ws upgrade to fail")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing-origin status = %v, want 403", resp)
	}

	// 4. Same-origin authenticated /ws succeeds and sends hello with server_id.
	rawConn, _, err := dialWS(t, live.srv, "/ws", cookies, live.srv.URL)
	if err != nil {
		t.Fatalf("same-origin /ws dial failed: %v", err)
	}
	ws := newWSClient(rawConn)
	hello := ws.next(t, 2*time.Second)
	if hello["type"] != realtime.TypeHello || hello["server_id"] == "" {
		t.Fatalf("unexpected hello frame: %+v", hello)
	}
	if live.svc.Realtime.UserSubscriberCount() != 1 {
		t.Fatalf("UserSubscriberCount = %d, want 1", live.svc.Realtime.UserSubscriberCount())
	}

	// Application-level ping receives pong.
	if err := wsjson.Write(t.Context(), rawConn, map[string]string{"type": "ping"}); err != nil {
		t.Fatalf("write ping: %v", err)
	}
	pong := ws.next(t, 2*time.Second)
	if pong["type"] != "pong" {
		t.Fatalf("expected pong, got %+v", pong)
	}

	// Clean disconnect removes subscriber without leaks.
	ws.close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && live.svc.Realtime.UserSubscriberCount() > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := live.svc.Realtime.UserSubscriberCount(); got != 0 {
		t.Fatalf("UserSubscriberCount after disconnect = %d, want 0", got)
	}
}

func TestWebSocketFolderIsolationHandlerEmitsAndReconnectReplay(t *testing.T) {
	live := newFastRealtimeApp(t, nil)
	ownerCookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	// Invite and create a second member (Alex) who does NOT have access to Pat's private folder 1.
	inviteURL := live.browser.Post("/people/invites", url.Values{"email": {"alex@family.local"}}).
		AssertRedirect("/admin/people").AssertInertia("People").Prop[string]("inviteUrl")
	alexBrowser := webtest.New(t, live.app)
	alexBrowser.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong pass"},
	}).AssertRedirect("/")
	alexCookies := loginCookiesLive(t, live, "alex@family.local", "another strong pass")

	patRaw, _, err := dialWS(t, live.srv, "/ws", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat ws dial: %v", err)
	}
	patWS := newWSClient(patRaw)
	defer patWS.close()
	helloPat := patWS.next(t, 2*time.Second)
	serverID := helloPat["server_id"].(string)

	alexRaw, _, err := dialWS(t, live.srv, "/ws", alexCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("alex ws dial: %v", err)
	}
	alexWS := newWSClient(alexRaw)
	defer alexWS.close()
	_ = alexWS.next(t, 2*time.Second)

	// Pat creates a directory in private folder 1 with a tab client ID header.
	req, _ := http.NewRequest(http.MethodPost, "/folders/1/directories", strings.NewReader(url.Values{"dir": {""}, "name": {"Notes"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(services.ClientIDHeader, "tab-pat-1")
	live.browser.Do(req).AssertStatus(http.StatusFound)

	msg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	if msg["origin"] != "tab-pat-1" {
		t.Fatalf("origin = %v, want tab-pat-1", msg["origin"])
	}
	payload := msg["payload"].(map[string]any)
	upserts := payload["upserts"].([]any)
	if len(upserts) != 1 || upserts[0].(map[string]any)["path"] != "Notes" {
		t.Fatalf("unexpected upserts: %+v", upserts)
	}
	seqAfterMkdir := uint64(msg["seq"].(float64))

	// Alex must NOT receive any event for Pat's private folder.
	alexWS.assertQuiet(t, 150*time.Millisecond)

	// Rename Notes -> Docs.
	live.browser.Put("/folders/1/rename", url.Values{"path": {"Notes"}, "name": {"Docs"}}).AssertOK()
	renameMsg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	renames := renameMsg["payload"].(map[string]any)["renames"].([]any)
	if len(renames) != 1 || renames[0].(map[string]any)["to"] != "Docs" {
		t.Fatalf("unexpected rename delta: %+v", renameMsg)
	}

	// Disconnect Pat, create a file while disconnected, then reconnect with ?since=<seq>&server=<serverID>.
	patWS.close()
	live.browser.Post("/folders/1/directories", url.Values{"dir": {"Docs"}, "name": {"Missed"}}).AssertOK()
	time.Sleep(60 * time.Millisecond) // allow debounce flush

	patRaw2, _, err := dialWS(t, live.srv, fmt.Sprintf("/ws?since=%d&server=%s", seqAfterMkdir, serverID), ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat reconnect: %v", err)
	}
	patWS2 := newWSClient(patRaw2)
	defer patWS2.close()
	hello2 := patWS2.next(t, 2*time.Second)
	if hello2["payload"].(map[string]any)["resync"] != false {
		t.Fatalf("expected replay without full resync, got %+v", hello2)
	}
	// Replay must deliver the Docs/Missed directory created while disconnected.
	foundMissed := false
	deadline := time.Now().Add(2 * time.Second)
	for !foundMissed && time.Now().Before(deadline) {
		replayed := patWS2.nextOfType(t, realtime.TypeFolderEntries, time.Until(deadline))
		if uint64(replayed["seq"].(float64)) <= seqAfterMkdir {
			t.Fatalf("replayed seq %v <= %d", replayed["seq"], seqAfterMkdir)
		}
		if upserts, ok := replayed["payload"].(map[string]any)["upserts"].([]any); ok {
			for _, raw := range upserts {
				if raw.(map[string]any)["path"] == "Docs/Missed" {
					foundMissed = true
					break
				}
			}
		}
	}
	if !foundMissed {
		t.Fatal("expected replay to include Docs/Missed created while disconnected")
	}

	// Reconnecting with a different server ID (simulated server restart) signals resync: true.
	patRaw3, _, err := dialWS(t, live.srv, "/ws?since=1&server=previous-boot-id", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat restart reconnect: %v", err)
	}
	patWS3 := newWSClient(patRaw3)
	defer patWS3.close()
	hello3 := patWS3.next(t, 2*time.Second)
	if hello3["payload"].(map[string]any)["resync"] != true {
		t.Fatalf("expected resync=true after server restart, got %+v", hello3)
	}
}

func TestWebSocketRevocationsAccountSessionAndFolderAccess(t *testing.T) {
	live := newFastRealtimeApp(t, nil)
	_ = setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	// Create shared folder (ID 2) and invite Alex as editor.
	live.browser.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	inviteURL := live.browser.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")

	alexBrowser := webtest.New(t, live.app)
	alexBrowser.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {"another strong pass"}}).AssertRedirect("/folders/2")

	alexCookies1 := loginCookiesLive(t, live, "alex@family.local", "another strong pass")

	// 1. Removing Alex from shared folder 2 immediately sends revoked(folder) and closes WS.
	alexRaw, _, err := dialWS(t, live.srv, "/ws", alexCookies1, live.srv.URL)
	if err != nil {
		t.Fatalf("alex ws dial: %v", err)
	}
	alexWS := newWSClient(alexRaw)
	defer alexWS.close()
	_ = alexWS.next(t, 2*time.Second)

	alexUser, err := model.Query[models.User]().WhereEq("email", "alex@family.local").First(live.app.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	live.browser.Delete(fmt.Sprintf("/folders/2/members/%d", alexUser.ID)).AssertOK()

	rev := alexWS.nextOfType(t, realtime.TypeRevoked, 2*time.Second)
	revPayload := rev["payload"].(map[string]any)
	if revPayload["scope"] != realtime.ScopeFolder || revPayload["reason"] != realtime.ReasonFolderUnshared {
		t.Fatalf("unexpected folder revocation payload: %+v", revPayload)
	}
	alexWS.close()

	// 2. Blocking Alex immediately sends revoked(account) and closes WS.
	alexRaw2, _, err := dialWS(t, live.srv, "/ws", alexCookies1, live.srv.URL)
	if err != nil {
		t.Fatalf("alex ws2 dial: %v", err)
	}
	alexWS2 := newWSClient(alexRaw2)
	defer alexWS2.close()
	_ = alexWS2.next(t, 2*time.Second)

	live.browser.Post(fmt.Sprintf("/people/block/%d", alexUser.ID), nil).AssertRedirect("/admin/people")

	revBlock := alexWS2.nextOfType(t, realtime.TypeRevoked, 2*time.Second)
	revBlockPayload := revBlock["payload"].(map[string]any)
	if revBlockPayload["scope"] != realtime.ScopeAccount || revBlockPayload["reason"] != realtime.ReasonAccountBlocked {
		t.Fatalf("unexpected block revocation payload: %+v", revBlockPayload)
	}
}

func TestPublicShareWebSocketSecurityConfinementDropAndRevocation(t *testing.T) {
	live := newFastRealtimeApp(t, nil)
	_ = setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	// Prepare nested directories: Photos/Trip (shared) and Photos/Secret (sibling, NOT shared).
	live.browser.Post("/folders/1/directories", url.Values{"dir": {""}, "name": {"Photos"}}).AssertOK()
	live.browser.Post("/folders/1/directories", url.Values{"dir": {"Photos"}, "name": {"Trip"}}).AssertOK()
	live.browser.Post("/folders/1/directories", url.Values{"dir": {"Photos"}, "name": {"Secret"}}).AssertOK()

	// Create password-protected view share on Photos/Trip.
	shareURL := live.browser.Post("/folders/1/shares", url.Values{
		"path":     {"Photos/Trip"},
		"mode":     {models.ShareModeView},
		"password": {"sunset123"},
	}).AssertRedirect("/shares").AssertInertia("Shares").Prop[string]("newShareUrl")
	slug := strings.TrimPrefix(shareURL, "/s/")

	// 1. Cross-origin rejected with 403.
	if conn, resp, err := dialWS(t, live.srv, "/s/"+slug+"/ws", nil, "https://evil.example"); err == nil {
		_ = conn.CloseNow()
		t.Fatal("expected cross-origin share WS to fail")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin share WS status = %v, want 403", resp)
	}

	// 2. Password-locked share rejected with 403 before unlock.
	if conn, resp, err := dialWS(t, live.srv, "/s/"+slug+"/ws", nil, live.srv.URL); err == nil {
		_ = conn.CloseNow()
		t.Fatal("expected locked share WS to fail")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("locked share WS status = %v, want 403", resp)
	}

	// 3. Unlock share via real HTTP cookie flow, then connect to /s/{slug}/ws.
	jarClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	getShare, err := jarClient.Get(live.srv.URL + "/s/" + slug)
	if err != nil {
		t.Fatal(err)
	}
	shareHTML, _ := io.ReadAll(getShare.Body)
	_ = getShare.Body.Close()
	csrf := extractCSRF(string(shareHTML))
	shareCookies := getShare.Cookies()

	unlockReq, _ := http.NewRequest(http.MethodPost, live.srv.URL+"/s/"+slug+"/unlock", strings.NewReader(url.Values{"password": {"sunset123"}}.Encode()))
	unlockReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if csrf != "" {
		unlockReq.Header.Set("X-CSRF-TOKEN", csrf)
	}
	for _, c := range shareCookies {
		unlockReq.AddCookie(c)
	}
	unlockRes, err := jarClient.Do(unlockReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = unlockRes.Body.Close()
	shareCookies = mergeCookies(shareCookies, unlockRes.Cookies())

	shareRaw, _, err := dialWS(t, live.srv, "/s/"+slug+"/ws", shareCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("unlocked share WS dial failed: %v", err)
	}
	shareWS := newWSClient(shareRaw)
	defer shareWS.close()
	_ = shareWS.next(t, 2*time.Second)

	// 4. Changes in sibling Photos/Secret must NEVER appear on Photos/Trip share WS.
	live.browser.Post("/folders/1/directories", url.Values{"dir": {"Photos/Secret"}, "name": {"HiddenDir"}}).AssertOK()
	shareWS.assertQuiet(t, 150*time.Millisecond)

	// 5. Changes inside Photos/Trip arrive with path relative to share root ("Beach") and ZERO folder_id.
	live.browser.Post("/folders/1/directories", url.Values{"dir": {"Photos/Trip"}, "name": {"Beach"}}).AssertOK()
	shareMsg := shareWS.nextOfType(t, realtime.TypeShareEntries, 2*time.Second)
	rawBytes, _ := json.Marshal(shareMsg)
	if strings.Contains(string(rawBytes), "folder_id") || strings.Contains(string(rawBytes), "Photos/Trip") {
		t.Fatalf("share WS leaked internal folder_id or parent prefix: %s", string(rawBytes))
	}
	upserts := shareMsg["payload"].(map[string]any)["upserts"].([]any)
	if len(upserts) != 1 || upserts[0].(map[string]any)["path"] != "Beach" {
		t.Fatalf("unexpected share upserts: %+v", upserts)
	}

	// 6. Deleting share immediately sends revoked(share) and closes WS.
	sh, err := model.Query[models.Share]().WhereEq("slug", slug).First(live.app.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	live.browser.Delete(fmt.Sprintf("/shares/%d", sh.ID)).AssertRedirect("/shares")
	rev := shareWS.nextOfType(t, realtime.TypeRevoked, 2*time.Second)
	if rev["payload"].(map[string]any)["scope"] != realtime.ScopeShare {
		t.Fatalf("expected share revocation, got %+v", rev)
	}
	shareWS.close()

	// 7. Drop share WebSocket receives live quota updates (uploaded_bytes / remaining_bytes).
	dropURL := live.browser.Post("/folders/1/shares", url.Values{
		"path":      {"Photos/Trip"},
		"mode":      {models.ShareModeDrop},
		"max_bytes": {"10 MB"},
	}).AssertRedirect("/shares").AssertInertia("Shares").Prop[string]("newShareUrl")
	dropSlug := strings.TrimPrefix(dropURL, "/s/")

	dropRaw, _, err := dialWS(t, live.srv, "/s/"+dropSlug+"/ws", nil, live.srv.URL)
	if err != nil {
		t.Fatalf("drop share WS dial failed: %v", err)
	}
	dropWS := newWSClient(dropRaw)
	defer dropWS.close()
	_ = dropWS.next(t, 2*time.Second)

	payload := bytes.Repeat([]byte("x"), 2048)
	createReq, _ := http.NewRequest(http.MethodPost, "/s/"+dropSlug+"/uploads", nil)
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", fmt.Sprintf("%d", len(payload)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("guest.jpg")))
	createRes := live.browser.Do(createReq)
	createRes.AssertStatus(http.StatusCreated)
	patchReq, _ := http.NewRequest(http.MethodPatch, createRes.Header.Get("Location"), bytes.NewReader(payload))
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchReq.Header.Set("Upload-Offset", "0")
	live.browser.Do(patchReq).AssertStatus(http.StatusNoContent)

	dropMsg := dropWS.nextOfType(t, realtime.TypeShareDrop, 2*time.Second)
	dp := dropMsg["payload"].(map[string]any)
	if int64(dp["uploaded_bytes"].(float64)) != 2048 {
		t.Fatalf("uploaded_bytes = %v, want 2048", dp["uploaded_bytes"])
	}
	if int64(dp["remaining_bytes"].(float64)) >= int64(dp["max_bytes"].(float64)) {
		t.Fatalf("remaining_bytes did not decrease: %+v", dp)
	}
}

func TestEngineEventsStreamPushesMacChangesToBrowserWS(t *testing.T) {
	pollCount := 0
	fakeST := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/system/ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case "/rest/events":
			pollCount++
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("limit") == "1" {
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": 10, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "idle"}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 11, "type": "RemoteChangeDetected", "data": map[string]any{"folder": "skrin-1", "path": "from-mac.txt", "action": "added"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer fakeST.Close()

	live := newFastRealtimeApp(t, map[string]string{
		"SKRIN_SYNCTHING_URL":     fakeST.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	})
	live.svc.Engine = engine.NewSyncthing(engine.SyncthingConfig{BaseURL: fakeST.URL, APIKey: "test-key"})

	ownerCookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	patRaw, _, err := dialWS(t, live.srv, "/ws", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat ws dial: %v", err)
	}
	patWS := newWSClient(patRaw)
	defer patWS.close()
	_ = patWS.next(t, 2*time.Second)

	// Anchor engine watcher (also broadcasts engine_running=true).
	appCtx := live.app.Context(t.Context())
	if err := live.svc.PollEngineEventsOnce(appCtx, time.Second); err != nil {
		t.Fatalf("anchor PollEngineEventsOnce: %v", err)
	}
	statusMsg := patWS.nextOfType(t, realtime.TypeEngineStatus, 2*time.Second)
	if statusMsg["payload"].(map[string]any)["engine_running"] != true {
		t.Fatalf("expected engine_running=true, got %+v", statusMsg)
	}

	// Simulate Syncthing writing from-mac.txt on disk inside folder 1.
	folder, err := model.Query[models.Folder]().Find(appCtx, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	root, err := live.svc.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "from-mac.txt"), []byte("hello from Finder"), 0o640); err != nil {
		t.Fatal(err)
	}

	// Next poll reads RemoteChangeDetected and pushes folder.entries with empty origin.
	if err := live.svc.PollEngineEventsOnce(appCtx, time.Second); err != nil {
		t.Fatalf("PollEngineEventsOnce: %v", err)
	}

	entryMsg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	if entryMsg["origin"] != nil && entryMsg["origin"] != "" {
		t.Fatalf("expected empty origin for Mac-synced file, got %v", entryMsg["origin"])
	}
	upserts := entryMsg["payload"].(map[string]any)["upserts"].([]any)
	if len(upserts) != 1 || upserts[0].(map[string]any)["name"] != "from-mac.txt" {
		t.Fatalf("unexpected Mac-synced upserts: %+v", upserts)
	}
	if pollCount < 2 {
		t.Fatalf("pollCount = %d, want >= 2", pollCount)
	}
}

func TestWebSocketEncryptedSessionValidates(t *testing.T) {
	live := newFastRealtimeApp(t, map[string]string{
		"SESSION_ENCRYPT": "true",
	})

	ownerCookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	conn, _, err := dialWS(t, live.srv, "/ws", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("ws dial with SESSION_ENCRYPT=true failed: %v", err)
	}
	ws := newWSClient(conn)
	defer ws.close()

	hello := ws.next(t, 2*time.Second)
	if hello["type"] != realtime.TypeHello {
		t.Fatalf("first frame = %+v, want hello (must not revoke encrypted session)", hello)
	}

	// Heartbeat / periodic check must keep the encrypted session alive.
	ws.assertQuiet(t, 120*time.Millisecond)
}

func TestEngineWatcherRecoveryResyncsSubscribers(t *testing.T) {
	var mode int32 // 0=anchor(id=10), 1=fail(503), 2=recover(id=12)
	fakeST := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/system/ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ping":"pong"}`))
		case "/rest/events":
			switch mode {
			case 0:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": 10, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "idle"}},
				})
			case 1:
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
			case 2:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": 12, "type": "StateChanged", "data": map[string]any{"folder": "skrin-1", "to": "idle"}},
				})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer fakeST.Close()

	live := newFastRealtimeApp(t, map[string]string{
		"SKRIN_SYNCTHING_URL":     fakeST.URL,
		"SKRIN_SYNCTHING_API_KEY": "test-key",
	})
	live.svc.Engine = engine.NewSyncthing(engine.SyncthingConfig{BaseURL: fakeST.URL, APIKey: "test-key"})

	ownerCookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")
	patRaw, _, err := dialWS(t, live.srv, "/ws", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat ws dial: %v", err)
	}
	patWS := newWSClient(patRaw)
	defer patWS.close()
	_ = patWS.next(t, 2*time.Second)

	appCtx := live.app.Context(t.Context())

	// 1. Initial startup anchor must NOT send resync.
	if err := live.svc.PollEngineEventsOnce(appCtx, time.Second); err != nil {
		t.Fatalf("initial anchor: %v", err)
	}
	_ = patWS.nextOfType(t, realtime.TypeEngineStatus, 2*time.Second)
	patWS.assertQuiet(t, 80*time.Millisecond)

	// 2. Poll failure resets anchor and arms recovery resync.
	mode = 1
	if err := live.svc.PollEngineEventsOnce(appCtx, time.Second); err == nil {
		t.Fatal("expected poll error on 503")
	}

	// 3. Recovery anchor succeeds and sends resync to connected browsers.
	mode = 2
	if err := live.svc.PollEngineEventsOnce(appCtx, time.Second); err != nil {
		t.Fatalf("recovery anchor: %v", err)
	}
	resyncMsg := patWS.nextOfType(t, realtime.TypeResync, 2*time.Second)
	if resyncMsg["type"] != realtime.TypeResync {
		t.Fatalf("expected resync after recovery anchor, got %+v", resyncMsg)
	}
}

func TestEngineLocalChangeSuppressesWebUploadToast(t *testing.T) {
	live := newFastRealtimeApp(t, nil)
	ownerCookies := setupOwnerLive(t, live, "Pat", "pat@family.local", "correct horse battery")

	patRaw, _, err := dialWS(t, live.srv, "/ws", ownerCookies, live.srv.URL)
	if err != nil {
		t.Fatalf("pat ws dial: %v", err)
	}
	patWS := newWSClient(patRaw)
	defer patWS.close()
	_ = patWS.next(t, 2*time.Second)

	appCtx := live.app.Context(t.Context())
	folder, err := model.Query[models.Folder]().Find(appCtx, int64(1))
	if err != nil {
		t.Fatal(err)
	}
	root, err := live.svc.Box.FolderRoot(folder.DiskPath)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "web-upload.txt")
	if err := os.WriteFile(target, []byte("from browser"), 0o640); err != nil {
		t.Fatal(err)
	}

	// 1. Web upload publishes with origin="tab-web" and a summary.
	live.svc.PublishFolderFilesChanged(appCtx, folder, "tab-web", []string{"web-upload.txt"}, nil, nil, &realtime.ChangeSummary{
		Action: "added",
		Count:  1,
		Name:   "web-upload.txt",
	})
	webMsg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	if webMsg["origin"] != "tab-web" || webMsg["payload"].(map[string]any)["summary"] == nil {
		t.Fatalf("expected web upload with origin and summary, got %+v", webMsg)
	}

	// 2. Syncthing scans the same write and emits LocalChangeDetected: entry update is
	// still sent, but summary is omitted so no remote toast fires for the user's own upload.
	if err := live.svc.HandleEngineEvents(appCtx, []engine.Event{{
		Kind:     engine.EventFilesChanged,
		FolderID: "skrin-1",
		Paths:    []string{"web-upload.txt"},
		Action:   "added",
	}}); err != nil {
		t.Fatal(err)
	}
	echoMsg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	if echoMsg["payload"].(map[string]any)["summary"] != nil {
		t.Fatalf("expected nil summary for Syncthing echo of recent web upload, got %+v", echoMsg["payload"])
	}

	// 3. A later Mac edit changes the file content/size: summary MUST be included.
	if err := os.WriteFile(target, []byte("edited on Mac with different size"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := live.svc.HandleEngineEvents(appCtx, []engine.Event{{
		Kind:     engine.EventFilesChanged,
		FolderID: "skrin-1",
		Paths:    []string{"web-upload.txt"},
		Action:   "changed",
	}}); err != nil {
		t.Fatal(err)
	}
	macMsg := patWS.nextOfType(t, realtime.TypeFolderEntries, 2*time.Second)
	if macMsg["payload"].(map[string]any)["summary"] == nil {
		t.Fatalf("expected non-nil summary for subsequent Mac edit, got %+v", macMsg["payload"])
	}
}
