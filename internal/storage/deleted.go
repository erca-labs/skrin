package storage

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// TrashedPath is a file or directory that was moved to Trash in Skrin.
type TrashedPath struct {
	Path string // relative to its folder
	At   time.Time
}

// SplitVersions sorts the copies in .stversions into files that were deleted on a synced Mac and the copies of all
// other files, newest first. Every file is in one of the two. A deleted file has only its newest copy, the one that
// comes back. Its other copies are among the earlier ones again once it's restored.
//
// Syncthing keeps the same kind of copy when a file is deleted, moved or replaced. So a file counts as deleted when
// nothing is at its path, unless it's found somewhere else or someone moved it to Trash in Skrin. When in doubt it
// counts as deleted. The stats tell where a file may have gone, without a walk of the folder.
func SplitVersions(folderRoot string, stats FolderStats, trashed []TrashedPath) (deleted, earlier []VersionEntry, err error) {
	entries, err := ListVersions(folderRoot)
	if err != nil {
		return nil, nil, err
	}

	// The first entry of each path is its newest copy.
	newest := make([]VersionEntry, 0)
	gone := map[string]bool{}
	kept := map[uint64][]string{} // earlier copies of files that are still there
	for _, e := range entries {
		isGone, seen := gone[e.OriginalPath]
		if !seen {
			isGone = !fileExists(filepath.Join(folderRoot, filepath.FromSlash(e.OriginalPath)))
			gone[e.OriginalPath] = isGone
			if isGone {
				newest = append(newest, e)
			}
		}
		if !isGone && e.Size > 0 {
			mark := fileMark(e.Size, e.ModifiedAt)
			kept[mark] = append(kept[mark], versionFile(folderRoot, e))
		}
	}

	finder := newMovedFinder(folderRoot, stats, newest, kept)
	deleted = make([]VersionEntry, 0)
	isDeleted := map[string]bool{}
	for _, e := range newest {
		if inTrash(trashed, e) || finder.moved(e) {
			continue
		}
		deleted = append(deleted, e)
		isDeleted[e.OriginalPath] = true
	}

	earlier = make([]VersionEntry, 0)
	for _, e := range entries {
		if !isDeleted[e.OriginalPath] {
			earlier = append(earlier, e)
		}
	}

	return deleted, earlier, nil
}

// inTrash reports whether the file was moved to Trash in Skrin after the copy was made, by itself or in a directory.
func inTrash(trashed []TrashedPath, e VersionEntry) bool {
	for _, t := range trashed {
		if isAtOrBelow(e.OriginalPath, t.Path) && !e.SavedAt.After(t.At) {
			return true
		}
	}

	return false
}

func isAtOrBelow(rel, parent string) bool {
	return rel == parent || strings.HasPrefix(rel, parent+"/")
}

// fileExists is false only when there surely is no file there.
func fileExists(full string) bool {
	info, err := os.Lstat(full)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
	}

	return !info.IsDir()
}

func versionFile(folderRoot string, e VersionEntry) string {
	return filepath.Join(folderRoot, versionsDirName, filepath.FromSlash(e.VersionPath))
}

// movedFinder looks for files that are gone from their path in the rest of their folder.
type movedFinder struct {
	root string
	kept map[uint64][]string            // earlier copies, by mark, of files that are still there
	dirs map[uint64][]string            // where the stats saw a file with that mark
	read map[string]map[uint64][]string // the files in the directories read so far, by mark
}

func newMovedFinder(root string, stats FolderStats, entries []VersionEntry, kept map[uint64][]string) *movedFinder {
	f := &movedFinder{root: root, kept: kept, dirs: map[uint64][]string{}, read: map[string]map[uint64][]string{}}
	wanted := make(map[uint64]bool, len(entries))
	for _, e := range entries {
		wanted[fileMark(e.Size, e.ModifiedAt)] = true
	}
	if len(wanted) == 0 {
		return f
	}
	for dir, counted := range stats.dirs {
		for _, mark := range counted.marks {
			if wanted[mark] && !slices.Contains(f.dirs[mark], dir) {
				f.dirs[mark] = append(f.dirs[mark], dir)
			}
		}
	}

	return f
}

// moved reports whether the file is somewhere else in the folder now. The stats can be older than the deletion, and
// then they still hold the deleted file, so the directory is read again.
func (f *movedFinder) moved(e VersionEntry) bool {
	if e.Size == 0 {
		return false
	}
	mark := fileMark(e.Size, e.ModifiedAt)
	copied := versionFile(f.root, e)
	same := func(candidate string) bool { return sameStart(copied, candidate) }

	// A file that was just renamed isn't in the stats yet, so its own directory is read too. One that was moved and
	// then replaced is among the earlier copies at its new path.
	if slices.ContainsFunc(f.files(parentDir(e.OriginalPath))[mark], same) || slices.ContainsFunc(f.kept[mark], same) {
		return true
	}

	return slices.ContainsFunc(f.dirs[mark], func(dir string) bool {
		return slices.ContainsFunc(f.files(dir)[mark], same)
	})
}

// files reads which visible files are in a directory now. A directory that's gone has none.
func (f *movedFinder) files(dir string) map[uint64][]string {
	if files, ok := f.read[dir]; ok {
		return files
	}

	files := map[uint64][]string{}
	full := filepath.Join(f.root, filepath.FromSlash(dir))
	entries, _ := os.ReadDir(full)
	for _, entry := range entries {
		if !entry.Type().IsRegular() || IsHidden(entry.Name()) {
			continue
		}
		if info, err := entry.Info(); err == nil && info.Size() > 0 {
			mark := fileMark(info.Size(), info.ModTime())
			files[mark] = append(files[mark], filepath.Join(full, entry.Name()))
		}
	}
	f.read[dir] = files

	return files
}

