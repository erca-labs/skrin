package feature_test

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

func TestFileVersionsAreListedAndRestoredInPlace(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")
	uploadTestFile(t, owner, 2, "", "Budget.xlsx", []byte("current"))
	found, err := filepath.Glob(filepath.Join(dataDir, "*", "*", "Budget.xlsx"))
	if err != nil || len(found) != 1 {
		t.Fatalf("Budget.xlsx is at %v, %v", found, err)
	}
	root := filepath.Dir(found[0])
	if err := os.MkdirAll(filepath.Join(root, ".stversions"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".stversions", "Budget~20261224-101500.xlsx"), []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}

	owner.Get("/folders/2/versions?path=Budget.xlsx").AssertOK().
		AssertJSONPath("versions.0.version_path", "Budget~20261224-101500.xlsx").
		AssertJSONPath("versions.0.size", 2)
	owner.Get("/folders/2/versions?path=Other.xlsx").AssertOK().
		AssertJSON(map[string]any{"versions": []any{}})
	owner.Get("/folders/2/versions?path=" + url.QueryEscape("../1")).AssertNotFound()

	// The file that is there now stays as it is, and the notice is left to the page that asked.
	version := url.Values{"version_path": {"Budget~20261224-101500.xlsx"}}
	owner.Post("/folders/2/versions/restore", version).AssertOK().
		AssertJSON(map[string]string{"path": "Budget (restored).xlsx", "name": "Budget (restored).xlsx"})
	if data, err := os.ReadFile(filepath.Join(root, "Budget.xlsx")); err != nil || string(data) != "current" {
		t.Fatalf("Budget.xlsx = %q, %v", data, err)
	}
	owner.Get("/folders/2").AssertProp("notice", "").AssertPropCount("entries", 2)
	owner.Post("/folders/2/versions/restore", url.Values{"version_path": {"Gone~20261224-101500.xlsx"}}).AssertNotFound()

	viewer := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	viewer.Get("/folders/2/versions?path=Budget.xlsx").AssertForbidden()
	owner.Post("/folders/2/members", url.Values{"user_id": {"2"}, "role": {models.MemberRoleViewer}})
	viewer.Get("/folders/2").AssertOK()
	viewer.Get("/folders/2/versions?path=Budget.xlsx").AssertForbidden()
	viewer.Post("/folders/2/versions/restore", version).AssertForbidden()
}

func TestChangingTheOpenDirectoryFollowsIt(t *testing.T) {
	owner := tests.New(t)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	for _, dir := range [][2]string{{"", "Trips"}, {"", "Archive"}, {"Trips", "Rome"}} {
		owner.Post("/folders/1/directories", url.Values{"dir": {dir[0]}, "name": {dir[1]}}).AssertOK()
	}
	from := func(page string) *laraveltest.Client {
		return owner.WithoutRedirects().WithHeader("Referer", page)
	}

	from("/folders/1?path=Trips%2FRome").
		Put("/folders/1/rename", url.Values{"path": {"Trips/Rome"}, "name": {"Rome & Ostia"}}).
		AssertRedirect("/folders/1?path=Trips%2FRome+%26+Ostia")
	from("/folders/1?path=Trips%2FRome+%26+Ostia").
		Put("/folders/1/move", url.Values{"path": {"Trips/Rome & Ostia"}, "target_dir": {"Archive"}}).
		AssertRedirect("/folders/1?path=Archive%2FRome+%26+Ostia")
	from("/folders/1?path=Archive%2FRome+%26+Ostia").
		Post("/folders/1/trash", url.Values{"path": {"Archive/Rome & Ostia"}}).
		AssertRedirect("/folders/1?path=Archive")
	from("/folders/1?path=Archive").
		Post("/folders/1/trash", url.Values{"path": {"Archive"}}).
		AssertRedirect("/folders/1")

	// From the list that a directory is in, the page stays where it was.
	from("/folders/1").
		Put("/folders/1/rename", url.Values{"path": {"Trips"}, "name": {"Journeys"}}).
		AssertRedirect("/folders/1")
}
