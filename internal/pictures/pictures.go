// Package pictures makes small upright JPEGs of photos: thumbnails for the
// grid, and previews of HEIC photos that browsers can't show themselves.
//
// Every picture is decoded in a short-lived child process, so a file that
// crashes or hangs a decoder never takes the server down with it. At most two
// decodes run at once, a very big picture runs alone, and a picture over
// 100 megapixels is refused from its header. Results and failures are cached
// in one directory, keyed by the source's path, size and time.
package pictures

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
)

const (
	// ThumbSide and PreviewSide are the longest sides of what is made.
	ThumbSide   = 320
	PreviewSide = 2048
	// MaxPixels is the largest picture read; one over BigPixels runs alone.
	MaxPixels = 100_000_000
	BigPixels = 30_000_000

	// The most memory a decoder may use, enforced by the kernel. Two small
	// ones, or a big one alone, fit beside the server in 1 GB. A picture that
	// needs more counts as unreadable.
	smallMemory = 350 << 20
	bigMemory   = 700 << 20

	childTimeout = 20 * time.Second
	// A picture that timed out isn't tried again for a while.
	timeoutMemory = 15 * time.Minute
)

var (
	// ErrUnsupported means this server can't make pictures of this kind of file.
	ErrUnsupported = errors.New("pictures: unsupported format")
	// ErrUnreadable means the picture can't be read, or is too big to read.
	ErrUnreadable = errors.New("pictures: unreadable picture")

	errTooBig = errors.New("pictures: too many pixels")
)

// Kind is the decoder a file name needs, or "" when it isn't a picture this
// package reads.
func Kind(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".gif":
		return "gif"
	case ".webp":
		return "webp"
	case ".heic", ".heif":
		return "heic"
	case ".avif":
		return "avif"
	}

	return ""
}

// NeedsPreview reports whether a picture must be converted to be shown in a
// browser, rather than served as it is.
func NeedsPreview(name string) bool {
	return Kind(name) == "heic"
}

// ShowOriginal reports whether a browser may be given the original file in
// place of a thumbnail that couldn't be made: for kinds browsers show, when
// this server can't read them at all, or when the file is small.
func ShowOriginal(err error, name string, size int64) bool {
	if Kind(name) == "" || NeedsPreview(name) {
		return false
	}

	return errors.Is(err, ErrUnsupported) || (errors.Is(err, ErrUnreadable) && size <= 1<<20)
}

// memoryFor is the most memory the decoder of a picture may use.
func memoryFor(pixels int64) uint64 {
	if pixels > BigPixels {
		return bigMemory
	}

	return smallMemory
}

// Options are for tests: the zero value runs this binary as the child and
// finds avifdec on PATH.
type Options struct {
	// Command starts the child; the arguments follow it.
	Command []string
	// AVIFDec is the path to avifdec; "-" means there is none.
	AVIFDec string
	Timeout time.Duration
}

// Maker makes and caches pictures in one directory.
type Maker struct {
	dir     string
	command []string
	avifdec string
	timeout time.Duration
	slots   *semaphore.Weighted

	mu       sync.Mutex
	flights  map[string]*flight
	timedOut map[string]time.Time
}

type flight struct {
	done    chan struct{}
	path    string
	err     error
	waiters int
	cancel  context.CancelFunc
}

// New returns a Maker that caches in dir.
func New(dir string, opts Options) *Maker {
	m := &Maker{
		dir:      dir,
		command:  opts.Command,
		avifdec:  opts.AVIFDec,
		timeout:  opts.Timeout,
		slots:    semaphore.NewWeighted(2),
		flights:  map[string]*flight{},
		timedOut: map[string]time.Time{},
	}
	if m.command == nil {
		if self, err := os.Executable(); err == nil {
			m.command = []string{self, childArg}
		}
	}
	switch m.avifdec {
	case "":
		m.avifdec, _ = exec.LookPath("avifdec")
	case "-":
		m.avifdec = ""
	}
	if m.timeout == 0 {
		m.timeout = childTimeout
	}

	return m
}

