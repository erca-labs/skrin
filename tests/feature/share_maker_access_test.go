package feature_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
)

// makerFixture is the owner's shared folder with a file in it. Alex and the
// owner can edit it, and both have a view link and a drop link to it.
type makerFixture struct {
	owner, guest         *laraveltest.Client
	folder               string
	alexID               int64
	view, drop           string
	ownerView, ownerDrop string
}

func newMakerFixture(t *testing.T) *makerFixture {
	t.Helper()
	dataDir := t.TempDir()
	f := &makerFixture{owner: peopleClient(t, dataDir, nil)}
	setupOwner(t, f.owner)
	alex := invitePerson(t, f.owner, "alex@family.local", "Alex", "alex password 123")
	f.alexID = userID(t, alex)

	// Each account starts with a private folder, so the shared one is the third.
	f.folder = "/folders/3"
	f.owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect(f.folder)
	f.setRole(models.MemberRoleEditor)
	writeFile(t, filepath.Join(dataDir, "shared", "3", "plan.pdf"), 10)

	link := func(maker *laraveltest.Client, mode string) string {
		return maker.Post(f.folder+"/shares", url.Values{"path": {""}, "mode": {mode}}).
			AssertRedirect("/shares").Prop[string]("newShareUrl")
	}
	f.view, f.drop = link(alex, models.ShareModeView), link(alex, models.ShareModeDrop)
	f.ownerView, f.ownerDrop = link(f.owner, models.ShareModeView), link(f.owner, models.ShareModeDrop)
	f.guest = f.owner.NewBrowser()

	return f
}

func (f *makerFixture) setRole(role string) {
	f.owner.Get(f.folder).AssertOK()
	f.owner.Post(f.folder+"/members", url.Values{"user_id": {itoa(f.alexID)}, "role": {role}}).AssertRedirect(f.folder)
}

func (f *makerFixture) startUpload(t *testing.T, dropURL string) string {
	t.Helper()

	return f.guest.Do(tusCreateRequest(t, dropURL+"/uploads", "", "dance.jpg", 5)).
		AssertStatus(http.StatusCreated).Header.Get("Location")
}

func (f *makerFixture) sendUpload(t *testing.T, location string, want int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPatch, location, strings.NewReader("photo"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	req.Header.Set("Upload-Offset", "0")
	f.guest.Do(req).AssertStatus(want)
}

func TestLinksStopWorkingWhenTheirMakerIsRemovedFromTheFolder(t *testing.T) {
	f := newMakerFixture(t)
	f.guest.Get(f.view).AssertOK()
	f.guest.Get(f.view + "/download?path=plan.pdf").AssertOK()
	f.guest.Get(f.drop).AssertOK()
	started := f.startUpload(t, f.drop)

	f.owner.Get(f.folder).AssertOK()
	f.owner.Delete(f.folder + "/members/" + itoa(f.alexID)).AssertRedirect(f.folder)

	f.guest.Get(f.view).AssertNotFound()
	f.guest.Get(f.view + "/download").AssertNotFound()
	f.guest.Get(f.view + "/download?path=plan.pdf").AssertNotFound()
	f.guest.Get(f.view + "/preview?path=plan.pdf").AssertNotFound()
	f.guest.Get(f.drop).AssertNotFound()
	f.guest.Do(tusCreateRequest(t, f.drop+"/uploads", "", "late.jpg", 5)).AssertNotFound()
	f.sendUpload(t, started, http.StatusNotFound)

	// Links made by someone still in the folder aren't affected.
	f.guest.Get(f.ownerView).AssertOK()
	f.sendUpload(t, f.startUpload(t, f.ownerDrop), http.StatusNoContent)
}

func TestDropLinksStopWorkingWhenTheirMakerBecomesAViewer(t *testing.T) {
	f := newMakerFixture(t)
	started := f.startUpload(t, f.drop)

	f.setRole(models.MemberRoleViewer)

	f.guest.Get(f.drop).AssertNotFound()
	f.guest.Do(tusCreateRequest(t, f.drop+"/uploads", "", "late.jpg", 5)).AssertNotFound()
	f.sendUpload(t, started, http.StatusNotFound)

	// A viewer can still make view links, so theirs keeps working.
	f.guest.Get(f.view).AssertOK()
	f.guest.Get(f.view + "/download?path=plan.pdf").AssertOK()
	f.guest.Get(f.ownerDrop).AssertOK()
}
