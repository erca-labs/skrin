package feature_test

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"app/models"
	"app/tests"
)

func TestMacSystemFilesStayOutOfReach(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	base := "/folders/" + strconv.FormatInt(folderID, 10)
	personalDir := filepath.Join(dataDir, "users", "1")

	write := func(rel string) {
		t.Helper()
		full := filepath.Join(personalDir, "Trips", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("png-data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("sunset.png")
	write(".env")
	dirs := []string{".Trashes", ".Spotlight-V100", ".localized", ".DS_Store", "._sunset.png"}
	for _, d := range dirs {
		write(d + "/501/sunset.png")
	}

	// Only sunset.png and .env show.
	owner.Get(base+"?path=Trips").AssertOK().AssertPropCount("entries", 2)
	owner.Get(base + "/download?path=Trips/.env").AssertOK()

	shareURL := owner.Post(base+"/shares", url.Values{
		"path": {"Trips"},
		"mode": {models.ShareModeView},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	guest := owner.NewBrowser()
	guest.Get(shareURL).AssertOK().AssertPropCount("entries", 2)
	guest.Get(shareURL + "/download?path=sunset.png").AssertOK()

	for _, d := range dirs {
		nested := "Trips/" + d + "/501/sunset.png"
		owner.Get(base + "?path=Trips/" + url.QueryEscape(d)).AssertNotFound()
		owner.Get(base + "/download?path=" + url.QueryEscape(nested)).AssertNotFound()
		owner.Get(base + "/preview?path=" + url.QueryEscape(nested)).AssertNotFound()
		owner.Get(base + "/thumb?path=" + url.QueryEscape(nested)).AssertNotFound()
		guest.Get(shareURL + "/download?path=" + url.QueryEscape(d+"/501/sunset.png")).AssertNotFound()
		guest.Get(shareURL + "/preview?path=" + url.QueryEscape(d+"/501/sunset.png")).AssertNotFound()
		owner.Post(base+"/shares", url.Values{"path": {"Trips/" + d}, "mode": {models.ShareModeView}}).AssertNotFound()
		owner.Post(base+"/trash", url.Values{"path": {"Trips/" + d}}).AssertInvalid("path")
		if _, err := os.Stat(filepath.Join(personalDir, "Trips", d, "501", "sunset.png")); err != nil {
			t.Fatalf("%s was touched: %v", d, err)
		}
	}

	body := owner.Get(base + "/search?q=sunset").AssertOK().JSON[struct {
		Entries []struct {
			Path string `json:"path"`
		} `json:"entries"`
	}]()
	if len(body.Entries) != 1 || body.Entries[0].Path != "Trips/sunset.png" {
		t.Fatalf("search reached hidden files: %+v", body)
	}

	// Uploads of system files, or into a hidden folder, are refused.
	upload := func(name, dir string) *http.Request {
		req, err := http.NewRequest(http.MethodPost, base+"/uploads", nil)
		if err != nil {
			t.Fatal(err)
		}
		meta := "filename " + base64.StdEncoding.EncodeToString([]byte(name))
		if dir != "" {
			meta += ",dir " + base64.StdEncoding.EncodeToString([]byte(dir))
		}
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Length", "4")
		req.Header.Set("Upload-Metadata", meta)

		return req
	}
	for _, name := range []string{".DS_Store", "._sunset.png", ".localized", ".Spotlight-V100", ".Trashes"} {
		owner.Do(upload(name, "Trips")).AssertStatus(http.StatusBadRequest)
		owner.Do(upload("ok.txt", "Trips/"+name)).AssertStatus(http.StatusBadRequest)
	}
	owner.Do(upload(".env.local", "Trips")).AssertStatus(http.StatusCreated)
}
