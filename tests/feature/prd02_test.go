package feature_test

import (
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestAgentInstallAndDownloadEndpoints(t *testing.T) {
	distDir := t.TempDir()
	t.Setenv("SKRIN_AGENT_DIST", distDir)
	if err := os.WriteFile(filepath.Join(distDir, "skrin-agent-darwin-arm64"), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	client := tests.New(t)
	script := client.Get("/install").AssertOK()
	if !strings.Contains(script.Body, "/downloads/agent/${os}/${arch}") {
		t.Fatalf("unexpected install script: %s", script.Body)
	}

	dl := client.Get("/downloads/agent/darwin/arm64").AssertOK()
	if got := dl.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff, got %q", got)
	}

	client.Get("/downloads/agent/windows/amd64").AssertNotFound()
}

func TestMacAppInstallerNeedsAReleasesAddress(t *testing.T) {
	client := tests.New(t)
	client.Get("/install-mac").AssertNotFound()

	client = tests.New(t, laraveltest.Env(map[string]string{"SKRIN_MAC_RELEASES": "https://skrin.example/mac/"}))
	client.Get("/install-mac").AssertOK().
		AssertSee("https://skrin.example/mac/Skrin.zip")
}

func TestRecursiveSearchAndThumbnailEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	nested := filepath.Join(dataDir, "users", "1", "Summer", "Day1")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}

	imgPath := filepath.Join(nested, "sunset.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	img.Set(0, 0, color.RGBA{R: 255, G: 100, B: 50, A: 255})
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	base := "/folders/" + strconv.FormatInt(folderID, 10)
	searchRes := owner.Get(base + "/search?q=sunset").AssertOK()
	body := searchRes.JSON[struct {
		Entries []struct {
			Path string `json:"path"`
		} `json:"entries"`
	}]()
	if len(body.Entries) != 1 || body.Entries[0].Path != "Summer/Day1/sunset.png" {
		t.Fatalf("unexpected search response: %+v", body)
	}

	thumb := owner.Get(base + "/thumb?path=Summer/Day1/sunset.png").AssertOK()
	if got := thumb.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff on thumbnail, got %q", got)
	}
}
