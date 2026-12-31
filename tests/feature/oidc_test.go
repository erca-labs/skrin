package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type fakeOIDCUser struct {
	Sub           string `json:"sub"`
	Name          string `json:"name"`
	Username      string `json:"preferred_username"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

type fakeOIDC struct {
	server *httptest.Server
	mu     sync.Mutex
	user   fakeOIDCUser
}

func newFakeOIDC(t *testing.T, initial fakeOIDCUser) *fakeOIDC {
	t.Helper()
	f := &fakeOIDC{user: initial}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": f.server.URL + "/authorize",
				"token_endpoint":         f.server.URL + "/api/oidc/token",
				"userinfo_endpoint":      f.server.URL + "/api/oidc/userinfo",
			})
		case "/api/oidc/token":
			if err := r.ParseForm(); err != nil || r.FormValue("code") == "" || r.FormValue("code_verifier") == "" {
				http.Error(w, "bad token request", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "fake-access-token"})
		case "/api/oidc/userinfo":
			f.mu.Lock()
			u := f.user
			f.mu.Unlock()
			_ = json.NewEncoder(w).Encode(u)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOIDC) setUser(u fakeOIDCUser) {
	f.mu.Lock()
	f.user = u
	f.mu.Unlock()
}

func oidcStateFromRedirect(t *testing.T, client *laraveltest.Client, path string) string {
	t.Helper()
	res := client.Get(path)
	res.AssertStatus(http.StatusFound)
	loc := res.Header.Get("Location")
	parsed, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("invalid redirect location %q: %v", loc, err)
	}
	state := parsed.Query().Get("state")
	if state == "" {
		t.Fatalf("missing state in redirect %q", loc)
	}
	return state
}

func TestOIDCDisabledReturnsNotFound(t *testing.T) {
	client := tests.New(t)
	client.Get("/auth/oidc/redirect").AssertNotFound()
	client.Get("/setup").AssertOK().AssertInertia("Setup").AssertProp("oidc", nil)
}

func TestOIDCFirstRunOwnerAndMemberSignupAndReturn(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{
		Sub:           "pid-owner",
		Name:          "Pat",
		Username:      "pat",
		Email:         "pat@family.local",
		EmailVerified: true,
	})

	owner := tests.New(t, laraveltest.Env(map[string]string{
		"OIDC_PROVIDER_NAME": "Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "skrin",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_ALLOW_SIGNUP":  "true",
	}))

	owner.Get("/setup").
		AssertOK().
		AssertInertia("Setup").
		AssertProp("oidc.name", "Pocket ID")

	state := oidcStateFromRedirect(t, owner, "/auth/oidc/redirect")
	owner.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=abc").
		AssertRedirect("/").
		AssertAuthenticated()

	owner.Get("/").
		AssertOK().
		AssertInertia("Home").
		AssertProp("user.role", models.UserRoleOwner).
		AssertProp("folders.0.name", "My files")

	// Password login does not work for passwordless SSO accounts.
	owner.Delete("/session").AssertRedirect("/login")
	owner.Post("/login", url.Values{
		"email":    {"pat@family.local"},
		"password": {""},
	}).AssertInvalid("password")
	owner.Post("/login", url.Values{
		"email":    {"pat@family.local"},
		"password": {"anything at all"},
	}).AssertInvalid("email")

	// Returning login matches provider_id and does not duplicate account.
	state = oidcStateFromRedirect(t, owner, "/auth/oidc/redirect")
	owner.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=def").
		AssertRedirect("/").
		AssertAuthenticated()

	// Password confirmation for passkeys rejects cleanly when account has no password.
	owner.PostJSON("/user/confirm-password", map[string]any{"password": "wrong"}).
		AssertStatus(http.StatusUnprocessableEntity)
	owner.Get("/account").
		AssertOK().
		AssertInertia("Account").
		AssertProp("hasPassword", false)

	// Second user signs up automatically via OIDC as a member.
	idp.setUser(fakeOIDCUser{
		Sub:           "pid-member",
		Name:          "Alex",
		Email:         "alex@family.local",
		EmailVerified: true,
	})
	member := owner.NewBrowser()
	state = oidcStateFromRedirect(t, member, "/auth/oidc/redirect")
	member.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=ghi").
		AssertRedirect("/").
		AssertAuthenticated()

	member.Get("/").
		AssertOK().
		AssertProp("user.role", models.UserRoleMember).
		AssertProp("user.email", "alex@family.local").
		AssertPropCount("folders", 1)
}

func TestOIDCLinksExistingVerifiedAccountAndRejectsUnverified(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{
		Sub:           "pid-1",
		Name:          "Pat",
		Email:         "pat@family.local",
		EmailVerified: false,
	})
	client := tests.New(t, laraveltest.Env(map[string]string{
		"OIDC_PROVIDER_NAME": "Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "skrin",
		"OIDC_CLIENT_SECRET": "secret",
	}))

	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	client.Delete("/session").AssertRedirect("/login")

	// Unverified email cannot link an existing account.
	state := oidcStateFromRedirect(t, client, "/auth/oidc/redirect")
	errMsg := client.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=1").
		AssertRedirect("/login").
		AssertGuest().
		Prop[string]("authError")
	if !strings.Contains(strings.ToLower(errMsg), "verified") {
		t.Fatalf("expected verified email error, got %q", errMsg)
	}

	// Verified email links and signs the user in.
	idp.setUser(fakeOIDCUser{
		Sub:           "pid-1",
		Name:          "Pat",
		Email:         "pat@family.local",
		EmailVerified: true,
	})
	state = oidcStateFromRedirect(t, client, "/auth/oidc/redirect")
	client.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=2").
		AssertRedirect("/").
		AssertAuthenticated()
	client.Get("/").AssertOK().AssertProp("user.role", models.UserRoleOwner)
}

func TestOIDCSignupDisabledBlocksUnknownButAllowsInvite(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{
		Sub:           "pid-stranger",
		Name:          "Stranger",
		Email:         "stranger@example.com",
		EmailVerified: true,
	})
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"OIDC_PROVIDER_NAME": "Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "skrin",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_ALLOW_SIGNUP":  "false",
	}))

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Stranger blocked when signup is disabled.
	stranger := owner.NewBrowser()
	state := oidcStateFromRedirect(t, stranger, "/auth/oidc/redirect")
	msg := stranger.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=1").
		AssertRedirect("/login").
		AssertGuest().
		Prop[string]("authError")
	if !strings.Contains(strings.ToLower(msg), "invite") {
		t.Fatalf("expected invite-required error, got %q", msg)
	}

	// Invited user can join via OIDC even when open signup is disabled.
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"sam@family.local"},
		"role":  {models.MemberRoleEditor},
	}).AssertRedirect("/folders/2").Prop[string]("inviteUrl")
	token := strings.TrimPrefix(inviteURL, "/invites/")

	idp.setUser(fakeOIDCUser{
		Sub:           "pid-sam",
		Name:          "Sam",
		Email:         "sam@family.local",
		EmailVerified: true,
	})
	guest := owner.NewBrowser()
	state = oidcStateFromRedirect(t, guest, "/auth/oidc/redirect?invite="+url.QueryEscape(token))
	guest.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&code=2").
		AssertRedirect("/folders/2").
		AssertAuthenticated()

	guest.Get("/folders/2").AssertOK().AssertProp("role", models.MemberRoleEditor)
	guest.Get(inviteURL).AssertNotFound()
}

func TestOIDCCancelAndInvalidState(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-1", Email: "a@b.com", EmailVerified: true})
	client := tests.New(t, laraveltest.Env(map[string]string{
		"OIDC_PROVIDER_NAME": "Pocket ID",
		"OIDC_ISSUER_URL":    idp.server.URL,
		"OIDC_CLIENT_ID":     "skrin",
		"OIDC_CLIENT_SECRET": "secret",
	}))
	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	client.Delete("/session")

	// Invalid state.
	msg := client.Get("/auth/oidc/callback?state=wrong&code=abc").
		AssertRedirect("/login").
		AssertGuest().
		Prop[string]("authError")
	if !strings.Contains(strings.ToLower(msg), "expired") {
		t.Fatalf("expected expired error, got %q", msg)
	}

	// Cancelled login.
	state := oidcStateFromRedirect(t, client, "/auth/oidc/redirect")
	msg = client.Get("/auth/oidc/callback?state=" + url.QueryEscape(state) + "&error=access_denied").
		AssertRedirect("/login").
		AssertGuest().
		Prop[string]("authError")
	if !strings.Contains(strings.ToLower(msg), "cancelled") {
		t.Fatalf("expected cancelled error, got %q", msg)
	}
}
