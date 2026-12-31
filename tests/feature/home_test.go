package feature_test

import (
	"testing"

	"app/tests"
)

func TestFreshBoxRedirectsToSetup(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect("/setup")
	client.Get("/setup").AssertOK().AssertInertia("Setup")
}