// Thumbnail returns the path of an upright JPEG of src, at most 320 px.
func (m *Maker) Thumbnail(ctx context.Context, src string) (string, error) {
	return m.get(ctx, src, ThumbSide)
}

// Preview returns the path of an upright JPEG of src, at most 2048 px.
func (m *Maker) Preview(ctx context.Context, src string) (string, error) {
	return m.get(ctx, src, PreviewSide)
}

func (m *Maker) get(ctx context.Context, src string, side int) (string, error) {
	kind := Kind(src)
	if kind == "" || len(m.command) == 0 || (kind == "avif" && m.avifdec == "") {
		return "", ErrUnsupported
	}
	info, err := os.Lstat(src)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fs.ErrNotExist
	}
	key := Key(src, info)
	out := m.file(key, side)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if m.failed(key) {
		return "", ErrUnreadable
	}

	return m.do(ctx, out, func(ctx context.Context) (string, error) {
		if _, err := os.Stat(out); err == nil {
			return out, nil
		}

		return m.make(ctx, kind, src, key, side, out)
	})
}

// failed reports whether the picture under key couldn't be read before.
func (m *Maker) failed(key string) bool {
	if _, err := os.Stat(m.badFile(key)); err == nil {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	until, ok := m.timedOut[key]
	if ok && time.Now().After(until) {
		delete(m.timedOut, key)

		return false
	}

	return ok
}

// do runs work once for everyone asking for the same file at the same time.
// It's cancelled when the last of them stops waiting.
func (m *Maker) do(ctx context.Context, id string, work func(context.Context) (string, error)) (string, error) {
	m.mu.Lock()
	f := m.flights[id]
	if f == nil {
		fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		f = &flight{done: make(chan struct{}), cancel: cancel}
		m.flights[id] = f
		go func() {
			f.path, f.err = work(fctx)
			cancel()
			m.mu.Lock()
			if m.flights[id] == f {
				delete(m.flights, id)
			}
			m.mu.Unlock()
			close(f.done)
		}()
	}
	f.waiters++
	m.mu.Unlock()

	select {
	case <-f.done:
		return f.path, f.err
	case <-ctx.Done():
		m.mu.Lock()
		f.waiters--
		if f.waiters == 0 {
			f.cancel()
			if m.flights[id] == f {
				delete(m.flights, id)
			}
		}
		m.mu.Unlock()

		return "", ctx.Err()
	}
}

func (m *Maker) make(ctx context.Context, kind, src, key string, side int, out string) (string, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", err
	}
	w, h, err := size(kind, f)
	_ = f.Close()
	pixels := int64(w) * int64(h)
	if err != nil || pixels > MaxPixels {
		return "", m.remember(key)
	}
	weight := int64(1)
	if pixels > BigPixels {
		weight = 2
	}
	if err := m.slots.Acquire(ctx, weight); err != nil {
		return "", err
	}
	defer m.slots.Release(weight)

	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(m.dir, ".tmp-*.jpg")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()

	runCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	args := append(append([]string{}, m.command[1:]...), kind, src, m.avifdec, strconv.Itoa(side), tmpPath)
	cmd := exec.CommandContext(runCtx, m.command[0], args...)
	cmd.Env = []string{}
	cmd.Dir = m.dir
	cmd.WaitDelay = time.Second
	ownGroup(cmd)
	err = cmd.Run()

	var exit *exec.ExitError
	switch {
	case err == nil:
		if err := os.Rename(tmpPath, out); err != nil {
			return "", err
		}

		return out, nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case runCtx.Err() != nil, errors.As(err, &exit) && exit.ExitCode() < 0:
		// Timed out, or killed by someone else: try again later.
		m.mu.Lock()
		m.timedOut[key] = time.Now().Add(timeoutMemory)
		m.mu.Unlock()

		return "", ErrUnreadable
	case errors.As(err, &exit) && exit.ExitCode() != exitFailed:
		// It said it can't read the picture, or crashed on it.
		return "", m.remember(key)
	}

	return "", err
}

// remember notes that the picture under key can't be read, until it changes.
func (m *Maker) remember(key string) error {
	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(m.badFile(key), nil, 0o600); err != nil {
		return err
	}

	return ErrUnreadable
}
