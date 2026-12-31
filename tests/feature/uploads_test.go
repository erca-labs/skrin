package feature_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/internal/uploads"
	"app/models"
	"app/services"
	"app/tests"
)

func TestResumableTusUploadFlow(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	uploadBase := "/folders/" + strconv.FormatInt(folderID, 10) + "/uploads"

	content := []byte("chunk one + chunk two")
	meta := "filename " + base64.StdEncoding.EncodeToString([]byte("hello.txt")) +
		",dir " + base64.StdEncoding.EncodeToString([]byte("Notes"))

	// Create upload via POST.
	createReq, err := http.NewRequest(http.MethodPost, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(content)))
	createReq.Header.Set("Upload-Metadata", meta)

	created := owner.Do(createReq).AssertStatus(http.StatusCreated)
	loc := created.Header.Get("Location")
	if loc == "" {
		t.Fatal("expected Location header from tus create")
	}

	// Upload first half.
	patch1, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(content[:10]))
	if err != nil {
		t.Fatal(err)
	}
	patch1.Header.Set("Tus-Resumable", "1.0.0")
	patch1.Header.Set("Content-Type", "application/offset+octet-stream")
	patch1.Header.Set("Upload-Offset", "0")
	owner.Do(patch1).AssertStatus(http.StatusNoContent)

	// HEAD reports resumed offset.
	headReq, err := http.NewRequest(http.MethodHead, loc, nil)
	if err != nil {
		t.Fatal(err)
	}
	headReq.Header.Set("Tus-Resumable", "1.0.0")
	headRes := owner.Do(headReq).AssertStatus(http.StatusOK)
	if got := headRes.Header.Get("Upload-Offset"); got != "10" {
		t.Fatalf("HEAD Upload-Offset = %q, want 10", got)
	}

	// Upload second half, which finalizes the plain file on disk.
	patch2, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(content[10:]))
	if err != nil {
		t.Fatal(err)
	}
	patch2.Header.Set("Tus-Resumable", "1.0.0")
	patch2.Header.Set("Content-Type", "application/offset+octet-stream")
	patch2.Header.Set("Upload-Offset", "10")
	owner.Do(patch2).AssertStatus(http.StatusNoContent)

	saved, err := os.ReadFile(filepath.Join(dataDir, "users", "1", "Notes", "hello.txt"))
	if err != nil || !bytes.Equal(saved, content) {
		t.Fatalf("saved file = %q, err = %v", saved, err)
	}
}

func TestViewerCannotStartTusUpload(t *testing.T) {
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

	req, err := http.NewRequest(http.MethodPost, "/folders/2/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", "5")
	req.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("no.txt")))

	member.Do(req).AssertForbidden()
}

func TestResumableTusUploadAccepts4MiBChunkInSharedFolder(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	owner.Post("/folders", url.Values{"name": {"Family"}, "kind": {models.FolderKindShared}}).AssertRedirect("/folders/2")

	// Matches CHUNK_SIZE in resources/js/lib/uploader.ts (4 MiB) and exceeds
	// the framework's 2 MiB default Limits.Body for non-multipart requests.
	chunk := bytes.Repeat([]byte("a"), 4<<20)
	tail := bytes.Repeat([]byte("b"), 1<<20)
	uploadBase := "/folders/2/uploads"

	createReq, err := http.NewRequest(http.MethodPost, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(chunk)+len(tail)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("IMG_0001.JPG")))

	loc := owner.Do(createReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	patch1, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(chunk))
	if err != nil {
		t.Fatal(err)
	}
	patch1.Header.Set("Tus-Resumable", "1.0.0")
	patch1.Header.Set("Content-Type", "application/offset+octet-stream")
	patch1.Header.Set("Upload-Offset", "0")
	owner.Do(patch1).AssertStatus(http.StatusNoContent)

	patch2, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(tail))
	if err != nil {
		t.Fatal(err)
	}
	patch2.Header.Set("Tus-Resumable", "1.0.0")
	patch2.Header.Set("Content-Type", "application/offset+octet-stream")
	patch2.Header.Set("Upload-Offset", strconv.Itoa(len(chunk)))
	owner.Do(patch2).AssertStatus(http.StatusNoContent)

	saved, err := os.ReadFile(filepath.Join(dataDir, "shared", "2", "IMG_0001.JPG"))
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if len(saved) != len(chunk)+len(tail) {
		t.Fatalf("saved file len = %d, want %d", len(saved), len(chunk)+len(tail))
	}
}

func TestResumableTusUploadRejectsOversizedChunk(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	uploadBase := "/folders/" + strconv.FormatInt(folderID, 10) + "/uploads"

	oversized := bytes.Repeat([]byte("x"), int(uploads.MaxChunkSize)+1)

	createReq, err := http.NewRequest(http.MethodPost, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(oversized)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("huge.bin")))

	loc := owner.Do(createReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	patchReq, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(oversized))
	if err != nil {
		t.Fatal(err)
	}
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchReq.Header.Set("Upload-Offset", "0")
	res := owner.Do(patchReq).AssertStatus(http.StatusRequestEntityTooLarge)
	if got := res.Header.Get("Tus-Resumable"); got != "1.0.0" {
		t.Fatalf("Tus-Resumable = %q, want 1.0.0", got)
	}
}

