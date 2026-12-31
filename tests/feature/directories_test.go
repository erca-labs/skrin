package feature_test

import (
	"net/url"
	"testing"

	"app/models"
	"app/tests"
)

func TestDirectoriesListsWhereToMoveSomething(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	owner.Post("/folders/2/directories", url.Values{"dir": {""}, "name": {"Recipes"}}).AssertOK()
	owner.Post("/folders/2/directories", url.Values{"dir": {"Recipes"}, "name": {"Christmas"}}).AssertOK()
	uploadTestFile(t, owner, 2, "", "ham.txt", []byte("ham"))

	// Only folders, and none that Skrin keeps for itself.
	owner.Get("/folders/2/directories").AssertOK().
		AssertJSON(map[string]any{"directories": []map[string]string{{"name": "Recipes", "path": "Recipes"}}})
	owner.Get("/folders/2/directories?path=Recipes").AssertOK().
		AssertJSON(map[string]any{"directories": []map[string]string{{"name": "Christmas", "path": "Recipes/Christmas"}}})
	owner.Get("/folders/2/directories?path=Recipes/Christmas").AssertOK().
		AssertJSON(map[string]any{"directories": []map[string]string{}})
	for _, path := range []string{"Nowhere", "../1", ".stversions", "ham.txt"} {
		owner.Get("/folders/2/directories?path=" + url.QueryEscape(path)).AssertNotFound()
	}

	viewer := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	viewer.Get("/folders/2/directories").AssertForbidden()
	owner.Post("/folders/2/members", url.Values{"user_id": {"2"}, "role": {models.MemberRoleViewer}})
	viewer.Get("/folders/2").AssertOK()
	viewer.Get("/folders/2/directories").AssertForbidden()
}

func TestOwnerTrashesSomeoneElsesFolder(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alex.Post("/folders", url.Values{"name": {"House"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/3")
	alex.Post("/folders/3/members", url.Values{"user_id": {"1"}, "role": {models.MemberRoleEditor}})

	owner.Get("/").
		AssertProp("folders.1.name", "House").
		AssertProp("folders.1.mine", false).
		AssertProp("folders.1.can_trash", true)
	// It ends up in Alex's Trash, so the notice says who can restore it and doesn't point to one's own.
	owner.WithoutRedirects().Delete("/folders/3").AssertRedirect("/")
	owner.Get("/").
		AssertProp("notice", "Moved House to Trash. The person who made it can restore it.").
		AssertProp("noticeInTrash", false)
	owner.Get("/trash").AssertPropCount("deletedFolders", 0)
	alex.Get("/trash").AssertProp("deletedFolders.0.name", "House")
}
