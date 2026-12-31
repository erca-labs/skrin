//go:build unix

package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func zipBytes(t *testing.T, dir, top string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := ZipDir(context.Background(), &buf, dir, top); err != nil {
		t.Fatalf("ZipDir: %v", err)
	}

	return buf.Bytes()
}

func readZip(t *testing.T, data []byte) (*zip.Reader, map[string]string) {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open ZIP: %v", err)
	}
	contents := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		contents[f.Name] = string(body)
	}

	return r, contents
}

func names(r *zip.Reader) []string {
	out := make([]string, 0, len(r.File))
	for _, f := range r.File {
		out = append(out, f.Name)
	}

	return out
}

func TestZipDirWritesTheTreeUnderOneTopDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Trips")
	outside := t.TempDir()
	writeTree(t, outside, map[string]string{"secret.txt": "not yours"})
	writeTree(t, dir, map[string]string{
		"notes.txt":           "hello",
		"Räksmörgås/å ä ö.md": "smörgås",
		"Räksmörgås/deep/x":   "deep",
		"empty/":              "",
		"Photos/beach.jpg":    "jpeg bytes",
		// Hidden, conflict copies and Skrin's own, at the top and deeper.
		".DS_Store":                      "meta",
		"._notes.txt":                    "apple double",
		".stfolder/":                     "",
		".stversions/notes~20260101.txt": "old",
		".skrin-thumbs/abc.jpg":          "thumb",
		".skrin-trash/1/gone.txt":        "trash",
		"notes.sync-conflict-20261201-120000-ABC.txt": "conflict",
		"Photos/.DS_Store":   "meta",
		"Photos/._beach.jpg": "apple double",
		"Photos/beach.sync-conflict-20261201-120000-ABC.jpg": "conflict",
		"Photos/.stversions/beach.jpg":                       "old",
		"Photos/.skrin-uploads/part":                         "partial",
	})
	// Symlinks at the top and deeper, to a file and to a directory outside.
	for _, link := range []string{"link.txt", "Photos/link.txt"} {
		if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []string{"linkdir", "Photos/linkdir"} {
		if err := os.Symlink(outside, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "Photos", "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}

	modified := time.Date(2024, 6, 1, 12, 30, 45, 0, time.UTC)
	for _, rel := range []string{"notes.txt", "Räksmörgås/å ä ö.md", "empty", "Photos"} {
		if err := os.Chtimes(filepath.Join(dir, rel), modified, modified); err != nil {
			t.Fatal(err)
		}
	}

	r, contents := readZip(t, zipBytes(t, dir, "Trips"))

	want := []string{
		"Trips/",
		"Trips/Photos/",
		"Trips/Photos/beach.jpg",
		"Trips/Räksmörgås/",
		"Trips/Räksmörgås/deep/",
		"Trips/Räksmörgås/deep/x",
		"Trips/Räksmörgås/å ä ö.md",
		"Trips/empty/",
		"Trips/notes.txt",
	}
	got := names(r)
	if !slices.Equal(got, want) {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if contents["Trips/notes.txt"] != "hello" || contents["Trips/Räksmörgås/å ä ö.md"] != "smörgås" ||
		contents["Trips/Photos/beach.jpg"] != "jpeg bytes" {
		t.Fatalf("contents = %q", contents)
	}

	for _, f := range r.File {
		if f.Method != zip.Store {
			t.Errorf("%s: method %d, want stored", f.Name, f.Method)
		}
		if f.NonUTF8 {
			t.Errorf("%s: name not marked UTF-8", f.Name)
		}
		if strings.ContainsAny(f.Name, "åäö") && f.Flags&0x800 == 0 {
			t.Errorf("%s: UTF-8 flag missing", f.Name)
		}
		if strings.Contains(f.Name, "\\") || strings.HasPrefix(f.Name, "/") {
			t.Errorf("%s: name isn't relative with slashes", f.Name)
		}
		if f.Name == "Trips/empty/" && !f.Mode().IsDir() {
			t.Errorf("empty directory isn't marked as one")
		}
	}
	for _, name := range []string{"Trips/notes.txt", "Trips/Räksmörgås/å ä ö.md", "Trips/empty/", "Trips/Photos/"} {
		f := find(r, name)
		if !f.Modified.Equal(modified) {
			t.Errorf("%s modified = %v, want %v", name, f.Modified.UTC(), modified)
		}
	}
}

func find(r *zip.Reader, name string) *zip.File {
	for _, f := range r.File {
		if f.Name == name {
			return f
		}
	}

	return nil
}

func TestZipDirNamesAreNFCAndTopIsSafe(t *testing.T) {
	dir := t.TempDir()
	// A Mac writes "å" as "a" and a combining ring.
	writeTree(t, dir, map[string]string{"Sma\u030aland.txt": "nfd"})

	r, _ := readZip(t, zipBytes(t, dir, "Mum/Dad"))
	if got := names(r); !slices.Equal(got, []string{"Mum-Dad/", "Mum-Dad/Småland.txt"}) {
		t.Fatalf("names = %q", got)
	}
	if ZipName("Mum/Dad") != "Mum-Dad.zip" || ZipName("") != "Download.zip" {
		t.Fatalf("ZipName = %q, %q", ZipName("Mum/Dad"), ZipName(""))
	}
}

func TestZipDirRefusesARootThatIsASymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	if err := ZipDir(context.Background(), io.Discard, link, "x"); err == nil {
		t.Fatal("expected a symlinked directory to be refused")
	}
}

// zipWithHook runs a zipper with a read hook into a buffer.
func zipWithHook(ctx context.Context, w io.Writer, dir string, hook func(string, io.Reader) io.Reader) error {
	z, out := newZipper(ctx, w)
	z.readHook = hook

	return z.write(out, dir, "Top")
}

func TestZipDirNeverFollowsASymlinkSwappedInWhileWriting(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeTree(t, outside, map[string]string{"secret.txt": "not yours"})
	writeTree(t, dir, map[string]string{
		"a.txt":     "first",
		"b/inner":   "inner",
		"c.txt":     "third",
		"d/e/f.txt": "deep",
	})

	var buf bytes.Buffer
	err := zipWithHook(context.Background(), &buf, dir, func(name string, r io.Reader) io.Reader {
		if name == "Top/a.txt" {
			// Listed as a directory and a file, but links by the time they're opened.
			swap(t, filepath.Join(dir, "b"), outside)
			swap(t, filepath.Join(dir, "c.txt"), filepath.Join(outside, "secret.txt"))
			swap(t, filepath.Join(dir, "d", "e"), outside)
		}

		return r
	})
	if err != nil {
		t.Fatal(err)
	}

	r, contents := readZip(t, buf.Bytes())
	for name, body := range contents {
		if body == "not yours" || strings.Contains(name, "secret") {
			t.Fatalf("followed a swapped-in symlink: %q", names(r))
		}
	}
	if got := names(r); !slices.Equal(got, []string{"Top/", "Top/a.txt", "Top/d/"}) {
		t.Fatalf("names = %q", got)
	}
}

func swap(t *testing.T, path, target string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestZipDirLeavesOutAFileThatDisappears(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a.txt": "first", "b.txt": "second", "c/d.txt": "third"})

	var buf bytes.Buffer
	err := zipWithHook(context.Background(), &buf, dir, func(name string, r io.Reader) io.Reader {
		if name == "Top/a.txt" {
			_ = os.Remove(filepath.Join(dir, "b.txt"))
			_ = os.RemoveAll(filepath.Join(dir, "c"))
		}

		return r
	})
	if err != nil {
		t.Fatal(err)
	}

	r, _ := readZip(t, buf.Bytes())
	if got := names(r); !slices.Equal(got, []string{"Top/", "Top/a.txt"}) {
		t.Fatalf("names = %q", got)
	}
}

type failingReader struct {
	r     io.Reader
	after int
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, syscall.EIO
	}
	n, err := f.r.Read(p[:min(len(p), f.after)])
	f.after -= n

	return n, err
}

func TestZipDirStopsWithoutFinishingOnAReadError(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a.txt": "first", "b.txt": strings.Repeat("b", 1000), "c.txt": "third"})

	var buf bytes.Buffer
	err := zipWithHook(context.Background(), &buf, dir, func(name string, r io.Reader) io.Reader {
		if name == "Top/b.txt" {
			return &failingReader{r: r, after: 10}
		}

		return r
	})

	var readErr *ZipReadError
	if !errors.As(err, &readErr) || !errors.Is(err, syscall.EIO) || readErr.Name != "Top/b.txt" {
		t.Fatalf("err = %v, want a read error for Top/b.txt", err)
	}
	if strings.Contains(buf.String(), "third") {
		t.Fatal("kept going after the read error")
	}
	if _, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len())); err == nil {
		t.Fatal("an unfinished ZIP opened as if it were complete")
	}
}

