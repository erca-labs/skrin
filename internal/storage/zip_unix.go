//go:build unix

package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/text/unicode/norm"
)

// ZipDir writes the directory at dir, an absolute path from Resolve, to w as
// a ZIP whose entries sit under one top directory named top. It walks and
// writes as it goes, so nothing is copied to disk or held in memory. A slash
// in top becomes a dash.
//
// Files are stored, not compressed. Hidden and conflict files, Skrin's own
// directories, and anything that isn't a regular file or directory are left
// out at every level. Every name is opened relative to its parent directory
// with O_NOFOLLOW and checked once open, so a symlink, even one swapped in
// during the walk, is never followed.
//
// A file or directory that disappears during the walk is left out. Any other
// error, or ctx ending, stops the walk before the ZIP is finished, so a ZIP
// that ZipDir returns an error for is never complete.
func ZipDir(ctx context.Context, w io.Writer, dir, top string) error {
	z, out := newZipper(ctx, w)

	return z.write(out, dir, top)
}

func (z *zipper) write(out interface{ Flush() error }, dir, top string) error {
	root, err := openDir(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	info, err := root.Stat()
	if err != nil {
		return err
	}
	if err := z.walk(root, zipTop(top)+"/", info); err != nil {
		return err
	}
	if err := z.zw.Close(); err != nil {
		return err
	}

	return out.Flush()
}

func openDir(dir string) (*os.File, error) {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: dir, Err: err}
	}

	return os.NewFile(uintptr(fd), dir), nil
}

// walk adds the open directory d as name, then everything in it.
func (z *zipper) walk(d *os.File, name string, info fs.FileInfo) error {
	if err := z.ctx.Err(); err != nil {
		return err
	}
	if err := z.addDir(name, info.ModTime()); err != nil {
		return err
	}

	entries, err := d.ReadDir(-1)
	if err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	for _, entry := range entries {
		if err := z.ctx.Err(); err != nil {
			return err
		}
		raw := entry.Name()
		kind := entry.Type()
		if zipLeavesOut(raw) || (!kind.IsDir() && !kind.IsRegular()) {
			continue
		}

		child, err := openAt(d, raw, kind.IsDir())
		if err != nil {
			if vanished(err) {
				continue
			}

			return &fs.PathError{Op: "open", Path: name + raw, Err: err}
		}
		err = z.add(child, name+norm.NFC.String(raw))
		child.Close()
		if err != nil {
			return err
		}
	}

	return nil
}

// add writes what was opened, going by what it is now rather than what the
// listing said, since it may have been swapped in the meantime.
func (z *zipper) add(f *os.File, name string) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}

	switch {
	case info.IsDir():
		return z.walk(f, name+"/", info)
	case info.Mode().IsRegular():
		return z.addFile(name, info.ModTime(), info.Size(), f)
	default:
		return nil
	}
}

// openAt opens name inside the directory d without following a symlink.
// O_NONBLOCK keeps a FIFO swapped in for a file from blocking the open.
func openAt(d *os.File, name string, dir bool) (*os.File, error) {
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
	if dir {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat(int(d.Fd()), name, flags, 0)
	if err != nil {
		return nil, err
	}

	return os.NewFile(uintptr(fd), name), nil
}

// vanished reports whether an open failed because the name is gone or is no
// longer what the listing said: now a symlink (ELOOP, or EMLINK on FreeBSD),
// a file where a directory was, or a socket.
func vanished(err error) bool {
	return errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EMLINK) ||
		errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ENXIO)
}

// CheckZipItems reports which of items, cleaned paths relative to the folder
// root root, ZipItems could not add: each is opened from root one name at a
// time without following a symlink, and must be a regular file or directory
// that no hidden, conflict or Skrin name leads to.
func CheckZipItems(root string, items []string) ([]string, error) {
	d, err := openDir(root)
	if err != nil {
		return nil, err
	}
	defer d.Close()

	var missing []string
	for _, item := range items {
		f, _, err := openItem(d, item)
		if err != nil {
			if vanished(err) || errors.Is(err, ErrInvalidPath) {
				missing = append(missing, item)

				continue
			}

			return nil, err
		}
		info, err := f.Stat()
		f.Close()
		if err != nil {
			return nil, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			missing = append(missing, item)
		}
	}

	return missing, nil
}

