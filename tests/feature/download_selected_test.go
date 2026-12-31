package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/tests"
)

type downloadRefusal struct {
	Message string        `json:"message"`
	Failed  []bulkFailure `json:"failed"`
}

// refusal reads why a selection was not downloaded.
func refusal(t *testing.T, res *webtest.Response) downloadRefusal {
	t.Helper()
	if res.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422: %s", res.Status, res.Body)
	}
	if got := res.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if res.Header.Get("Content-Disposition") != "" {
		t.Fatalf("a refusal is a download: %q", res.Header.Get("Content-Disposition"))
	}
	var out downloadRefusal
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("body %q: %v", res.Body, err)
	}

	return out
}

func pick(dir string, paths ...string) url.Values {
	return url.Values{"paths[]": paths, "dir": {dir}}
}

// selectedFolder is the owner's private folder with a tree to pick from.
func selectedFolder(t *testing.T) (*laraveltest.Client, string, string) {
	t.Helper()
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	root := filepath.Join(dataDir, "users", "1")
	zipTree(t, filepath.Join(root, "Trips"), t.TempDir())
	mustWrite(t, filepath.Join(root, "notes.txt"), "notes")
	mustWrite(t, filepath.Join(root, "Photos", "2024", "beach.jpg"), "sand")
	mustWrite(t, filepath.Join(root, "Photos", "2024", "Summer", "boat.jpg"), "boat")
	mustWrite(t, filepath.Join(root, "Photos", "2025", "beach.jpg"), "snow")

	return owner, "/folders/1/download", root
}

func TestDownloadingSeveralItemsGivesOneZip(t *testing.T) {
	owner, download, _ := selectedFolder(t)

	res := owner.Post(download, pick("", "notes.txt", "Trips")).AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="My files.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, contents := zipEntries(t, res)
	want := []string{
		"My files/",
		"My files/Trips/",
		"My files/Trips/Empty/",
		"My files/Trips/Göteborg/",
		"My files/Trips/Göteborg/fika.txt",
		"My files/Trips/plan.txt",
		"My files/notes.txt",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}
	for _, body := range contents {
		if body == "not yours" || body == "conflict" || body == "meta" || body == "apple double" {
			t.Fatalf("contents = %q", contents)
		}
	}
	if contents["My files/notes.txt"] != "notes" || contents["My files/Trips/plan.txt"] != "the plan" {
		t.Fatalf("contents = %q", contents)
	}
}

// Search results from different directories may share a name, so each keeps
// its path from the deepest directory that holds them all.
func TestSameNamesFromDifferentDirectoriesDontCollide(t *testing.T) {
	owner, download, _ := selectedFolder(t)

	res := owner.Post(download, pick("Photos", "Photos/2024/beach.jpg", "Photos/2025/beach.jpg", "Photos/2024/Summer/boat.jpg")).AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="Photos.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, contents := zipEntries(t, res)
	want := []string{
		"Photos/",
		"Photos/2024/",
		"Photos/2024/Summer/",
		"Photos/2024/Summer/boat.jpg",
		"Photos/2024/beach.jpg",
		"Photos/2025/",
		"Photos/2025/beach.jpg",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}
	if contents["Photos/2024/beach.jpg"] != "sand" || contents["Photos/2025/beach.jpg"] != "snow" {
		t.Fatalf("contents = %q", contents)
	}

	// Items deeper than the directory being viewed sit straight under its name.
	names, _ = zipEntries(t, owner.Post(download, pick("Photos", "Photos/2024/beach.jpg", "Photos/2024/Summer")).AssertOK())
	if want := []string{"Photos/", "Photos/Summer/", "Photos/Summer/boat.jpg", "Photos/beach.jpg"}; !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}
}