func TestUploadsPurgeCommand(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	uploadBase := "/folders/" + strconv.FormatInt(folderID, 10) + "/uploads"

	createReq, err := http.NewRequest(http.MethodPost, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", "1024")
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("stale.bin")))
	loc := owner.Do(createReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	// Before retention expires, uploads:purge keeps the upload.
	owner.Command("uploads:purge").AssertSuccessful().AssertOutputContains("Purged 0 abandoned upload(s) and 0 orphaned file(s).")
	stageDir := filepath.Join(dataDir, uploads.DirName)
	entries, err := os.ReadDir(stageDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 staging files before purge, got %d (err=%v)", len(entries), err)
	}

	// Travel past the 7-day retention window and verify uploads:purge removes it.
	owner.Travel(8 * 24 * time.Hour)
	owner.Command("uploads:purge").AssertSuccessful().AssertOutputContains("Purged 1 abandoned upload(s) and 0 orphaned file(s).")

	entries, err = os.ReadDir(stageDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected 0 staging files after purge, got %d (err=%v)", len(entries), err)
	}
	_ = loc
}

func TestConfigurableMaxUploadSizeFromEnv(t *testing.T) {
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_MAX_UPLOAD_SIZE": "25GiB",
	}))
	services.From(owner.Context()).Uploads.SetFreeSpaceFunc(func() (int64, bool) {
		return 100 << 30, true
	})

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	folderIDStr := strconv.FormatInt(folderID, 10)
	uploadBase := "/folders/" + folderIDStr + "/uploads"

	optReq, err := http.NewRequest(http.MethodOptions, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	optRes := owner.Do(optReq).AssertStatus(http.StatusNoContent)
	if got := optRes.Header.Get("Tus-Max-Size"); got != strconv.FormatInt(25<<30, 10) {
		t.Fatalf("Tus-Max-Size = %q, want %d", got, int64(25<<30))
	}

	// Signed-in upload larger than the old 10 GiB constant is accepted.
	largeReq, err := http.NewRequest(http.MethodPost, uploadBase, nil)
	if err != nil {
		t.Fatal(err)
	}
	largeReq.Header.Set("Tus-Resumable", "1.0.0")
	largeReq.Header.Set("Upload-Length", strconv.FormatInt(12<<30, 10))
	largeReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("concert.mov")))
	loc := owner.Do(largeReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	delReq, err := http.NewRequest(http.MethodDelete, loc, nil)
	if err != nil {
		t.Fatal(err)
	}
	delReq.Header.Set("Tus-Resumable", "1.0.0")
	owner.Do(delReq).AssertStatus(http.StatusNoContent)

	// Drop-link OPTIONS also reflects SKRIN_MAX_UPLOAD_SIZE.
	owner.Post("/folders/"+folderIDStr+"/directories", url.Values{"dir": {""}, "name": {"Videos"}}).AssertRedirect("/")
	dropURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path":      {"Videos"},
		"mode":      {models.ShareModeDrop},
		"max_bytes": {strconv.FormatInt(50<<30, 10)},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	dropOptReq, err := http.NewRequest(http.MethodOptions, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	dropOptRes := owner.NewBrowser().Do(dropOptReq).AssertStatus(http.StatusNoContent)
	if got := dropOptRes.Header.Get("Tus-Max-Size"); got != strconv.FormatInt(25<<30, 10) {
		t.Fatalf("drop Tus-Max-Size = %q, want %d", got, int64(25<<30))
	}
}

func TestAuthenticatedUploadRefusedWhenDiskSpaceIsLow(t *testing.T) {
	owner := tests.New(t, laraveltest.Env(map[string]string{
		"SKRIN_MIN_FREE_SPACE": "1G",
	}))
	services.From(owner.Context()).Uploads.SetFreeSpaceFunc(func() (int64, bool) {
		return (1 << 30) + 100, true
	})

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	uploadBase := "/folders/" + strconv.FormatInt(folderID, 10) + "/uploads"

	makeReq := func(name string, size int) *http.Request {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, uploadBase, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", strconv.Itoa(size))
		req.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte(name)))
		return req
	}

	// First 80-byte reservation leaves 20 bytes above the 1 GiB reserve.
	loc1 := owner.Do(makeReq("first.bin", 80)).AssertStatus(http.StatusCreated).Header.Get("Location")

	// Second 30-byte reservation would dip below the reserve and is refused with 507.
	lowRes := owner.Do(makeReq("second.bin", 30)).AssertStatus(http.StatusInsufficientStorage)
	if !strings.Contains(lowRes.Body, "free disk space") {
		t.Fatalf("expected clear low-disk-space error, got %q", lowRes.Body)
	}

	// Cancelling the first upload frees space for the second.
	delReq, err := http.NewRequest(http.MethodDelete, loc1, nil)
	if err != nil {
		t.Fatal(err)
	}
	delReq.Header.Set("Tus-Resumable", "1.0.0")
	owner.Do(delReq).AssertStatus(http.StatusNoContent)

	owner.Do(makeReq("second.bin", 30)).AssertStatus(http.StatusCreated)
}
