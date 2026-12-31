package feature_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

type bulkFailure struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type bulkResult struct {
	Action  string        `json:"action"`
	Message string        `json:"message"`
	Done    int           `json:"done"`
	Failed  []bulkFailure `json:"failed"`
}

// bulkFolder signs up an owner and writes files into their personal folder.
func bulkFolder(t *testing.T, files ...string) (*laraveltest.Client, string, string) {
	t.Helper()
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	personal := filepath.Join(dataDir, "users", "1")
	for _, f := range files {
		full := filepath.Join(personal, filepath.FromSlash(f))
		if strings.HasSuffix(f, "/") {
			if err := os.MkdirAll(full, 0o750); err != nil {
				t.Fatal(err)
			}

			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return owner, "/folders/" + strconv.FormatInt(folderID, 10), personal
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)

	return err == nil
}

func TestMoveSeveralItems(t *testing.T) {
	owner, base, dir := bulkFolder(t, "a.jpg", "b.jpg", "Trips/c.jpg", "Archive/")

	res := owner.Put(base+"/move", url.Values{
		"paths[]":    {"a.jpg", "b.jpg", "Trips"},
		"target_dir": {"Archive"},
	}).AssertOK().Flash[bulkResult]("bulk")

	if res.Action != "move" || res.Done != 3 || len(res.Failed) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Message != "Moved 3 items to Archive." {
		t.Fatalf("message: %q", res.Message)
	}
	for _, p := range []string{"Archive/a.jpg", "Archive/b.jpg", "Archive/Trips/c.jpg"} {
		if !exists(t, filepath.Join(dir, p)) {
			t.Fatalf("%s missing", p)
		}
	}

	// One item through the old field still works as before.
	owner.Put(base+"/move", url.Values{"path": {"Archive/a.jpg"}, "target_dir": {""}})
	if !exists(t, filepath.Join(dir, "a.jpg")) {
		t.Fatal("single move did not happen")
	}
}

func TestMoveSeveralReportsWhatFailed(t *testing.T) {
	owner, base, dir := bulkFolder(t, "a.jpg", "b.jpg", "Archive/b.jpg", "Archive/Inner/")

	res := owner.Put(base+"/move", url.Values{
		"paths[]":    {"a.jpg", "b.jpg", "missing.jpg", "Archive"},
		"target_dir": {"Archive/Inner"},
	}).AssertOK().Flash[bulkResult]("bulk")

	if res.Done != 2 {
		t.Fatalf("expected a.jpg and b.jpg moved, got %+v", res)
	}
	reasons := map[string]string{}
	for _, f := range res.Failed {
		reasons[f.Path] = f.Reason
	}
	if len(reasons) != 2 ||
		!strings.Contains(reasons["missing.jpg"], "no longer here") ||
		!strings.Contains(reasons["Archive"], "into itself") {
		t.Fatalf("unexpected failures: %+v", res.Failed)
	}
	if res.Message != "Moved 2 of 4 items to Archive/Inner. 2 were not moved." {
		t.Fatalf("message: %q", res.Message)
	}
	if !exists(t, filepath.Join(dir, "Archive/Inner/a.jpg")) || !exists(t, filepath.Join(dir, "Archive/Inner/b.jpg")) {
		t.Fatal("the items that could move did not")
	}

	// A name already taken at the destination fails that one item only.
	res = owner.Put(base+"/move", url.Values{
		"paths[]":    {"Archive/Inner/b.jpg"},
		"target_dir": {"Archive"},
	}).AssertOK().Flash[bulkResult]("bulk")
	if res.Done != 0 || len(res.Failed) != 1 || res.Failed[0].Name != "b.jpg" ||
		!strings.Contains(res.Failed[0].Reason, "already there") || res.Message != "b.jpg was not moved." {
		t.Fatalf("unexpected result: %+v", res)
	}

	// A destination that isn't a folder is refused before anything moves.
	owner.Put(base+"/move", url.Values{"paths[]": {"Archive/Inner/a.jpg"}, "target_dir": {"Nowhere"}}).
		AssertInvalid("target_dir")
	owner.Put(base+"/move", url.Values{"paths[]": {"Archive/Inner/a.jpg"}, "target_dir": {".stversions"}}).
		AssertInvalid("target_dir")
}

func TestTrashSeveralItems(t *testing.T) {
	owner, base, dir := bulkFolder(t, "a.jpg", "b.jpg", "Trips/c.jpg", "Trips/d.jpg")

	// Duplicates count once, and an item inside a selected folder goes with that folder.
	res := owner.Post(base+"/trash", url.Values{
		"paths[]": {"a.jpg", "b.jpg", "/a.jpg", "Trips", "Trips/c.jpg"},
	}).AssertOK().Flash[bulkResult]("bulk")

	if res.Action != "trash" || res.Done != 3 || len(res.Failed) != 0 || res.Message != "Moved 3 items to Trash." {
		t.Fatalf("unexpected result: %+v", res)
	}
	owner.Get("/trash").AssertOK().AssertPropCount("items", 3)
	if exists(t, filepath.Join(dir, "a.jpg")) || exists(t, filepath.Join(dir, "Trips")) {
		t.Fatal("trashed items are still in the folder")
	}

	// Every trashed item restores on its own.
	trashID := owner.Get("/trash").Prop[int64]("items.0.id")
	owner.Post("/trash/"+strconv.FormatInt(trashID, 10)+"/restore", nil).AssertRedirect("/trash")
	owner.Get("/trash").AssertOK().AssertPropCount("items", 2)
}

func TestTrashSeveralRefusesHiddenPathsAndKeepsGoing(t *testing.T) {
	owner, base, dir := bulkFolder(t, "a.jpg", "Trips/.DS_Store", "Trips/.Trashes/501/x.jpg")

	res := owner.Post(base+"/trash", url.Values{
		"paths[]": {"Trips/.DS_Store", "a.jpg", "Trips/.Trashes/501", "../outside"},
	}).AssertOK().Flash[bulkResult]("bulk")

	if res.Done != 1 || len(res.Failed) != 3 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, f := range res.Failed {
		if f.Reason != "That location is not allowed." {
			t.Fatalf("unexpected reason for %q: %q", f.Path, f.Reason)
		}
	}
	if !exists(t, filepath.Join(dir, "Trips/.DS_Store")) || !exists(t, filepath.Join(dir, "Trips/.Trashes/501/x.jpg")) {
		t.Fatal("a hidden file was touched")
	}
	if res.Message != "Moved 1 of 4 items to Trash. 3 were not moved." {
		t.Fatalf("message: %q", res.Message)
	}
}

func TestTrashSeveralPutsBackAnItemWhoseRecordFails(t *testing.T) {
	owner, base, dir := bulkFolder(t, "a.jpg", "b.jpg", "c.jpg")

	// Saving b.jpg's Trash record fails, so b.jpg alone must stay where it was.
	if _, err := db.Unprepared(owner.Context(), `CREATE TRIGGER refuse_b BEFORE INSERT ON trash_items
		WHEN NEW.original_path = 'b.jpg' BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}

	res := owner.Post(base+"/trash", url.Values{"paths[]": {"a.jpg", "b.jpg", "c.jpg"}}).
		AssertOK().Flash[bulkResult]("bulk")

	if res.Done != 2 || len(res.Failed) != 1 || res.Failed[0].Path != "b.jpg" ||
		!strings.Contains(res.Failed[0].Reason, "left where it was") {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !exists(t, filepath.Join(dir, "b.jpg")) {
		t.Fatal("b.jpg was not put back")
	}
	if exists(t, filepath.Join(dir, "a.jpg")) || exists(t, filepath.Join(dir, "c.jpg")) {
		t.Fatal("a.jpg and c.jpg should be in Trash")
	}
	owner.Get("/trash").AssertOK().AssertPropCount("items", 2)
}

func TestBulkLimitAndEmptyList(t *testing.T) {
	owner, base, _ := bulkFolder(t, "a.jpg")

	tooMany := make([]string, 501)
	for i := range tooMany {
		tooMany[i] = "f" + strconv.Itoa(i) + ".jpg"
	}
	owner.Post(base+"/trash", url.Values{"paths[]": tooMany}).AssertInvalid("paths")
	owner.Put(base+"/move", url.Values{"paths[]": tooMany, "target_dir": {""}}).AssertInvalid("paths")

	owner.PostJSON(base+"/trash", map[string]any{"paths": []string{}}).AssertInvalid("paths")
	owner.PutJSON(base+"/move", map[string]any{"paths": []string{}, "target_dir": ""}).AssertInvalid("paths")
	owner.Post(base+"/trash", nil).AssertInvalid("path")
	owner.Get("/trash").AssertOK().AssertPropCount("items", 0)
}

func TestViewerCannotMoveOrTrashSeveral(t *testing.T) {
	owner := tests.New(t)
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
	member := owner.NewBrowser()
	member.Post(inviteURL, url.Values{"name": {"Alex"}, "password": {"another strong password"}}).
		AssertRedirect("/folders/2")

	member.Put("/folders/2/move", url.Values{"paths[]": {"a.txt", "b.txt"}, "target_dir": {""}}).AssertForbidden()
	member.Post("/folders/2/trash", url.Values{"paths[]": {"a.txt", "b.txt"}}).AssertForbidden()
}
