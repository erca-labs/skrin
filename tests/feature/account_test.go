package feature_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/accounts"
	"app/models"
	"app/tests"
)

const ownerPassword = "correct horse battery"

// accountClient keeps sessions in the database, as Skrin does, so the session
// list and signing out other sessions work.
func accountClient(t *testing.T, env ...map[string]string) *laraveltest.Client {
	t.Helper()
	vars := map[string]string{"SESSION_DRIVER": "database", "SESSION_LIFETIME": "43200"}
	for _, more := range env {
		for k, v := range more {
			vars[k] = v
		}
	}

	return tests.New(t, laraveltest.Env(vars))
}

func setupOwner(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {ownerPassword},
	}).AssertRedirect("/").AssertAuthenticated()
}

func signIn(t *testing.T, client *laraveltest.Client, email, password string) {
	t.Helper()
	client.Post("/login", url.Values{"email": {email}, "password": {password}}).AssertAuthenticated()
}

// addMember invites a member through a shared folder and returns their browser.
func addMember(t *testing.T, owner *laraveltest.Client, email, password string) *laraveltest.Client {
	t.Helper()
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}})
	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {email},
		"role":  {models.MemberRoleViewer},
	}).Prop[string]("inviteUrl")
	member := owner.NewBrowser()
	member.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {password}}).AssertAuthenticated()

	return member
}

func TestAccountPageListsSessionsWithoutRawIDs(t *testing.T) {
	laptop := accountClient(t)
	setupOwner(t, laptop)
	phone := laptop.NewBrowser().WithHeader("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")
	signIn(t, phone, "pat@family.local", ownerPassword)

	res := laptop.Get("/account").
		AssertOK().
		AssertInertia("Account").
		AssertProp("email", "pat@family.local").
		AssertProp("hasPassword", true).
		AssertPropCount("sessions", 2).
		AssertProp("sessions.0.current", true).
		AssertProp("sessions.1.current", false).
		AssertProp("sessions.1.device", "Safari on iPhone")

	handle := res.Prop[string]("sessions.1.id")
	if len(handle) != 32 {
		t.Fatalf("session handle = %q, want a 32-character hash", handle)
	}
	laptop.AssertDatabaseMissing("sessions", map[string]any{"id": handle})
}

func TestChangePasswordNeedsCurrentPasswordAndSignsOutOtherSessions(t *testing.T) {
	laptop := accountClient(t)
	setupOwner(t, laptop)
	phone := laptop.NewBrowser()
	signIn(t, phone, "pat@family.local", ownerPassword)

	laptop.Put("/account/password", url.Values{
		"current_password": {"not my password"},
		"password":         {"a brand new password"},
	}).AssertInvalid("current_password")
	laptop.Put("/account/password", url.Values{
		"current_password": {ownerPassword},
		"password":         {"short"},
	}).AssertInvalid("password")
	phone.Get("/").AssertOK().AssertInertia("Home")

	laptop.Put("/account/password", url.Values{
		"current_password": {ownerPassword},
		"password":         {"a brand new password"},
	}).AssertRedirect("/account").AssertAuthenticated().AssertProp("notice", "Password changed. You're signed out everywhere else.")

	laptop.Get("/").AssertOK().AssertInertia("Home")
	phone.Get("/").AssertRedirect("/login").AssertGuest()

	other := laptop.NewBrowser()
	other.Post("/login", url.Values{"email": {"pat@family.local"}, "password": {ownerPassword}}).AssertInvalid("email")
	signIn(t, other, "pat@family.local", "a brand new password")
}

func TestWrongCurrentPasswordIsRateLimited(t *testing.T) {
	client := accountClient(t)
	setupOwner(t, client)

	for range 5 {
		client.Put("/account/password", url.Values{
			"current_password": {"wrong"},
			"password":         {"a brand new password"},
		}).AssertInvalidMessage("current_password", "Wrong password.")
	}
	res := client.Put("/account/password", url.Values{
		"current_password": {ownerPassword},
		"password":         {"a brand new password"},
	}).AssertInvalid("current_password")
	if msg := res.Prop[map[string]any]("errors")["current_password"]; !strings.Contains(msg.(string), "Too many attempts") {
		t.Fatalf("error = %v, want the rate limit message", msg)
	}
}

