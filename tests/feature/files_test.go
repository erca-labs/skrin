package feature_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

func TestFileBrowserPreviewDownloadAndTrash(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	base := "/folders/" + strconv.FormatInt(folderID, 10)

	// Create a folder and drop two files directly on disk (plain files on disk are authoritative).
	owner.Post(base+"/directories", url.Values{"dir": {""}, "name": {"Trips"}}).AssertRedirect("/")
	personalDir := filepath.Join(dataDir, "users", "1")
	if err := os.WriteFile(filepath.Join(personalDir, "Trips", "badge.png"), []byte("png-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personalDir, "icon.svg"), []byte("<svg></svg>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personalDir, "hidden.sync-conflict-123.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Hidden conflict files stay out of normal listings.
	owner.Get(base).AssertOK().AssertInertia("Folder").AssertPropCount("entries", 2)

	// Preview serves safe PNG inline with nosniff.
	preview := owner.Get(base + "/preview?path=Trips/badge.png").AssertOK()
	if got := preview.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff, got %q", got)
	}

	// Preview refuses to serve SVG inline (forces download attachment).
	svg := owner.Get(base + "/preview?path=icon.svg").AssertOK()
	if disp := svg.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "attachment") {
		t.Fatalf("expected SVG to download as attachment, got %q", disp)
	}

	// Traversal is blocked.
	owner.Get(base + "/download?path=../other").AssertNotFound()

	// Rename & move to Trash, then restore, then delete permanently.
	owner.Put(base+"/rename", url.Values{"path": {"Trips/badge.png"}, "name": {"cover.png"}})
	owner.Post(base+"/trash", url.Values{"path": {"Trips/cover.png"}})

	trashPage := owner.Get("/trash").AssertOK().AssertInertia("Trash").AssertPropCount("items", 1)
	trashID := trashPage.Prop[int64]("items.0.id")
	owner.Post("/trash/"+strconv.FormatInt(trashID, 10)+"/restore", nil).AssertRedirect("/trash")
	owner.Get("/trash").AssertOK().AssertPropCount("items", 0)

	// Move back to Trash and delete permanently.
	owner.Post(base+"/trash", url.Values{"path": {"Trips/cover.png"}})
	trashID = owner.Get("/trash").AssertOK().Prop[int64]("items.0.id")
	owner.Delete("/trash/" + strconv.FormatInt(trashID, 10)).AssertRedirect("/trash")
	owner.Get("/trash").AssertOK().AssertPropCount("items", 0)
}

func TestViewerCanBrowseButCannotModifySharedFolder(t *testing.T) {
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
	member.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong password"},
	}).AssertRedirect("/folders/2")

	base := "/folders/2"
	member.Get(base).AssertOK().AssertProp("role", models.MemberRoleViewer)
	member.Post(base+"/directories", url.Values{"dir": {""}, "name": {"Blocked"}}).AssertForbidden()
	member.Put(base+"/rename", url.Values{"path": {"a.txt"}, "name": {"b.txt"}}).AssertForbidden()
	member.Put(base+"/move", url.Values{"path": {"a.txt"}, "target_dir": {""}}).AssertForbidden()
	member.Post(base+"/trash", url.Values{"path": {"a.txt"}}).AssertForbidden()
}
