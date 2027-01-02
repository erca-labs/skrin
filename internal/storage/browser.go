package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"app/internal/nameorder"
)

const trashDirName = ".skrin-trash"

var (
	// ErrInvalidName is returned for empty, hidden-traversal, or slash-containing item names.
	ErrInvalidName = errors.New("invalid name")
	// ErrAlreadyExists is returned when creating, renaming, or moving onto an existing path.
	ErrAlreadyExists = errors.New("already exists")
)

// Entry describes one visible file or directory inside a folder listing.
type Entry struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	Kind        string    `json:"kind"` // "file" or "dir"
	Size        int64     `json:"size"`
	ModifiedAt  time.Time `json:"modified_at"`
	PreviewKind string    `json:"preview_kind"` // See PreviewKind.
}

// FolderRoot returns the absolute path of a folder's relative disk path inside the box.
func (b *Box) FolderRoot(diskPath string) (string, error) {
	return b.Resolve(b.root, diskPath)
}

// CleanRel normalizes a user-supplied relative directory path using forward slashes.
func CleanRel(rel string) string {
	return cleanExact(strings.TrimSpace(rel))
}

// CleanExact normalizes a slash-separated relative path while preserving
// leading and trailing spaces in filenames (such as files synced from a Mac).
func CleanExact(rel string) string {
	return cleanExact(rel)
}

// cleanExact is CleanRel for a path that Skrin sent itself. A file from a Mac can have a name that starts or ends
// with a space, and without it the path would be another file's.
func cleanExact(rel string) string {
	normalized := norm.NFC.String(strings.ReplaceAll(rel, "\\", "/"))
	normalized = strings.TrimPrefix(normalized, "/")
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == "" {
		return ""
	}

	return cleaned
}

// ValidateName rejects empty names, "." / "..", path separators, null bytes, and reserved internal names.
func ValidateName(name string) (string, error) {
	trimmed := norm.NFC.String(strings.TrimSpace(name))
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return "", ErrInvalidName
	}
	if strings.ContainsAny(trimmed, "/\\\x00") {
		return "", ErrInvalidName
	}
	if IsHidden(trimmed) || trimmed == trashDirName {
		return "", ErrInvalidName
	}

	return trimmed, nil
}

// StatEntry returns the visible Entry at relPath inside folderRoot.
// Returns (Entry{}, false, nil) if the path does not exist, is hidden, or is a symlink.
func (b *Box) StatEntry(folderRoot, relPath string) (Entry, bool, error) {
	cleaned := cleanExact(relPath)
	if cleaned == "" || HasHiddenPart(cleaned) {
		return Entry{}, false, nil
	}
	target, err := b.Resolve(folderRoot, cleaned)
	if err != nil {
		// If a terminal symlink points outside folderRoot, Resolve rejects it with
		// ErrInvalidPath. Confirm the parent is confined and treat a terminal symlink
		// as invisible rather than an error.
		if errors.Is(err, ErrInvalidPath) {
			parentRel := path.Dir(cleaned)
			if parentRel == "." {
				parentRel = ""
			}
			if parentAbs, pErr := b.Resolve(folderRoot, parentRel); pErr == nil {
				candidate := filepath.Join(parentAbs, path.Base(cleaned))
				if info, lErr := os.Lstat(candidate); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
					return Entry{}, false, nil
				}
			}
		}
		return Entry{}, false, err
	}
	info, err := os.Lstat(target)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Entry{}, false, nil
		}
		return Entry{}, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Entry{}, false, nil
	}

	name := norm.NFC.String(info.Name())
	if IsHidden(name) || name == trashDirName || name == thumbsDirName {
		return Entry{}, false, nil
	}

	kind := "file"
	size := info.Size()
	preview := PreviewKind(name)
	if info.IsDir() {
		kind = "dir"
		size = 0
		preview = ""
	}

	return Entry{
		Name:        name,
		Path:        cleaned,
		Kind:        kind,
		Size:        size,
		ModifiedAt:  info.ModTime().UTC(),
		PreviewKind: preview,
	}, true, nil
}

// List reads the visible entries of relPath under folderRoot, sorted directories first then by name.
// Directories have no size here, since counting one means walking it: Stats has their sizes.
func (b *Box) List(folderRoot, relPath string) ([]Entry, error) {
	if HasHiddenPart(CleanRel(relPath)) {
		return nil, ErrInvalidPath
	}
	dir, err := b.Resolve(folderRoot, relPath)
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	prefix := CleanRel(relPath)
	items := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := norm.NFC.String(de.Name())
		if IsHidden(name) || name == trashDirName || name == thumbsDirName {
			continue
		}
		// Never expose symlinks inside a synced box through the web browser.
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}

		kind := "file"
		size := info.Size()
		preview := PreviewKind(name)
		if de.IsDir() {
			kind = "dir"
			size = 0
			preview = ""
		}

		itemPath := name
		if prefix != "" {
			itemPath = prefix + "/" + name
		}

		items = append(items, Entry{
			Name:        name,
			Path:        itemPath,
			Kind:        kind,
			Size:        size,
			ModifiedAt:  info.ModTime().UTC(),
			PreviewKind: preview,
		})
	}

	sortEntries(items)

	return items, nil
}

