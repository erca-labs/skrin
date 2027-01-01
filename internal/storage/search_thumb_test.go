package storage_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"

	"app/internal/pictures"
	"app/internal/storage"
)

func TestSearchFindsNestedFilesAndSkipsHidden(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.CreatePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	nested := filepath.Join(root, "Trips", "2026")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(nested, "passport-copy.pdf"), "pdf")
	if err := os.MkdirAll(filepath.Join(root, ".stversions"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(root, ".stversions", "passport-old.pdf"), "old")

	hits, err := box.Search(root, "passport")
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Path != "Trips/2026/passport-copy.pdf" {
		t.Fatalf("unexpected search hits: %+v", hits)
	}
}

func TestThumbnailResizesAndCachesPNG(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := box.CreatePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	root, err := box.FolderRoot(rel)
	if err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(root, "big.png")
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := range 480 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{R: 60, G: 78, B: 122, A: 255})
		}
	}
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	thumb1, err := box.Thumbnail(t.Context(), root, "big.png")
	if err != nil || thumb1 == "" {
		t.Fatalf("Thumbnail = (%q, %v)", thumb1, err)
	}
	thumb2, err := box.Thumbnail(t.Context(), root, "big.png")
	if err != nil || thumb2 != thumb1 {
		t.Fatalf("expected cached thumb path %q, got %q (%v)", thumb1, thumb2, err)
	}

	tf, err := os.Open(thumb1)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tf.Close() }()
	decoded, err := jpeg.Decode(tf)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 320 || decoded.Bounds().Dy() != 240 {
		t.Fatalf("thumbnail dimensions = %dx%d, want 320x240", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}
}

func TestDeleteThumbnailsLeavesOtherFoldersAlone(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	thumbs := make(map[string]string)
	for _, folder := range []string{"mine", "yours"} {
		root := filepath.Join(box.Root(), folder)
		if err := os.MkdirAll(filepath.Join(root, "trip"), 0o750); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(root, "trip", "beach.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 400, 400))); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		if thumbs[folder], err = box.Thumbnail(t.Context(), root, "trip/beach.png"); err != nil || thumbs[folder] == "" {
			t.Fatalf("Thumbnail() = %q, %v", thumbs[folder], err)
		}
	}

	if err := box.DeleteThumbnails(filepath.Join(box.Root(), "mine")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(thumbs["mine"]); !os.IsNotExist(err) {
		t.Fatalf("thumbnail is still cached: %v", err)
	}
	if _, err := os.Stat(thumbs["yours"]); err != nil {
		t.Fatalf("another folder's thumbnail is gone: %v", err)
	}
	if err := box.DeleteThumbnails(filepath.Join(box.Root(), "missing")); err != nil {
		t.Fatalf("DeleteThumbnails(missing folder) = %v", err)
	}
}

func writePNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func cached(t *testing.T, box *storage.Box) []string {
	t.Helper()
	entries, err := os.ReadDir(box.PicturesDir())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
}

func TestDeleteThumbnailsAlsoDeletesPreviewsFailuresAndOldThumbnails(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(box.Root(), "mine")
	writePNG(t, filepath.Join(mine, "beach.png"))
	var photo bytes.Buffer
	if err := heic.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(mine, "photo.heic"), photo.String())
	mustWrite(t, filepath.Join(mine, "broken.jpg"), "not a picture")
	writePNG(t, filepath.Join(box.Root(), "yours", "beach.png"))

	if _, err := box.Thumbnail(t.Context(), mine, "beach.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := box.Preview(t.Context(), mine, "photo.heic"); err != nil {
		t.Fatal(err)
	}
	if _, err := box.Thumbnail(t.Context(), mine, "broken.jpg"); !errors.Is(err, pictures.ErrUnreadable) {
		t.Fatalf("broken thumbnail = %v", err)
	}
	// What the version before made: <sha256 of path|size|time>.jpg.
	src := filepath.Join(mine, "beach.png")
	info, _ := os.Stat(src)
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", src, info.Size(), info.ModTime().UnixNano()))
	mustWrite(t, filepath.Join(box.PicturesDir(), hex.EncodeToString(sum[:])+".jpg"), "old")
	if _, err := box.Thumbnail(t.Context(), filepath.Join(box.Root(), "yours"), "beach.png"); err != nil {
		t.Fatal(err)
	}
	if n := len(cached(t, box)); n != 5 {
		t.Fatalf("cached = %v, want 5 files", cached(t, box))
	}

	if err := box.DeleteThumbnails(mine); err != nil {
		t.Fatal(err)
	}
	if left := cached(t, box); len(left) != 1 || !strings.HasSuffix(left[0], "-320.jpg") {
		t.Fatalf("left = %v, want only the other folder's thumbnail", left)
	}
}

