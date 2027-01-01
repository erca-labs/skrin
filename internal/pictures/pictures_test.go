package pictures

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gen2brain/h265/heic"
)

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

// pattern is 40 × 20: red on the left, blue on the right.
func pattern() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := blue
			if x < 20 {
				c = red
			}
			img.Set(x, y, c)
		}
	}

	return img
}

func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}

	return p
}

func encoded(t *testing.T, kind string, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	var err error
	switch kind {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95})
	case "gif":
		err = gif.Encode(&buf, img, nil)
	case "heic":
		err = heic.Encode(&buf, img, heic.EncodeOptions{Quality: 90, Exif: tiffWithOrientation(6)})
	}
	if err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

// tiffWithOrientation is EXIF with an orientation and a made-up location.
func tiffWithOrientation(o uint16) []byte {
	b := []byte("MM\x00\x2a\x00\x00\x00\x08")
	b = binary.BigEndian.AppendUint16(b, 2)
	b = append(b, 0x01, 0x12, 0x00, 0x03, 0, 0, 0, 1)
	b = binary.BigEndian.AppendUint16(b, o)
	b = append(b, 0, 0)
	b = append(b, 0x01, 0x0e, 0x00, 0x02, 0, 0, 0, 12, 0, 0, 0, 26) // ImageDescription
	b = append(b, 0, 0, 0, 0)
	b = append(b, "GPS 59.3293\x00"...)

	return b
}

// jpegWith puts EXIF and an ICC profile in a JPEG.
func jpegWith(t *testing.T, img image.Image, exif, icc []byte) []byte {
	t.Helper()
	plain := encoded(t, "jpeg", img)
	seg := func(marker byte, body []byte) []byte {
		n := len(body) + 2

		return append([]byte{0xFF, marker, byte(n >> 8), byte(n)}, body...)
	}
	out := append([]byte{}, plain[:2]...)
	out = append(out, seg(0xE1, append([]byte("Exif\x00\x00"), exif...))...)
	out = append(out, seg(0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), icc...))...)

	return append(out, plain[2:]...)
}