// sortEntries puts directories first, and both kinds in the order of their names.
func sortEntries(items []Entry) {
	nameorder.Sort(items, func(item Entry) string { return item.Name })
	slices.SortStableFunc(items, func(a, b Entry) int {
		switch {
		case a.Kind == b.Kind:
			return 0
		case a.Kind == "dir":
			return -1
		default:
			return 1
		}
	})
}

// MakeDir creates a new directory named name inside relDir under folderRoot.
func (b *Box) MakeDir(folderRoot, relDir, name string) (string, error) {
	validName, err := ValidateName(name)
	if err != nil {
		return "", err
	}
	if HasHiddenPart(CleanRel(relDir)) {
		return "", ErrInvalidPath
	}

	parent, err := b.Resolve(folderRoot, relDir)
	if err != nil {
		return "", err
	}

	rel := validName
	if cleaned := CleanRel(relDir); cleaned != "" {
		rel = cleaned + "/" + validName
	}

	target, err := b.Resolve(folderRoot, rel)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(target); err == nil {
		return "", ErrAlreadyExists
	}
	if _, err := os.Stat(parent); err != nil {
		return "", err
	}
	if err := os.Mkdir(target, 0o750); err != nil {
		return "", err
	}
	b.InvalidateSize(target)

	return rel, nil
}

// Rename renames an item inside its current directory under folderRoot. Its earlier copies follow, except those of
// what is in Trash.
func (b *Box) Rename(folderRoot, relPath, newName string, trashed ...TrashedPath) (string, error) {
	validName, err := ValidateName(newName)
	if err != nil {
		return "", err
	}

	cleaned := cleanExact(relPath)
	src, err := b.Resolve(folderRoot, relPath)
	if err != nil {
		return "", err
	}
	if cleaned == "" || HasHiddenPart(cleaned) {
		return "", ErrInvalidPath
	}

	parent := path.Dir(cleaned)
	var dstRel string
	if parent == "." {
		dstRel = validName
	} else {
		dstRel = parent + "/" + validName
	}

	dst, err := b.Resolve(folderRoot, dstRel)
	if err != nil {
		return "", err
	}
	if dst == src {
		return dstRel, nil
	}
	if _, err := os.Lstat(dst); err == nil {
		return "", ErrAlreadyExists
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	b.InvalidateSize(src, dst)
	b.moveVersions(folderRoot, cleaned, dstRel, trashed)

	return dstRel, nil
}

// Move relocates relPath into targetDir (both relative to folderRoot). Its earlier copies follow as they do in Rename.
func (b *Box) Move(folderRoot, relPath, targetDir string, trashed ...TrashedPath) (string, error) {
	cleanedSrc := CleanRel(relPath)
	cleanedTarget := CleanRel(targetDir)
	if cleanedSrc == "" || HasHiddenPart(cleanedSrc) || HasHiddenPart(cleanedTarget) {
		return "", ErrInvalidPath
	}

	src, err := b.Resolve(folderRoot, cleanedSrc)
	if err != nil {
		return "", err
	}

	name := path.Base(cleanedSrc)
	dstRel := name
	if cleanedTarget != "" {
		dstRel = cleanedTarget + "/" + name
	}

	// Refuse moving a directory into itself or one of its own descendants.
	if cleanedTarget == cleanedSrc || strings.HasPrefix(cleanedTarget, cleanedSrc+"/") {
		return "", ErrInvalidPath
	}

	dst, err := b.Resolve(folderRoot, dstRel)
	if err != nil {
		return "", err
	}
	if dst == src {
		return dstRel, nil
	}
	if _, err := os.Lstat(dst); err == nil {
		return "", ErrAlreadyExists
	}
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	b.InvalidateSize(src, dst)
	b.moveVersions(folderRoot, cleanedSrc, dstRel, trashed)

	return dstRel, nil
}

// MoveToTrash moves relPath out of folderRoot into <data>/.skrin-trash/<key> so Syncthing never syncs Trash.
func (b *Box) MoveToTrash(folderRoot, relPath string) (key, name, kind string, size int64, err error) {
	cleaned := CleanRel(relPath)
	if cleaned == "" {
		return "", "", "", 0, ErrInvalidPath
	}

	src, err := b.Resolve(folderRoot, cleaned)
	if err != nil {
		return "", "", "", 0, err
	}

	info, err := os.Lstat(src)
	if err != nil {
		return "", "", "", 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", "", "", 0, ErrInvalidPath
	}

	kind = "file"
	size = info.Size()
	if info.IsDir() {
		kind = "dir"
		size = dirSize(src)
	}

	trashRoot := filepath.Join(b.root, trashDirName)
	if err := os.MkdirAll(trashRoot, 0o750); err != nil {
		return "", "", "", 0, err
	}

	key, err = randomKey()
	if err != nil {
		return "", "", "", 0, err
	}

	dst := filepath.Join(trashRoot, key)
	if err := os.Rename(src, dst); err != nil {
		return "", "", "", 0, err
	}
	b.InvalidateSize(src)

	return key, path.Base(cleaned), kind, size, nil
}

// RestoreFromTrash puts a trashed item back at originalPath under folderRoot, adding a suffix if the spot is taken.
func (b *Box) RestoreFromTrash(folderRoot, trashKey, originalPath string) (string, error) {
	if trashKey == "" || strings.ContainsAny(trashKey, "/\\\x00") {
		return "", ErrInvalidPath
	}
	trashRoot := filepath.Join(b.root, trashDirName)
	src, err := b.Resolve(trashRoot, trashKey)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(src); err != nil {
		return "", err
	}

	cleaned := CleanRel(originalPath)
	if cleaned == "" {
		return "", ErrInvalidPath
	}

	dstRel := cleaned
	dst, err := b.Resolve(folderRoot, dstRel)
	if err != nil {
		return "", err
	}

	// Ensure parent directories exist if they were moved or deleted too.
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", err
	}

	dst, err = TakeName(dst, restoredSuffix, func(candidate string) error {
		return MoveNoReplace(src, candidate)
	})
	if err != nil {
		return "", err
	}
	dstRel = path.Join(path.Dir(dstRel), filepath.Base(dst))
	b.InvalidateSize(dst)

	return dstRel, nil
}

