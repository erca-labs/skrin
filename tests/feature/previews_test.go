package feature_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"app/models"
	"app/tests"
)

const webPage = "<!DOCTYPE html><html><body><script>alert(document.cookie)</script></body></html>"

// A file's name can say anything, so what's in it must never decide that a
// browser treats it as a web page.
func TestPreviewsNeverServeAWebPage(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	home := filepath.Join(dataDir, "users", "1")

	for _, ext := range strings.Fields("png jpg jpeg gif webp avif pdf mp4 webm mov mp3 m4a aac wav flac ogg oga opus txt md markdown") {
		mustWrite(t, filepath.Join(home, "page."+ext), webPage)
		res := owner.Get("/folders/1/preview?path=page." + ext).AssertOK()
		got := res.Header.Get("Content-Type")
		if got == "" || strings.Contains(got, "html") || strings.Contains(got, "xml") || strings.Contains(got, "script") {
			t.Errorf(".%s: Content-Type = %q", ext, got)
		}
		if res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf(".%s: no nosniff", ext)
		}
	}

	// These could run code, so they're only ever downloads.
	for _, name := range []string{"page.html", "page.svg", "page.xhtml", "page.xml", "page.js", "page"} {
		mustWrite(t, filepath.Join(home, name), webPage)
		res := owner.Get("/folders/1/preview?path=" + name).AssertOK()
		if got := res.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
			t.Errorf("%s: Content-Disposition = %q", name, got)
		}
	}
}

func TestAudioCanBeSkippedThrough(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	mustWrite(t, filepath.Join(dataDir, "users", "1", "song.mp3"), "0123456789")

	owner.Get("/folders/1").AssertOK().AssertProp("entries.0.preview_kind", "audio")
	res := owner.WithHeader("Range", "bytes=4-6").Get("/folders/1/preview?path=song.mp3")
	if res.Status != http.StatusPartialContent || res.Body != "456" || res.Header.Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("%d %q %q", res.Status, res.Body, res.Header.Get("Content-Type"))
	}
}

func TestTextPreviewsInTheAppAndOnViewLinks(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	viewer := addMember(t, owner, "alex@family.local", "another strong password")
	const note = "# Åre\n\n- <b>skidor</b>\n"
	mustWrite(t, filepath.Join(dataDir, "shared", "2", "Trip", "packing.md"), note)
	mustWrite(t, filepath.Join(dataDir, "users", "1", "mine.txt"), note)

	viewer.Get("/folders/2?path=Trip").AssertOK().AssertProp("entries.0.preview_kind", "text")
	res := viewer.Get("/folders/2/preview?path=Trip/packing.md").AssertOK()
	if res.Body != note || res.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("%q as %q", res.Body, res.Header.Get("Content-Type"))
	}
	viewer.Get("/folders/1/preview?path=mine.txt").AssertForbidden()

	link := owner.Post("/folders/2/shares", url.Values{
		"path":     {"Trip/packing.md"},
		"mode":     {models.ShareModeView},
		"password": {"family123"},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	guest := owner.NewBrowser()
	guest.Get(link + "/preview").AssertForbidden()
	guest.Post(link+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(link)
	guest.Get(link).AssertOK().AssertProp("previewKind", "text")
	if got := guest.Get(link + "/preview").AssertOK().Body; got != note {
		t.Fatalf("link preview = %q", got)
	}

	// Something else that's named like a text file.
	mustWrite(t, filepath.Join(dataDir, "shared", "2", "photo.txt"), "\x89PNG\x00\x00\x01")
	viewer.Get("/folders/2/preview?path=photo.txt").AssertStatus(http.StatusUnsupportedMediaType)
}
