package storage

import (
	"archive/zip"
	"bufio"
	"context"
	"io"
	"io/fs"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// zipBufferSize is how much of the ZIP is gathered before it goes to the
// client, and how much of a file is read between checks for a cancel.
const zipBufferSize = 128 << 10

// ZipName is the file name of the ZIP that ZipDir makes with the top
// directory top.
func ZipName(top string) string {
	return zipTop(top) + ".zip"
}

// zipTop makes a directory's name safe as the one top directory of a ZIP. A
// folder's own name may hold a slash, which would split it in two.
func zipTop(name string) string {
	name = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\':
			return '-'
		case 0:
			return -1
		}

		return r
	}, norm.NFC.String(name))
	if name == "" || name == "." || name == ".." {
		return "Download"
	}

	return name
}

// zipLeavesOut reports whether a name in a folder stays out of a ZIP: what
// IsHidden covers (conflict copies included), and Skrin's own files and
// directories, such as Trash and thumbnails.
func zipLeavesOut(name string) bool {
	return IsHidden(name) || strings.HasPrefix(norm.NFC.String(name), ".skrin-")
}

// zipper writes a directory tree into a ZIP as it walks it.
type zipper struct {
	ctx context.Context
	zw  *zip.Writer
	buf []byte
	// readHook lets tests put a reader between a file and the ZIP.
	readHook func(name string, r io.Reader) io.Reader
}

func newZipper(ctx context.Context, w io.Writer) (*zipper, *bufio.Writer) {
	out := bufio.NewWriterSize(w, zipBufferSize)

	return &zipper{ctx: ctx, zw: zip.NewWriter(out), buf: make([]byte, zipBufferSize)}, out
}

func (z *zipper) addDir(name string, modified time.Time) error {
	header := &zip.FileHeader{Name: name, Method: zip.Store, Modified: modified}
	header.SetMode(fs.ModeDir | 0o755)
	_, err := z.zw.CreateHeader(header)

	return err
}

// addFile copies up to size bytes of r into the ZIP, checking for a cancel
// between reads. A file that grows while it's read is cut at size, and one
// that shrinks ends early, so the ZIP stays consistent either way.
func (z *zipper) addFile(name string, modified time.Time, size int64, r io.Reader) error {
	header := &zip.FileHeader{Name: name, Method: zip.Store, Modified: modified}
	header.SetMode(0o644)
	entry, err := z.zw.CreateHeader(header)
	if err != nil {
		return err
	}
	if z.readHook != nil {
		r = z.readHook(name, r)
	}

	for remaining := size; remaining > 0; {
		if err := z.ctx.Err(); err != nil {
			return err
		}
		n, err := r.Read(z.buf[:min(int64(len(z.buf)), remaining)])
		if n > 0 {
			if _, werr := entry.Write(z.buf[:n]); werr != nil {
				return werr
			}
			remaining -= int64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return &ZipReadError{Name: name, Err: err}
		}
	}

	return nil
}

// ZipReadError is a file in a ZIP that could not be read. The ZIP is left
// unfinished, so the download fails instead of looking complete.
type ZipReadError struct {
	Name string
	Err  error
}

func (e *ZipReadError) Error() string {
	return "storage: reading " + e.Name + " for a ZIP: " + e.Err.Error()
}

func (e *ZipReadError) Unwrap() error {
	return e.Err
}
