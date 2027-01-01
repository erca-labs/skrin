package feature_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestPWAAssetsAreServedWithNoCacheHeaders(t *testing.T) {
	client := tests.New(t)

	client.Get("/site.webmanifest").
		AssertOK().
		AssertHeader("Content-Type", "application/manifest+json; charset=utf-8").
		AssertHeader("Cache-Control", "no-cache").
		AssertHeader("X-Content-Type-Options", "nosniff")

	client.Get("/sw.js").
		AssertOK().
		AssertHeader("Content-Type", "text/javascript; charset=utf-8").
		AssertHeader("Cache-Control", "no-cache").
		AssertHeader("X-Content-Type-Options", "nosniff")

	client.Get("/offline.html").
		AssertOK().
		AssertHeader("Content-Type", "text/html; charset=utf-8").
		AssertHeader("Cache-Control", "no-cache").
		AssertHeader("X-Content-Type-Options", "nosniff")

	client.Get("/opening.html").
		AssertOK().
		AssertHeader("Content-Type", "text/html; charset=utf-8").
		AssertHeader("Cache-Control", "no-cache").
		AssertHeader("X-Content-Type-Options", "nosniff")
}

func TestPWAAssetsLeaveTheSessionAlone(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/sw.js", "/site.webmanifest", "/offline.html", "/opening.html"} {
		client.Get(path).AssertOK().AssertHeaderMissing("Set-Cookie")
	}
}

func TestEveryLaunchImageExists(t *testing.T) {
	client := tests.New(t)

	page := client.Get("/setup").AssertOK()
	images := regexp.MustCompile(`apple-touch-startup-image"[^>]*href="([^"]+)"`).FindAllStringSubmatch(page.Body, -1)
	if len(images) == 0 {
		t.Fatal("expected launch images for iPhones")
	}
	for _, image := range images {
		client.Get(image[1]).AssertOK().AssertHeader("Content-Type", "image/png")
	}
}

func TestBuiltAssetsAreCompressedAndCachedForGood(t *testing.T) {
	base := t.TempDir()
	assets := filepath.Join(base, "public", "build", "assets")
	if err := os.MkdirAll(assets, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{"app-1a2b.js": "plain", "app-1a2b.js.gz": "gzipped", "font-3c.woff2": "font"} {
		if err := os.WriteFile(filepath.Join(assets, name), []byte(contents), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_BASE_PATH": base}))

	client.WithHeader("Accept-Encoding", "gzip, br").Get("/build/assets/app-1a2b.js").
		AssertOK().
		AssertHeader("Content-Encoding", "gzip").
		AssertHeader("Content-Type", "text/javascript; charset=utf-8").
		AssertHeader("Vary", "Accept-Encoding").
		AssertHeader("Cache-Control", "public, max-age=31536000, immutable")
	client.WithHeader("Accept-Encoding", "identity").Get("/build/assets/app-1a2b.js").
		AssertOK().
		AssertHeaderMissing("Content-Encoding").
		AssertSee("plain")
	client.WithHeader("Accept-Encoding", "gzip").Get("/build/assets/font-3c.woff2").
		AssertOK().
		AssertHeaderMissing("Content-Encoding")
	client.Get("/build/assets/missing.js").AssertNotFound().AssertHeaderMissing("Cache-Control")
	client.Get("/build/assets/..%2F..%2Findex.js").AssertNotFound()
}
