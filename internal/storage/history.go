package storage

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	versionsDirName = ".stversions"
	conflictMarker  = ".sync-conflict-"

	ConflictKeepOriginal = "keep_original"
	ConflictKeepConflict = "keep_conflict"
	ConflictKeepBoth     = "keep_both"
)

// VersionEntry represents one recoverable previous copy in Syncthing's .stversions directory.
type VersionEntry struct {
	VersionPath  string    `json:"version_path"`  // relative to .stversions/
	OriginalPath string    `json:"original_path"` // relative to folderRoot
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	ModifiedAt   time.Time `json:"modified_at"` // when the copy was last changed, before it was replaced
	SavedAt      time.Time `json:"saved_at"`
}

// ConflictEntry represents an unresolved Syncthing conflict copy paired with its original path.
type ConflictEntry struct {
	ConflictPath     string    `json:"conflict_path"`
	OriginalPath     string    `json:"original_path"`
	Name             string    `json:"name"`
	ConflictSize     int64     `json:"conflict_size"`
	OriginalSize     int64     `json:"original_size"`
	OriginalExists   bool      `json:"original_exists"`
	ConflictModified time.Time `json:"conflict_modified"`
	OriginalModified time.Time `json:"original_modified"`
	CreatedLabel     string    `json:"created_label"`
}

var (
	stVersionRe  = regexp.MustCompile(`(?s)^(.*)~(\d{8})-(\d{6})(\.[^.]*)?$`)
	stConflictRe = regexp.MustCompile(`^(.+)\.sync-conflict-(\d{8})-(\d{6})-[A-Za-z0-9]+(\.[^.]+)?$`)
)

// ListVersions scans <folderRoot>/.stversions/ for previous file copies, newest first.
func ListVersions(folderRoot string) ([]VersionEntry, error) {
	versionsRoot := filepath.Join(folderRoot, versionsDirName)
	info, err := os.Stat(versionsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []VersionEntry{}, nil
		}

		return nil, err
	}
	if !info.IsDir() {
		return []VersionEntry{}, nil
	}

	items, err := walkVersions(versionsRoot, versionsRoot, func(error) error { return nil })
	if err != nil {
		return nil, err
	}

	sortVersions(items)

	return items, nil
}

// walkVersions reads the copies in dir and below it. What can't be read goes to failed, which decides whether to go on.
func walkVersions(versionsRoot, dir string, failed func(error) error) ([]VersionEntry, error) {
	items := make([]VersionEntry, 0)
	err := filepath.WalkDir(dir, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return failed(walkErr)
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(versionsRoot, fullPath)
		if err != nil {
			return nil
		}
		entry, ok, err := versionEntry(filepath.ToSlash(rel), d)
		if err != nil {
			return failed(err)
		}
		if ok {
			items = append(items, entry)
		}

		return nil
	})

	return items, err
}

// FileVersions lists the previous copies of one file, newest first. It reads only the directory they are in.
func (b *Box) FileVersions(folderRoot, relPath string) ([]VersionEntry, error) {
	return b.versionsAt(folderRoot, CleanRel(relPath))
}

// versionsAt is FileVersions for a clean path.
func (b *Box) versionsAt(folderRoot, rel string) ([]VersionEntry, error) {
	if rel == "" || HasHiddenPart(rel) {
		return nil, ErrInvalidPath
	}
	dir := path.Dir(rel)
	full, err := b.Resolve(filepath.Join(folderRoot, versionsDirName), dir)
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(full)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return []VersionEntry{}, nil
		}

		return nil, err
	}

	items := make([]VersionEntry, 0)
	for _, d := range files {
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			continue
		}
		entry, ok, err := versionEntry(path.Join(dir, d.Name()), d)
		if err != nil {
			return nil, err
		}
		if ok && entry.OriginalPath == rel {
			items = append(items, entry)
		}
	}
	sortVersions(items)

	return items, nil
}

