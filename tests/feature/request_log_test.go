package feature_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	"app/tests"
)

func requestLines(t *testing.T, log *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for line := range strings.Lines(log.String()) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if entry["msg"] == "Request handled." {
			lines = append(lines, entry)
		}
	}
	log.Reset()

	return lines
}

func TestRequestsAreLoggedWithoutTheirAddress(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	logger := slog.New(slog.NewJSONHandler(&log, nil))

	client := tests.New(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Logger = logger
	}))
	slog.SetDefault(logger)

	const token = "very-secret-token"
	for _, address := range []string{"/reset/" + token, "/invites/" + token, "/s/" + token, "/nothing/" + token} {
		client.Get(address + "?path=" + token)
	}
	if strings.Contains(log.String(), token) {
		t.Fatalf("the log holds a secret address:\n%s", log.String())
	}
	var routes []string
	for _, line := range requestLines(t, &log) {
		routes = append(routes, line["route"].(string))
	}
	if got, want := strings.Join(routes, " "), "/reset/{token} /invites/{token} /s/{slug} /{fallback...}"; got != want {
		t.Fatalf("logged routes %q, want %q", got, want)
	}

	client.Get("/setup").AssertOK()
	lines := requestLines(t, &log)
	if len(lines) != 1 || lines[0]["method"] != "GET" || lines[0]["status"] != float64(http.StatusOK) {
		t.Fatalf("expected one line with method and status, got %v", lines)
	}
	if _, ok := lines[0]["duration_ms"].(float64); !ok {
		t.Fatalf("expected a duration, got %v", lines[0])
	}
}

func TestRoutineRequestsAreLoggedOnlyWhenTheyFail(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	logger := slog.New(slog.NewJSONHandler(&log, nil))

	st := newFakeSyncthing(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": "key",
	}), laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Logger = logger
	}))
	slog.SetDefault(logger)

	client.Get("/ready").AssertOK()
	client.Get("/up").AssertOK()
	if lines := requestLines(t, &log); len(lines) != 0 {
		t.Fatalf("expected no lines for healthy probes, got %v", lines)
	}

	st.up.Store(false)
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable)
	client.Get("/api/agent/status").AssertStatus(http.StatusUnauthorized)
	lines := requestLines(t, &log)
	if len(lines) != 2 || lines[0]["route"] != "/ready" || lines[1]["route"] != "/api/agent/status" {
		t.Fatalf("expected a line for each failure, got %v", lines)
	}
}