func TestChangeEmailNormalisesAndRejectsDuplicates(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	addMember(t, owner, "alex@family.local", "alex password 123")

	owner.Put("/account/email", url.Values{
		"email":            {"new@family.local"},
		"current_password": {"wrong password"},
	}).AssertInvalid("current_password")
	owner.Put("/account/email", url.Values{
		"email":            {"  ALEX@Family.local "},
		"current_password": {ownerPassword},
	}).AssertInvalidMessage("email", "Another account already uses this email.")
	owner.Put("/account/email", url.Values{
		"email":            {"not an email"},
		"current_password": {ownerPassword},
	}).AssertInvalid("email")

	owner.Put("/account/email", url.Values{
		"email":            {" Pat.New@Family.LOCAL"},
		"current_password": {ownerPassword},
	}).AssertRedirect("/account").AssertProp("email", "pat.new@family.local")
	owner.AssertDatabaseHas("users", map[string]any{"email": "pat.new@family.local"})

	other := owner.NewBrowser()
	signIn(t, other, "PAT.NEW@family.local", ownerPassword)
}

func oidcEnv(idp *fakeOIDC) map[string]string {
	return map[string]string{
		"OIDC_PROVIDER_NAME": "Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "skrin",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_ALLOW_SIGNUP":  "true",
	}
}

// oidcSignIn signs client in with the fake provider and returns the decrypted
// remember cookie it was given.
func oidcSignIn(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	state := oidcStateFromRedirect(t, client, "/auth/oidc/redirect")
	res := client.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=abc").AssertAuthenticated()
	remember := res.Cookie("remember_web")
	if remember == nil || remember.Value == "" {
		t.Fatal("single sign-on did not set a remember cookie")
	}

	return remember.Value
}

func TestPasswordlessAccountNeedsRecentConfirmation(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	client := accountClient(t, oidcEnv(idp))
	oidcSignIn(t, client)

	client.Get("/account").
		AssertOK().
		AssertProp("hasPassword", false).
		AssertProp("confirmed", true).
		AssertProp("oidc.name", "Pocket ID")

	client.Travel(accounts.ConfirmWindow + time.Minute)
	client.Get("/account").AssertProp("confirmed", false)
	client.Put("/account/password", url.Values{"password": {"my first password"}}).AssertInvalid("confirm")
	client.Put("/account/email", url.Values{"email": {"other@family.local"}}).AssertInvalid("confirm")

	// Another provider account doesn't confirm this one.
	idp.setUser(fakeOIDCUser{Sub: "pid-someone-else", Name: "Mallory", Email: "mallory@family.local", EmailVerified: true})
	state := oidcStateFromRedirect(t, client, "/account/confirm/oidc")
	client.Get("/auth/oidc/callback?state="+url.QueryEscape(state)+"&code=abc").
		AssertRedirect("/account").
		AssertAuthenticated().
		AssertProp("confirmed", false)

	// A callback without a confirmation in progress leaves the user as they are.
	client.Get("/auth/oidc/callback?state=whatever&code=abc").AssertRedirect("/")

	idp.setUser(fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	state = oidcStateFromRedirect(t, client, "/account/confirm/oidc")
	client.Get("/auth/oidc/callback?state="+url.QueryEscape(state)+"&code=abc").
		AssertRedirect("/account").
		AssertProp("confirmed", true)

	client.Put("/account/password", url.Values{"password": {"my first password"}}).
		AssertRedirect("/account").
		AssertProp("hasPassword", true)

	other := client.NewBrowser()
	signIn(t, other, "pat@family.local", "my first password")
}

func TestPasswordUsersCannotUseSingleSignOnConfirmation(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Email: "pat@family.local", EmailVerified: true})
	client := accountClient(t, oidcEnv(idp))
	setupOwner(t, client)

	// The account isn't linked to the provider.
	client.Get("/account/confirm/oidc").AssertNotFound()
}

func TestSignOutOtherSessionsEndsTheirRememberCookies(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	laptop := accountClient(t, oidcEnv(idp))
	oidcSignIn(t, laptop)
	phone := laptop.NewBrowser()
	phoneCookie := oidcSignIn(t, phone)

	// The phone's remember cookie alone signs in, as it would once its session ran out.
	laptop.NewBrowser().WithCookie("remember_web", phoneCookie).Get("/").AssertOK().AssertInertia("Home")

	res := laptop.Delete("/account/sessions").AssertRedirect("/account").AssertAuthenticated().AssertPropCount("sessions", 1)
	laptopCookie := res.Cookie("remember_web")
	if laptopCookie == nil || laptopCookie.Value == "" {
		t.Fatal("this device's remember cookie was not renewed")
	}

	laptop.Get("/").AssertOK().AssertInertia("Home")
	phone.Get("/").AssertRedirect("/login").AssertGuest()
	laptop.NewBrowser().WithCookie("remember_web", phoneCookie).Get("/").AssertRedirect("/login").AssertGuest()
	laptop.NewBrowser().WithCookie("remember_web", laptopCookie.Value).Get("/").AssertOK().AssertInertia("Home")
}

