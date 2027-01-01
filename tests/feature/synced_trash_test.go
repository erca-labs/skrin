package feature_test

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"app/models"
	"app/tests"
)

func TestFilesDeletedOnAMacAreInTrash(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	root := filepath.Join(dataDir, "shared", "2")
	put := func(rel, data string) string {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}

		return full
	}
	gone := func(full string) {
		t.Helper()
		if _, err := os.Stat(full); !os.IsNotExist(err) {
			t.Fatalf("%s is still there: %v", full, err)
		}
	}
	put(".stversions/Docs/Plan~20261224-101500.txt", "v1")
	put(".stversions/Docs/Plan~20261224-111500.txt", "newest")
	put(".stversions/Budget~20261224-101500.xlsx", "before")
	put("Budget.xlsx", "now")
	owner.Get("/").AssertOK()
	owner.Get("/status").AssertOK() // counts the folders, so that the lists come with the page

	owner.Get("/trash").AssertOK().AssertPropCount("items", 0).AssertPropCount("syncedItems", 1).
		AssertProp("syncedItems.0.original_path", "Docs/Plan.txt").
		AssertProp("syncedItems.0.size", 6)
	owner.Get("/history").AssertOK().AssertPropCount("versions", 1).
		AssertProp("versions.0.original_path", "Budget.xlsx")

	// Only editors see or touch them.
	plan := url.Values{"path": {"Docs/Plan.txt"}}
	viewer := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	viewer.Post("/trash/synced/2/restore", plan).AssertForbidden()
	owner.Post("/folders/2/members", url.Values{"user_id": {"2"}, "role": {models.MemberRoleViewer}})
	viewer.Get("/status").AssertOK()
	viewer.Get("/trash").AssertOK().AssertPropCount("syncedItems", 0)
	viewer.Post("/trash/synced/2/restore", plan).AssertForbidden()
	viewer.Delete("/trash/synced/2?" + plan.Encode()).AssertForbidden()

	// Restoring brings back the newest copy. What was there before is version history again.
	owner.Post("/trash/synced/2/restore", plan).AssertRedirect("/trash")
	if data, err := os.ReadFile(filepath.Join(root, "Docs", "Plan.txt")); err != nil || string(data) != "newest" {
		t.Fatalf("Plan.txt = %q, %v", data, err)
	}
	owner.Get("/trash").AssertPropCount("syncedItems", 0)
	owner.Get("/history").AssertPropCount("versions", 3)
	owner.Post("/trash/synced/2/restore", url.Values{"path": {"Nothing.txt"}}).AssertNotFound()
	owner.Post("/trash/synced/2/restore", url.Values{"path": {"../1/Nothing.txt"}}).AssertNotFound()

	// Copies of a file that's there are never deleted, such as from a page that's out of date.
	owner.Delete("/trash/synced/2?" + plan.Encode()).AssertRedirect("/trash")
	owner.Get("/history").AssertPropCount("versions", 3)

	if err := os.Remove(filepath.Join(root, "Docs", "Plan.txt")); err != nil {
		t.Fatal(err)
	}
	owner.Delete("/trash/synced/2?" + plan.Encode()).AssertRedirect("/trash")
	gone(filepath.Join(root, ".stversions", "Docs", "Plan~20261224-101500.txt"))
	gone(filepath.Join(root, ".stversions", "Docs", "Plan~20261224-111500.txt"))

	// Moved to Trash in Skrin, a file is listed once, and deleting it takes its earlier copies too.
	owner.Post("/folders/2/trash", url.Values{"path": {"Budget.xlsx"}})
	owner.Get("/trash").AssertPropCount("items", 1).AssertPropCount("syncedItems", 0)
	owner.Delete("/trash/1").AssertRedirect("/trash")
	owner.Get("/trash").AssertPropCount("items", 0).AssertPropCount("syncedItems", 0)
	gone(filepath.Join(root, ".stversions", "Budget~20261224-101500.xlsx"))
}