// cancelWriter cancels its context on the first write that reaches it.
type cancelWriter struct {
	cancel  context.CancelFunc
	written int
}

func (w *cancelWriter) Write(p []byte) (int, error) {
	w.cancel()
	w.written += len(p)

	return len(p), nil
}

type countingReader struct {
	r    io.Reader
	read *int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.read += int64(n)

	return n, err
}

func TestZipDirStopsReadingAsSoonAsItIsCancelled(t *testing.T) {
	dir := t.TempDir()
	const size = 256 << 20
	sparse(t, filepath.Join(dir, "big.bin"), size)
	writeTree(t, dir, map[string]string{"later.txt": "never"})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &cancelWriter{cancel: cancel}
	var read int64
	err := zipWithHook(ctx, out, dir, func(_ string, r io.Reader) io.Reader {
		return countingReader{r: r, read: &read}
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	// The first flush to the client cancels; at most a couple of buffers are read after it.
	if read > 4*zipBufferSize {
		t.Fatalf("read %d bytes after cancelling, want at most %d", read, 4*zipBufferSize)
	}
}

func sparse(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// headTail keeps the start and end of what's written to it and counts the
// rest, which for a ZIP of a sparse file is all zeros.
type headTail struct {
	head, tail []byte
	size       int64
	limit      int
}

func (h *headTail) Write(p []byte) (int, error) {
	h.size += int64(len(p))
	if room := h.limit - len(h.head); room > 0 {
		h.head = append(h.head, p[:min(room, len(p))]...)
	}
	h.tail = append(h.tail, p...)
	// Trimming only once the tail is twice the limit keeps copying rare.
	if over := len(h.tail) - h.limit; over > h.limit {
		h.tail = append(h.tail[:0], h.tail[over:]...)
	}

	return len(p), nil
}

// ReadAt answers from the head and tail, and with zeros between them.
func (h *headTail) ReadAt(p []byte, off int64) (int, error) {
	if off >= h.size {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), h.size)
	p = p[:end-off]
	clear(p)
	if head := int64(len(h.head)); off < head {
		copy(p, h.head[off:min(head, end)])
	}
	if tailStart := h.size - int64(len(h.tail)); end > tailStart {
		from := max(off, tailStart)
		copy(p[from-off:], h.tail[from-tailStart:])
	}
	if end == h.size {
		return len(p), io.EOF
	}

	return len(p), nil
}

// zipSparse zips a directory with one sparse file of size bytes and a small
// one after it, and returns the ZIP and how much ZipDir allocated.
func zipSparse(t *testing.T, size int64) (*headTail, uint64) {
	t.Helper()
	dir := t.TempDir()
	sparse(t, filepath.Join(dir, "video.mov"), size)
	writeTree(t, dir, map[string]string{"after.txt": "after"})

	const limit = 1 << 20
	out := &headTail{limit: limit, head: make([]byte, 0, limit), tail: make([]byte, 0, 3*limit)}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := ZipDir(context.Background(), out, dir, "Big"); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	return out, after.TotalAlloc - before.TotalAlloc
}

func TestZipDirHandlesFilesOver4GBInLittleMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("reads 4 GB")
	}
	const size = 4<<30 + 1<<20
	small, smallAlloc := zipSparse(t, 1<<20)
	if _, err := zip.NewReader(small, small.size); err != nil {
		t.Fatalf("open small ZIP: %v", err)
	}
	out, bigAlloc := zipSparse(t, size)

	t.Logf("allocated %d bytes for 4 GB, %d for 1 MB", bigAlloc, smallAlloc)
	// Writing 4 GB allocates about what writing 1 MB does: the buffers, not the file.
	if bigAlloc > smallAlloc+(1<<20) {
		t.Fatalf("allocated %d bytes for 4 GB, %d for 1 MB", bigAlloc, smallAlloc)
	}

	r, err := zip.NewReader(out, out.size)
	if err != nil {
		t.Fatalf("open ZIP: %v", err)
	}
	f := find(r, "Big/video.mov")
	if f == nil || f.UncompressedSize64 != size || f.CompressedSize64 != size {
		t.Fatalf("video.mov = %+v", f)
	}
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	// Reading it to the end checks the CRC and the ZIP64 data descriptor.
	n, err := io.Copy(io.Discard, rc)
	if err != nil || n != size {
		t.Fatalf("read %d bytes, err %v", n, err)
	}
	if find(r, "Big/after.txt") == nil {
		t.Fatalf("names = %q", names(r))
	}
}

