package feature_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/internal/handover"
	"app/tests"
)

type readyPayload struct {
	OK       bool `json:"ok"`
	Database bool `json:"database"`
	Sync     bool `json:"sync"`
}

func TestReadyEndpointReportsHealthWithoutSignInAndLeavesUpAsLiveness(t *testing.T) {
	const secretKey = "ready-test-super-secret-key"

	st := newFakeSyncthing(t)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL":     st.srv.URL,
		"SKRIN_SYNCTHING_API_KEY": secretKey,
	}))

	// Works unauthenticated, even on a fresh box before /setup.
	client.Get("/up").AssertOK()

	res := client.Get("/ready").
		AssertOK().
		AssertHeader("Cache-Control", "no-store")
	if cookie := res.Header.Get("Set-Cookie"); cookie != "" {
		t.Fatalf("expected /ready to avoid creating a session cookie, got Set-Cookie=%q", cookie)
	}
	for _, secret := range []string{secretKey, st.srv.URL, st.serverID} {
		if strings.Contains(res.Body, secret) {
			t.Fatalf("/ready response leaked %q: %s", secret, res.Body)
		}
	}

	got := res.JSON[readyPayload]()
	if !got.OK || !got.Database || !got.Sync {
		t.Fatalf("expected healthy ready payload, got %+v", got)
	}

	// When Syncthing stops answering, /ready returns 503 while /up stays 200.
	st.up.Store(false)

	client.Get("/up").AssertOK()

	down := client.Get("/ready").
		AssertStatus(http.StatusServiceUnavailable).
		AssertHeader("Cache-Control", "no-store").
		JSON[readyPayload]()
	if down.OK || !down.Database || down.Sync {
		t.Fatalf("expected sync=false ok=false when Syncthing is down, got %+v", down)
	}

	// Once Syncthing recovers, /ready returns 200 again.
	st.up.Store(true)

	recovered := client.Get("/ready").AssertOK().JSON[readyPayload]()
	if !recovered.OK || !recovered.Database || !recovered.Sync {
		t.Fatalf("expected recovered ready payload, got %+v", recovered)
	}
}

func TestReadyEndpointWhenSyncthingIsUnreachable(t *testing.T) {
	// Start and immediately close a local server to guarantee an unreachable URL.
	closed := httptest.NewServer(http.NewServeMux())
	unreachableURL := closed.URL
	closed.Close()

	client := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL": unreachableURL,
		"SKRIN_SYNCTHING_BIN": "",
	}))

	client.Get("/up").AssertOK()

	got := client.Get("/ready").
		AssertStatus(http.StatusServiceUnavailable).
		JSON[readyPayload]()
	if got.OK || !got.Database || got.Sync {
		t.Fatalf("expected database=true sync=false ok=false when Syncthing is unreachable, got %+v", got)
	}
}

func TestReadyEndpointWhenDatabaseIsUnavailable(t *testing.T) {
	st := newFakeSyncthing(t)
	tmp := t.TempDir()
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
		"APP_ENV":             "testing",
		"APP_DEBUG":           "true",
		"CACHE_STORE":         "memory",
		"DATABASE_URL":        "sqlite:" + filepath.Join(tmp, "missing-dir", "skrin.sqlite"),
		"OTEL_SDK_DISABLED":   "true",
		"QUEUE_CONNECTION":    "sync",
		"SESSION_DRIVER":      "memory",
		"SKRIN_DATA_DIR":      tmp,
		"SKRIN_SYNCTHING_URL": st.srv.URL,
	}))

	client.Get("/up").AssertOK()

	got := client.Get("/ready").
		AssertStatus(http.StatusServiceUnavailable).
		JSON[readyPayload]()
	if got.OK || got.Database || !got.Sync {
		t.Fatalf("expected database=false sync=true ok=false when DB is unavailable, got %+v", got)
	}
}

func TestReadyEndpointWhileWaitingToTakeOverSync(t *testing.T) {
	closed := httptest.NewServer(http.NewServeMux())
	unreachableURL := closed.URL
	closed.Close()

	marker := filepath.Join(t.TempDir(), "standby")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(handover.MarkerEnv, marker)
	client := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL": unreachableURL,
		"SKRIN_SYNCTHING_BIN": "",
	}))

	got := client.Get("/ready").AssertOK().JSON[readyPayload]()
	if !got.OK || got.Sync {
		t.Fatalf("expected ready without sync while standing by, got %+v", got)
	}

	// After the takeover, a missing engine is a fault again.
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	client.Get("/ready").AssertStatus(http.StatusServiceUnavailable)
}
