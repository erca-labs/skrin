package feature_test

import (
	"net/url"
	"testing"

	"app/tests"
)

// A page prefetches tabs and loads deferred props on its own, so those
// requests may land anywhere between two that the user makes.
func TestBackgroundRequestsLeaveTheSessionAlone(t *testing.T) {
	client := tests.New(t)
	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	background := map[string][2]string{
		"prefetch":       {"Purpose", "prefetch"},
		"partial reload": {"X-Inertia-Partial-Component", "Home"},
	}
	for name, header := range background {
		t.Run(name, func(t *testing.T) {
			// The header makes the page that opens after the POST a background request too.
			waiting := client.WithHeader(header[0], header[1])
			waiting.Post("/devices/pairings", url.Values{"name": {"Mac"}}).AssertOK()
			waiting.Get("/").AssertOK()

			if code := client.Get("/devices").AssertOK().Prop[string]("pairingCode"); code == "" {
				t.Fatal("the pairing code was lost before its page opened")
			}
			if code := client.Get("/devices").AssertOK().Prop[string]("pairingCode"); code != "" {
				t.Fatal("expected the pairing code to be shown once")
			}
		})
	}
}
