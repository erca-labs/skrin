package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/tests"
)

const (
	passkeyAppURL = "https://skrin.test"
	passkeyAppKey = "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
)

func passkeyClient(t *testing.T) *laraveltest.Client {
	return tests.New(t, laraveltest.Env(map[string]string{
		"APP_URL":          passkeyAppURL,
		"APP_KEY":          passkeyAppKey,
		"SESSION_LIFETIME": "43200",
	}))
}

func ceremonyOptions(res *webtest.Response) json.RawMessage {
	return res.AssertOK().JSON[struct {
		Options json.RawMessage `json:"options"`
	}]().Options
}

func setupOwnerForPasskeys(t *testing.T, client *laraveltest.Client) {
	t.Helper()

	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.test"},
		"password": {"correct horse battery staple"},
	}).AssertRedirect("/").AssertAuthenticated()
}

func addPasskey(t *testing.T, client *laraveltest.Client, device *tests.Authenticator, name string) (string, *tests.SoftPasskey) {
	t.Helper()

	credential, passkey := device.Create(ceremonyOptions(client.GetJSON("/user/passkeys/options")))
	res := client.PostJSON("/user/passkeys", map[string]any{"name": name, "credential": credential}).
		AssertOK().
		AssertJSONPath("status", "passkey-registered")

	id := res.JSON[struct {
		ID string `json:"id"`
	}]().ID

	return id, passkey
}

func TestOwnerCanRegisterPasskeyAndSignInWithIt(t *testing.T) {
	client := passkeyClient(t)
	device := tests.NewAuthenticator(t, passkeyAppURL)

	setupOwnerForPasskeys(t, client)
	_, passkey := addPasskey(t, client, device, "MacBook Air")

	client.Delete("/session").AssertRedirect("/login").AssertGuest()

	guest := client.NewBrowser()
	assertion := device.Sign(ceremonyOptions(guest.GetJSON("/passkeys/login/options")), passkey)
	res := guest.PostJSON("/passkeys/login", map[string]any{"credential": assertion, "remember": true}).
		AssertOK().
		AssertAuthenticated().
		AssertCookiePresent("remember_web")

	redirect := res.JSON[struct {
		Redirect string `json:"redirect"`
	}]().Redirect
	if !strings.HasSuffix(redirect, "/") {
		t.Errorf("redirect = %q, want URL ending in /", redirect)
	}
}

func TestPasskeyManagementRequiresConfirmationAfterTimeout(t *testing.T) {
	client := passkeyClient(t)
	device := tests.NewAuthenticator(t, passkeyAppURL)

	setupOwnerForPasskeys(t, client)
	client.Travel(4 * time.Hour)

	client.GetJSON("/user/passkeys/options").AssertStatus(http.StatusLocked)

	client.PostJSON("/user/confirm-password", map[string]any{
		"password": "wrong password",
	}).AssertStatus(http.StatusUnprocessableEntity)
	client.GetJSON("/user/passkeys/options").AssertStatus(http.StatusLocked)

	client.PostJSON("/user/confirm-password", map[string]any{
		"password": "correct horse battery staple",
	}).AssertOK()

	id, _ := addPasskey(t, client, device, "iPhone")
	client.Get("/account").
		AssertOK().
		AssertInertia("Account").
		AssertProp("passkeys.0.name", "iPhone").
		AssertProp("passkeys.0.authenticator", "Apple Passwords")

	client.DeleteJSON("/user/passkeys/" + url.PathEscape(id)).AssertOK()
	client.Get("/account").
		AssertOK().
		AssertProp("passkeys", []any{})
}

func TestPasskeysPageListsOnlyCurrentUsersPasskeys(t *testing.T) {
	client := passkeyClient(t)
	device := tests.NewAuthenticator(t, passkeyAppURL)

	setupOwnerForPasskeys(t, client)
	addPasskey(t, client, device, "Owner Mac")

	client.Post("/folders", url.Values{
		"name": {"Shared"},
		"kind": {"shared"},
	}).AssertRedirect("/folders/2")
	inviteRes := client.Post("/folders/2/invites", url.Values{"email": {"member@family.test"}, "role": {"viewer"}})
	inviteRes.AssertOK()
	inviteURL := inviteRes.Prop[string]("inviteUrl")

	member := client.NewBrowser()
	member.Post(inviteURL, url.Values{
		"name":     {"Member"},
		"password": {"another strong password"},
	}).AssertRedirect("/folders/2").AssertAuthenticated()

	member.Get("/account").
		AssertOK().
		AssertInertia("Account").
		AssertProp("passkeys", []any{})
}
