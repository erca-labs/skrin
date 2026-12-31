package feature_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/accounts"
	"app/models"
	"app/tests"
)

// peopleClient is a server with sessions in the database, a fake Syncthing,
// and its files in dataDir.
func peopleClient(t *testing.T, dataDir string, st *fakeSyncthing, env ...map[string]string) *laraveltest.Client {
	t.Helper()
	// Sessions outlast the 30 days before a removed account is deleted.
	vars := map[string]string{"SESSION_DRIVER": "database", "SESSION_LIFETIME": "86400"}
	if st != nil {
		vars["SKRIN_SYNCTHING_URL"] = st.srv.URL
		vars["SKRIN_SYNCTHING_API_KEY"] = "test-key"
	}
	for _, more := range env {
		for k, v := range more {
			vars[k] = v
		}
	}

	return tests.NewWithDataDir(t, dataDir, laraveltest.Env(vars))
}

// invitePerson invites email from the People page and returns their browser,
// signed in after accepting.
func invitePerson(t *testing.T, owner *laraveltest.Client, email, name, password string) *laraveltest.Client {
	t.Helper()
	inviteURL := owner.Post("/people/invites", url.Values{"email": {email}}).
		AssertRedirect("/admin/people").
		AssertInertia("People").
		AssertProp("inviteFor", email).
		Prop[string]("inviteUrl")
	if !strings.HasPrefix(inviteURL, "/invites/") {
		t.Fatalf("invite URL = %q", inviteURL)
	}
	person := owner.NewBrowser()
	person.Post(inviteURL, url.Values{"name": {name}, "password": {password}}).AssertRedirect("/").AssertAuthenticated()

	return person
}

func userID(t *testing.T, browser *laraveltest.Client) int64 {
	t.Helper()

	return browser.Get("/account").AssertOK().Prop[int64]("user.id")
}

func writeFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s on disk: %v", path, err)
	}
}

func agentRequest(t *testing.T, client *laraveltest.Client, method, path, token string, body any) *http.Request {
	t.Helper()
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	return req
}

func TestPeoplePageListsEveryoneWithStorageAndWaitingInvites(t *testing.T) {
	dataDir := t.TempDir()
	owner := peopleClient(t, dataDir, nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)

	// Alex's private folder, and a shared folder of the owner's that Alex is
	// in, which counts for the owner only.
	writeFile(t, filepath.Join(dataDir, "users", "1", "a.bin"), 1000)
	writeFile(t, filepath.Join(dataDir, "users", itoa(alexID), "b.bin"), 300)
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/3")
	owner.Post("/folders/3/members", url.Values{"user_id": {itoa(alexID)}, "role": {models.MemberRoleEditor}})
	writeFile(t, filepath.Join(dataDir, "shared", "3", "c.bin"), 200)

	owner.Post("/people/invites", url.Values{"email": {"sam@family.local"}}).AssertRedirect("/admin/people")
	owner.Post("/folders/3/invites", url.Values{"email": {"kim@family.local"}, "role": {models.MemberRoleViewer}})

	page := owner.Get("/admin/people").
		AssertOK().
		AssertInertia("People").
		AssertProp("inviteUrl", "").
		AssertPropCount("people", 2).
		AssertProp("people.0.name", "Pat").
		AssertProp("people.0.role", models.UserRoleOwner).
		AssertProp("people.0.shared_folders", 1).
		AssertProp("people.1.name", "Alex").
		AssertProp("people.1.email", "alex@family.local").
		AssertProp("people.1.role", models.UserRoleMember).
		AssertProp("people.1.private_folders", 1).
		AssertProp("people.1.blocked_at", nil).
		AssertPropCount("invites", 2).
		AssertProp("invites.0.email", "sam@family.local").
		AssertProp("invites.0.folder_name", nil).
		AssertProp("invites.1.email", "kim@family.local").
		AssertProp("invites.1.folder_name", "Family").
		AssertProp("invites.1.invited_by", "Pat").
		AssertDeferred("storage").
		AssertPropMissing("storage")

	page.LoadDeferredProps().
		AssertProp("storage.1", int64(1200)).
		AssertProp("storage."+itoa(alexID), int64(300))

	// Counted once, the sizes come with the page.
	owner.Get("/admin/people").AssertProp("storage.1", int64(1200))
}