// versionEntry describes a copy in .stversions by its path there. It is false for hidden files and ones that are gone.
func versionEntry(rel string, d fs.DirEntry) (VersionEntry, bool, error) {
	info, err := d.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return VersionEntry{}, false, nil
	}
	if err != nil {
		return VersionEntry{}, false, err
	}
	modified := info.ModTime().UTC()
	original, savedAt := parseVersionName(rel, modified)
	if HasHiddenPart(original) {
		return VersionEntry{}, false, nil
	}

	return VersionEntry{
		VersionPath:  rel,
		OriginalPath: original,
		Name:         path.Base(original),
		Size:         info.Size(),
		ModifiedAt:   modified,
		SavedAt:      savedAt,
	}, true, nil
}

func sortVersions(items []VersionEntry) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].SavedAt.After(items[j].SavedAt)
	})
}

// RestoreVersion copies a version back to its original path without overwriting an existing file.
func (b *Box) RestoreVersion(folderRoot, versionRel string) (string, error) {
	versionsRoot := filepath.Join(folderRoot, versionsDirName)
	src, err := b.Resolve(versionsRoot, versionRel)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}

	origRel, _ := parseVersionName(cleanExact(versionRel), time.Now().UTC())
	if HasHiddenPart(origRel) {
		return "", ErrInvalidPath
	}
	dstRel := origRel
	dst, err := b.Resolve(folderRoot, dstRel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", err
	}
	dst, err = TakeName(dst, restoredSuffix, func(candidate string) error {
		return writeNewFile(candidate, data)
	})
	if err != nil {
		return "", err
	}
	dstRel = path.Join(path.Dir(dstRel), filepath.Base(dst))
	b.InvalidateSize(dst)

	return dstRel, nil
}

// writeNewFile writes data to a file that must not exist yet.
func writeNewFile(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(name)
	}

	return err
}

// ListConflicts scans folderRoot (excluding .stversions and .stfolder) for Syncthing conflict copies.
func ListConflicts(folderRoot string) ([]ConflictEntry, error) {
	if _, err := os.Stat(folderRoot); err != nil {
		if os.IsNotExist(err) {
			return []ConflictEntry{}, nil
		}

		return nil, err
	}

	items := make([]ConflictEntry, 0)
	err := filepath.WalkDir(folderRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == versionsDirName || d.Name() == ".stfolder" || d.Name() == trashDirName {
				return filepath.SkipDir
			}

			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || isHalfCopied(d.Name()) || !strings.Contains(d.Name(), conflictMarker) {
			return nil
		}

		rel, err := filepath.Rel(folderRoot, fullPath)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		origRel, label := parseConflictName(relSlash)
		if HasHiddenPart(origRel) {
			return nil
		}

		cfi, err := d.Info()
		if err != nil {
			return nil
		}

		entry := ConflictEntry{
			ConflictPath:     relSlash,
			OriginalPath:     origRel,
			Name:             path.Base(origRel),
			ConflictSize:     cfi.Size(),
			ConflictModified: cfi.ModTime().UTC(),
			CreatedLabel:     label,
		}

		if ofi, err := os.Stat(filepath.Join(folderRoot, filepath.FromSlash(origRel))); err == nil {
			entry.OriginalExists = true
			entry.OriginalSize = ofi.Size()
			entry.OriginalModified = ofi.ModTime().UTC()
		}

		items = append(items, entry)

		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].ConflictModified.After(items[j].ConflictModified)
	})

	return items, nil
}

// ConflictResolution describes what ResolveConflictDetail moved to Trash and/or wrote.
type ConflictResolution struct {
	TrashedKey      string
	TrashedOrigPath string
	TrashedName     string
	TrashedSize     int64
	ChangedPath     string
}

// ResolveConflict handles a conflict copy safely by moving discarded copies to Trash instead of hard-deleting.
func (b *Box) ResolveConflict(folderRoot, conflictRel, choice string) (trashedKey, trashedOrigPath, trashedName string, trashedSize int64, err error) {
	res, err := b.ResolveConflictDetail(folderRoot, conflictRel, choice)
	if err != nil {
		return "", "", "", 0, err
	}

	return res.TrashedKey, res.TrashedOrigPath, res.TrashedName, res.TrashedSize, nil
}

