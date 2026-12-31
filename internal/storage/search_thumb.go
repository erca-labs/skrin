package storage

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"app/internal/pictures"
)

const (
	thumbsDirName = ".skrin-thumbs"
	maxSearchHits = 100
)

// Search walks folderRoot recursively and returns up to 100 visible entries whose name contains query.
func (b *Box) Search(folderRoot, query string) ([]Entry, error) {
	q := strings.ToLower(norm.NFC.String(strings.TrimSpace(query)))
	if q == "" {
		return []Entry{}, nil
	}

	absRoot, err := b.Resolve(folderRoot, "")
	if err != nil {
		return nil, err
	}

	results := make([]Entry, 0)
	err = filepath.WalkDir(absRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if fullPath == absRoot {
			return nil
		}
		name := norm.NFC.String(d.Name())
		if IsHidden(name) || name == trashDirName || name == thumbsDirName {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		if strings.Contains(strings.ToLower(name), q) {
			rel, err := filepath.Rel(absRoot, fullPath)
			if err != nil {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			kind := "file"
			size := info.Size()
			preview := PreviewKind(name)
			if d.IsDir() {
				kind = "dir"
				size = 0
				preview = ""
			}
			results = append(results, Entry{
				Name:        name,
				Path:        filepath.ToSlash(rel),
				Kind:        kind,
				Size:        size,
				ModifiedAt:  info.ModTime().UTC(),
				PreviewKind: preview,
			})
			if len(results) >= maxSearchHits {
				return filepath.SkipAll
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	sortEntries(results)

	return results, nil
}

// Thumbnail returns the path of a cached upright JPEG of a picture, at most
// 320 px. See package pictures for its errors.
func (b *Box) Thumbnail(ctx context.Context, folderRoot, relPath string) (string, error) {
	return b.picture(ctx, folderRoot, relPath, b.pictures.Thumbnail)
}

// Preview returns the path of a cached upright JPEG of a picture, at most
// 2048 px, for pictures browsers can't show themselves.
func (b *Box) Preview(ctx context.Context, folderRoot, relPath string) (string, error) {
	return b.picture(ctx, folderRoot, relPath, b.pictures.Preview)
}

func (b *Box) picture(ctx context.Context, folderRoot, relPath string, get func(context.Context, string) (string, error)) (string, error) {
	if HasHiddenPart(CleanRel(relPath)) {
		return "", ErrInvalidPath
	}
	src, err := b.Resolve(folderRoot, relPath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrInvalidPath
	}

	return get(ctx, src)
}

// UsePictures replaces how pictures are made, for tests.
func (b *Box) UsePictures(m *pictures.Maker) {
	b.pictures = m
}

// PicturesDir is where thumbnails and previews are cached.
func (b *Box) PicturesDir() string {
	return filepath.Join(b.StateRoot(), thumbsDirName)
}

// DeleteThumbnails deletes the cached thumbnails, previews and remembered
// failures of every file in folderRoot. Call it before the files go, since
// the cache is keyed by path, size, and time.
func (b *Box) DeleteThumbnails(folderRoot string) error {
	return filepath.WalkDir(folderRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}

			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}

			return err
		}

		return b.pictures.Forget(path, info)
	})
}

// CleanThumbnails deletes cached pictures of files that have changed, moved
// or gone, and left-over temporary files, when they're older than an hour.
// If any folder can't be read, it deletes only the temporary files.
func (b *Box) CleanThumbnails(now time.Time) (int, error) {
	keep := map[string]bool{}
	complete := true
	// The separator follows a data folder that is itself a link.
	root := b.root + string(filepath.Separator)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			complete = false
			if entry != nil && entry.IsDir() && path != root {
				return filepath.SkipDir
			}

			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			top := filepath.Dir(path) == b.root && strings.HasPrefix(name, ".skrin-")
			if path != root && (IsHidden(name) || name == trashDirName || name == thumbsDirName || top) {
				return filepath.SkipDir
			}

			return nil
		}
		if !entry.Type().IsRegular() || pictures.Kind(name) == "" || IsHidden(name) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if !os.IsNotExist(err) {
				complete = false
			}

			return nil
		}
		keep[pictures.Key(path, info)] = true

		return nil
	})
	if err != nil {
		complete = false
	}

	return b.pictures.Prune(keep, complete, now.Add(-time.Hour))
}