func TestOwnerInvitesWithoutAFolderAndCancelsInvites(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)

	owner.Post("/people/invites", url.Values{"email": {"not an email"}}).AssertInvalid("email")
	owner.Post("/people/invites", url.Values{"email": {"pat@family.local"}}).
		AssertInvalidMessage("email", "This email already has an account here")

	// Accepting an invite without a folder gives only their own folder.
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alex.Get("/").AssertPropCount("folders", 1).AssertProp("folders.0.name", "My files")
	owner.Get("/admin/people").AssertPropCount("people", 2).AssertPropCount("invites", 0)

	// Shown once.
	inviteURL := owner.Post("/people/invites", url.Values{"email": {"sam@family.local"}}).Prop[string]("inviteUrl")
	owner.Get("/admin/people").AssertProp("inviteUrl", "")

	inviteID := owner.Get("/admin/people").AssertPropCount("invites", 1).Prop[int64]("invites.0.id")
	owner.Delete("/people/invites/"+itoa(inviteID)).
		AssertRedirect("/admin/people").
		AssertPropCount("invites", 0)
	owner.Delete("/people/invites/" + itoa(inviteID)).AssertNotFound()
	owner.NewBrowser().Get(inviteURL).AssertNotFound()

	// A folder's invite can be cancelled here too.
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}})
	folderInvite := owner.Post("/folders/3/invites", url.Values{"email": {"kim@family.local"}, "role": {models.MemberRoleViewer}}).Prop[string]("inviteUrl")
	inviteID = owner.Get("/admin/people").Prop[int64]("invites.0.id")
	owner.Delete("/people/invites/" + itoa(inviteID)).AssertRedirect("/admin/people")
	owner.NewBrowser().Get(folderInvite).AssertNotFound()
}

func TestMembersCannotOpenPeopleOrCallItsRoutes(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	owner.Post("/people/invites", url.Values{"email": {"sam@family.local"}})
	inviteID := owner.Get("/admin/people").Prop[int64]("invites.0.id")

	alex.Get("/admin/people").AssertForbidden()
	alex.Post("/people/invites", url.Values{"email": {"mallory@family.local"}}).AssertForbidden()
	alex.Delete("/people/invites/" + itoa(inviteID)).AssertForbidden()
	alex.Post("/people/block/1", nil).AssertForbidden()
	alex.Delete("/people/block/1").AssertForbidden()
	alex.Delete("/people/1").AssertForbidden()
	owner.AssertDatabaseCount("invites", 2)
	owner.AssertDatabaseHas("users", map[string]any{"id": 1, "blocked_at": nil})

	guest := owner.NewBrowser()
	guest.Get("/admin/people").AssertRedirect("/login")
	guest.Post("/people/block/1", nil).AssertRedirect("/login")
}

func TestTheLastOwnerCannotBeBlockedOrRemoved(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)

	owner.Post("/people/block/1", nil).
		AssertInvalidMessage("person", "You're the only owner, so this account can't be blocked or removed.")
	owner.Delete("/people/1").
		AssertInvalidMessage("person", "You're the only owner, so this account can't be blocked or removed.")
	owner.AssertDatabaseHas("users", map[string]any{"id": 1, "blocked_at": nil})

	// With a second owner, neither can block themselves, and blocking the
	// other leaves one who can still sign in.
	ctx := owner.Context()
	alexUser, err := model.Query[models.User]().Find(ctx, alexID)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &alexUser, db.Values{"role": models.UserRoleOwner}); err != nil {
		t.Fatal(err)
	}
	owner.Post("/people/block/1", nil).AssertInvalidMessage("person", "You can't block or remove your own account.")
	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	// Now the first owner is the last one who isn't blocked.
	if _, err := accounts.Block(ctx, &alexUser, 1); err != accounts.ErrLastOwner {
		t.Fatalf("Block(last owner) err = %v, want ErrLastOwner", err)
	}
	if _, err := accounts.Remove(ctx, &alexUser, 1); err != accounts.ErrLastOwner {
		t.Fatalf("Remove(last owner) err = %v, want ErrLastOwner", err)
	}
	owner.Get("/admin/people").AssertOK()
}

func TestBlockingEndsSessionsAndUnblockingLetsThemSignInAgain(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	phone := owner.NewBrowser()
	signIn(t, phone, "alex@family.local", "alex password 123")

	owner.Post("/people/block/"+itoa(alexID), nil).
		AssertRedirect("/admin/people").
		AssertProp("notice", "Blocked Alex. They're signed out everywhere, their devices stopped syncing, and their links are paused.").
		AssertProp("people.1.blocked_at", owner.Get("/admin/people").Prop[string]("people.1.blocked_at"))
	if owner.Get("/admin/people").Prop[string]("people.1.blocked_at") == "" {
		t.Fatal("blocked_at is not set")
	}
	owner.AssertDatabaseMissing("sessions", map[string]any{"user_id": alexID})

	alex.Get("/").AssertRedirect("/login").AssertGuest()
	phone.Get("/").AssertRedirect("/login").AssertGuest()

	// Blocking twice changes nothing.
	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	owner.Delete("/people/block/"+itoa(alexID)).
		AssertRedirect("/admin/people").
		AssertProp("notice", "Unblocked Alex. They can sign in again, and their devices sync again.").
		AssertProp("people.1.blocked_at", nil)
	signIn(t, alex, "alex@family.local", "alex password 123")
	alex.Get("/").AssertOK().AssertInertia("Home")
}

