package updates_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/internal/version"
	"app/tests"
	"app/updates"
)

var now = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

func run(t *testing.T, current string) {
	t.Helper()
	before := version.Current
	version.Current = current
	t.Cleanup(func() { version.Current = before })
}

// github answers like GitHub's list of releases.
func github(t *testing.T, status int, body string) (string, *http.Header) {
	t.Helper()
	sent := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*sent = r.Header.Clone()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv.URL, sent
}

func TestCheckFindsTheNewestServerRelease(t *testing.T) {
	ctx := tests.New(t).Context()
	run(t, "v0.3.8")
	url, sent := github(t, http.StatusOK, `[
		{"tag_name": "mac-v0.9.0"},
		{"tag_name": "v0.5.0", "draft": true},
		{"tag_name": "v0.6.0", "prerelease": true},
		{"tag_name": "v0.3.9"},
		{"tag_name": "v0.3.10"},
		{"tag_name": "v0.3.8"}
	]`)

	if view, err := updates.Load(ctx, true, now); err != nil || view.State != updates.Unknown || view.CheckedAt != nil {
		t.Fatalf("before the first check: %+v, %v", view, err)
	}
	if due, err := updates.Due(ctx, now); err != nil || !due {
		t.Fatalf("the first check should be due: %v, %v", due, err)
	}
	if latest, err := updates.Check(ctx, url, now); err != nil || latest.String() != "0.3.10" {
		t.Fatalf("Check = %v, %v", latest, err)
	}
	if got := sent.Get("User-Agent"); got != "Skrin" {
		t.Errorf("User-Agent = %q, which should say nothing about this server", got)
	}

	view, err := updates.Load(ctx, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if view.State != updates.Available || view.Latest != "0.3.10" ||
		view.URL != "https://github.com/erca-labs/skrin/releases/tag/v0.3.10" || !view.CheckedAt.Equal(now) {
		t.Errorf("view = %+v", view)
	}

	if due, _ := updates.Due(ctx, now.Add(23*time.Hour)); due {
		t.Error("due again within a day")
	}
	if due, _ := updates.Due(ctx, now.Add(24*time.Hour)); !due {
		t.Error("not due after a day")
	}

	// The owner has updated since the check.
	run(t, "v0.3.10")
	if view, _ := updates.Load(ctx, true, now); view.State != updates.Current || view.Latest != "" {
		t.Errorf("after the update: %+v", view)
	}
	if view, _ := updates.Load(ctx, true, now.Add(4*24*time.Hour)); view.State != updates.Unknown || view.CheckedAt == nil {
		t.Errorf("with an old answer: %+v", view)
	}
	if view, _ := updates.Load(ctx, false, now); view.State != updates.Off {
		t.Errorf("turned off: %+v", view)
	}
}

func TestAFailedCheckKeepsTheLastAnswer(t *testing.T) {
	ctx := tests.New(t).Context()
	run(t, "v0.3.8")
	good, _ := github(t, http.StatusOK, `[{"tag_name": "v0.3.9"}]`)
	if _, err := updates.Check(ctx, good, now); err != nil {
		t.Fatal(err)
	}

	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"rate limit":     {http.StatusForbidden, `{"message": "rate limit"}`},
		"not JSON":       {http.StatusOK, "<html>"},
		"only Mac":       {http.StatusOK, `[{"tag_name": "mac-v0.4.0"}]`},
		"too long":       {http.StatusOK, "[" + strings.Repeat(" ", 9<<20) + "]"},
		"nothing at all": {http.StatusOK, "[]"},
	} {
		url, _ := github(t, answer.status, answer.body)
		if _, err := updates.Check(ctx, url, now.Add(time.Hour)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if view, _ := updates.Load(ctx, true, now); view.Latest != "0.3.9" || !view.CheckedAt.Equal(now) {
		t.Errorf("view = %+v", view)
	}
}

func TestBuildsThatAreNotReleasesNeverCheck(t *testing.T) {
	ctx := tests.New(t).Context()
	for _, current := range []string{"development", "c2d6d99ac13ae0394e0f2f0ec87d5414d88186f6"} {
		run(t, current)
		if due, err := updates.Due(ctx, now); err != nil || due {
			t.Errorf("%s: Due = %v, %v", current, due, err)
		}
		if view, _ := updates.Load(ctx, true, now); view.State != updates.Unreleased {
			t.Errorf("%s: view = %+v", current, view)
		}
	}
}