// ZipItems writes items, distinct cleaned paths relative to the folder root
// root with none inside another, to w as one ZIP under the top directory top.
// Each keeps its path relative to the deepest directory that holds them all,
// so items with the same name from different directories don't collide.
//
// It follows the rules of ZipDir at every level, the parents of each item
// included: no symlink is followed, and hidden, conflict and Skrin's own names
// are left out. An item that has disappeared is left out too; check them with
// CheckZipItems first.
func ZipItems(ctx context.Context, w io.Writer, root, top string, items []string) error {
	z, out := newZipper(ctx, w)

	d, err := openDir(root)
	if err != nil {
		return err
	}
	defer d.Close()

	sorted := slices.Clone(items)
	slices.Sort(sorted)
	base := commonDir(sorted)

	topName := zipTop(top) + "/"
	baseDir := d
	if base != "" {
		baseDir, _, err = openItem(d, base)
		if err != nil {
			return err
		}
		defer baseDir.Close()
	}
	info, err := baseDir.Stat()
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &fs.PathError{Op: "open", Path: base, Err: unix.ENOTDIR}
	}
	if err := z.addDir(topName, info.ModTime()); err != nil {
		return err
	}

	written := map[string]bool{topName: true}
	for _, item := range sorted {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := item
		if base != "" {
			rel = strings.TrimPrefix(item, base+"/")
		}
		f, parents, err := openItem(baseDir, rel)
		if err != nil {
			if vanished(err) || errors.Is(err, ErrInvalidPath) {
				continue
			}

			return &fs.PathError{Op: "open", Path: item, Err: err}
		}
		// The directories between the top and the item get entries of their own.
		name := topName
		for i, part := range strings.Split(rel, "/")[:len(parents)] {
			name += part + "/"
			if written[name] {
				continue
			}
			written[name] = true
			if err := z.addDir(name, parents[i]); err != nil {
				f.Close()

				return err
			}
		}
		err = z.add(f, topName+rel)
		f.Close()
		if err != nil {
			return err
		}
	}
	if err := z.zw.Close(); err != nil {
		return err
	}

	return out.Flush()
}

// openItem opens the cleaned relative path rel inside the directory d one name
// at a time, never following a symlink, and gives the modification times of
// the directories it passed through on the way. A hidden, conflict or Skrin
// name anywhere on the way is ErrInvalidPath.
func openItem(d *os.File, rel string) (*os.File, []time.Time, error) {
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || zipLeavesOut(part) || HasHiddenPart(part) {
			return nil, nil, ErrInvalidPath
		}
	}

	var parents []time.Time
	dir := d
	for _, part := range parts[:len(parts)-1] {
		next, err := openAt(dir, part, true)
		if dir != d {
			dir.Close()
		}
		if err != nil {
			return nil, nil, err
		}
		info, err := next.Stat()
		if err != nil {
			next.Close()

			return nil, nil, err
		}
		parents = append(parents, info.ModTime())
		dir = next
	}

	f, err := openAt(dir, parts[len(parts)-1], false)
	if dir != d {
		dir.Close()
	}

	return f, parents, err
}

// commonDir is the deepest directory that holds every one of paths.
func commonDir(paths []string) string {
	var common []string
	for i, p := range paths {
		parts := strings.Split(path.Dir(p), "/")
		if parts[0] == "." {
			parts = nil
		}
		if i == 0 {
			common = parts

			continue
		}
		n := 0
		for n < len(common) && n < len(parts) && common[n] == parts[n] {
			n++
		}
		common = common[:n]
	}

	return strings.Join(common, "/")
}
