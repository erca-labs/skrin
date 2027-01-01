package feature_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

// setUpDropLink returns the owner, a guest, the drop link and the directory it puts files in.
func setUpDropLink(t *testing.T) (owner, guest *laraveltest.Client, uploadsURL, root string) {
	t.Helper()
	dataDir := t.TempDir()
	owner = tests.NewWithDataDir(t, dataDir)
	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")
	folderID := strconv.FormatInt(owner.Get("/").AssertOK().Prop[int64]("folders.0.id"), 10)
	owner.Post("/folders/"+folderID+"/directories", url.Values{"dir": {""}, "name": {"Drop"}}).AssertRedirect("/")
	dropURL := owner.Post("/folders/"+folderID+"/shares", url.Values{
		"path": {"Drop"},
		"mode": {models.ShareModeDrop},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")

	return owner, owner.NewBrowser(), dropURL + "/uploads", filepath.Join(dataDir, "users", "1", "Drop")
}

// takeNames makes note.txt and all its numbered forms.
func takeNames(t *testing.T, root string) {
	t.Helper()
	for i := 1; i < 1000; i++ {
		name := "note.txt"
		if i > 1 {
			name = fmt.Sprintf("note (%d).txt", i)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func assertNamesUntouched(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"note.txt", "note (2).txt", "note (999).txt"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != "existing" {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}

func TestUploadsWithNoFreeNameAreRefused(t *testing.T) {
	owner, guest, dropURL, root := setUpDropLink(t)
	takeNames(t, root)

	for name, upload := range map[string]struct {
		client        *laraveltest.Client
		endpoint, dir string
	}{"drop link": {guest, dropURL, ""}, "signed in": {owner, "/folders/1/uploads", "Drop"}} {
		// Empty files are finished as they're made, the rest when their last bytes arrive.
		for _, length := range []int{0, 3} {
			res := upload.client.Do(tusCreateRequest(t, upload.endpoint, upload.dir, "note.txt", length))
			if res.Status != http.StatusUnprocessableEntity || !strings.Contains(string(res.Body), "too many files with this name") {
				t.Fatalf("%s, %d bytes: %d %s", name, length, res.Status, res.Body)
			}
		}
	}
	assertNamesUntouched(t, root)
}

func TestUploadsThatLoseTheLastNameAreRefused(t *testing.T) {
	owner, guest, dropURL, root := setUpDropLink(t)

	for name, upload := range map[string]struct {
		client        *laraveltest.Client
		endpoint, dir string
	}{"drop link": {guest, dropURL, ""}, "signed in": {owner, "/folders/1/uploads", "Drop"}} {
		created := upload.client.Do(tusCreateRequest(t, upload.endpoint, upload.dir, "note.txt", 3)).AssertStatus(http.StatusCreated)
		takeNames(t, root)

		patch, err := http.NewRequest(http.MethodPatch, created.Header.Get("Location"), bytes.NewReader([]byte("new")))
		if err != nil {
			t.Fatal(err)
		}
		patch.Header.Set("Tus-Resumable", "1.0.0")
		patch.Header.Set("Content-Type", "application/offset+octet-stream")
		patch.Header.Set("Upload-Offset", "0")
		res := upload.client.Do(patch)
		if res.Status != http.StatusUnprocessableEntity || !strings.Contains(string(res.Body), "too many files with this name") {
			t.Fatalf("%s: %d %s", name, res.Status, res.Body)
		}
		assertNamesUntouched(t, root)
		for i := 1; i < 1000; i++ {
			file := "note.txt"
			if i > 1 {
				file = fmt.Sprintf("note (%d).txt", i)
			}
			if err := os.Remove(filepath.Join(root, file)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSecondUploadOfALongNameKeepsBoth(t *testing.T) {
	owner, guest, dropURL, root := setUpDropLink(t)

	for name, upload := range map[string]struct {
		client        *laraveltest.Client
		endpoint, dir string
	}{"d": {guest, dropURL, ""}, "s": {owner, "/folders/1/uploads", "Drop"}} {
		long := strings.Repeat(name, 251) + ".txt"
		for _, body := range []string{"first", "second"} {
			tusSend(t, upload.client, upload.endpoint, upload.dir, long, []byte(body)).AssertStatus(http.StatusNoContent)
		}
		for file, want := range map[string]string{long: "first", strings.Repeat(name, 247) + " (2).txt": "second"} {
			if got, err := os.ReadFile(filepath.Join(root, file)); err != nil || string(got) != want {
				t.Fatalf("%s upload = %q, %v, want %q", name, got, err, want)
			}
		}
	}
}
