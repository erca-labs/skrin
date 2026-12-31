package feature_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

func uploadTestFile(t *testing.T, client *laraveltest.Client, folderID int64, dir, filename string, data []byte) {
	t.Helper()
	meta := "filename " + base64.StdEncoding.EncodeToString([]byte(filename))
	if dir != "" {
		meta += ",dir " + base64.StdEncoding.EncodeToString([]byte(dir))
	}
	createReq, err := http.NewRequest(http.MethodPost, fmt.Sprintf("/folders/%d/uploads", folderID), nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(data)))
	createReq.Header.Set("Upload-Metadata", meta)
	createRes := client.Do(createReq)
	createRes.AssertStatus(http.StatusCreated)
	loc := createRes.Header.Get("Location")
	if loc == "" {
		t.Fatalf("missing upload Location header")
	}
	patchReq, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchReq.Header.Set("Upload-Offset", "0")
	client.Do(patchReq).AssertStatus(http.StatusNoContent)
}

func TestStorageSizesOnHomeFolderAndTrash(t *testing.T) {
	dataDir := t.TempDir()
	client := tests.NewWithDataDir(t, dataDir)

	client.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	client.Post("/folders", url.Values{
		"name": {"Family"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")

	// Upload through the real tus endpoints so cache invalidation is verified end-to-end.
	client.Post("/folders/1/directories", url.Values{"dir": {""}, "name": {"Photos"}}).AssertOK()
	uploadTestFile(t, client, 1, "Photos", "a.jpg", bytes.Repeat([]byte("a"), 1200))
	uploadTestFile(t, client, 1, "", "notes.txt", bytes.Repeat([]byte("b"), 300))
	uploadTestFile(t, client, 2, "", "trip.pdf", bytes.Repeat([]byte("c"), 500))

	// Nothing has been counted yet, so the pages come without sizes and load them after.
	home := client.Get("/").
		AssertOK().
		AssertInertia("Home").
		AssertProp("folders.0.name", "My files").
		AssertProp("folders.1.name", "Family").
		AssertDeferred("stats").
		AssertPropMissing("stats")
	stats := home.LoadDeferredProps()
	stats.
		AssertProp("stats.sizes.1", int64(1500)).
		AssertProp("stats.sizes.2", int64(500)).
		AssertProp("stats.storage.total_bytes", int64(2000)).
		AssertProp("stats.conflicts_count", 0)

	if free := stats.Prop[int64]("stats.storage.disk_free_bytes"); free <= 0 {
		t.Fatalf("expected positive disk_free_bytes on Unix, got %d", free)
	}

	// Once a folder has been counted, its sizes come with the page.
	client.Get("/folders/1").
		AssertOK().
		AssertInertia("Folder").
		AssertProp("sizes.total", int64(1500)).
		AssertProp("entries.0.name", "Photos").
		AssertProp("sizes.dirs", map[string]int64{"Photos": 1200})

	client.Get("/folders/1?path=Photos").
		AssertOK().
		AssertInertia("Folder").
		AssertProp("sizes.total", int64(1200))

	// Move file to Trash: active size drops, Trash size rises immediately.
	client.Post("/folders/1/trash", url.Values{"path": {"notes.txt"}}).AssertOK()
	client.Get("/").
		AssertOK().
		AssertProp("stats.sizes.1", int64(1200)).
		AssertProp("stats.storage.total_bytes", int64(1700))
	client.Get("/trash").AssertProp("sizes.total", int64(300))

	// Soft-delete shared folder: Trash page reports deleted folder size and totalBytes.
	client.Delete("/folders/2").AssertRedirect("/")
	client.Get("/trash").
		AssertOK().
		AssertInertia("Trash").
		AssertProp("deletedFolders.0.name", "Family").
		AssertProp("sizes.folders.2", int64(500)).
		AssertProp("sizes.total", int64(800))
}
