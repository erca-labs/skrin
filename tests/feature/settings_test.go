package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

func TestOwnerCanConfigureOIDCInUIAndMembersAreForbidden(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{
		Sub:           "pid-ui-member",
		Name:          "Sam",
		Email:         "sam@family.local",
		EmailVerified: true,
	})

	owner := tests.New(t, laraveltest.Env(map[string]string{
		"APP_KEY": passkeyAppKey,
	}))

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Initially unconfigured.
	owner.Get("/admin").
		AssertOK().
		AssertInertia("Server").
		AssertProp("oidc.source", "none").
		AssertProp("oidc.enabled", false).
		AssertProp("oidc.has_secret", false).
		AssertProp("version", "development").
		AssertProp("update.state", "unreleased")

	// Test live discovery endpoint.
	owner.PostJSON("/settings/oidc/test", map[string]any{
		"issuer_url": idp.server.URL,
	}).AssertOK().AssertJSONPath("ok", true)

	// Validation rejects enabled without required fields.
	owner.PutJSON("/settings/oidc", map[string]any{
		"enabled":       true,
		"provider_name": "Pocket ID",
		"issuer_url":    "not-a-url",
		"client_id":     "",
	}).AssertStatus(http.StatusUnprocessableEntity)

	// Save valid OIDC config; secret is encrypted in DB and never returned in props.
	owner.PutJSON("/settings/oidc", map[string]any{
		"enabled":       true,
		"provider_name": "Pocket ID",
		"issuer_url":    idp.server.URL,
		"client_id":     "skrin-ui",
		"client_secret": "super-secret-value",
		"allow_signup":  true,
		"scopes":        "openid profile email",
	}).AssertRedirect("/admin").
		AssertInertia("Server").
		AssertProp("oidc.source", "database").
		AssertProp("oidc.enabled", true).
		AssertProp("oidc.has_secret", true).
		AssertProp("oidc.client_id", "skrin-ui")

	// Updating other fields with blank secret keeps the existing secret.
	owner.PutJSON("/settings/oidc", map[string]any{
		"enabled":       true,
		"provider_name": "Household Pocket ID",
		"issuer_url":    idp.server.URL,
		"client_id":     "skrin-ui",
		"client_secret": "",
		"allow_signup":  true,
		"scopes":        "openid profile email",
	}).AssertRedirect("/admin").
		AssertInertia("Server").
		AssertProp("oidc.provider_name", "Household Pocket ID").
		AssertProp("oidc.has_secret", true)

	// New guest immediately sees the UI-configured provider and can sign up.
	guest := owner.NewBrowser()
	guest.Get("/login").
		AssertOK().
		AssertInertia("SignIn").
		AssertProp("oidc.name", "Household Pocket ID").
		AssertProp("oidc.allowSignup", true)

	state := oidcStateFromRedirect(t, guest, "/auth/oidc/redirect")
	guest.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=ui-code").
		AssertRedirect("/").
		AssertAuthenticated()

	// Member cannot view or modify server settings.
	guest.Get("/admin").AssertForbidden()
	guest.PutJSON("/settings/oidc", map[string]any{"enabled": false}).AssertForbidden()
	guest.PostJSON("/settings/oidc/test", map[string]any{"issuer_url": idp.server.URL}).AssertForbidden()

	// Owner can disable OIDC in the UI and /auth/oidc/redirect immediately returns 404.
	owner.PutJSON("/settings/oidc", map[string]any{
		"enabled":       false,
		"provider_name": "Household Pocket ID",
		"issuer_url":    idp.server.URL,
		"client_id":     "skrin-ui",
		"allow_signup":  false,
	}).AssertRedirect("/admin")

	stranger := owner.NewBrowser()
	stranger.Get("/login").AssertOK().AssertProp("oidc", nil)
	stranger.Get("/auth/oidc/redirect").AssertNotFound()

	// Also verify member role is properly assigned.
	guest.Get("/").AssertOK().AssertProp("user.role", models.UserRoleMember)
}

func TestSettingsDatabaseOverridesEnvironmentOIDC(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{
		Sub:           "pid-env",
		Name:          "Env",
		Email:         "env@family.local",
		EmailVerified: true,
	})
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"APP_KEY":            passkeyAppKey,
		"OIDC_PROVIDER_NAME": "Env Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "env-client",
		"OIDC_CLIENT_SECRET": "env-secret",
	}))

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Get("/admin").
		AssertOK().
		AssertProp("oidc.source", "environment").
		AssertProp("oidc.provider_name", "Env Pocket ID").
		AssertProp("oidc.has_secret", true)

	// Disabling from UI overrides the env var config.
	owner.PutJSON("/settings/oidc", map[string]any{
		"enabled":       false,
		"provider_name": "Env Pocket ID",
		"issuer_url":    idp.server.URL,
		"client_id":     "env-client",
	}).AssertRedirect("/admin").
		AssertProp("oidc.source", "database").
		AssertProp("oidc.enabled", false)

	guest := owner.NewBrowser()
	res := guest.Get("/login").AssertOK()
	if res.Prop[any]("oidc") != nil {
		t.Fatalf("expected oidc disabled after UI override, got %v", res.Prop[any]("oidc"))
	}
	guest.Get("/auth/oidc/redirect").AssertNotFound()

	// Bad test URL returns 502 with plain error message.
	testRes := owner.PostJSON("/settings/oidc/test", map[string]any{
		"issuer_url": "http://127.0.0.1:1",
	}).AssertStatus(http.StatusBadGateway)
	if msg := testRes.JSON[map[string]any]()["error"].(string); !strings.Contains(strings.ToLower(msg), "discovery") {
		t.Fatalf("expected discovery error, got %q", msg)
	}
}
