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
	"sync"
	"sync/atomic"
	"testing"

	"go.laravel.com/db"

	"app/internal/uploads"
	"app/models"
	"app/services"
	"app/tests"
)

func TestPasswordProtectedViewShareFlow(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	personalDir := filepath.Join(dataDir, "users", "1")
	if err := os.WriteFile(filepath.Join(personalDir, "plan.pdf"), []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}

	shareURL := owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/shares", url.Values{
		"path":         {"plan.pdf"},
		"mode":         {models.ShareModeView},
		"password":     {"family123"},
		"expires_days": {"7"},
	}).AssertRedirect("/shares").AssertInertia("Shares").Prop[string]("newShareUrl")

	if !strings.HasPrefix(shareURL, "/s/") {
		t.Fatalf("unexpected share URL: %q", shareURL)
	}

	// Unauthenticated visitor sees password prompt and cannot download directly yet.
	guest := owner.NewBrowser()
	guest.Get(shareURL).AssertOK().AssertInertia("SharePassword")
	guest.Get(shareURL + "/download").AssertForbidden()

	// Wrong password is rejected.
	guest.Post(shareURL+"/unlock", url.Values{"password": {"nope"}}).AssertInvalid("password")

	// Right password unlocks viewing and downloading.
	guest.Post(shareURL+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(shareURL)
	guest.Get(shareURL).AssertOK().AssertInertia("ShareView").AssertProp("name", "plan.pdf")
	dl := guest.Get(shareURL + "/download").AssertOK()
	if got := dl.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff, got %q", got)
	}

	// Owner revoking the link returns 404 for guests.
	shareID := owner.Get("/shares").AssertOK().Prop[int64]("shares.0.id")
	owner.Delete("/shares/" + strconv.FormatInt(shareID, 10)).AssertRedirect("/shares")
	guest.Get(shareURL).AssertNotFound()
}

func TestDropShareAcceptsUploadsWithoutExposingExistingFiles(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/directories", url.Values{
		"dir":  {""},
		"name": {"Wedding photos"},
	}).AssertRedirect("/")

	dropURL := owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/shares", url.Values{
		"path": {"Wedding photos"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	guest := owner.NewBrowser()
	guest.Get(dropURL).AssertOK().AssertInertia("ShareDrop").AssertProp("name", "Wedding photos")
	guest.Get(dropURL + "/download").AssertForbidden()

	content := []byte("guest photo bytes")
	createReq, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(content)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("dance.jpg")))
	created := guest.Do(createReq).AssertStatus(http.StatusCreated)
	loc := created.Header.Get("Location")

	patchReq, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchReq.Header.Set("Upload-Offset", "0")
	guest.Do(patchReq).AssertStatus(http.StatusNoContent)

	saved, err := os.ReadFile(filepath.Join(dataDir, "users", "1", "Wedding photos", "dance.jpg"))
	if err != nil || !bytes.Equal(saved, content) {
		t.Fatalf("saved drop file = %q, err = %v", saved, err)
	}

	// Upload count updated on the owner's Shares page.
	owner.Get("/shares").AssertOK().AssertProp("shares.0.upload_count", 1)
}