// DeleteTrashed permanently removes a trashed item from <data>/.skrin-trash/.
func (b *Box) DeleteTrashed(trashKey string) error {
	if trashKey == "" || strings.ContainsAny(trashKey, "/\\\x00") {
		return ErrInvalidPath
	}
	trashRoot := filepath.Join(b.root, trashDirName)
	target, err := b.Resolve(trashRoot, trashKey)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}

	return nil
}

// previewTypes are the files that are safe to show in the browser, with the
// type to serve them as. Never add SVG, HTML, XML or JavaScript.
var previewTypes = map[string]struct{ kind, contentType string }{
	".png":  {"image", "image/png"},
	".jpg":  {"image", "image/jpeg"},
	".jpeg": {"image", "image/jpeg"},
	".gif":  {"image", "image/gif"},
	".webp": {"image", "image/webp"},
	".avif": {"image", "image/avif"},
	// Shown as a JPEG made from them, never as they are.
	".heic": {"image", "image/jpeg"},
	".heif": {"image", "image/jpeg"},
	".pdf":  {"pdf", "application/pdf"},
	".mp4":  {"video", "video/mp4"},
	".webm": {"video", "video/webm"},
	// Some browsers refuse video/quicktime, but find out for themselves what this is.
	".mov":      {"video", "application/octet-stream"},
	".mp3":      {"audio", "audio/mpeg"},
	".m4a":      {"audio", "audio/mp4"},
	".aac":      {"audio", "audio/aac"},
	".wav":      {"audio", "audio/wav"},
	".flac":     {"audio", "audio/flac"},
	".ogg":      {"audio", "audio/ogg"},
	".oga":      {"audio", "audio/ogg"},
	".opus":     {"audio", "audio/ogg"},
	".txt":      {"text", "text/plain; charset=utf-8"},
	".md":       {"text", "text/plain; charset=utf-8"},
	".markdown": {"text", "text/plain; charset=utf-8"},
}

// PreviewKind says how a file is shown in the browser: "image", "pdf", "video",
// "audio" or "text", or "" when it's only downloaded.
func PreviewKind(name string) string {
	kind, _ := PreviewType(name)

	return kind
}

// PreviewType returns the kind and the content type to serve a preview as.
func PreviewType(name string) (kind, contentType string) {
	t := previewTypes[strings.ToLower(path.Ext(name))]

	return t.kind, t.contentType
}

// restoredSuffix numbers the names beside a taken one: " (restored)", then " (restored 2)" to 999.
func restoredSuffix(i int) string {
	switch n := i - 1; {
	case n == 1:
		return " (restored)"
	case n < 1000:
		return " (restored " + itoa(n) + ")"
	default:
		return ""
	}
}

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if full != dir && skipsDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if IsHidden(d.Name()) {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}

		return nil
	})

	return total
}

func randomKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return hex.EncodeToString(buf), nil
}

func itoa(v int) string {
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}

	return string(buf[i:])
}
