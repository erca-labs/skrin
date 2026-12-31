package feature_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// zipEntries opens a ZIP response and returns its entries' names and contents.
func zipEntries(t *testing.T, res *webtest.Response) ([]string, map[string]string) {
	t.Helper()
	if got := res.Header.Get("Content-Type"); got != "application/zip" {
		t.Fatalf("Content-Type = %q, want application/zip", got)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	r, err := zip.NewReader(bytes.NewReader([]byte(res.Body)), int64(len(res.Body)))
	if err != nil {
		t.Fatalf("open ZIP: %v", err)
	}
	var names []string
	contents := map[string]string{}
	for _, f := range r.File {
		names = append(names, f.Name)
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(rc)
		rc.Close()
		contents[f.Name] = string(body)
	}

	return names, contents
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// zipTree fills dir with visible files, an empty directory, and things that
// must stay out of a ZIP at the top and deeper.
func zipTree(t *testing.T, dir, outside string) {
	t.Helper()
	mustWrite(t, filepath.Join(outside, "secret.txt"), "not yours")
	mustWrite(t, filepath.Join(dir, "plan.txt"), "the plan")
	mustWrite(t, filepath.Join(dir, "Göteborg", "fika.txt"), "kanelbulle")
	mustWrite(t, filepath.Join(dir, ".DS_Store"), "meta")
	mustWrite(t, filepath.Join(dir, "plan.sync-conflict-20261201-120000-ABC.txt"), "conflict")
	mustWrite(t, filepath.Join(dir, "Göteborg", "._fika.txt"), "apple double")
	mustWrite(t, filepath.Join(dir, "Göteborg", "fika.sync-conflict-20261201-120000-ABC.txt"), "conflict")
	if err := os.MkdirAll(filepath.Join(dir, "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"link.txt", filepath.Join("Göteborg", "link.txt")} {
		if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
}

var zipTreeNames = []string{
	"Trips/",
	"Trips/Empty/",
	"Trips/Göteborg/",
	"Trips/Göteborg/fika.txt",
	"Trips/plan.txt",
}

func TestDownloadingADirectoryGivesAZip(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	zipTree(t, filepath.Join(dataDir, "users", "1", "Trips"), t.TempDir())

	res := owner.Get("/folders/1/download?path=Trips").AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="Trips.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, contents := zipEntries(t, res)
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q, want %q", names, zipTreeNames)
	}
	if contents["Trips/Göteborg/fika.txt"] != "kanelbulle" || contents["Trips/plan.txt"] != "the plan" {
		t.Fatalf("contents = %q", contents)
	}

	// A directory deeper down is named after itself, safely encoded.
	res = owner.Get("/folders/1/download?path=" + url.QueryEscape("Trips/Göteborg")).AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="G_teborg.zip"; filename*=UTF-8''G%C3%B6teborg.zip` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if names, _ := zipEntries(t, res); !slices.Equal(names, []string{"Göteborg/", "Göteborg/fika.txt"}) {
		t.Fatalf("names = %q", names)
	}

	// Previews stay files only; hidden directories, the folder itself, and symlinks aren't downloads.
	owner.Get("/folders/1/preview?path=Trips").AssertNotFound()
	owner.Get("/folders/1/download?path=").AssertNotFound()
	owner.Get("/folders/1/download?path=Trips/.stversions").AssertNotFound()
	if err := os.Symlink(filepath.Join(dataDir, "users", "1", "Trips"), filepath.Join(dataDir, "users", "1", "Shortcut")); err != nil {
		t.Fatal(err)
	}
	owner.Get("/folders/1/download?path=Shortcut").AssertNotFound()
}

func TestViewersDownloadDirectoriesAndOthersCannot(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	viewer := addMember(t, owner, "alex@family.local", "alex password 123")
	zipTree(t, filepath.Join(dataDir, "shared", "2", "Trips"), t.TempDir())

	names, _ := zipEntries(t, viewer.Get("/folders/2/download?path=Trips").AssertOK())
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q", names)
	}

	// The owner's private folder is not Alex's to download.
	mustWrite(t, filepath.Join(dataDir, "users", "1", "Private", "diary.txt"), "mine")
	if res := viewer.Get("/folders/1/download?path=Private"); res.Status != http.StatusForbidden && res.Status != http.StatusNotFound {
		t.Fatalf("status = %d, want 403 or 404", res.Status)
	}
	owner.NewBrowser().Get("/folders/2/download?path=Trips").AssertRedirect("/login")
}

// A read error part way must break the connection, never finish the ZIP.
func TestADirectoryZipBreaksOffOnAReadError(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root bypasses file permissions")
	}
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	dir := filepath.Join(dataDir, "users", "1", "Trips")
	mustWrite(t, filepath.Join(dir, "a.txt"), "readable")
	mustWrite(t, filepath.Join(dir, "b.txt"), "locked")
	if err := os.Chmod(filepath.Join(dir, "b.txt"), 0o000); err != nil {
		t.Fatal(err)
	}

	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want the connection broken with http.ErrAbortHandler", got)
		}
	}()
	owner.Get("/folders/1/download?path=Trips")
	t.Fatal("the response finished")
}

// shareFixture is a view link to the directory Trips in the owner's folder.
type shareFixture struct {
	owner   *laraveltest.Client
	guest   *laraveltest.Client
	dataDir string
	url     string
}

func newShareFixture(t *testing.T, values url.Values) shareFixture {
	t.Helper()
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	zipTree(t, filepath.Join(dataDir, "users", "1", "Trips"), t.TempDir())

	values.Set("path", "Trips")
	if values.Get("mode") == "" {
		values.Set("mode", models.ShareModeView)
	}
	shareURL := owner.Post("/folders/1/shares", values).AssertRedirect("/shares").Prop[string]("newShareUrl")

	return shareFixture{owner: owner, guest: owner.NewBrowser(), dataDir: dataDir, url: shareURL}
}

func (f shareFixture) downloads(t *testing.T) int64 {
	t.Helper()

	return f.owner.Get("/shares").AssertOK().Prop[int64]("shares.0.download_count")
}

func TestAViewLinkDownloadsItsDirectoryAsAZip(t *testing.T) {
	f := newShareFixture(t, url.Values{})

	f.guest.Get(f.url).AssertOK().AssertInertia("ShareView").AssertProp("kind", "dir")

	res := f.guest.Get(f.url + "/download").AssertOK()
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="Trips.zip"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	names, contents := zipEntries(t, res)
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q", names)
	}
	for _, body := range contents {
		if body == "not yours" || body == "conflict" {
			t.Fatalf("contents = %q", contents)
		}
	}
	if got := f.downloads(t); got != 1 {
		t.Fatalf("download_count = %d, want 1", got)
	}

	// A directory inside it, from its row.
	names, _ = zipEntries(t, f.guest.Get(f.url+"/download?path="+url.QueryEscape("Göteborg")).AssertOK())
	if !slices.Equal(names, []string{"Göteborg/", "Göteborg/fika.txt"}) {
		t.Fatalf("names = %q", names)
	}
	if got := f.downloads(t); got != 2 {
		t.Fatalf("download_count = %d, want 2", got)
	}

	// Hidden paths, escapes, symlinks, and previews of a directory are refused.
	if err := os.MkdirAll(filepath.Join(f.dataDir, "users", "1", "Trips", ".stversions", "old"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.guest.Get(f.url + "/download?path=.stversions").AssertNotFound()
	f.guest.Get(f.url + "/download?path=.stversions/old").AssertNotFound()
	f.guest.Get(f.url + "/download?path=..").AssertNotFound()
	f.guest.Get(f.url + "/download?path=link.txt").AssertNotFound()
	f.guest.Get(f.url + "/preview").AssertNotFound()
	f.guest.Get(f.url + "/preview?path=Göteborg").AssertNotFound()
	if got := f.downloads(t); got != 2 {
		t.Fatalf("download_count = %d after refusals, want 2", got)
	}
}

func TestAPasswordProtectsADirectoryZip(t *testing.T) {
	f := newShareFixture(t, url.Values{"password": {"family123"}})

	f.guest.Get(f.url + "/download").AssertForbidden()
	f.guest.Get(f.url + "/download?path=Göteborg").AssertForbidden()

	f.guest.Post(f.url+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(f.url)
	names, _ := zipEntries(t, f.guest.Get(f.url+"/download").AssertOK())
	if !slices.Equal(names, zipTreeNames) {
		t.Fatalf("names = %q", names)
	}
}

func TestAnExpiredLinkGivesNoZip(t *testing.T) {
	f := newShareFixture(t, url.Values{"expires_days": {"1"}})
	f.guest.Get(f.url + "/download").AssertOK()

	f.guest.Travel(2 * 24 * time.Hour)
	f.guest.Get(f.url + "/download").AssertNotFound()
	f.guest.Get(f.url + "/download?path=Göteborg").AssertNotFound()
}

func TestADropLinkGivesNoZip(t *testing.T) {
	f := newShareFixture(t, url.Values{"mode": {models.ShareModeDrop}})

	f.guest.Get(f.url + "/download").AssertForbidden()
	f.guest.Get(f.url + "/download?path=Göteborg").AssertForbidden()
}

func TestATrashedFolderGivesNoZip(t *testing.T) {
	f := newShareFixture(t, url.Values{})
	f.guest.Get(f.url + "/download").AssertOK()
	if _, err := db.Table("folders").WhereEq("id", 1).Update(f.owner.Context(), db.Values{"deleted_at": date.Now(f.owner.Context())}); err != nil {
		t.Fatal(err)
	}

	f.guest.Get(f.url + "/download").AssertNotFound()
}

func TestABlockedOrRemovedMakersLinkGivesNoZip(t *testing.T) {
	dataDir := t.TempDir()
	owner := peopleClient(t, dataDir, nil)
	setupOwner(t, owner)
	alex := invitePerson(t, owner, "alex@family.local", "Alex", "alex password 123")
	alexID := userID(t, alex)
	zipTree(t, filepath.Join(dataDir, "users", itoa(alexID), "Trips"), t.TempDir())
	shareURL := alex.Post("/folders/2/shares", url.Values{"path": {"Trips"}, "mode": {models.ShareModeView}}).Prop[string]("newShareUrl")

	guest := owner.NewBrowser()
	guest.Get(shareURL + "/download").AssertOK()

	owner.Post("/people/block/"+itoa(alexID), nil).AssertRedirect("/admin/people")
	guest.Get(shareURL + "/download").AssertNotFound()
	guest.Get(shareURL + "/download?path=Göteborg").AssertNotFound()

	owner.Delete("/people/block/" + itoa(alexID)).AssertRedirect("/admin/people")
	guest.Get(shareURL + "/download").AssertOK()

	owner.Delete("/people/" + strconv.FormatInt(alexID, 10)).AssertRedirect("/admin/people")
	guest.Get(shareURL + "/download").AssertNotFound()
}