// ResolveConflictDetail resolves a conflict copy and returns both Trash metadata and any visible path written.
func (b *Box) ResolveConflictDetail(folderRoot, conflictRel, choice string) (ConflictResolution, error) {
	cleaned := CleanRel(conflictRel)
	if !strings.Contains(path.Base(cleaned), conflictMarker) {
		return ConflictResolution{}, ErrInvalidPath
	}

	conflictAbs, err := b.Resolve(folderRoot, cleaned)
	if err != nil {
		return ConflictResolution{}, err
	}
	if _, err := os.Lstat(conflictAbs); err != nil {
		return ConflictResolution{}, err
	}

	origRel, label := parseConflictName(cleaned)
	if HasHiddenPart(origRel) {
		return ConflictResolution{}, ErrInvalidPath
	}
	origAbs, err := b.Resolve(folderRoot, origRel)
	if err != nil {
		return ConflictResolution{}, err
	}

	switch choice {
	case ConflictKeepOriginal:
		key, name, _, size, err := b.MoveToTrash(folderRoot, cleaned)
		if err != nil {
			return ConflictResolution{}, err
		}

		return ConflictResolution{
			TrashedKey:      key,
			TrashedOrigPath: cleaned,
			TrashedName:     name,
			TrashedSize:     size,
		}, nil

	case ConflictKeepConflict:
		var key, name string
		var size int64
		if _, statErr := os.Lstat(origAbs); statErr == nil {
			key, name, _, size, err = b.MoveToTrash(folderRoot, origRel)
			if err != nil {
				return ConflictResolution{}, err
			}
		}
		if err := os.Rename(conflictAbs, origAbs); err != nil {
			return ConflictResolution{}, err
		}
		b.InvalidateSize(conflictAbs, origAbs)

		return ConflictResolution{
			TrashedKey:      key,
			TrashedOrigPath: origRel,
			TrashedName:     name,
			TrashedSize:     size,
			ChangedPath:     origRel,
		}, nil

	case ConflictKeepBoth:
		nice := path.Join(path.Dir(origRel), withSuffix(path.Base(origRel), " (conflict copy "+label+")"))
		dst, err := b.Resolve(folderRoot, nice)
		if err != nil {
			return ConflictResolution{}, err
		}
		dst, err = TakeName(dst, restoredSuffix, func(candidate string) error {
			return MoveNoReplace(conflictAbs, candidate)
		})
		if err != nil {
			return ConflictResolution{}, err
		}
		b.InvalidateSize(conflictAbs, dst)

		createdRel := nice
		if rel, relErr := filepath.Rel(folderRoot, dst); relErr == nil {
			createdRel = cleanExact(filepath.ToSlash(rel))
		}

		return ConflictResolution{
			ChangedPath: createdRel,
		}, nil

	default:
		return ConflictResolution{}, errors.New("invalid conflict resolution choice")
	}
}

func parseVersionName(rel string, fallback time.Time) (string, time.Time) {
	dir := path.Dir(rel)
	base := path.Base(rel)
	match := stVersionRe.FindStringSubmatch(base)
	if match == nil {
		return rel, fallback
	}

	origBase := match[1] + match[4]
	origRel := origBase
	if dir != "." {
		origRel = dir + "/" + origBase
	}
	// Syncthing names copies in local time, and it runs with Skrin's time zone.
	ts, err := time.ParseInLocation("20060102-150405", match[2]+"-"+match[3], time.Local)
	if err != nil {
		ts = fallback
	}

	return origRel, ts.UTC()
}

func parseConflictName(rel string) (string, string) {
	dir := path.Dir(rel)
	base := path.Base(rel)
	match := stConflictRe.FindStringSubmatch(base)
	if match == nil {
		return rel, "earlier"
	}

	origBase := match[1] + match[4]
	origRel := origBase
	if dir != "." {
		origRel = dir + "/" + origBase
	}
	ts, err := time.Parse("20060102-150405", match[2]+"-"+match[3])
	label := match[2]
	if err == nil {
		label = ts.Format("2 Jan")
	}

	return origRel, label
}
