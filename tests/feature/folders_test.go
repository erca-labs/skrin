package feature_test

import (
	"net/url"
	"strconv"
	"testing"

	"app/models"
	"app/tests"
)

func TestUsersCanCreateMultiplePrivateFolders(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{
		"name": {"Documents"},
		"kind": {"personal"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{
		"name": {"Receipts"},
		"kind": {"personal"},
	}).AssertRedirect("/")

	// Owner sees My files + Documents + Receipts sorted alphabetically.
	owner.Get("/").
		AssertOK().
		AssertInertia("Home").
		AssertProp("folders.0.name", "Documents").
		AssertProp("folders.1.name", "My files").
		AssertProp("folders.2.name", "Receipts")

	// Create a shared folder and invite a member directly into it.
	owner.Post("/folders", url.Values{
		"name": {"House"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/4")

	inviteURL := owner.Post("/folders/4/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/4").AssertInertia("Folder").Prop[string]("inviteUrl")

	member := owner.NewBrowser()
	member.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong password"},
	}).AssertRedirect("/folders/4")

	member.Post("/folders", url.Values{
		"name": {"Alex Photos"},
		"kind": {"personal"},
	}).AssertRedirect("/")

	// Member sees only their own two private folders plus the shared folder they joined.
	member.Get("/").
		AssertOK().
		AssertInertia("Home").
		AssertProp("folders.0.name", "Alex Photos").
		AssertProp("folders.1.name", "My files").
		AssertProp("folders.2.name", "House")

	// Any user can create their own shared volume and invite others into it.
	member.Post("/folders", url.Values{
		"name": {"Alex Shared"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/7")

	member.Get("/").
		AssertOK().
		AssertPropCount("folders", 4).
		AssertProp("folders.2.name", "Alex Shared")
}

func TestHomeListsFoldersInNameOrder(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	for _, name := range []string{"Year 10", "äpplen", "Year 2", "Åre"} {
		owner.Post("/folders", url.Values{"name": {name}, "kind": {models.FolderKindPersonal}}).AssertRedirect("/")
	}

	owner.Get("/").
		AssertOK().
		AssertProp("folders.0.name", "My files").
		AssertProp("folders.1.name", "Year 2").
		AssertProp("folders.2.name", "Year 10").
		AssertProp("folders.3.name", "Åre").
		AssertProp("folders.4.name", "äpplen")
}

func TestSoftDeleteAndRestoreVolume(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	owner.Post("/folders", url.Values{
		"name": {"Desktop"},
		"kind": {models.FolderKindPersonal},
	}).AssertRedirect("/")

	desktopID := owner.Get("/").Prop[int64]("folders.0.id")
	idStr := strconv.FormatInt(desktopID, 10)

	owner.Delete("/folders/" + idStr).AssertRedirect("/")
	owner.Get("/").AssertOK().AssertPropCount("folders", 1)
	owner.Get("/folders/" + idStr).AssertNotFound()

	owner.Get("/trash").
		AssertOK().
		AssertInertia("Trash").
		AssertPropCount("deletedFolders", 1).
		AssertProp("deletedFolders.0.name", "Desktop")

	owner.Post("/trash/folders/"+idStr+"/restore", nil).AssertRedirect("/trash")
	owner.Get("/").AssertOK().AssertPropCount("folders", 2)
}