func TestDropShareAccepts4MiBChunk(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/directories", url.Values{
		"dir":  {""},
		"name": {"Trip photos"},
	}).AssertRedirect("/")

	dropURL := owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/shares", url.Values{
		"path": {"Trip photos"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	guest := owner.NewBrowser()
	content := bytes.Repeat([]byte("p"), 4<<20)

	createReq, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(content)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("IMG_0002.HEIC")))
	loc := guest.Do(createReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	patchReq, err := http.NewRequest(http.MethodPatch, loc, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchReq.Header.Set("Upload-Offset", "0")
	guest.Do(patchReq).AssertStatus(http.StatusNoContent)

	saved, err := os.ReadFile(filepath.Join(dataDir, "users", "1", "Trip photos", "IMG_0002.HEIC"))
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if len(saved) != len(content) {
		t.Fatalf("saved drop file len = %d, want %d", len(saved), len(content))
	}
}

func TestTrashedFolderDisablesViewShareUntilRestored(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	folderIDStr := strconv.FormatInt(folderID, 10)
	if err := os.WriteFile(filepath.Join(dataDir, "users", "1", "plan.pdf"), []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}

	shareURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path":         {"plan.pdf"},
		"mode":         {models.ShareModeView},
		"password":     {"family123"},
		"expires_days": {"7"},
	}).AssertRedirect("/shares").AssertInertia("Shares").Prop[string]("newShareUrl")

	guest := owner.NewBrowser()
	guest.Post(shareURL+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(shareURL)
	guest.Get(shareURL).AssertOK().AssertInertia("ShareView")
	guest.Get(shareURL + "/download").AssertOK()
	guest.Get(shareURL + "/preview").AssertOK()

	// Move the folder to Trash: every view share route must return 404.
	owner.Delete("/folders/" + folderIDStr).AssertRedirect("/")
	owner.Get("/shares").AssertOK().AssertPropCount("shares", 0)

	guest.Get(shareURL).AssertNotFound()
	guest.Post(shareURL+"/unlock", url.Values{"password": {"family123"}}).AssertNotFound()
	guest.Get(shareURL + "/download").AssertNotFound()
	guest.Get(shareURL + "/preview").AssertNotFound()

	freshGuest := owner.NewBrowser()
	freshGuest.Get(shareURL).AssertNotFound()
	freshGuest.Post(shareURL+"/unlock", url.Values{"password": {"family123"}}).AssertNotFound()

	// Restoring the folder brings the unexpired link back.
	owner.Post("/trash/folders/"+folderIDStr+"/restore", nil).AssertRedirect("/trash")
	owner.Get("/shares").AssertOK().AssertPropCount("shares", 1)

	guest.Get(shareURL).AssertOK().AssertInertia("ShareView").AssertProp("name", "plan.pdf")
	guest.Get(shareURL + "/download").AssertOK()
	guest.Get(shareURL + "/preview").AssertOK()

	freshGuest.Get(shareURL).AssertOK().AssertInertia("SharePassword")
	freshGuest.Post(shareURL+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(shareURL)
	freshGuest.Get(shareURL).AssertOK().AssertInertia("ShareView")
}

func TestTrashedFolderDisablesDropShareAndInFlightUploadsUntilRestored(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	folderIDStr := strconv.FormatInt(folderID, 10)
	owner.Post("/folders/"+folderIDStr+"/directories", url.Values{
		"dir":  {""},
		"name": {"Drop box"},
	}).AssertRedirect("/")

	dropURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path": {"Drop box"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	guest := owner.NewBrowser()

	optReq, err := http.NewRequest(http.MethodOptions, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	guest.Do(optReq).AssertStatus(http.StatusNoContent)

	// Start a two-chunk upload and send only the first chunk before trashing the folder.
	part1 := []byte("first-")
	part2 := []byte("second")
	createReq, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	createReq.Header.Set("Tus-Resumable", "1.0.0")
	createReq.Header.Set("Upload-Length", strconv.Itoa(len(part1)+len(part2)))
	createReq.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("clip.bin")))
	inFlightURL := guest.Do(createReq).AssertStatus(http.StatusCreated).Header.Get("Location")

	patch1, err := http.NewRequest(http.MethodPatch, inFlightURL, bytes.NewReader(part1))
	if err != nil {
		t.Fatal(err)
	}
	patch1.Header.Set("Tus-Resumable", "1.0.0")
	patch1.Header.Set("Content-Type", "application/offset+octet-stream")
	patch1.Header.Set("Upload-Offset", "0")
	guest.Do(patch1).AssertStatus(http.StatusNoContent)

	// Trash the folder: every drop route (including in-flight uploads) must return 404.
	owner.Delete("/folders/" + folderIDStr).AssertRedirect("/")

	guest.Get(dropURL).AssertNotFound()

	optTrashed, err := http.NewRequest(http.MethodOptions, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	guest.Do(optTrashed).AssertNotFound()

	createTrashed, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	createTrashed.Header.Set("Tus-Resumable", "1.0.0")
	createTrashed.Header.Set("Upload-Length", "4")
	createTrashed.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("blocked.bin")))
	guest.Do(createTrashed).AssertNotFound()

	headTrashed, err := http.NewRequest(http.MethodHead, inFlightURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	headTrashed.Header.Set("Tus-Resumable", "1.0.0")
	guest.Do(headTrashed).AssertNotFound()

	patchTrashed, err := http.NewRequest(http.MethodPatch, inFlightURL, bytes.NewReader(part2))
	if err != nil {
		t.Fatal(err)
	}
	patchTrashed.Header.Set("Tus-Resumable", "1.0.0")
	patchTrashed.Header.Set("Content-Type", "application/offset+octet-stream")
	patchTrashed.Header.Set("Upload-Offset", strconv.Itoa(len(part1)))
	guest.Do(patchTrashed).AssertNotFound()

	delTrashed, err := http.NewRequest(http.MethodDelete, inFlightURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	delTrashed.Header.Set("Tus-Resumable", "1.0.0")
	guest.Do(delTrashed).AssertNotFound()

	// Restore the folder: OPTIONS works again, the in-flight upload can finish, and new uploads can be created/deleted.
	owner.Post("/trash/folders/"+folderIDStr+"/restore", nil).AssertRedirect("/trash")

	optRestored, err := http.NewRequest(http.MethodOptions, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	guest.Do(optRestored).AssertStatus(http.StatusNoContent)

	headRestored, err := http.NewRequest(http.MethodHead, inFlightURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	headRestored.Header.Set("Tus-Resumable", "1.0.0")
	headRes := guest.Do(headRestored).AssertOK()
	if got := headRes.Header.Get("Upload-Offset"); got != strconv.Itoa(len(part1)) {
		t.Fatalf("HEAD Upload-Offset = %q, want %d", got, len(part1))
	}

	patchRestored, err := http.NewRequest(http.MethodPatch, inFlightURL, bytes.NewReader(part2))
	if err != nil {
		t.Fatal(err)
	}
	patchRestored.Header.Set("Tus-Resumable", "1.0.0")
	patchRestored.Header.Set("Content-Type", "application/offset+octet-stream")
	patchRestored.Header.Set("Upload-Offset", strconv.Itoa(len(part1)))
	guest.Do(patchRestored).AssertStatus(http.StatusNoContent)

	saved, err := os.ReadFile(filepath.Join(dataDir, "users", "1", "Drop box", "clip.bin"))
	if err != nil || !bytes.Equal(saved, append(part1, part2...)) {
		t.Fatalf("saved drop file = %q, err = %v", saved, err)
	}

	createCancel, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	createCancel.Header.Set("Tus-Resumable", "1.0.0")
	createCancel.Header.Set("Upload-Length", "10")
	createCancel.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("cancel.bin")))
	cancelLoc := guest.Do(createCancel).AssertStatus(http.StatusCreated).Header.Get("Location")

	delRestored, err := http.NewRequest(http.MethodDelete, cancelLoc, nil)
	if err != nil {
		t.Fatal(err)
	}
	delRestored.Header.Set("Tus-Resumable", "1.0.0")
	guest.Do(delRestored).AssertStatus(http.StatusNoContent)
}

func TestRevokingShareOnTrashedFolder(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	// Create a shared folder and invite a viewer member so we can verify authorization too.
	owner.Post("/folders", url.Values{
		"name": {"Family"},
		"kind": {models.FolderKindShared},
	}).AssertRedirect("/folders/2")
	inviteURL := owner.Post("/folders/2/invites", url.Values{
		"email": {"alex@family.local"},
		"role":  {models.MemberRoleViewer},
	}).AssertRedirect("/folders/2").Prop[string]("inviteUrl")

	viewer := owner.NewBrowser()
	viewer.Post(inviteURL, url.Values{
		"name":     {"Alex"},
		"password": {"another strong password"},
	}).AssertRedirect("/folders/2")

	if err := os.WriteFile(filepath.Join(dataDir, "shared", "2", "notes.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	shareURL := owner.Post("/folders/2/shares", url.Values{
		"path": {"notes.txt"},
		"mode": {models.ShareModeView},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	ownerShareID := owner.Get("/shares").AssertOK().Prop[int64]("shares.0.id")
	ownerShareIDStr := strconv.FormatInt(ownerShareID, 10)

	viewerShareURL := viewer.Post("/folders/2/shares", url.Values{
		"path": {"notes.txt"},
		"mode": {models.ShareModeView},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	viewerShareID := viewer.Get("/shares").AssertOK().Prop[int64]("shares.0.id")
	viewerShareIDStr := strconv.FormatInt(viewerShareID, 10)

	// Trash the shared folder.
	owner.Delete("/folders/2").AssertRedirect("/")

	// A viewer who did not create a share cannot revoke it, but can revoke their own share.
	viewer.Delete("/shares/" + ownerShareIDStr).AssertForbidden()
	viewer.Delete("/shares/" + viewerShareIDStr).AssertRedirect("/shares")

	// The owner can still revoke their share while the folder is in Trash.
	owner.Delete("/shares/" + ownerShareIDStr).AssertRedirect("/shares")

	// Restoring the folder does not revive either revoked share.
	owner.Post("/trash/folders/2/restore", nil).AssertRedirect("/trash")
	owner.NewBrowser().Get(shareURL).AssertNotFound()
	owner.NewBrowser().Get(viewerShareURL).AssertNotFound()
}

func TestDropShareDefaultCustomAndParallelSizeLimits(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	folderIDStr := strconv.FormatInt(folderID, 10)
	owner.Post("/folders/"+folderIDStr+"/directories", url.Values{
		"dir":  {""},
		"name": {"Inbox"},
	}).AssertRedirect("/")

	// Invalid size limits are rejected on creation.
	owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path":      {"Inbox"},
		"mode":      {models.ShareModeDrop},
		"max_bytes": {"0"},
	}).AssertInvalid("max_bytes")
	owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path":      {"Inbox"},
		"mode":      {models.ShareModeDrop},
		"max_bytes": {"100G"},
	}).AssertInvalid("max_bytes")

	// Default drop link gets DefaultDropMaxBytes (5 GiB).
	defaultDropURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path": {"Inbox"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	sharesRes := owner.Get("/shares").AssertOK()
	if got := sharesRes.Prop[int64]("shares.0.max_bytes"); got != models.DefaultDropMaxBytes {
		t.Fatalf("default drop max_bytes = %d, want %d", got, models.DefaultDropMaxBytes)
	}
	guest := owner.NewBrowser()
	guest.Get(defaultDropURL).AssertOK().AssertInertia("ShareDrop").
		AssertProp("maxBytes", models.DefaultDropMaxBytes).
		AssertProp("remainingBytes", models.DefaultDropMaxBytes)

	// Custom 100-byte drop link enforces total limit across completed and parallel unfinished uploads.
	limitedURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path":      {"Inbox"},
		"mode":      {models.ShareModeDrop},
		"max_bytes": {"100"},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	makePost := func(filename string, size int) *http.Request {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, limitedURL+"/uploads", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", strconv.Itoa(size))
		req.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte(filename)))
		return req
	}

	// Upload 60 bytes and finalize it.
	loc1 := guest.Do(makePost("first.bin", 60)).AssertStatus(http.StatusCreated).Header.Get("Location")
	patch1, err := http.NewRequest(http.MethodPatch, loc1, bytes.NewReader(bytes.Repeat([]byte("a"), 60)))
	if err != nil {
		t.Fatal(err)
	}
	patch1.Header.Set("Tus-Resumable", "1.0.0")
	patch1.Header.Set("Content-Type", "application/offset+octet-stream")
	patch1.Header.Set("Upload-Offset", "0")
	guest.Do(patch1).AssertStatus(http.StatusNoContent)

	owner.Get("/shares").AssertOK().
		AssertProp("shares.0.upload_count", 1).
		AssertProp("shares.0.uploaded_bytes", 60).
		AssertProp("shares.0.max_bytes", 100)
	guest.Get(limitedURL).AssertOK().
		AssertProp("uploadedBytes", 60).
		AssertProp("remainingBytes", 40)

	// A 50-byte upload exceeds the 40 remaining bytes.
	overRes := guest.Do(makePost("too-big.bin", 50)).AssertStatus(http.StatusRequestEntityTooLarge)
	if !strings.Contains(overRes.Body, "size limit") {
		t.Fatalf("expected clear size limit error, got %q", overRes.Body)
	}

	// Parallel unfinished uploads: 4 concurrent requests for 25 bytes against 40 remaining bytes -> only 1 succeeds.
	var wg sync.WaitGroup
	start := make(chan struct{})
	var createdCount atomic.Int32
	var limitCount atomic.Int32
	winnerLoc := make(chan string, 4)

	for i := range 4 {
		b := owner.NewBrowser()
		req := makePost("parallel-"+strconv.Itoa(i)+".bin", 25)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res := b.Do(req)
			switch res.Status {
			case http.StatusCreated:
				createdCount.Add(1)
				winnerLoc <- res.Header.Get("Location")
			case http.StatusRequestEntityTooLarge:
				limitCount.Add(1)
			default:
				t.Errorf("unexpected status %d: %s", res.Status, res.Body)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(winnerLoc)

	if createdCount.Load() != 1 || limitCount.Load() != 3 {
		t.Fatalf("parallel drop POSTs: created=%d rejected=%d, want 1 and 3", createdCount.Load(), limitCount.Load())
	}

	inFlightLoc := <-winnerLoc
	// Remaining space reported on ShareDrop includes the unfinished 25-byte reservation (40 - 25 = 15).
	guest.Get(limitedURL).AssertOK().AssertProp("remainingBytes", 15)

	// Cancelling the unfinished upload frees its 25-byte reservation so a 35-byte upload fits.
	delReq, err := http.NewRequest(http.MethodDelete, inFlightLoc, nil)
	if err != nil {
		t.Fatal(err)
	}
	delReq.Header.Set("Tus-Resumable", "1.0.0")
	guest.Do(delReq).AssertStatus(http.StatusNoContent)

	guest.Do(makePost("after-cancel.bin", 35)).AssertStatus(http.StatusCreated)

	// Pre-existing drop link with max_bytes = 0 in SQLite still falls back to DefaultDropMaxBytes.
	limitedID := owner.Get("/shares").AssertOK().Prop[int64]("shares.0.id")
	if _, err := db.Table("shares").WhereEq("id", limitedID).Update(owner.Context(), db.Values{"max_bytes": 0}); err != nil {
		t.Fatal(err)
	}
	if got := owner.Get("/shares").AssertOK().Prop[int64]("shares.0.max_bytes"); got != models.DefaultDropMaxBytes {
		t.Fatalf("legacy max_bytes=0 share reported %d, want %d", got, models.DefaultDropMaxBytes)
	}
}

func TestDropShareRefusesUploadsWhenDiskSpaceIsLow(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	folderIDStr := strconv.FormatInt(folderID, 10)
	owner.Post("/folders/"+folderIDStr+"/directories", url.Values{
		"dir":  {""},
		"name": {"Guest uploads"},
	}).AssertRedirect("/")

	dropURL := owner.Post("/folders/"+folderIDStr+"/shares", url.Values{
		"path": {"Guest uploads"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	services.From(owner.Context()).Uploads.SetFreeSpaceFunc(func() (int64, bool) {
		return uploads.DefaultMinFreeSpace + 50, true
	})

	guest := owner.NewBrowser()
	req, err := http.NewRequest(http.MethodPost, dropURL+"/uploads", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", "51")
	req.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("video.mp4")))

	res := guest.Do(req).AssertStatus(http.StatusInsufficientStorage)
	if !strings.Contains(res.Body, "free disk space") {
		t.Fatalf("expected clear low-disk-space error, got %q", res.Body)
	}
}