func TestSignOutOneSessionEndsOnlyThatSession(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	laptop := accountClient(t, oidcEnv(idp))
	oidcSignIn(t, laptop)
	phone := laptop.NewBrowser().WithHeader("User-Agent", "Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Mobile Safari/537.36")
	phoneCookie := oidcSignIn(t, phone)
	tablet := laptop.NewBrowser()
	oidcSignIn(t, tablet)

	res := laptop.Get("/account").AssertPropCount("sessions", 3)
	var phoneHandle string
	for i := range 3 {
		path := "sessions." + strconv.Itoa(i)
		if res.Prop[string](path+".device") == "Chrome on Android" {
			phoneHandle = res.Prop[string](path + ".id")
		}
	}
	if phoneHandle == "" {
		t.Fatal("the phone's session is not listed")
	}

	// The current session can't be signed out this way.
	laptop.Delete("/account/sessions/" + res.Prop[string]("sessions.0.id")).AssertNotFound()

	laptop.Delete("/account/sessions/"+phoneHandle).AssertRedirect("/account").AssertPropCount("sessions", 2)

	phone.Get("/").AssertRedirect("/login").AssertGuest()
	laptop.NewBrowser().WithCookie("remember_web", phoneCookie).Get("/").AssertRedirect("/login").AssertGuest()
	laptop.Get("/").AssertOK().AssertInertia("Home")
	tablet.Get("/").AssertOK().AssertInertia("Home")
}

func TestCannotSignOutAnotherUsersSession(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	member := addMember(t, owner, "alex@family.local", "alex password 123")

	memberHandle := member.Get("/account").AssertPropCount("sessions", 1).Prop[string]("sessions.0.id")

	owner.Delete("/account/sessions/" + memberHandle).AssertNotFound()
	owner.Delete("/account/sessions/not-a-session").AssertNotFound()
	owner.Delete("/account/sessions").AssertRedirect("/account")

	member.Get("/").AssertOK().AssertInertia("Home")
}

func createResetLink(t *testing.T, owner *laraveltest.Client, userID int64) string {
	t.Helper()
	resetURL := owner.Post("/people/reset-links", url.Values{"user_id": {itoa(userID)}}).
		AssertRedirect("/admin/people").
		AssertProp("resetFor", "Alex").
		Prop[string]("resetUrl")
	if !strings.HasPrefix(resetURL, "/reset/") {
		t.Fatalf("reset URL = %q", resetURL)
	}

	return resetURL
}

func itoa(v int64) string {
	return strconv.FormatInt(v, 10)
}

func TestOwnerResetLinkSetsPasswordOnceAndSignsOutEverywhere(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	member := addMember(t, owner, "alex@family.local", "alex password 123")
	alexID := member.Get("/account").Prop[int64]("user.id")

	resetURL := createResetLink(t, owner, alexID)
	owner.Get("/admin/people").
		AssertProp("resetUrl", "").
		AssertPropCount("resetLinks", 1).
		AssertProp("resetLinks.0.email", "alex@family.local")
	owner.AssertDatabaseMissing("reset_links", map[string]any{"token_hash": strings.TrimPrefix(resetURL, "/reset/")})

	guest := owner.NewBrowser()
	guest.Get(resetURL).
		AssertOK().
		AssertInertia("ResetPassword").
		AssertProp("valid", true).
		AssertProp("email", "alex@family.local")
	guest.Post(resetURL, url.Values{"password": {"short"}}).AssertInvalid("password")

	guest.Post(resetURL, url.Values{"password": {"alex new password"}}).
		AssertRedirect("/account").
		AssertAuthenticated().
		AssertInertia("Account")

	member.Get("/").AssertRedirect("/login").AssertGuest()
	owner.Get("/admin/people").AssertPropCount("resetLinks", 0)

	// Reused.
	again := owner.NewBrowser()
	again.Get(resetURL).AssertOK().AssertProp("valid", false)
	again.Post(resetURL, url.Values{"password": {"attacker password"}}).AssertRedirect(resetURL).AssertGuest()
	again.Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"attacker password"}}).AssertInvalid("email")
	signIn(t, again, "alex@family.local", "alex new password")
}

