package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

// A member who is not the server owner creates a shared folder, manages its people, and
// moves it to Trash, but cannot manage people in a shared folder they were only added to.
func TestMemberManagesTheSharedFolderTheyCreated(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// The owner's shared folder brings in two members: Alex (user 2) and Sam (user 3).
	owner.Post("/folders", url.Values{
		"name": {"House"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")

	join := func(email, name string) *laraveltest.Client {
		inviteURL := owner.Post("/folders/2/invites", url.Values{
			"email": {email},
			"role":  {models.MemberRoleEditor},
		}).AssertRedirect("/folders/2").AssertInertia("Folder").Prop[string]("inviteUrl")

		person := owner.NewBrowser()
		person.Post(inviteURL, url.Values{
			"name":     {name},
			"password": {"another strong password"},
		}).AssertRedirect("/folders/2")

		return person
	}
	alex := join("alex@family.local", "Alex")
	join("sam@family.local", "Sam")

	alex.Post("/folders", url.Values{
		"name": {"Alex Shared"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/5")

	page := alex.Get("/folders/5").
		AssertOK().
		AssertProp("canManageMembers", true).
		AssertPropCount("members", 1).
		AssertProp("members.0.name", "Alex").
		AssertPropCount("allUsers", 3)

	// Alex can choose from everyone's names, but gets nothing else about them.
	for _, option := range page.Prop[[]map[string]any]("allUsers") {
		if len(option) != 2 || option["id"] == nil || option["name"] == nil {
			t.Fatalf("option = %v, want only id and name", option)
		}
	}

	// Invite someone new.
	alex.Post("/folders/5/invites", url.Values{
		"email": {"kim@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/5")
	alex.Get("/folders/5").AssertPropCount("pendingInvites", 1)
	alex.AssertDatabaseHas("invites", map[string]any{"folder_id": 5, "email": "kim@family.local"})

	// Add someone who has an account, then change their role.
	alex.Post("/folders/5/members", url.Values{
		"user_id": {"3"},
		"role":    {models.MemberRoleViewer},
	}).AssertRedirect("/folders/5")
	alex.AssertDatabaseHas("folder_members", map[string]any{"folder_id": 5, "user_id": 3, "role": models.MemberRoleViewer})

	alex.Post("/folders/5/members", url.Values{
		"user_id": {"3"},
		"role":    {models.MemberRoleEditor},
	}).AssertRedirect("/folders/5")
	alex.AssertDatabaseHas("folder_members", map[string]any{"folder_id": 5, "user_id": 3, "role": models.MemberRoleEditor})

	// Remove them again.
	alex.Delete("/folders/5/members/3").AssertRedirect("/folders/5")
	alex.AssertDatabaseMissing("folder_members", map[string]any{"folder_id": 5, "user_id": 3})

	// In the owner's folder Alex is only a member, so the server refuses every change to its people.
	alex.Get("/folders/2").AssertOK().AssertProp("canManageMembers", false)
	alex.Post("/folders/2/invites", url.Values{
		"email": {"lee@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertForbidden()
	alex.Post("/folders/2/members", url.Values{
		"user_id": {"3"},
		"role":    {models.MemberRoleViewer},
	}).AssertForbidden()
	alex.Delete("/folders/2/members/3").AssertForbidden()
	alex.Delete("/folders/2").AssertForbidden()
	alex.AssertDatabaseHas("folder_members", map[string]any{"folder_id": 2, "user_id": 3, "role": models.MemberRoleEditor})

	// Alex can move the folder they made to Trash and find it there.
	alex.Get("/").AssertProp("folders.1.name", "Alex Shared").
		AssertProp("folders.1.mine", true).
		AssertProp("folders.1.can_trash", true)
	// The redirect would show the notice, and it shows only once.
	alex.WithoutRedirects().Delete("/folders/5").AssertRedirect("/")
	alex.Get("/").
		AssertProp("notice", "Moved Alex Shared to Trash.").
		AssertProp("noticeInTrash", true)
	alex.Get("/").AssertProp("notice", "")
	alex.Get("/trash").
		AssertOK().
		AssertPropCount("deletedFolders", 1).
		AssertProp("deletedFolders.0.name", "Alex Shared")
}