func TestZipDirHandlesMoreThan65535Entries(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 66,000 files")
	}
	dir := t.TempDir()
	const count = 66_000
	for i := range count {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%05d.txt", i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}

	data := zipBytes(t, dir, "Many")
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open ZIP: %v", err)
	}
	if len(r.File) != count+1 {
		t.Fatalf("got %d entries, want %d", len(r.File), count+1)
	}
	if last := r.File[len(r.File)-1].Name; last != fmt.Sprintf("Many/%05d.txt", count-1) {
		t.Fatalf("last entry = %q", last)
	}
}

func zipItemsBytes(t *testing.T, root, top string, items ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := ZipItems(context.Background(), &buf, root, top, items); err != nil {
		t.Fatalf("ZipItems: %v", err)
	}

	return buf.Bytes()
}

func TestZipItemsKeepsPathsFromTheirDeepestCommonDirectory(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"Photos/2024/beach.jpg":         "sand",
		"Photos/2024/Summer/boat.jpg":   "boat",
		"Photos/2024/Summer/.DS_Store":  "meta",
		"Photos/2024/Summer/._boat.jpg": "apple double",
		"Photos/2025/beach.jpg":         "snow",
		"Photos/2025/Empty/":            "",
	})

	r, contents := readZip(t, zipItemsBytes(t, root, "Photos", "Photos/2025", "Photos/2024/beach.jpg", "Photos/2024/Summer"))
	want := []string{
		"Photos/",
		"Photos/2024/",
		"Photos/2024/Summer/",
		"Photos/2024/Summer/boat.jpg",
		"Photos/2024/beach.jpg",
		"Photos/2025/",
		"Photos/2025/Empty/",
		"Photos/2025/beach.jpg",
	}
	if got := names(r); !slices.Equal(got, want) {
		t.Fatalf("names = %q, want %q", got, want)
	}
	if contents["Photos/2024/beach.jpg"] != "sand" || contents["Photos/2025/beach.jpg"] != "snow" {
		t.Fatalf("contents = %q", contents)
	}
	if !find(r, "Photos/2024/").Mode().IsDir() {
		t.Fatal("Photos/2024/ is not a directory")
	}

	// A top with a slash is made safe, as in ZipDir.
	r, _ = readZip(t, zipItemsBytes(t, root, "a/b", "Photos/2024/beach.jpg", "Photos/2025/beach.jpg"))
	if got := names(r); !slices.Equal(got, []string{"a-b/", "a-b/2024/", "a-b/2024/beach.jpg", "a-b/2025/", "a-b/2025/beach.jpg"}) {
		t.Fatalf("names = %q", got)
	}
}

