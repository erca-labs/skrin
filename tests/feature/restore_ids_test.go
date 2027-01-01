package feature_test

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
)

func folderIDs(browser *laraveltest.Client) map[string]int64 {
	ids := map[string]int64{}
	for _, folder := range browser.Get("/").AssertOK().Prop[[]map[string]any]("folders") {
		ids[folder["name"].(string)] = int64(folder["id"].(float64))
	}

	return ids
}

// createdFolder makes a folder called name and returns its ID.
func createdFolder(t *testing.T, browser *laraveltest.Client, name, kind string) int64 {
	t.Helper()
	browser.Post("/folders", url.Values{"name": {name}, "kind": {kind}})
	if id, ok := folderIDs(browser)[name]; ok {
		return id
	}
	t.Fatalf("no folder %q", name)

	return 0
}

// A restored database doesn't know the accounts and folders made after the
// backup, and would hand out their IDs again. A new database over the same
// files is the furthest back a restore can go.
func TestNewAccountsAndFoldersStartEmptyAfterARestore(t *testing.T) {
	dataDir := t.TempDir()
	before := peopleClient(t, dataDir, nil)
	setupOwner(t, before)
	anna := invitePerson(t, before, "anna@family.local", "Anna", "anna password 123")
	annaID := userID(t, anna)
	diaries := createdFolder(t, anna, "Diaries", models.FolderKindPersonal)
	house := createdFolder(t, anna, "House", models.FolderKindShared)
	left := []string{
		filepath.Join(dataDir, "users", "1", "left.txt"),
		filepath.Join(dataDir, "users", itoa(annaID), "left.txt"),
		filepath.Join(dataDir, "users", itoa(annaID)+"-"+itoa(diaries), "left.txt"),
		filepath.Join(dataDir, "shared", itoa(house), "left.txt"),
	}
	for _, path := range left {
		writeFile(t, path, 10)
	}

	after := peopleClient(t, dataDir, nil)
	setupOwner(t, after)
	bob := invitePerson(t, after, "bob@family.local", "Bob", "bob password 1234")
	if id := userID(t, bob); id <= annaID {
		t.Errorf("Bob got ID %d, which Anna's files may belong to", id)
	}
	for _, browser := range []*laraveltest.Client{after, bob} {
		// Enough of them to pass every ID that was used before.
		for _, name := range []string{"A", "B", "C"} {
			for _, kind := range []string{models.FolderKindPersonal, models.FolderKindShared} {
				if id := createdFolder(t, browser, name+" "+kind, kind); id == diaries || id == house {
					t.Errorf("new %s folder got ID %d, which a Mac may still sync", kind, id)
				}
			}
		}
		for name, id := range folderIDs(browser) {
			if entries := folderNames(browser, "/folders/"+itoa(id), "entries"); len(entries) != 0 {
				t.Errorf("new folder %q opens with %s", name, strings.Join(entries, ", "))
			}
		}
	}
	for _, path := range left {
		assertFile(t, path)
	}
}