func TestResetLinksExpireAndCanBeRevoked(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	member := addMember(t, owner, "alex@family.local", "alex password 123")
	alexID := member.Get("/account").Prop[int64]("user.id")
	guest := owner.NewBrowser()

	// Bogus.
	guest.Get("/reset/not-a-real-token").AssertOK().AssertInertia("ResetPassword").AssertProp("valid", false)
	guest.Post("/reset/not-a-real-token", url.Values{"password": {"alex new password"}}).AssertRedirect("/reset/not-a-real-token")

	// A new link revokes the one before it.
	first := createResetLink(t, owner, alexID)
	second := createResetLink(t, owner, alexID)
	guest.Get(first).AssertProp("valid", false)
	guest.Get(second).AssertProp("valid", true)

	// Revoked by the owner.
	linkID := owner.Get("/admin/people").AssertPropCount("resetLinks", 1).Prop[int64]("resetLinks.0.id")
	member.Delete("/people/reset-links/" + itoa(linkID)).AssertForbidden()
	owner.Delete("/people/reset-links/"+itoa(linkID)).AssertRedirect("/admin/people").AssertPropCount("resetLinks", 0)
	owner.Delete("/people/reset-links/" + itoa(linkID)).AssertNotFound()
	guest.Get(second).AssertProp("valid", false)

	// Changing the password makes an outstanding link useless.
	third := createResetLink(t, owner, alexID)
	member.Put("/account/password", url.Values{
		"current_password": {"alex password 123"},
		"password":         {"alex changed it herself"},
	}).AssertRedirect("/account")
	guest.Get(third).AssertProp("valid", false)

	signIn(t, guest, "alex@family.local", "alex changed it herself")

	// Expired. Last, since travelling back in time would leave the rate limit full.
	expired := createResetLink(t, owner, alexID)
	stranger := owner.NewBrowser()
	stranger.Get(expired).AssertProp("valid", true)
	owner.Travel(accounts.ResetLinkTTL + time.Minute)
	stranger.Get(expired).AssertOK().AssertProp("valid", false)
	stranger.Post(expired, url.Values{"password": {"alex new password"}}).AssertRedirect(expired).AssertGuest()
	stranger.Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"alex new password"}}).AssertInvalid("email")
}

func TestOnlyTheOwnerCreatesResetLinks(t *testing.T) {
	owner := accountClient(t)
	setupOwner(t, owner)
	member := addMember(t, owner, "alex@family.local", "alex password 123")
	ownerID := owner.Get("/account").Prop[int64]("user.id")
	alexID := member.Get("/account").Prop[int64]("user.id")

	member.Post("/people/reset-links", url.Values{"user_id": {itoa(ownerID)}}).AssertForbidden()
	member.Post("/people/reset-links", url.Values{"user_id": {itoa(alexID)}}).AssertForbidden()
	owner.AssertDatabaseCount("reset_links", 0)

	owner.Post("/people/reset-links", url.Values{"user_id": {itoa(ownerID)}}).AssertInvalid("user_id")
	owner.Post("/people/reset-links", url.Values{"user_id": {"999"}}).AssertInvalid("user_id")
	owner.AssertDatabaseCount("reset_links", 0)
}

func TestResetAttemptsAreRateLimited(t *testing.T) {
	client := accountClient(t)
	setupOwner(t, client)
	guest := client.NewBrowser()

	for range 10 {
		guest.Get("/reset/guess").AssertOK()
	}
	guest.Get("/reset/guess").AssertStatus(http.StatusTooManyRequests)
	guest.Post("/reset/guess", url.Values{"password": {"some long password"}}).AssertInvalid("password")
}

func TestResetLinkIsConsumedOnce(t *testing.T) {
	client := accountClient(t)
	setupOwner(t, client)
	ctx := client.Context()

	owner, token, err := accounts.CreateOwnerResetLink(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.ResetPassword(ctx, token, "first new password"); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if _, err := accounts.ResetPassword(ctx, token, "second new password"); err != accounts.ErrInvalidResetLink {
		t.Fatalf("second use: err = %v, want ErrInvalidResetLink", err)
	}
	client.AssertDatabaseHas("reset_links", map[string]any{"user_id": owner.ID})
	signIn(t, client.NewBrowser(), "pat@family.local", "first new password")
}

func TestOwnerResetCommandPrintsSingleUseLink(t *testing.T) {
	client := accountClient(t, map[string]string{"APP_URL": "https://skrin.example"})

	client.Command("owner:reset").AssertFailed().AssertErrorOutputContains("no owner yet")

	setupOwner(t, client)

	res := client.Command("owner:reset").AssertSuccessful().AssertOutputContains("https://skrin.example/reset/")
	i := strings.Index(res.Stdout, "/reset/")
	token := strings.Fields(res.Stdout[i+len("/reset/"):])[0]
	resetURL := "/reset/" + token

	guest := client.NewBrowser()
	guest.Get(resetURL).AssertOK().AssertProp("valid", true).AssertProp("email", "pat@family.local")
	guest.Post(resetURL, url.Values{"password": {"recovered password"}}).AssertRedirect("/account").AssertAuthenticated()

	client.Get("/").AssertRedirect("/login").AssertGuest()
	guest.Get(resetURL).AssertProp("valid", false)

	// The link from the command lasts an hour.
	_, token, err := accounts.CreateOwnerResetLink(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.Travel(accounts.ConsoleResetLinkTTL + time.Minute)
	client.NewBrowser().Get("/reset/"+token).AssertProp("valid", false)
}
