package alerts

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type received struct {
	method  string
	path    string
	query   string
	header  http.Header
	body    string
	user    string
	pass    string
	hasAuth bool
}

func receiver(t *testing.T, status int) (*httptest.Server, chan received) {
	t.Helper()
	got := make(chan received, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		user, pass, ok := r.BasicAuth()
		got <- received{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(body), user, pass, ok}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(strings.Repeat("x", 1<<20)))
	}))
	t.Cleanup(srv.Close)

	return srv, got
}

func TestNtfyFollowsItsDocs(t *testing.T) {
	srv, got := receiver(t, http.StatusOK)
	m := MessageFor(Problem{Kind: KindSync}, Started, t0, "https://skrin.example/admin")
	if err := NewSender().Send(t.Context(), srv.URL+"/skrin-topic?auth=tk_secret", FormatNtfy, m); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.method != http.MethodPost || r.path != "/skrin-topic" || r.query != "auth=tk_secret" {
		t.Fatalf("request = %s %s?%s", r.method, r.path, r.query)
	}
	if r.body != m.Text {
		t.Fatalf("body = %q", r.body)
	}
	want := map[string]string{
		"Title":    "Sync has stopped",
		"Priority": "high",
		"Tags":     "warning",
		"Click":    "https://skrin.example/admin",
	}
	for k, v := range want {
		if r.header.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, r.header.Get(k), v)
		}
	}

	solved := MessageFor(Problem{Kind: KindSync}, Solved, t0, "")
	_ = NewSender().Send(t.Context(), srv.URL+"/t", FormatNtfy, solved)
	r = <-got
	if r.header.Get("Priority") != "default" || r.header.Get("Tags") != "white_check_mark" || r.header.Get("Click") != "" {
		t.Fatalf("solved headers = %v", r.header)
	}
}

func TestNtfyEncodesNonASCIIHeaders(t *testing.T) {
	srv, got := receiver(t, http.StatusOK)
	m := TestMessage(t0, "")
	m.Title = "Skrin – låda"
	if err := NewSender().Send(t.Context(), srv.URL, FormatNtfy, m); err != nil {
		t.Fatal(err)
	}
	r := <-got
	raw := r.header.Get("Title")
	if !strings.HasPrefix(raw, "=?UTF-8?b?") && !strings.HasPrefix(raw, "=?UTF-8?B?") {
		t.Fatalf("title header = %q", raw)
	}
	decoded, err := new(mime.WordDecoder).DecodeHeader(raw)
	if err != nil || decoded != m.Title {
		t.Fatalf("decoded = %q, %v", decoded, err)
	}
}

func TestJSONWebhookBody(t *testing.T) {
	srv, got := receiver(t, http.StatusNoContent)
	m := MessageFor(Problem{Kind: KindDevice}, Started, t0, "https://skrin.example/admin")
	if err := NewSender().Send(t.Context(), srv.URL+"/hook", FormatJSON, m); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.header.Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", r.header.Get("Content-Type"))
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatal(err)
	}
	summary := "A device has been away\nA device hasn't been seen for 14 days. Open Admin in Skrin to see which one.\nhttps://skrin.example/admin"
	want := map[string]string{
		"text": summary, "content": summary, "kind": "device", "state": "started",
		"title": "A device has been away", "message": m.Text, "time": "2026-12-27T12:00:00Z",
		"url": "https://skrin.example/admin",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("%s = %q, want %q", k, body[k], v)
		}
	}
}

func TestBasicAuthInTheAddressIsSent(t *testing.T) {
	srv, got := receiver(t, http.StatusOK)
	address := strings.Replace(srv.URL, "http://", "http://owner:pa55word@", 1)
	if err := NewSender().Send(t.Context(), address, FormatNtfy, TestMessage(t0, "")); err != nil {
		t.Fatal(err)
	}
	if r := <-got; !r.hasAuth || r.user != "owner" || r.pass != "pa55word" {
		t.Fatalf("auth = %v %q %q", r.hasAuth, r.user, r.pass)
	}
}

func TestRedirectsArentFollowed(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	t.Cleanup(target.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirect.Close)

	err := NewSender().Send(t.Context(), redirect.URL+"/topic", FormatNtfy, TestMessage(t0, ""))
	if err == nil || err.Error() != "The address answered with status 302." {
		t.Fatalf("err = %v", err)
	}
	if followed.Load() {
		t.Fatal("the redirect was followed")
	}
}

func TestErrorsNeverHoldTheAddress(t *testing.T) {
	// A port nothing listens on.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := l.Addr().String()
	_ = l.Close()

	srv, _ := receiver(t, http.StatusInternalServerError)
	cases := map[string]string{
		"http://owner:hunter2@" + closed + "/topic-s3cret?auth=tk_s3cret":                                "Could not reach the address.",
		strings.Replace(srv.URL, "http://", "http://owner:hunter2@", 1) + "/topic-s3cret?auth=tk_s3cret": "The address answered with status 500.",
		"ftp://owner:hunter2@example.com/topic-s3cret":                                                   "The address isn't a valid http:// or https:// address.",
	}
	for address, want := range cases {
		err := NewSender().Send(t.Context(), address, FormatJSON, TestMessage(t0, ""))
		if err == nil || err.Error() != want {
			t.Errorf("err = %v, want %q", err, want)
		}
		for _, secret := range []string{"hunter2", "s3cret", closed} {
			if err != nil && strings.Contains(err.Error(), secret) {
				t.Errorf("error %q holds %q", err, secret)
			}
		}
	}
}

func TestSendGivesUpAfterItsTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	t.Cleanup(func() { close(block); srv.Close() })

	s := NewSender()
	s.Client.Timeout = 100 * time.Millisecond
	start := time.Now()
	err := s.Send(context.Background(), srv.URL, FormatNtfy, TestMessage(t0, ""))
	if err == nil || err.Error() != "The address didn't answer in time." || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
	if NewSender().Client.Timeout != SendTimeout || SendTimeout != 10*time.Second {
		t.Fatal("the send timeout changed")
	}
}

func TestAddressHost(t *testing.T) {
	if got := AddressHost("https://owner:pw@ntfy.home.lan:8080/topic?auth=tk"); got != "ntfy.home.lan:8080" {
		t.Fatalf("host = %q", got)
	}
	for _, ok := range []string{"http://192.168.1.10/topic", "https://ntfy.sh/x", "http://localhost:8080"} {
		if !ValidAddress(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"", "ntfy.sh/x", "ftp://x/y", "http://", "javascript:alert(1)"} {
		if ValidAddress(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
}