// webpWith wraps a simple WebP in an extended one with an EXIF chunk.
func webpWith(t *testing.T, exif []byte) []byte {
	t.Helper()
	simple, err := os.ReadFile("testdata/pattern.webp")
	if err != nil {
		t.Fatal(err)
	}
	chunk := func(typ string, body []byte) []byte {
		b := append([]byte(typ), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
		b = append(b, body...)
		if len(body)%2 == 1 {
			b = append(b, 0)
		}

		return b
	}
	vp8x := []byte{0x08, 0, 0, 0, 39, 0, 0, 19, 0, 0} // has EXIF; 40 × 20
	body := append([]byte("WEBP"), chunk("VP8X", vp8x)...)
	body = append(body, simple[12:]...)
	body = append(body, chunk("EXIF", exif)...)

	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

func decodeJPEG(t *testing.T, path string) image.Image {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	return img
}

// near reports whether c is close to want, allowing for JPEG.
func near(c color.Color, want color.RGBA) bool {
	r, g, b, _ := c.RGBA()
	d := func(a uint32, b uint8) bool { return int(a>>8)-int(b) < 60 && int(b)-int(a>>8) < 60 }

	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

// assertSides checks the picture's size and the colours at the middle of
// its first and last quarter, along its longest side.
func assertSides(t *testing.T, img image.Image, w, h int, first, last color.RGBA) {
	t.Helper()
	b := img.Bounds()
	if b.Dx() != w || b.Dy() != h {
		t.Fatalf("size = %dx%d, want %dx%d", b.Dx(), b.Dy(), w, h)
	}
	var a, z color.Color
	if w >= h {
		a, z = img.At(w/4, h/2), img.At(3*w/4, h/2)
	} else {
		a, z = img.At(w/2, h/4), img.At(w/2, 3*h/4)
	}
	if !near(a, first) || !near(z, last) {
		t.Fatalf("colours = %v … %v, want %v … %v", a, z, first, last)
	}
}

func newMaker(t *testing.T, opts Options) (*Maker, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ".skrin-thumbs")
	if opts.AVIFDec == "" {
		opts.AVIFDec = "-"
		if p, err := exec.LookPath("avifdec"); err == nil {
			opts.AVIFDec = p
		}
	}

	return New(dir, opts), dir
}

func TestThumbnailsOfEveryKindAreUpright(t *testing.T) {
	m, _ := newMaker(t, Options{})
	src := t.TempDir()
	img := pattern()

	cases := []struct {
		name        string
		data        []byte
		w, h        int
		first, last color.RGBA
	}{
		{"plain.png", encoded(t, "png", img), 40, 20, red, blue},
		{"plain.gif", encoded(t, "gif", img), 40, 20, red, blue},
		{"plain.jpg", encoded(t, "jpeg", img), 40, 20, red, blue},
		// Turned a quarter clockwise, the left side ends up on top.
		{"turned.jpeg", jpegWith(t, img, tiffWithOrientation(6), nil), 20, 40, red, blue},
		{"mirrored.jpg", jpegWith(t, img, tiffWithOrientation(2), nil), 40, 20, blue, red},
		{"turned.webp", webpWith(t, tiffWithOrientation(8)), 20, 40, blue, red},
		{"plain.webp", mustRead(t, "testdata/pattern.webp"), 40, 20, red, blue},
		// HEIC's EXIF repeats the container's turn, so it's never applied.
		{"photo.HEIC", encoded(t, "heic", img), 40, 20, red, blue},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := m.Thumbnail(t.Context(), write(t, src, c.name, c.data))
			if err != nil {
				t.Fatal(err)
			}
			assertSides(t, decodeJPEG(t, out), c.w, c.h, c.first, c.last)
		})
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestAVIFIsUpright(t *testing.T) {
	m, _ := newMaker(t, Options{})
	if m.avifdec == "" {
		t.Skip("avifdec is not installed")
	}
	for name, want := range map[string][2]color.RGBA{
		"pattern.avif":  {red, blue},
		"turned.avif":   {blue, red}, // irot: a quarter anticlockwise, the right side on top
		"mirrored.avif": {blue, red}, // imir: left and right swapped
	} {
		out, err := m.Thumbnail(t.Context(), write(t, t.TempDir(), name, mustRead(t, "testdata/"+name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w, h := 40, 20
		if name == "turned.avif" {
			w, h = 20, 40
		}
		assertSides(t, decodeJPEG(t, out), w, h, want[0], want[1])
	}
}

func TestTheContainerSizeIsRead(t *testing.T) {
	for _, name := range []string{"pattern.avif", "turned.avif", "mirrored.avif"} {
		f, err := os.Open("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		w, h, err := readHEIF(f)
		_ = f.Close()
		if err != nil || w != 40 || h != 20 {
			t.Errorf("%s: %dx%d, %v; want 40x20", name, w, h, err)
		}
	}
}

func TestWithoutAVIFDecAVIFIsUnsupported(t *testing.T) {
	m, _ := newMaker(t, Options{AVIFDec: "-"})
	src := write(t, t.TempDir(), "p.avif", mustRead(t, "testdata/pattern.avif"))
	if _, err := m.Thumbnail(t.Context(), src); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
	if !ShowOriginal(ErrUnsupported, src, 1<<30) {
		t.Fatal("an AVIF this server can't read isn't shown as it is")
	}
}

func TestPreviewsKeepTheColourProfileAndNothingElse(t *testing.T) {
	m, _ := newMaker(t, Options{})
	icc := []byte("Display P3 profile, pretend")
	big := image.NewNRGBA(image.Rect(0, 0, 3000, 1500))
	src := write(t, t.TempDir(), "big.jpg", jpegWith(t, big, tiffWithOrientation(1), icc))

	out, err := m.Preview(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	data := mustRead(t, out)
	if !bytes.Contains(data, append([]byte("ICC_PROFILE\x00\x01\x01"), icc...)) {
		t.Error("the colour profile is gone")
	}
	for _, leak := range []string{"Exif", "GPS", "59.3293"} {
		if bytes.Contains(data, []byte(leak)) {
			t.Errorf("the preview contains %q", leak)
		}
	}
	if b := decodeJPEG(t, out).Bounds(); b.Dx() != PreviewSide || b.Dy() != PreviewSide/2 {
		t.Errorf("preview is %v", b)
	}

	// HEIC's own EXIF doesn't come along either.
	heicOut, err := m.Thumbnail(t.Context(), write(t, t.TempDir(), "p.heic", encoded(t, "heic", pattern())))
	if err != nil {
		t.Fatal(err)
	}
	if data := mustRead(t, heicOut); bytes.Contains(data, []byte("Exif")) || bytes.Contains(data, []byte("GPS")) {
		t.Error("the HEIC thumbnail contains EXIF")
	}
}

func TestTransparentPicturesAreOnWhite(t *testing.T) {
	m, _ := newMaker(t, Options{})
	out, err := m.Thumbnail(t.Context(), write(t, t.TempDir(), "clear.png", encoded(t, "png", image.NewNRGBA(image.Rect(0, 0, 10, 10)))))
	if err != nil {
		t.Fatal(err)
	}
	if c := decodeJPEG(t, out).At(5, 5); !near(c, color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("colour = %v, want white", c)
	}
}

// fake is a child that records its runs in dir and then runs script.
func fake(dir, script string) []string {
	return []string{"/bin/sh", "-c", `echo run >> '` + dir + `/runs'; ` + script, "sh"}
}

func runs(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "runs"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}

	return strings.Count(string(data), "run")
}

// hugePNG has a header that says w × h and a 1 × 1 picture after it.
func hugePNG(t *testing.T, w, h uint32) []byte {
	t.Helper()
	data := encoded(t, "png", image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(data[16:], w)
	binary.BigEndian.PutUint32(data[20:], h)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))

	return data
}

func TestTooManyPixelsAreRefusedBeforeDecoding(t *testing.T) {
	log := t.TempDir()
	m, dir := newMaker(t, Options{Command: fake(log, "exit 0")})

	// A HEIC whose container says it's 20000 × 20000.
	heicData := encoded(t, "heic", pattern())
	i := bytes.Index(heicData, []byte("ispe"))
	binary.BigEndian.PutUint32(heicData[i+8:], 20000)
	binary.BigEndian.PutUint32(heicData[i+12:], 20000)

	for _, src := range []string{
		write(t, t.TempDir(), "huge.png", hugePNG(t, 20000, 20000)),
		write(t, t.TempDir(), "huge.heic", heicData),
	} {
		if _, err := m.Thumbnail(t.Context(), src); !errors.Is(err, ErrUnreadable) {
			t.Fatalf("err = %v, want ErrUnreadable", err)
		}
		info, _ := os.Stat(src)
		if _, err := os.Stat(filepath.Join(dir, Key(src, info)+".bad")); err != nil {
			t.Fatalf("the refusal isn't remembered: %v", err)
		}
	}
	if n := runs(t, log); n != 0 {
		t.Fatalf("the decoder ran %d times", n)
	}

	// The child refuses on its own too.
	src := write(t, t.TempDir(), "huge.png", hugePNG(t, 20000, 20000))
	if _, _, _, err := decode("png", src, "", t.TempDir()); !errors.Is(err, errTooBig) {
		t.Fatalf("decode = %v, want errTooBig", err)
	}
}

func TestADecoderCannotUseMoreMemoryThanItsLimit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux limits a decoder's memory")
	}
	// 90 MP at 16 bits a channel needs 720 MB, more than any decoder gets.
	data := hugePNG(t, 10000, 9000)
	data[24] = 16
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	dir := t.TempDir()
	src := write(t, dir, "deep.png", data)

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(self, childArg, "png", src, "", "320", filepath.Join(dir, "out.jpg")).CombinedOutput()
	// Under RLIMIT_DATA, Go 1.27's greenteagc can SIGSEGV in spanQueue.tryDrain instead of printing an OOM error.
	oom := bytes.Contains(out, []byte("out of memory")) ||
		bytes.Contains(out, []byte("cannot allocate memory")) ||
		(bytes.Contains(out, []byte("SIGSEGV: segmentation violation")) && bytes.Contains(out, []byte("mgcmark_greenteagc.go")))
	if err == nil || !oom {
		t.Fatalf("the decoder wasn't stopped: %v\n%.500s", err, out)
	}
}

func TestACrashIsRememberedUntilTheFileChanges(t *testing.T) {
	log := t.TempDir()
	m, _ := newMaker(t, Options{Command: fake(log, "exit 2")})
	src := write(t, t.TempDir(), "bad.jpg", encoded(t, "jpeg", pattern()))

	for range 3 {
		if _, err := m.Thumbnail(t.Context(), src); !errors.Is(err, ErrUnreadable) {
			t.Fatalf("err = %v, want ErrUnreadable", err)
		}
	}
	if n := runs(t, log); n != 1 {
		t.Fatalf("the decoder ran %d times, want once", n)
	}
	if _, err := m.Preview(t.Context(), src); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("preview err = %v, want ErrUnreadable", err)
	}

	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(src, later, later); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Thumbnail(t.Context(), src)
	if n := runs(t, log); n != 2 {
		t.Fatalf("a changed file wasn't tried again: %d runs", n)
	}
}

func TestThePanickingDecoderDoesNotTakeTheServerDown(t *testing.T) {
	m, _ := newMaker(t, Options{})
	// Not a JPEG at all: the real child says it can't read it.
	src := write(t, t.TempDir(), "junk.jpg", []byte("\xff\xd8\xff\xe0 this is not a picture"))
	if _, err := m.Thumbnail(t.Context(), src); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want ErrUnreadable", err)
	}
	if !ShowOriginal(ErrUnreadable, src, 30) || ShowOriginal(ErrUnreadable, src, 2<<20) {
		t.Fatal("only a small original is shown in place of its thumbnail")
	}
	if ShowOriginal(ErrUnreadable, "photo.heic", 30) {
		t.Fatal("a HEIC is never shown as it is")
	}
}

func TestAHangingDecoderIsKilledAndTriedAgainLater(t *testing.T) {
	log := t.TempDir()
	pidFile := filepath.Join(log, "pid")
	m, dir := newMaker(t, Options{
		Command: fake(log, `sleep 30 & echo $! > '`+pidFile+`'; wait`),
		Timeout: 300 * time.Millisecond,
	})
	src := write(t, t.TempDir(), "slow.jpg", encoded(t, "jpeg", pattern()))

	start := time.Now()
	if _, err := m.Thumbnail(t.Context(), src); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want ErrUnreadable", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	assertGone(t, pidFile)

	// Not on disk, so a restart tries again; in memory for a while.
	info, _ := os.Stat(src)
	if _, err := os.Stat(filepath.Join(dir, Key(src, info)+".bad")); !os.IsNotExist(err) {
		t.Fatalf("a timeout was remembered on disk: %v", err)
	}
	_, _ = m.Thumbnail(t.Context(), src)
	if n := runs(t, log); n != 1 {
		t.Fatalf("tried again at once: %d runs", n)
	}
	m.mu.Lock()
	m.timedOut[Key(src, info)] = time.Now().Add(-time.Second)
	m.mu.Unlock()
	_, _ = m.Thumbnail(t.Context(), src)
	if n := runs(t, log); n != 2 {
		t.Fatalf("not tried again later: %d runs", n)
	}
}

// assertGone waits for the process in pidFile to be gone.
func assertGone(t *testing.T, pidFile string) {
	t.Helper()
	for range 50 {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 0 {
				if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); os.IsNotExist(err) {
					return
				}
				if stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil && strings.Contains(string(stat), ") Z ") {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat("/proc"); err != nil {
		t.Skip("no /proc to check with")
	}
	t.Fatal("the decoder's own child is still running")
}

func TestACancelledRequestStopsTheDecoderAndIsNotRemembered(t *testing.T) {
	log := t.TempDir()
	pidFile := filepath.Join(log, "pid")
	m, dir := newMaker(t, Options{Command: fake(log, `sleep 30 & echo $! > '`+pidFile+`'; wait`)})
	src := write(t, t.TempDir(), "slow.jpg", encoded(t, "jpeg", pattern()))

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := m.Thumbnail(ctx, src); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the request's own error", err)
	}
	assertGone(t, pidFile)
	info, _ := os.Stat(src)
	if m.failed(Key(src, info)) {
		t.Fatal("a cancelled request was remembered as a failure")
	}
	if _, err := os.Stat(filepath.Join(dir, Key(src, info)+".bad")); !os.IsNotExist(err) {
		t.Fatal("a cancelled request was remembered on disk")
	}
}

// copier is a child that copies a picture to the output, slowly, noting how
// many run at once.
func copier(t *testing.T, log string) []string {
	t.Helper()
	jpg := write(t, log, "out.jpg", encoded(t, "jpeg", pattern()))
	script := `touch '` + log + `'/running.$$; ls '` + log + `' | grep -c running >> '` + log + `/counts'; ` +
		`sleep 0.4; rm '` + log + `'/running.$$; cp '` + jpg + `' "$5"`

	return fake(log, script)
}

func TestAtMostTwoDecodesRunAndABigPictureRunsAlone(t *testing.T) {
	log := t.TempDir()
	m, _ := newMaker(t, Options{Command: copier(t, log)})
	src := t.TempDir()
	var paths []string
	for i := range 5 {
		paths = append(paths, write(t, src, strconv.Itoa(i)+".jpg", encoded(t, "jpeg", pattern())))
	}
	big := write(t, src, "big.png", hugePNG(t, 8000, 8000)) // 64 MP

	var wg sync.WaitGroup
	for _, p := range paths {
		wg.Go(func() {
			if _, err := m.Thumbnail(t.Context(), p); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	counts := strings.Fields(string(mustRead(t, filepath.Join(log, "counts"))))
	most := 0
	for _, c := range counts {
		n, _ := strconv.Atoi(c)
		most = max(most, n)
	}
	if most != 2 {
		t.Fatalf("at most %d ran at once, want 2 (%v)", most, counts)
	}

	// The big one while two small ones run: it waits for both and runs alone.
	_ = os.Remove(filepath.Join(log, "counts"))
	for _, p := range []string{paths[0] + ".jpg", big, paths[1] + ".jpg"} {
		if p != big {
			if err := os.WriteFile(p, encoded(t, "jpeg", pattern()), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		wg.Go(func() {
			if _, err := m.Thumbnail(t.Context(), p); err != nil {
				t.Error(err)
			}
		})
		time.Sleep(50 * time.Millisecond)
	}
	wg.Wait()
	counts = strings.Fields(string(mustRead(t, filepath.Join(log, "counts"))))
	if len(counts) != 3 || counts[1] != "1" {
		t.Fatalf("counts = %v, want the big picture alone in the middle", counts)
	}
}

func TestTheSamePictureAtOnceIsMadeOnce(t *testing.T) {
	log := t.TempDir()
	m, _ := newMaker(t, Options{Command: copier(t, log)})
	src := write(t, t.TempDir(), "same.jpg", encoded(t, "jpeg", pattern()))

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := m.Thumbnail(t.Context(), src); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := runs(t, log); n != 1 {
		t.Fatalf("made %d times, want once", n)
	}
}

func TestAWaitingRequestStopsWaitingWhenCancelled(t *testing.T) {
	log := t.TempDir()
	m, _ := newMaker(t, Options{Command: fake(log, "sleep 2")})
	src := t.TempDir()
	busy, stop := context.WithCancel(t.Context())
	defer stop()
	var wg sync.WaitGroup
	for i := range 2 {
		p := write(t, src, strconv.Itoa(i)+".jpg", encoded(t, "jpeg", pattern()))
		wg.Go(func() { _, _ = m.Thumbnail(busy, p) })
	}
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := m.Thumbnail(ctx, write(t, src, "third.jpg", encoded(t, "jpeg", pattern()))); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Fatalf("waited %v", waited)
	}
	stop()
	wg.Wait()
	if n := runs(t, log); n != 2 {
		t.Fatalf("%d decoders ran, want the two that had a slot", n)
	}
}

func TestPruneDeletesOnlyOldCacheFiles(t *testing.T) {
	m, dir := newMaker(t, Options{})
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	keep, gone := strings.Repeat("a", 64), strings.Repeat("b", 64)
	old := time.Now().Add(-2 * time.Hour)
	files := map[string]time.Time{
		keep + "-320.jpg":                    old,
		gone + "-320.jpg":                    old,
		gone + "-2048.jpg":                   old,
		gone + ".bad":                        old,
		strings.Repeat("c", 64) + "-320.jpg": time.Now(), // just made for a file the walk missed
		strings.Repeat("d", 64) + ".jpg":     old,        // made by the version before
		".tmp-123.jpg":                       old,
		".thumb-456.jpg":                     old,
		".tmp-new.jpg":                       time.Now(),
		"notes.txt":                          old,
		strings.Repeat("e", 63) + ".jpg":     old,
		keep + ".bad":                        old,
		strings.Repeat("f", 64) + ".bad":     old.Add(-8 * 24 * time.Hour), // tried again after a week
	}
	for name, at := range files {
		p := write(t, dir, name, nil)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	left := func() map[string]bool {
		entries, _ := os.ReadDir(dir)
		out := map[string]bool{}
		for _, e := range entries {
			out[e.Name()] = true
		}

		return out
	}

	// A walk that couldn't read everything deletes nothing it didn't find.
	n, err := m.Prune(map[string]bool{keep: true}, false, time.Now().Add(-time.Hour))
	if err != nil || n != 4 {
		t.Fatalf("Prune(incomplete) = %d, %v; want 4", n, err)
	}
	if l := left(); l[strings.Repeat("d", 64)+".jpg"] || l[".tmp-123.jpg"] || l[".thumb-456.jpg"] || !l[gone+"-320.jpg"] {
		t.Fatalf("left = %v", l)
	}

	n, err = m.Prune(map[string]bool{keep: true}, true, time.Now().Add(-time.Hour))
	if err != nil || n != 3 {
		t.Fatalf("Prune(complete) = %d, %v; want 3", n, err)
	}
	want := []string{keep + "-320.jpg", keep + ".bad", strings.Repeat("c", 64) + "-320.jpg", ".tmp-new.jpg", "notes.txt", strings.Repeat("e", 63) + ".jpg"}
	l := left()
	if len(l) != len(want) {
		t.Fatalf("left = %v, want %v", l, want)
	}
	for _, name := range want {
		if !l[name] {
			t.Fatalf("%s is gone", name)
		}
	}
}

func TestForgetDeletesEveryVersion(t *testing.T) {
	m, dir := newMaker(t, Options{})
	src := write(t, t.TempDir(), "p.jpg", encoded(t, "jpeg", pattern()))
	info, _ := os.Stat(src)
	if _, err := m.Thumbnail(t.Context(), src); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Preview(t.Context(), src); err != nil {
		t.Fatal(err)
	}
	write(t, dir, Key(src, info)+".bad", nil)
	write(t, dir, oldKey(src, info)+".jpg", nil)
	write(t, dir, "other.jpg", nil)

	if err := m.Forget(src, info); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "other.jpg" {
		t.Fatalf("left = %v", entries)
	}
}

func TestNamesStartingWithADashAreNotFlags(t *testing.T) {
	m, _ := newMaker(t, Options{})
	dir := t.TempDir()
	src := write(t, dir, "-o.png", encoded(t, "png", pattern()))
	out, err := m.Thumbnail(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	assertSides(t, decodeJPEG(t, out), 40, 20, red, blue)
	if m.avifdec != "" {
		out, err := m.Thumbnail(t.Context(), write(t, dir, "--help.avif", mustRead(t, "testdata/pattern.avif")))
		if err != nil {
			t.Fatal(err)
		}
		assertSides(t, decodeJPEG(t, out), 40, 20, red, blue)
	}
}