func TestCheckZipItemsFindsWhatCantBeAdded(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTree(t, root, map[string]string{
		"a.txt":                   "a",
		"Dir/b.txt":               "b",
		".stversions/old.txt":     "old",
		".skrin-trash/x.txt":      "x",
		"a.sync-conflict-1-2.txt": "conflict",
	})
	writeTree(t, outside, map[string]string{"secret.txt": "not yours"})
	for link, target := range map[string]string{"Away": outside, "Shortcut": filepath.Join(root, "Dir"), "link.txt": filepath.Join(root, "a.txt")} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}

	items := []string{
		"a.txt", "Dir", "Dir/b.txt",
		"gone.txt", "Dir/gone.txt", "Gone/b.txt",
		".stversions/old.txt", ".skrin-trash/x.txt", "a.sync-conflict-1-2.txt",
		"Away", "Away/secret.txt", "Shortcut/b.txt", "link.txt", "pipe", "a.txt/b",
	}
	missing, err := CheckZipItems(root, items)
	if err != nil {
		t.Fatal(err)
	}
	if want := items[3:]; !slices.Equal(missing, want) {
		t.Fatalf("missing = %q, want %q", missing, want)
	}
}

// An item that goes, or whose parent becomes a symlink, after the check is left out.
func TestZipItemsLeavesOutWhatChangedAfterTheCheck(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTree(t, root, map[string]string{
		"keep.txt":      "kept",
		"Gone/x.txt":    "x",
		"Swapped/y.txt": "mine",
	})
	writeTree(t, outside, map[string]string{"y.txt": "not yours"})
	if missing, _ := CheckZipItems(root, []string{"keep.txt", "Gone/x.txt", "Swapped/y.txt"}); len(missing) != 0 {
		t.Fatalf("missing = %q", missing)
	}
	if err := os.RemoveAll(filepath.Join(root, "Gone")); err != nil {
		t.Fatal(err)
	}
	swap(t, filepath.Join(root, "Swapped"), outside)

	r, contents := readZip(t, zipItemsBytes(t, root, "Top", "keep.txt", "Gone/x.txt", "Swapped/y.txt"))
	if got := names(r); !slices.Equal(got, []string{"Top/", "Top/keep.txt"}) {
		t.Fatalf("names = %q", got)
	}
	for _, body := range contents {
		if body == "not yours" {
			t.Fatal("followed a symlink")
		}
	}
}

func TestCommonDir(t *testing.T) {
	for _, c := range []struct {
		paths []string
		want  string
	}{
		{[]string{"a.txt", "b.txt"}, ""},
		{[]string{"x/a.txt", "x/b.txt"}, "x"},
		{[]string{"x/y/a.txt", "x/z/b.txt"}, "x"},
		{[]string{"x/y/a.txt", "x/y/Z"}, "x/y"},
		{[]string{"x/a.txt", "xy/b.txt"}, ""},
		{[]string{"x/y/a.txt", "x"}, ""},
	} {
		if got := commonDir(c.paths); got != c.want {
			t.Errorf("commonDir(%q) = %q, want %q", c.paths, got, c.want)
		}
	}
}