func TestCleanThumbnailsDeletesWhatNoLongerMatchesAFile(t *testing.T) {
	box, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(box.Root(), "users", "1")
	for _, name := range []string{"kept.png", "moved.png", "changed.png", "Trips/deep.png"} {
		writePNG(t, filepath.Join(root, name))
		if _, err := box.Thumbnail(t.Context(), root, name); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, filepath.Join(box.PicturesDir(), ".tmp-left-over.jpg"), "")
	mustWrite(t, filepath.Join(box.PicturesDir(), "README"), "not ours")
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range cached(t, box) {
		if err := os.Chtimes(filepath.Join(box.PicturesDir(), name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(root, "moved.png"), filepath.Join(root, "elsewhere.png")); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(root, "changed.png"), later, later); err != nil {
		t.Fatal(err)
	}
	// Made just now, for a file the walk may not have seen yet.
	writePNG(t, filepath.Join(root, "new.png"))
	if _, err := box.Thumbnail(t.Context(), root, "new.png"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "new.png")); err != nil {
		t.Fatal(err)
	}

	// While a folder can't be read, only left-over temporary files go.
	if os.Getuid() != 0 {
		trips := filepath.Join(root, "Trips")
		if err := os.Chmod(trips, 0); err != nil {
			t.Fatal(err)
		}
		n, err := box.CleanThumbnails(time.Now())
		_ = os.Chmod(trips, 0o750)
		if err != nil || n != 1 {
			t.Fatalf("CleanThumbnails(unreadable folder) = %d, %v; want 1", n, err)
		}
	}

	n, err := box.CleanThumbnails(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if left := cached(t, box); n < 2 || len(left) != 4 || !slices.Contains(left, "README") {
		t.Fatalf("removed %d, left = %v; want kept, deep, new and README", n, left)
	}
	for _, name := range []string{"kept.png", "Trips/deep.png"} {
		before := cached(t, box)
		if _, err := box.Thumbnail(t.Context(), root, name); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(before, cached(t, box)) {
			t.Fatalf("%s's thumbnail was deleted", name)
		}
	}

	// A missing data folder is no error and deletes nothing.
	gone, err := storage.NewWithState(filepath.Join(t.TempDir(), "unmounted"), box.StateRoot())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := gone.CleanThumbnails(time.Now()); err != nil || n != 0 {
		t.Fatalf("CleanThumbnails(missing root) = %d, %v", n, err)
	}
	if left := cached(t, box); len(left) != 4 {
		t.Fatalf("left = %v", left)
	}
}

func TestCleanThumbnailsFollowsALinkedDataFolder(t *testing.T) {
	link := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skip(err)
	}
	box, err := storage.NewWithState(link, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(link, "family")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(root, "kept.png"))
	if _, err := box.Thumbnail(t.Context(), root, "kept.png"); err != nil {
		t.Fatal(err)
	}
	if n, err := box.CleanThumbnails(time.Now().Add(2 * time.Hour)); err != nil || n != 0 {
		t.Fatalf("CleanThumbnails = %d, %v; want the thumbnail kept", n, err)
	}
}