func TestOneSelectedItemDownloadsAsItself(t *testing.T) {
	owner, download, _ := selectedFolder(t)

	res := owner.Post(download, pick("", "notes.txt")).AssertOK()
	if res.Body != "notes" || res.Header.Get("Content-Disposition") != `attachment; filename="notes.txt"` {
		t.Fatalf("body %q, Content-Disposition %q", res.Body, res.Header.Get("Content-Disposition"))
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}

	// One directory gives the ZIP its own menu gives.
	res = owner.Post(download, pick("", "Trips")).AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="Trips.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, _ := zipEntries(t, res)
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q, want %q", names, zipTreeNames)
	}
	menu, _ := zipEntries(t, owner.Get("/folders/1/download?path=Trips").AssertOK())
	if !slices.Equal(names, menu) {
		t.Fatalf("names = %q, menu gives %q", names, menu)
	}
}

// Duplicates count once, and what sits inside a selected directory goes along with it.
func TestDuplicatesAndNestedPicksCountOnce(t *testing.T) {
	owner, download, _ := selectedFolder(t)

	res := owner.Post(download, pick("", "Trips", "Trips/plan.txt", "/Trips", "Trips/Göteborg", "Trips/")).AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="Trips.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, _ := zipEntries(t, res)
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q", names)
	}

	names, _ = zipEntries(t, owner.Post(download, pick("", "notes.txt", "notes.txt", "Photos/2025", "Photos/2025/beach.jpg")).AssertOK())
	if want := []string{"My files/", "My files/Photos/", "My files/Photos/2025/", "My files/Photos/2025/beach.jpg", "My files/notes.txt"}; !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}
}

func TestHiddenPathsEscapesAndSymlinksGiveNothing(t *testing.T) {
	owner, download, root := selectedFolder(t)
	outside := t.TempDir()
	mustWrite(t, filepath.Join(outside, "secret.txt"), "not yours")
	mustWrite(t, filepath.Join(root, ".stversions", "old.txt"), "old")
	mustWrite(t, filepath.Join(root, ".skrin-thumbs", "x.jpg"), "thumb")
	if err := os.Symlink(outside, filepath.Join(root, "Away")); err != nil {
		t.Fatal(err)
	}
	// A symlink to a directory inside the folder is still a symlink.
	if err := os.Symlink(filepath.Join(root, "Photos"), filepath.Join(root, "Pictures")); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []string{
		".stversions/old.txt",
		".skrin-thumbs/x.jpg",
		"Trips/.DS_Store",
		"Trips/plan.sync-conflict-20261201-120000-ABC.txt",
		"../outside",
		"Trips/link.txt",
		"Away",
		"Away/secret.txt",
		"Pictures",
		"Pictures/2024/beach.jpg",
	} {
		got := refusal(t, owner.Post(download, pick("", "notes.txt", bad)))
		if got.Message != "Nothing was downloaded." || len(got.Failed) != 1 {
			t.Fatalf("%s: refusal = %+v", bad, got)
		}
		// Alone, too.
		refusal(t, owner.Post(download, pick("", bad)))
	}
}

func TestAMissingItemStopsTheWholeDownload(t *testing.T) {
	owner, download, _ := selectedFolder(t)

	got := refusal(t, owner.Post(download, pick("", "notes.txt", "gone.txt", "Trips", "Old/also gone")))
	if got.Message != "Nothing was downloaded." {
		t.Fatalf("message = %q", got.Message)
	}
	want := []bulkFailure{
		{Path: "gone.txt", Name: "gone.txt", Reason: "It is no longer here. It may have been moved or deleted already."},
		{Path: "Old/also gone", Name: "also gone", Reason: "It is no longer here. It may have been moved or deleted already."},
	}
	if !slices.Equal(got.Failed, want) {
		t.Fatalf("failed = %+v, want %+v", got.Failed, want)
	}

	if got := refusal(t, owner.Post(download, pick("", "gone.txt"))); len(got.Failed) != 1 || got.Failed[0].Name != "gone.txt" {
		t.Fatalf("refusal = %+v", got)
	}
}

