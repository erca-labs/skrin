package feature_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"app/internal/version"
	"app/tests"
	"app/updates"
)

func TestTheOwnerSeesEverywhereThatThereIsAnUpdate(t *testing.T) {
	before := version.Current
	version.Current = "v0.3.8"
	t.Cleanup(func() { version.Current = before })

	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Get("/devices").AssertOK().AssertProp("updateAvailable", false)

	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name": "v0.3.9"}]`))
	}))
	t.Cleanup(github.Close)
	if _, err := updates.Check(owner.Context(), github.URL, time.Now()); err != nil {
		t.Fatal(err)
	}

	owner.Get("/devices").AssertOK().AssertProp("updateAvailable", true)
	owner.Get("/admin").AssertOK().
		AssertProp("version", "0.3.8").
		AssertProp("update.state", "available").
		AssertProp("update.latest", "0.3.9")
	// Someone who isn't signed in learns nothing about the server.
	owner.NewBrowser().Get("/login").AssertOK().AssertProp("updateAvailable", false)
}
