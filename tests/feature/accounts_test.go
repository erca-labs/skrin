package feature_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

func TestSetupCreatesOwnerAndLocksSetupPage(t *testing.T) {
	client := tests.New(t)

	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/").AssertAuthenticated()

	client.Get("/").
		AssertOK().
		AssertInertia("Home").
		AssertPropCount("folders", 1).
		AssertProp("folders.0.name", "My files").
		AssertProp("folders.0.kind", models.FolderKindPersonal).
		AssertProp("folders.0.role", models.MemberRoleEditor)

	client.Get("/setup").AssertNotFound()
}

func TestSignInRejectsWrongPasswordAndAllowsValidPassword(t *testing.T) {
	client := tests.New(t)

	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	client.Delete("/session").AssertRedirect("/login")

	client.Post("/login", url.Values{
		"email":    {"pat@family.local"},
		"password": {"wrong password"},
	}).AssertInvalid("email")

	client.Post("/login", url.Values{
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertAuthenticated().AssertRedirect("/")
}

func TestInviteAndSharedFolderAccessFlow(t *testing.T) {
	owner := tests.New(t)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Owner creates a shared folder (redirects straight into it).
	owner.Post("/folders", url.Values{
		"name": {"Summer 2026"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")

	// Owner creates a single-use invite directly inside the shared folder.
	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")

	if !strings.HasPrefix(inviteURL, "/invites/") {
		t.Fatalf("expected /invites/ URL, got %q", inviteURL)
	}

	// Family member accepts the invite in a separate browser session.
	member := owner.NewBrowser()
	member.Get(inviteURL).AssertOK().AssertInertia("Invite").AssertProp("email", "alex@family.local")
	member.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong password"},
	}).AssertAuthenticated().AssertRedirect("/folders/2")

	// Invite cannot be reused.
	member.Get(inviteURL).AssertNotFound()

	// Legacy /family route is gone.
	member.Get("/family").AssertNotFound()
	member.Post("/folders", url.Values{
		"name": {"Alex Team"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/4")

	// Member sees their private folder plus their shared folders.
	member.Get("/").
		AssertOK().
		AssertPropCount("folders", 3).
		AssertProp("folders.0.name", "My files").
		AssertProp("folders.1.name", "Alex Team").
		AssertProp("folders.2.name", "Summer 2026").
		AssertProp("folders.2.kind", models.FolderKindShared).
		AssertProp("folders.2.role", models.MemberRoleViewer)

	// Non-owner cannot remove/manage members on Summer 2026.
	member.Post("/folders/2/invites", url.Values{
		"email": {"nope@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertForbidden()
}

func TestInviteDirectlyFromSharedFolderGrantsAccess(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{
		"name": {"Trip Planning"},
		"kind": {"shared"},
	}).AssertRedirect("/folders/2")

	folderID := owner.Get("/").Prop[int64]("folders.1.id")
	folderPath := "/folders/" + strconv.FormatInt(folderID, 10)

	inviteURL := owner.Post(folderPath+"/invites", url.Values{
		"email": {"sam@example.com"},
		"role":  {models.MemberRoleEditor},
	}).AssertRedirect(folderPath).AssertInertia("Folder").Prop[string]("inviteUrl")

	guest := owner.NewBrowser()
	guest.Get(inviteURL).
		AssertOK().
		AssertInertia("Invite").
		AssertProp("folderName", "Trip Planning")

	guest.Post(inviteURL, url.Values{
		"name":     {"Sam"},
		"password": {"a very good password"},
	}).AssertAuthenticated().AssertRedirect(folderPath)

	guest.Get(folderPath).
		AssertOK().
		AssertInertia("Folder").
		AssertProp("role", models.MemberRoleEditor)
}

func TestEveryPageListsTheFoldersTheUserCanOpen(t *testing.T) {
	owner := tests.New(t)
	owner.Get("/setup").AssertOK().AssertPropCount("sidebarFolders", 0)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").Prop[string]("inviteUrl")
	owner.Post("/folders", url.Values{"name": {"Not for Alex"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/3")

	for _, page := range []string{"/devices", "/folders/2"} {
		owner.Get(page).AssertOK().
			AssertPropCount("sidebarFolders", 3).
			AssertProp("sidebarFolders.0.name", "My files").
			AssertProp("sidebarFolders.1.id", 2).
			AssertProp("sidebarFolders.1.kind", models.FolderKindShared)
	}

	member := owner.NewBrowser()
	member.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {"another strong password"}}).AssertAuthenticated()
	member.Get("/account").AssertOK().
		AssertPropCount("sidebarFolders", 2).
		AssertProp("sidebarFolders.1.name", "Family")

	// A folder in Trash leaves the list at once.
	owner.Delete("/folders/2").AssertRedirect("/")
	member.Get("/account").AssertOK().AssertPropCount("sidebarFolders", 1)
}