func TestBlockedPasswordSignInSaysSoOnlyWithTheRightPassword(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	owner.Post("/people/block/"+itoa(userID(t, alex)), nil).AssertRedirect("/admin/people")

	guest := owner.NewBrowser()
	guest.Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"wrong password"}}).
		AssertInvalidMessage("email", "Wrong email or password.").
		AssertGuest()
	guest.Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"alex password 123"}}).
		AssertInvalidMessage("email", accounts.BlockedMessage).
		AssertGuest()
	guest.Get("/").AssertRedirect("/login")
}

func TestBlockingEndsRememberCookies(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	owner := peopleClient(t, t.TempDir(), nil, oidcEnv(idp))
	oidcSignIn(t, owner)

	idp.setUser(fakeOIDCUser{Sub: "pid-alex", Name: "Alex", Email: "alex@family.local", EmailVerified: true})
	alex := owner.NewBrowser()
	cookie := oidcSignIn(t, alex)
	alexID := userID(t, alex)
	owner.NewBrowser().WithCookie("remember_web", cookie).Get("/").AssertOK()

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")
	owner.NewBrowser().WithCookie("remember_web", cookie).Get("/").AssertRedirect("/login").AssertGuest()
}

func TestBlockedSingleSignOnIsRefusedAfterTheProviderVouches(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	owner := peopleClient(t, t.TempDir(), nil, oidcEnv(idp))
	oidcSignIn(t, owner)

	idp.setUser(fakeOIDCUser{Sub: "pid-alex", Name: "Alex", Email: "alex@family.local", EmailVerified: true})
	alex := owner.NewBrowser()
	oidcSignIn(t, alex)
	alexID := userID(t, alex)
	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	guest := owner.NewBrowser()
	state := oidcStateFromRedirect(t, guest, "/auth/oidc/redirect")
	guest.Get("/auth/oidc/callback?state="+url.QueryEscape(state)+"&code=abc").
		AssertRedirect("/login").
		AssertGuest().
		AssertProp("authError", accounts.BlockedMessage)
}

