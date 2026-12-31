package feature_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gen2brain/h265/heic"

	"app/models"
	"app/tests"
)

// heicPhoto is a 3000 × 1500 HEIC, left half red.
func heicPhoto(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 3000, 1500))
	for y := range 1500 {
		for x := range 3000 {
			c := color.NRGBA{0, 0, 255, 255}
			if x < 1500 {
				c = color.NRGBA{255, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := heic.Encode(&buf, img, heic.EncodeOptions{Quality: 50}); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// assertJPEG checks that body is a JPEG of w × h.
func assertJPEG(t *testing.T, contentType, body string, w, h int) {
	t.Helper()
	if contentType != "image/jpeg" {
		t.Fatalf("Content-Type = %q, want image/jpeg", contentType)
	}
	img, err := jpeg.Decode(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != w || b.Dy() != h {
		t.Fatalf("size = %v, want %dx%d", b, w, h)
	}
}

func TestHEICPhotosGetThumbnailsAndPreviewsButDownloadAsTheyAre(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	photo := heicPhoto(t)
	root := filepath.Join(dataDir, "users", "1")
	mustWrite(t, filepath.Join(root, "Trip", "IMG_0001.HEIC"), string(photo))
	mustWrite(t, filepath.Join(root, "Trip", "broken.heic"), "not a photo")
	mustWrite(t, filepath.Join(root, "Trip", "broken.png"), "small and not a picture")
	mustWrite(t, filepath.Join(root, "Trip", "big-broken.png"), strings.Repeat("x", 2<<20))

	owner.Get("/folders/1?path=Trip").AssertOK().AssertProp("entries.0.preview_kind", "image")

	thumb := owner.Get("/folders/1/thumb?path=Trip/IMG_0001.HEIC").AssertOK()
	assertJPEG(t, thumb.Header.Get("Content-Type"), thumb.Body, 320, 160)
	if thumb.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("no nosniff")
	}
	preview := owner.Get("/folders/1/preview?path=Trip/IMG_0001.HEIC").AssertOK()
	assertJPEG(t, preview.Header.Get("Content-Type"), preview.Body, 2048, 1024)

	download := owner.Get("/folders/1/download?path=Trip/IMG_0001.HEIC").AssertOK()
	if download.Body != string(photo) {
		t.Fatal("the download isn't the original file")
	}
	if got := download.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Fatalf("Content-Disposition = %q", got)
	}

	// A picture that can't be read: the grid shows its icon, and the
	// preview says there is none, rather than serving the HEIC.
	for range 2 {
		owner.Get("/folders/1/thumb?path=Trip/broken.heic").AssertNotFound()
		owner.Get("/folders/1/preview?path=Trip/broken.heic").AssertNotFound()
	}
	// A small file of a kind browsers show may still be tried as it is.
	small := owner.Get("/folders/1/thumb?path=Trip/broken.png").AssertOK()
	if small.Body != "small and not a picture" {
		t.Fatalf("body = %q", small.Body)
	}
	owner.Get("/folders/1/thumb?path=Trip/big-broken.png").AssertNotFound()

	owner.Command("thumbnails:purge").AssertSuccessful().AssertOutputContains("Deleted 0 cached picture(s).")
}

func TestViewersAndViewLinksSeeHEICPreviews(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)
	setupOwner(t, owner)
	viewer := addMember(t, owner, "alex@family.local", "another strong password")
	photo := heicPhoto(t)
	mustWrite(t, filepath.Join(dataDir, "shared", "2", "Summer", "beach.heic"), string(photo))
	mustWrite(t, filepath.Join(dataDir, "users", "1", "mine.heic"), string(photo))

	res := viewer.Get("/folders/2/preview?path=Summer/beach.heic").AssertOK()
	assertJPEG(t, res.Header.Get("Content-Type"), res.Body, 2048, 1024)
	res = viewer.Get("/folders/2/thumb?path=Summer/beach.heic").AssertOK()
	assertJPEG(t, res.Header.Get("Content-Type"), res.Body, 320, 160)
	viewer.Get("/folders/1/preview?path=mine.heic").AssertForbidden()
	viewer.Get("/folders/1/thumb?path=mine.heic").AssertForbidden()

	// A view link to the photo itself, with a password.
	link := owner.Post("/folders/2/shares", url.Values{
		"path":     {"Summer/beach.heic"},
		"mode":     {models.ShareModeView},
		"password": {"family123"},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	guest := owner.NewBrowser()
	guest.Get(link + "/preview").AssertForbidden()
	guest.Post(link+"/unlock", url.Values{"password": {"family123"}}).AssertRedirect(link)
	guest.Get(link).AssertOK().AssertProp("previewKind", "image")
	res = guest.Get(link + "/preview").AssertOK()
	assertJPEG(t, res.Header.Get("Content-Type"), res.Body, 2048, 1024)
	if guest.Get(link+"/download").AssertOK().Body != string(photo) {
		t.Fatal("the link's download isn't the original file")
	}

	// A view link to the directory around it.
	dirLink := owner.Post("/folders/2/shares", url.Values{
		"path": {"Summer"},
		"mode": {models.ShareModeView},
	}).AssertRedirect("/shares").Prop[string]("newShareUrl")
	res = guest.Get(dirLink + "/preview?path=beach.heic").AssertOK()
	assertJPEG(t, res.Header.Get("Content-Type"), res.Body, 2048, 1024)
	guest.Get(dirLink + "/preview?path=../../users/1/mine.heic").AssertNotFound()

	if _, err := os.Stat(filepath.Join(dataDir, ".skrin-thumbs")); err != nil {
		t.Fatalf("no cache: %v", err)
	}
}
