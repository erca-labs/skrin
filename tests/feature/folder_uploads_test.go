package feature_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

func tusCreateRequest(t *testing.T, endpoint, dir, filename string, length int) *http.Request {
	t.Helper()
	meta := "filename " + base64.StdEncoding.EncodeToString([]byte(filename))
	if dir != "" {
		meta += ",dir " + base64.StdEncoding.EncodeToString([]byte(dir))
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", strconv.Itoa(length))
	req.Header.Set("Upload-Metadata", meta)

	return req
}

func tusSend(t *testing.T, client *laraveltest.Client, endpoint, dir, filename string, body []byte) *webtest.Response {
	t.Helper()
	created := client.Do(tusCreateRequest(t, endpoint, dir, filename, len(body)))
	if created.Status != http.StatusCreated || len(body) == 0 {
		return created
	}
	patch, err := http.NewRequest(http.MethodPatch, created.Header.Get("Location"), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	patch.Header.Set("Tus-Resumable", "1.0.0")
	patch.Header.Set("Content-Type", "application/offset+octet-stream")
	patch.Header.Set("Upload-Offset", "0")

	return client.Do(patch)
}

func setUpOwner(t *testing.T) (*laraveltest.Client, string) {
	t.Helper()
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	return owner, filepath.Join(dataDir, "users", "1")
}

func TestFolderUploadKeepsItsStructure(t *testing.T) {
	owner, root := setUpOwner(t)

	files := map[string]string{
		"Holiday/beach.jpg":           "sand",
		"Holiday/Day two/boat.jpg":    "waves",
		"Holiday/Day two/Notes/a.txt": "",
	}
	for rel, body := range files {
		tusSend(t, owner, "/folders/1/uploads", "Trips/"+filepath.Dir(rel), filepath.Base(rel), []byte(body)).
			AssertStatus(func() int {
				if body == "" {
					return http.StatusCreated
				}
				return http.StatusNoContent
			}())
	}
	for rel, body := range files {
		got, err := os.ReadFile(filepath.Join(root, "Trips", filepath.FromSlash(rel)))
		if err != nil || string(got) != body {
			t.Fatalf("%s = %q, %v", rel, got, err)
		}
	}
}

func TestFolderUploadRefusesUnsafeFolderPaths(t *testing.T) {
	owner, root := setUpOwner(t)

	for _, dir := range []string{"../escape", "Photos/.Trashes/501", "Photos/._x", ".skrin-trash"} {
		owner.Do(tusCreateRequest(t, "/folders/1/uploads", dir, "x.txt", 1)).
			AssertStatus(http.StatusBadRequest).
			AssertSee("Invalid filename or folder path.")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape")); !os.IsNotExist(err) {
		t.Fatalf("escape directory exists: %v", err)
	}
}

func TestFolderUploadUnderAFileSaysSoPlainly(t *testing.T) {
	owner, root := setUpOwner(t)
	if err := os.WriteFile(filepath.Join(root, "Taxes"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}

	owner.Do(tusCreateRequest(t, "/folders/1/uploads", "Taxes/2026", "return.pdf", 3)).
		AssertStatus(http.StatusConflict).
		AssertSee("A file named “Taxes” is where a folder should be.")
}

func TestViewerCannotUploadAFolder(t *testing.T) {
	owner, _ := setUpOwner(t)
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

	member.Do(tusCreateRequest(t, "/folders/2/uploads", "Holiday/Day one", "beach.jpg", 4)).AssertForbidden()
}