func TestBlockedAccountIsNotLinkedToSingleSignOnByEmail(t *testing.T) {
	idp := newFakeOIDC(t, fakeOIDCUser{Sub: "pid-owner", Name: "Pat", Email: "pat@family.local", EmailVerified: true})
	owner := peopleClient(t, t.TempDir(), nil, oidcEnv(idp))
	oidcSignIn(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	idp.setUser(fakeOIDCUser{Sub: "pid-alex", Name: "Alex", Email: "alex@family.local", EmailVerified: true})
	guest := owner.NewBrowser()
	state := oidcStateFromRedirect(t, guest, "/auth/oidc/redirect")
	guest.Get("/auth/oidc/callback?state="+url.QueryEscape(state)+"&code=abc").
		AssertRedirect("/login").
		AssertGuest().
		AssertProp("authError", accounts.BlockedMessage)
	owner.AssertDatabaseHas("users", map[string]any{"id": alexID, "provider": nil, "provider_id": nil})
}

func TestBlockedPasskeySignInIsRefused(t *testing.T) {
	client := passkeyClient(t)
	device := tests.NewAuthenticator(t, passkeyAppURL)
	setupOwnerForPasskeys(t, client)
	alex := invitePerson(t, client, "alex@family.test", "Alex", "alex password 123")
	alexID := userID(t, alex)
	_, passkey := addPasskey(t, alex, device, "Alex's iPhone")

	client.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	guest := client.NewBrowser()
	assertion := device.Sign(ceremonyOptions(guest.GetJSON("/passkeys/login/options")), passkey)
	res := guest.PostJSON("/passkeys/login", map[string]any{"credential": assertion}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertGuest()
	if !strings.Contains(res.Body, accounts.BlockedMessage) {
		t.Fatalf("passkey refusal = %s, want the blocked message", res.Body)
	}

	client.Delete("/people/block/" + itoa(alexID)).AssertRedirect("/admin/people")
	assertion = device.Sign(ceremonyOptions(guest.GetJSON("/passkeys/login/options")), passkey)
	guest.PostJSON("/passkeys/login", map[string]any{"credential": assertion}).AssertOK().AssertAuthenticated()
}

func TestBlockingRevokesResetLinksAndRefusesNewOnes(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	resetURL := createResetLink(t, owner, alexID)

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	guest := owner.NewBrowser()
	guest.Get(resetURL).AssertOK().AssertProp("valid", false)
	guest.Post(resetURL, url.Values{"password": {"a new password here"}}).AssertGuest()
	owner.Post("/people/reset-links", url.Values{"user_id": {itoa(alexID)}}).
		AssertInvalidMessage("user_id", "Alex is blocked. Unblock them first.")

	// A link that somehow exists still doesn't work while they're blocked.
	_, token, err := accounts.CreateResetLink(owner.Context(), alexID, nil, accounts.ResetLinkTTL)
	if err != nil {
		t.Fatal(err)
	}
	guest.Get("/reset/"+token).AssertProp("valid", false)
	if _, err := accounts.ResetPassword(owner.Context(), token, "a new password here"); err != accounts.ErrInvalidResetLink {
		t.Fatalf("ResetPassword for a blocked account: err = %v", err)
	}
}

func TestInvitesFromABlockedPersonWaitUntilTheyAreUnblocked(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	alex.Post("/folders", url.Values{"name": {"Trip"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/3")
	inviteURL := alex.Post("/folders/3/invites", url.Values{"email": {"sam@family.local"}, "role": {models.MemberRoleViewer}}).Prop[string]("inviteUrl")

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")
	guest := owner.NewBrowser()
	guest.Get(inviteURL).AssertNotFound()
	guest.Post(inviteURL, url.Values{"name": {"Sam"}, "password": {"sam password 123"}}).AssertNotFound().AssertGuest()

	owner.Delete("/people/block/" + itoa(alexID)).AssertRedirect("/admin/people")
	guest.Get(inviteURL).AssertOK().AssertInertia("Invite")
}

func TestBlockingStopsDevicesAndPairingAndUnblockingBringsThemBack(t *testing.T) {
	st := newFakeSyncthing(t)
	owner := peopleClient(t, t.TempDir(), st)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	_, token := pairTestDevice(t, owner, alex, "Alex MacBook", "ALEX-MAC-1")
	code := alex.Post("/devices/pairings", url.Values{"name": {"Alex Mini"}}).Prop[string]("pairingCode")
	if !slices.Equal(st.folderDeviceIDs("skrin-2"), []string{"ALEX-MAC-1"}) {
		t.Fatalf("skrin-2 devices = %v", st.folderDeviceIDs("skrin-2"))
	}

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")

	if st.hasDevice("ALEX-MAC-1") || st.hasFolder("skrin-2") {
		t.Fatal("a blocked person's device still syncs")
	}

	// The device token on every agent route.
	api := owner.NewBrowser()
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", token, nil)).AssertForbidden()
	api.Do(agentRequest(t, api, http.MethodPost, "/api/agent/heartbeat", token, map[string]string{"engine_device_id": "ALEX-MAC-1"})).AssertForbidden()
	api.Do(agentRequest(t, api, http.MethodPost, "/api/agent/folders", token, map[string]string{"name": "Sneaky"})).AssertForbidden()
	api.Do(agentRequest(t, api, http.MethodDelete, "/api/agent/folders/2", token, nil)).AssertForbidden()
	owner.AssertDatabaseMissing("folders", map[string]any{"name": "Sneaky"})
	owner.AssertDatabaseHas("folders", map[string]any{"id": 2, "deleted_at": nil})

	// The pairing code made before.
	api.Do(agentRequest(t, api, http.MethodPost, "/api/pair", "", map[string]string{"code": code, "engine_device_id": "ALEX-MAC-2"})).
		AssertStatus(http.StatusUnauthorized)
	// A pairing code that somehow exists.
	ctx := owner.Context()
	pending := models.PairingToken{UserID: alexID, TokenHash: accounts.HashToken("WXYZ-2345"), DeviceName: "Mac", ExpiresAt: time.Now().Add(time.Hour)}
	if err := model.Create(ctx, &pending); err != nil {
		t.Fatal(err)
	}
	api.Do(agentRequest(t, api, http.MethodPost, "/api/pair", "", map[string]string{"code": "WXYZ-2345", "engine_device_id": "ALEX-MAC-2"})).
		AssertForbidden()
	owner.AssertDatabaseCount("devices", 1)

	// The heartbeat of the owner's own Mac doesn't bring Alex's back.
	_, ownerToken := pairTestDevice(t, owner, owner, "Pat Mac", "PAT-MAC-1")
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", ownerToken, nil)).AssertOK()
	if st.hasDevice("ALEX-MAC-1") {
		t.Fatal("reconciling brought a blocked person's device back")
	}

	owner.Delete("/people/block/" + itoa(alexID)).AssertRedirect("/admin/people")
	if !st.hasDevice("ALEX-MAC-1") || !slices.Equal(st.folderDeviceIDs("skrin-2"), []string{"ALEX-MAC-1"}) {
		t.Fatalf("after unblocking, skrin-2 devices = %v", st.folderDeviceIDs("skrin-2"))
	}
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", token, nil)).AssertOK()
}

func TestBlockingWhileSyncthingIsDownHealsOnReconcile(t *testing.T) {
	st := newFakeSyncthing(t)
	owner := peopleClient(t, t.TempDir(), st)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	pairTestDevice(t, owner, alex, "Alex MacBook", "ALEX-MAC-1")

	st.up.Store(false)
	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")
	st.up.Store(true)
	if !st.hasDevice("ALEX-MAC-1") {
		t.Fatal("expected the device to stay until Syncthing is back")
	}

	owner.Command("sync:reconcile").AssertSuccessful()
	if st.hasDevice("ALEX-MAC-1") || st.hasFolder("skrin-2") {
		t.Fatal("reconcile did not remove the blocked person's device")
	}
}

func TestBlockingPausesTheirShareLinks(t *testing.T) {
	dataDir := t.TempDir()
	owner := peopleClient(t, dataDir, nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	writeFile(t, filepath.Join(dataDir, "users", itoa(alexID), "plan.pdf"), 10)
	shareURL := alex.Post("/folders/2/shares", url.Values{"path": {"plan.pdf"}, "mode": {models.ShareModeView}}).Prop[string]("newShareUrl")
	dropURL := alex.Post("/folders/2/shares", url.Values{"path": {""}, "mode": {models.ShareModeDrop}}).Prop[string]("newShareUrl")

	guest := owner.NewBrowser()
	guest.Get(shareURL).AssertOK()

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")
	guest.Get(shareURL).AssertNotFound()
	guest.Get(shareURL + "/download").AssertNotFound()
	guest.Get(dropURL).AssertNotFound()

	owner.Delete("/people/block/" + itoa(alexID)).AssertRedirect("/admin/people")
	guest.Get(shareURL).AssertOK()
	guest.Get(dropURL).AssertOK()
}

// removalFixture is a server where Alex has a private folder, an extra
// private folder, a shared folder of their own that Sam is in, and editor
// access to the owner's shared folder, where they deleted a file and made a
// share link. Alex has a paired Mac.
type removalFixture struct {
	dataDir    string
	st         *fakeSyncthing
	owner      *laraveltest.Client
	alex, sam  *laraveltest.Client
	alexID     int64
	alexToken  string
	shareURL   string
	ownShare   string
	ownerShare string
	trashedID  int64
	myFiles    int64 // users/<alex>
	photos     int64 // users/<alex>-<id>
	trip       int64 // shared, Alex's, Sam is an editor
	family     int64 // shared, the owner's, Alex is an editor
	alreadyBin int64 // Alex's, in Trash before the removal
}

func newRemovalFixture(t *testing.T) *removalFixture {
	t.Helper()
	f := &removalFixture{dataDir: t.TempDir(), st: newFakeSyncthing(t)}
	f.owner = peopleClient(t, f.dataDir, f.st)
	setupOwner(t, f.owner)
	f.alex = invitePerson(t, f.owner, "alex@family.local", "Alex", "alex password 123")
	f.sam = invitePerson(t, f.owner, "sam@family.local", "Sam", "sam password 1234")
	f.alexID = userID(t, f.alex)
	samID := userID(t, f.sam)
	f.myFiles = 2

	f.alex.Post("/folders", url.Values{"name": {"Photos"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")
	f.photos = 4
	f.alex.Post("/folders", url.Values{"name": {"Trip"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/5")
	f.trip = 5
	f.alex.Post("/folders/5/members", url.Values{"user_id": {itoa(samID)}, "role": {models.MemberRoleEditor}}).AssertRedirect("/folders/5")
	f.owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/6")
	f.family = 6
	f.owner.Post("/folders/6/members", url.Values{"user_id": {itoa(f.alexID)}, "role": {models.MemberRoleEditor}})
	f.alex.Post("/folders", url.Values{"name": {"Old"}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")
	f.alreadyBin = 7
	f.alex.Delete("/folders/7").AssertRedirect("/")

	writeFile(t, f.path(f.myFiles, "diary.txt"), 10)
	writeFile(t, f.path(f.photos, "beach.jpg"), 20)
	writeFile(t, f.path(f.trip, "plan.txt"), 30)
	writeFile(t, f.path(f.family, "recipes.txt"), 40)
	writeFile(t, f.path(f.family, "keep.txt"), 50)
	writeFile(t, f.path(f.alreadyBin, "old.txt"), 60)

	f.alex.Get("/folders/6").AssertOK()
	f.alex.Post("/folders/6/trash", url.Values{"path": {"recipes.txt"}}).AssertOK()
	f.trashedID = f.owner.Get("/trash").AssertPropCount("items", 1).Prop[int64]("items.0.id")
	f.shareURL = f.alex.Post("/folders/6/shares", url.Values{"path": {"keep.txt"}, "mode": {models.ShareModeView}}).Prop[string]("newShareUrl")
	f.ownShare = f.alex.Post("/folders/2/shares", url.Values{"path": {"diary.txt"}, "mode": {models.ShareModeView}}).Prop[string]("newShareUrl")
	f.ownerShare = f.owner.Post("/folders/6/shares", url.Values{"path": {"keep.txt"}, "mode": {models.ShareModeView}}).Prop[string]("newShareUrl")
	f.alex.Post("/folders/5/invites", url.Values{"email": {"kim@family.local"}, "role": {models.MemberRoleViewer}})
	_, f.alexToken = pairTestDevice(t, f.owner, f.alex, "Alex MacBook", "ALEX-MAC-1")
	pairTestDevice(t, f.owner, f.sam, "Sam MacBook", "SAM-MAC-1")
	if !slices.Equal(f.st.folderDeviceIDs("skrin-5"), []string{"ALEX-MAC-1", "SAM-MAC-1"}) {
		t.Fatalf("skrin-5 devices = %v", f.st.folderDeviceIDs("skrin-5"))
	}

	return f
}

func (f *removalFixture) path(folderID int64, name string) string {
	folder, err := model.Query[models.Folder]().Find(f.owner.Context(), folderID)
	if err != nil {
		panic(err)
	}

	return filepath.Join(f.dataDir, filepath.FromSlash(folder.DiskPath), name)
}

// files are Alex's files on disk, in the folder each is in.
func (f *removalFixture) files() map[string]string {
	return map[string]string{
		"private": f.path(f.myFiles, "diary.txt"),
		"photos":  f.path(f.photos, "beach.jpg"),
		"shared":  f.path(f.trip, "plan.txt"),
		"trashed": f.path(f.alreadyBin, "old.txt"),
	}
}

func folderNames(browser *laraveltest.Client, path, prop string) []string {
	names := []string{}
	for _, folder := range browser.Get(path).AssertOK().Prop[[]map[string]any](prop) {
		names = append(names, folder["name"].(string))
	}
	slices.Sort(names)

	return names
}

func TestRemovingSomeoneKeepsTheirFilesPrivate(t *testing.T) {
	f := newRemovalFixture(t)
	owner := f.owner
	// A shared folder nobody else is in is as private as the others.
	f.alex.Post("/folders", url.Values{"name": {"Secret plans"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/8")

	owner.Delete("/people/"+itoa(f.alexID)).
		AssertRedirect("/admin/people").
		AssertProp("notice", "Removed Alex. You can undo this for 30 days.").
		AssertPropCount("people", 2).
		AssertPropCount("removed", 1).
		AssertProp("removed.0.name", "Alex").
		AssertProp("removed.0.private_folders", 3)

	// Alex is out everywhere.
	f.alex.Get("/").AssertRedirect("/login").AssertGuest()
	owner.NewBrowser().Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"alex password 123"}}).
		AssertInvalidMessage("email", accounts.BlockedMessage)
	api := owner.NewBrowser()
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", f.alexToken, nil)).AssertForbidden()
	if f.st.hasDevice("ALEX-MAC-1") {
		t.Fatal("the removed person's device is still in Syncthing")
	}
	for _, link := range []string{f.shareURL, f.ownShare} {
		owner.NewBrowser().Get(link).AssertNotFound()
	}
	owner.NewBrowser().Get(f.ownerShare).AssertOK()
	owner.AssertDatabaseMissing("invites", map[string]any{"email": "kim@family.local"})

	// The owner can't see or reach their folders, in Trash or out of it.
	if names := folderNames(owner, "/", "folders"); slices.ContainsFunc(names, func(name string) bool { return name != "Family" && name != "My files" }) {
		t.Fatalf("owner's folders = %v", names)
	}
	if names := folderNames(owner, "/trash", "deletedFolders"); len(names) != 0 {
		t.Fatalf("owner sees folders in Trash: %v", names)
	}
	page := owner.Get("/admin/people").AssertOK().Body
	for _, name := range []string{"Photos", "Secret plans", "Old", "Trip"} {
		if strings.Contains(page, name) {
			t.Fatalf("the People page names the folder %q", name)
		}
	}
	for _, id := range []int64{f.myFiles, f.photos, f.trip, 8} {
		owner.Get("/folders/" + itoa(id)).AssertForbidden()
		owner.Delete("/folders/" + itoa(id)).AssertForbidden()
		owner.Post("/folders/"+itoa(id)+"/members", url.Values{"user_id": {"1"}, "role": {models.MemberRoleEditor}}).AssertForbidden()
	}
	owner.Post("/trash/folders/"+itoa(f.alreadyBin)+"/restore", nil).AssertForbidden()
	owner.Delete("/trash/folders/" + itoa(f.alreadyBin)).AssertForbidden()

	// Sam keeps the shared folder, and Alex isn't someone to pick any more.
	f.sam.Get("/folders/"+itoa(f.trip)).AssertOK().AssertProp("entries.0.name", "plan.txt")
	if !slices.Equal(f.st.folderDeviceIDs("skrin-5"), []string{"SAM-MAC-1"}) {
		t.Fatalf("skrin-5 devices = %v, want only Sam's Mac", f.st.folderDeviceIDs("skrin-5"))
	}
	owner.Get("/folders/"+itoa(f.family)).AssertPropCount("allUsers", 2).AssertPropCount("members", 1)

	// Someone removed can't be blocked, unblocked, or removed again.
	owner.Post("/people/block/"+itoa(f.alexID), nil).AssertNotFound()
	owner.Delete("/people/block/" + itoa(f.alexID)).AssertNotFound()
	owner.Delete("/people/" + itoa(f.alexID)).AssertNotFound()
	owner.Post("/people/invites", url.Values{"email": {"alex@family.local"}}).AssertInvalid("email")
}

func TestUndoingARemovalBringsEverythingBack(t *testing.T) {
	f := newRemovalFixture(t)
	files := f.files()
	f.owner.Delete("/people/" + itoa(f.alexID)).AssertRedirect("/admin/people")

	f.sam.Post("/people/restore/"+itoa(f.alexID), nil).AssertForbidden()
	f.owner.Travel(accounts.RemovalGrace - time.Hour)
	f.owner.Command("trash:purge").AssertSuccessful()
	f.owner.Post("/people/restore/"+itoa(f.alexID), nil).
		AssertRedirect("/admin/people").
		AssertProp("notice", "Alex is back, with their files, devices, and links.").
		AssertPropCount("people", 3).
		AssertPropCount("removed", 0)
	f.owner.Post("/people/restore/"+itoa(f.alexID), nil).AssertNotFound()

	alex := f.owner.NewBrowser()
	alex.Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"alex password 123"}}).AssertRedirect("/").AssertAuthenticated()
	if names := folderNames(alex, "/", "folders"); !slices.Equal(names, []string{"Family", "My files", "Photos", "Trip"}) {
		t.Fatalf("Alex's folders = %v", names)
	}
	for _, name := range []string{"private", "photos", "shared"} {
		assertFile(t, files[name])
	}
	api := f.owner.NewBrowser()
	api.Do(agentRequest(t, api, http.MethodGet, "/api/agent/status", f.alexToken, nil)).AssertOK()
	if !f.st.hasDevice("ALEX-MAC-1") {
		t.Fatal("their device didn't come back to Syncthing")
	}
	f.owner.NewBrowser().Get(f.shareURL).AssertOK()
}

func TestUndoingTheRemovalOfSomeoneBlockedLeavesThemBlocked(t *testing.T) {
	f := newRemovalFixture(t)
	f.owner.Post("/people/block/"+itoa(f.alexID), nil).AssertRedirect("/admin/people")
	f.owner.Travel(time.Hour)
	f.owner.Delete("/people/" + itoa(f.alexID)).AssertRedirect("/admin/people")
	f.owner.NewBrowser().Get(f.shareURL).AssertNotFound()

	f.owner.Post("/people/restore/"+itoa(f.alexID), nil).
		AssertProp("notice", "Alex is back, but still blocked like before.")
	f.owner.NewBrowser().Post("/login", url.Values{"email": {"alex@family.local"}, "password": {"alex password 123"}}).
		AssertInvalidMessage("email", accounts.BlockedMessage)
}

func TestARemovedAccountIsDeletedForGoodAfter30Days(t *testing.T) {
	f := newRemovalFixture(t)
	owner := f.owner
	files := f.files()
	f.alex.Post("/folders", url.Values{"name": {"Secret plans"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/8")
	secret := f.path(8, "secret.txt")
	writeFile(t, secret, 10)
	owner.Delete("/people/" + itoa(f.alexID)).AssertRedirect("/admin/people")

	// Something that stays recoverable when Alex goes.
	owner.Travel(accounts.RemovalGrace)
	f.sam.Post("/folders/5/trash", url.Values{"path": {"plan.txt"}}).AssertOK()
	owner.Post("/people/restore/"+itoa(f.alexID), nil).AssertNotFound()
	owner.Command("trash:purge").AssertSuccessful().AssertOutputContains("Deleted 1 removed account(s).")

	owner.AssertDatabaseMissing("users", map[string]any{"id": f.alexID})
	for _, table := range []string{"folder_members", "devices", "pairing_tokens", "reset_links", "sessions"} {
		owner.AssertDatabaseMissing(table, map[string]any{"user_id": f.alexID})
	}
	owner.AssertDatabaseMissing("shares", map[string]any{"created_by": f.alexID})
	owner.AssertDatabaseCount("shares", 1)
	owner.NewBrowser().Get(f.shareURL).AssertNotFound()

	// Private files are gone from the server, wherever they were.
	for _, file := range []string{files["private"], files["photos"], files["trashed"], secret} {
		if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
			t.Fatalf("%s is still on disk: %v", filepath.Dir(file), err)
		}
	}
	for _, id := range []int64{f.myFiles, f.photos, f.alreadyBin, 8} {
		owner.AssertDatabaseMissing("folders", map[string]any{"id": id})
	}

	// Sam takes over the shared folder and what's in its Trash.
	samID := userID(t, f.sam)
	owner.AssertDatabaseHas("folders", map[string]any{"id": f.trip, "owner_id": samID, "deleted_at": nil})
	f.sam.Get("/folders/"+itoa(f.trip)).AssertOK().AssertProp("canManageMembers", true)
	f.sam.Get("/trash").AssertPropCount("items", 1)
	owner.Get("/folders/" + itoa(f.trip)).AssertForbidden()
	assertFile(t, f.path(f.family, "keep.txt"))
}

func TestASharedFolderPassesToAnEditorWhoCanSignIn(t *testing.T) {
	owner := peopleClient(t, t.TempDir(), nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alex.Post("/folders", url.Values{"name": {"Trip"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/3")
	ids := map[string]int64{"Alex": userID(t, alex)}
	for _, person := range []struct{ name, role string }{
		{"Blocked", models.MemberRoleEditor},
		{"Viewer", models.MemberRoleViewer},
		{"Editor", models.MemberRoleEditor},
		{"Later", models.MemberRoleEditor},
	} {
		browser := invitePerson(t, owner, strings.ToLower(person.name)+"@family.local", person.name, "a password 1234")
		ids[person.name] = userID(t, browser)
		alex.Post("/folders/3/members", url.Values{"user_id": {itoa(ids[person.name])}, "role": {person.role}})
	}
	owner.Post("/people/block/"+itoa(ids["Blocked"]), nil).AssertRedirect("/admin/people")

	owner.Delete("/people/" + itoa(ids["Alex"])).AssertRedirect("/admin/people")
	owner.Travel(accounts.RemovalGrace + time.Hour)
	owner.Command("trash:purge").AssertSuccessful()

	owner.AssertDatabaseHas("folders", map[string]any{"id": 3, "owner_id": ids["Editor"]})
}

func TestTheServerOwnerOnlySeesTheirOwnFoldersInTrash(t *testing.T) {
	f := newRemovalFixture(t)

	// "Old" is Alex's, in Trash since before.
	if names := folderNames(f.owner, "/trash", "deletedFolders"); len(names) != 0 {
		t.Fatalf("owner sees folders in Trash: %v", names)
	}
	f.owner.Post("/trash/folders/"+itoa(f.alreadyBin)+"/restore", nil).AssertForbidden()
	f.owner.Delete("/trash/folders/" + itoa(f.alreadyBin)).AssertForbidden()

	if names := folderNames(f.alex, "/trash", "deletedFolders"); !slices.Equal(names, []string{"Old"}) {
		t.Fatalf("Alex's folders in Trash = %v", names)
	}
	f.alex.Post("/trash/folders/"+itoa(f.alreadyBin)+"/restore", nil).AssertRedirect("/trash")

	// Nor can they move a private folder to Trash, or let themselves into a
	// shared one, from the web or a Mac.
	_, ownerToken := pairTestDevice(t, f.owner, f.owner, "Pat MacBook", "PAT-MAC-1")
	api := f.owner.NewBrowser()
	for _, id := range []int64{f.photos, f.trip} {
		f.owner.Delete("/folders/" + itoa(id)).AssertForbidden()
		api.Do(agentRequest(t, api, http.MethodDelete, "/api/agent/folders/"+itoa(id), ownerToken, nil)).AssertForbidden()
	}
	f.owner.Post("/folders/"+itoa(f.trip)+"/members", url.Values{"user_id": {"1"}, "role": {models.MemberRoleEditor}}).AssertForbidden()
}

func TestRemovingWhileSyncthingIsDownHealsOnReconcile(t *testing.T) {
	f := newRemovalFixture(t)

	f.st.up.Store(false)
	f.owner.Delete("/people/" + itoa(f.alexID)).AssertRedirect("/admin/people")
	f.st.up.Store(true)

	f.owner.Command("sync:reconcile").AssertSuccessful()
	if f.st.hasDevice("ALEX-MAC-1") {
		t.Fatal("reconcile kept the removed person's device")
	}
	if !slices.Equal(f.st.folderDeviceIDs("skrin-5"), []string{"SAM-MAC-1"}) {
		t.Fatalf("skrin-5 devices = %v", f.st.folderDeviceIDs("skrin-5"))
	}
}

func TestARemovedPersonsIDIsNeverHandedOutAgain(t *testing.T) {
	dataDir := t.TempDir()
	owner := peopleClient(t, dataDir, nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	writeFile(t, filepath.Join(dataDir, "users", itoa(alexID), "diary.txt"), 10)

	// Alex has the highest ID, which SQLite would hand out again without
	// AUTOINCREMENT.
	owner.Delete("/people/" + itoa(alexID)).AssertRedirect("/admin/people")
	owner.Travel(accounts.RemovalGrace)
	owner.Command("trash:purge").AssertSuccessful()

	nova := invitePerson(t, owner, "nova@family.local", "Nova", "nova password 123")
	novaID := userID(t, nova)
	if novaID <= alexID {
		t.Fatalf("new account got ID %d, the removed one had %d", novaID, alexID)
	}
	nova.Get("/").AssertPropCount("folders", 1)
	folderID := nova.Get("/").Prop[int64]("folders.0.id")
	nova.Get("/folders/"+itoa(folderID)).AssertOK().AssertPropCount("entries", 0)
	owner.AssertDatabaseHas("folders", map[string]any{"owner_id": novaID, "disk_path": "users/" + strconv.FormatInt(novaID, 10)})
}