// sameStart compares the first 16 KB of two files. Photos taken in a burst and files from one archive can have the
// same size and modification time, but they don't start the same.
func sameStart(a, b string) bool {
	first, err := readStart(a)
	if err != nil {
		return false
	}
	second, err := readStart(b)

	return err == nil && bytes.Equal(first, second)
}

func readStart(name string) ([]byte, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return io.ReadAll(io.LimitReader(file, 16<<10))
}

// RestoreDeleted brings back the newest copy of a file that was deleted on a synced Mac.
func (b *Box) RestoreDeleted(folderRoot, relPath string) (string, error) {
	versions, err := b.versionsAt(folderRoot, cleanExact(relPath))
	if err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "", fs.ErrNotExist
	}

	return b.RestoreVersion(folderRoot, versions[0].VersionPath)
}

// DeleteVersions deletes every copy of a deleted file for good. Copies of a file that's there again stay.
func (b *Box) DeleteVersions(folderRoot, relPath string) error {
	versions, err := b.versionsAt(folderRoot, cleanExact(relPath))
	if err != nil {
		return err
	}

	return b.deleteCopies(folderRoot, versions)
}

// DeleteVersionsInTrash deletes the copies that were made before a file or directory was moved to Trash in Skrin, so
// that deleting it from Trash leaves nothing behind. It fails when it can't read where they are.
func (b *Box) DeleteVersionsInTrash(folderRoot string, trashed TrashedPath) error {
	if HasHiddenPart(trashed.Path) {
		return nil // a conflict copy, which has no earlier copies
	}
	entries, err := b.versionsAt(folderRoot, trashed.Path)
	if err != nil {
		return err
	}
	versionsRoot := filepath.Join(folderRoot, versionsDirName)
	dir, err := b.Resolve(versionsRoot, trashed.Path)
	if err != nil {
		return err
	}
	below, err := walkVersions(versionsRoot, dir, func(err error) error {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return nil
		}

		return err
	})
	if err != nil {
		return err
	}

	versions := make([]VersionEntry, 0)
	for _, e := range append(entries, below...) {
		if inTrash([]TrashedPath{trashed}, e) {
			versions = append(versions, e)
		}
	}

	return b.deleteCopies(folderRoot, versions)
}

func (b *Box) deleteCopies(folderRoot string, versions []VersionEntry) error {
	for _, v := range versions {
		if fileExists(filepath.Join(folderRoot, filepath.FromSlash(v.OriginalPath))) {
			continue
		}
		full, err := b.Resolve(filepath.Join(folderRoot, versionsDirName), v.VersionPath)
		if err != nil {
			return err
		}
		if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	return nil
}

// moveVersions lets the earlier copies follow a file or directory that was moved in Skrin. Otherwise they'd look like
// copies of a file that was deleted. Copies of what was moved to Trash in Skrin stay, as Trash knows them by their path.
// The move itself is done, so a copy that can't follow is only logged.
func (b *Box) moveVersions(folderRoot, from, to string, trashed []TrashedPath) {
	info, err := os.Lstat(filepath.Join(folderRoot, filepath.FromSlash(to)))
	if err == nil {
		if info.IsDir() {
			err = b.moveVersionsBelow(folderRoot, from, to, trashed)
		} else {
			err = b.moveVersionsOf(folderRoot, from, to, trashed)
		}
	}
	if err != nil {
		slog.Warn("The earlier copies of a moved file could not follow it.", "error", err)
	}
}

func (b *Box) moveVersionsOf(folderRoot, from, to string, trashed []TrashedPath) error {
	versions, err := b.versionsAt(folderRoot, from)
	if err != nil {
		return err
	}
	var failed error
	for _, v := range versions {
		if inTrash(trashed, v) {
			continue
		}
		target := to
		if match := stVersionRe.FindStringSubmatch(path.Base(v.VersionPath)); match != nil {
			ext := path.Ext(to)
			target = strings.TrimSuffix(to, ext) + "~" + match[2] + "-" + match[3] + ext
		}
		failed = errors.Join(failed, b.moveCopy(folderRoot, v.VersionPath, target))
	}

	return failed
}

func (b *Box) moveVersionsBelow(folderRoot, from, to string, trashed []TrashedPath) error {
	staying := slices.ContainsFunc(trashed, func(t TrashedPath) bool {
		return isAtOrBelow(t.Path, from) || isAtOrBelow(from, t.Path)
	})
	if !staying {
		err := b.moveCopy(folderRoot, from, to)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // no copies in there
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		// An earlier directory at the new path left copies too, so these go in between them.
	}

	entries, err := ListVersions(folderRoot)
	if err != nil {
		return err
	}
	var failed error
	for _, v := range entries {
		if below, ok := strings.CutPrefix(v.VersionPath, from+"/"); ok && !inTrash(trashed, v) {
			failed = errors.Join(failed, b.moveCopy(folderRoot, v.VersionPath, to+"/"+below))
		}
	}

	return failed
}

// moveCopy moves a file or directory within .stversions.
func (b *Box) moveCopy(folderRoot, from, to string) error {
	versionsRoot := filepath.Join(folderRoot, versionsDirName)
	src, err := b.Resolve(versionsRoot, from)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(src); err != nil {
		return err
	}
	dst, err := b.Resolve(versionsRoot, to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}

	return MoveNoReplace(src, dst)
}
