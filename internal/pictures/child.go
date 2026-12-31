package pictures

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/gen2brain/h265/heic"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// childArg is the hidden first argument that makes Skrin's binary a decoder:
// it reads one picture, writes JPEGs, and exits, without booting the framework.
const childArg = "__skrin-picture"

// Exit codes of the child.
const (
	exitUnreadable = 3 // the picture can't be read or is too big: remember it
	exitFailed     = 4 // something else went wrong, such as a full disk
)

// The child runs from init, before main, so every binary and test binary that
// links this package can serve as its own decoder.
func init() {
	if len(os.Args) > 1 && os.Args[1] == childArg {
		os.Exit(runChild(os.Args[2:]))
	}
}

// runChild takes: kind, source, avifdec (may be empty), then pairs of longest
// side and output path.
func runChild(args []string) int {
	if len(args) < 5 || len(args)%2 == 0 {
		return exitFailed
	}
	img, t, icc, err := decode(args[0], args[1], args[2], filepath.Dir(args[4]))
	if err != nil {
		return exitUnreadable
	}
	for i := 3; i+1 < len(args); i += 2 {
		side, err := strconv.Atoi(args[i])
		if err != nil || side <= 0 {
			return exitFailed
		}
		if err := writeJPEG(args[i+1], render(img, side, t), icc); err != nil {
			return exitFailed
		}
	}

	return 0
}

// decode reads a whole picture with the turn that makes it upright and, for
// JPEG, WebP and HEIC, its ICC profile. Nothing else of its metadata is kept.
func decode(kind, src, avifdec, tmpDir string) (image.Image, turn, []byte, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, turn{}, nil, err
	}
	defer func() { _ = f.Close() }()

	w, h, err := size(kind, f)
	if err != nil {
		return nil, turn{}, nil, err
	}
	if int64(w)*int64(h) > MaxPixels {
		return nil, turn{}, nil, errTooBig
	}
	limitMemory(memoryFor(int64(w) * int64(h)))
	if _, err := f.Seek(0, 0); err != nil {
		return nil, turn{}, nil, err
	}

	var img image.Image
	var t turn
	var icc []byte
	switch kind {
	case "jpeg":
		t, icc = jpegMeta(f)
		if _, err := f.Seek(0, 0); err != nil {
			return nil, turn{}, nil, err
		}
		img, err = jpeg.Decode(bufio.NewReader(f))
	case "png":
		img, err = png.Decode(bufio.NewReader(f))
	case "gif":
		img, err = gif.Decode(bufio.NewReader(f))
	case "webp":
		t, icc = webpMeta(f)
		img, err = webp.Decode(bufio.NewReader(f))
	case "heic":
		// The container's rotation is applied here. Its EXIF often repeats
		// it, so EXIF is never read for HEIC.
		var ci heic.ColorInfo
		img, ci, err = heic.DecodeColor(bufio.NewReader(f), heic.Options{AutoRotate: true, FrameSizeLimit: MaxPixels})
		icc = ci.ICCP
	case "avif":
		img, err = decodeAVIF(avifdec, src, tmpDir)
	default:
		err = errors.New("unknown kind")
	}
	if err != nil {
		return nil, turn{}, nil, err
	}

	return img, t, icc, nil
}

// decodeAVIF runs avifdec, which writes the picture upright: it applies the
// container's rotation and mirroring (irot, imir) to PNG output.
func decodeAVIF(avifdec, src, tmpDir string) (image.Image, error) {
	if avifdec == "" {
		return nil, errors.New("avifdec is missing")
	}
	out := filepath.Join(tmpDir, fmt.Sprintf(".tmp-avif-%d.png", os.Getpid()))
	defer func() { _ = os.Remove(out) }()
	cmd := exec.Command(avifdec,
		"-j", "2", "-d", "8", "--png-compress", "0", "--ignore-icc",
		"--size-limit", strconv.Itoa(MaxPixels), "--dimension-limit", "32768",
		"--", src, out)
	cmd.Env = []string{}
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	return png.Decode(bufio.NewReader(f))
}

// render fits img within side × side on white and turns it upright.
func render(img image.Image, side int, t turn) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > side || h > side {
		if w >= h {
			w, h = side, max(1, h*side/w)
		} else {
			w, h = max(1, w*side/h), side
		}
	}
	// Halve while more than twice too big, then scale the rest of the way:
	// fast, and every step averages all pixels, so fine detail doesn't shimmer.
	next := func(r image.Rectangle) image.Rectangle {
		if r.Dx() > 2*w {
			return image.Rect(0, 0, (r.Dx()+1)/2, (r.Dy()+1)/2)
		}

		return image.Rect(0, 0, w, h)
	}
	dst := image.NewRGBA(next(b))
	// Transparent parts end up white, not black.
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	if dst.Rect.Size() == b.Size() {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	}
	for dst.Rect.Dx() != w || dst.Rect.Dy() != h {
		smaller := image.NewRGBA(next(dst.Rect))
		xdraw.ApproxBiLinear.Scale(smaller, smaller.Bounds(), dst, dst.Rect, xdraw.Src, nil)
		dst = smaller
	}

	return turned(dst, t)
}

// turned returns src turned anticlockwise by quarter turns, then mirrored.
func turned(src *image.RGBA, t turn) *image.RGBA {
	if t == (turn{}) {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if t.quarters%2 == 1 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch t.quarters {
			case 1:
				dx, dy = y, w-1-x
			case 2:
				dx, dy = w-1-x, h-1-y
			case 3:
				dx, dy = h-1-y, x
			default:
				dx, dy = x, y
			}
			if t.mirror {
				dx = dw - 1 - dx
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):][:4], src.Pix[src.PixOffset(x, y):][:4])
		}
	}

	return dst
}

// writeJPEG writes img to path with the ICC profile, when there is one, as
// APP2 segments right after the start of the image.
func writeJPEG(path string, img image.Image, icc []byte) error {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return err
	}
	out := buf.Bytes()
	const chunk = 65535 - 2 - 14
	if n := (len(icc) + chunk - 1) / chunk; n > 0 && n < 256 {
		var seg bytes.Buffer
		seg.Write(out[:2])
		for i := range n {
			part := icc[i*chunk : min(len(icc), (i+1)*chunk)]
			size := 2 + 14 + len(part)
			seg.Write([]byte{0xFF, 0xE2, byte(size >> 8), byte(size)})
			seg.WriteString("ICC_PROFILE\x00")
			seg.Write([]byte{byte(i + 1), byte(n)})
			seg.Write(part)
		}
		seg.Write(out[2:])
		out = seg.Bytes()
	}

	return os.WriteFile(path, out, 0o600)
}
