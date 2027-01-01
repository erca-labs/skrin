package storage

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThumbnailUsesStateRoot(t *testing.T) {
	dataDir := t.TempDir()
	stateDir := t.TempDir()

	box, err := NewWithState(dataDir, stateDir)
	if err != nil {
		t.Fatalf("NewWithState() error = %v", err)
	}
	if box.Root() != dataDir || box.StateRoot() != stateDir {
		t.Fatalf("unexpected roots: root=%q stateRoot=%q", box.Root(), box.StateRoot())
	}

	relFolder, err := box.CreatePersonalDir(1)
	if err != nil {
		t.Fatal(err)
	}
	folderRoot := filepath.Join(dataDir, relFolder)
	imgPath := filepath.Join(folderRoot, "sample.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	thumbPath, err := box.Thumbnail(t.Context(), folderRoot, "sample.png")
	if err != nil {
		t.Fatalf("Thumbnail() error = %v", err)
	}
	wantPrefix := filepath.Join(stateDir, thumbsDirName) + string(filepath.Separator)
	if !strings.HasPrefix(thumbPath, wantPrefix) {
		t.Fatalf("thumbnail path = %q, want prefix %q", thumbPath, wantPrefix)
	}
	if _, err := os.Stat(filepath.Join(dataDir, thumbsDirName)); !os.IsNotExist(err) {
		t.Fatalf("expected no .skrin-thumbs in data dir, got err = %v", err)
	}
}