func TestADownloadNamesUpTo500Items(t *testing.T) {
	owner, download, root := selectedFolder(t)
	var paths []string
	for i := range 501 {
		name := "f" + strconv.Itoa(i) + ".txt"
		mustWrite(t, filepath.Join(root, "Many", name), "x")
		paths = append(paths, "Many/"+name)
	}

	if got := refusal(t, owner.Post(download, pick("Many", paths...))); got.Message != "Choose up to 500 items at a time." {
		t.Fatalf("message = %q", got.Message)
	}
	names, _ := zipEntries(t, owner.Post(download, pick("Many", paths[:500]...)).AssertOK())
	if len(names) != 501 {
		t.Fatalf("%d entries, want 500 files and the top directory", len(names))
	}
	if got := refusal(t, owner.Post(download, url.Values{"dir": {""}})); got.Message != "Choose at least one item." {
		t.Fatalf("message = %q", got.Message)
	}
}

func TestViewersDownloadSelectedItemsButCantMoveOrTrashThem(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	viewer := addMember(t, owner, "alex@family.local", "alex password 123")
	shared := filepath.Join(dataDir, "shared", "2")
	mustWrite(t, filepath.Join(shared, "a.txt"), "a")
	mustWrite(t, filepath.Join(shared, "Trips", "b.txt"), "b")

	names, _ := zipEntries(t, viewer.Post("/folders/2/download", pick("", "a.txt", "Trips")).AssertOK())
	if want := []string{"Family/", "Family/Trips/", "Family/Trips/b.txt", "Family/a.txt"}; !slices.Equal(names, want) {
		t.Fatalf("names = %q, want %q", names, want)
	}

	viewer.Put("/folders/2/move", url.Values{"paths[]": {"a.txt"}, "target_dir": {"Trips"}}).AssertForbidden()
	viewer.Post("/folders/2/trash", url.Values{"paths[]": {"a.txt", "Trips"}}).AssertForbidden()
	if !exists(t, filepath.Join(shared, "a.txt")) || !exists(t, filepath.Join(shared, "Trips", "b.txt")) {
		t.Fatal("a viewer moved or trashed something")
	}
}

func TestOnlyMembersDownloadSelectedItems(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	viewer := addMember(t, owner, "alex@family.local", "alex password 123")
	mustWrite(t, filepath.Join(dataDir, "users", "1", "diary.txt"), "mine")
	mustWrite(t, filepath.Join(dataDir, "users", "1", "plans.txt"), "mine")

	res := viewer.Post("/folders/1/download", pick("", "diary.txt", "plans.txt"))
	if res.Status != http.StatusForbidden && res.Status != http.StatusNotFound {
		t.Fatalf("status = %d, want 403 or 404", res.Status)
	}
	if res.Body == "mine" || res.Header.Get("Content-Disposition") != "" {
		t.Fatal("a non-member got the files")
	}
	owner.NewBrowser().Post("/folders/1/download", pick("", "diary.txt", "plans.txt")).AssertRedirect("/login")
}

var csrfMeta = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)">`)

// A request from another site must carry the session's token, as a form does.
func TestDownloadingSelectedItemsNeedsTheCSRFToken(t *testing.T) {
	owner, download, _ := selectedFolder(t)
	match := csrfMeta.FindStringSubmatch(owner.Get("/folders/1").AssertOK().Body)
	if match == nil {
		t.Fatal("no csrf-token meta tag on the folder page")
	}
	plain := owner.WithHeader("Sec-Fetch-Site", "")
	forged := owner.WithHeader("Sec-Fetch-Site", "cross-site")

	for _, client := range []*laraveltest.Client{plain, forged} {
		res := client.Post(download, pick("", "notes.txt", "Trips"))
		if res.Status != http.StatusForbidden || res.Header.Get("Content-Disposition") != "" {
			t.Fatalf("status = %d without a token, want 403", res.Status)
		}
		form := pick("", "notes.txt", "Trips")
		form.Set("_token", "wrong")
		client.Post(download, form).AssertForbidden()
	}

	form := pick("", "notes.txt", "Trips")
	form.Set("_token", match[1])
	zipEntries(t, plain.Post(download, form).AssertOK())
}
