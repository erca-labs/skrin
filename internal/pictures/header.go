package pictures

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"

	"golang.org/x/image/webp"
)

var errHeader = errors.New("unreadable picture header")

// turn is how a decoded picture must be turned to stand upright: a number of
// quarter turns anticlockwise, then a mirror image left to right.
type turn struct {
	quarters int
	mirror   bool
}

// exifTurns maps the EXIF orientation tag to a turn.
var exifTurns = [9]turn{
	2: {0, true}, 3: {2, false}, 4: {2, true},
	5: {3, true}, 6: {3, false}, 7: {1, true}, 8: {1, false},
}

func exifTurn(orientation int) turn {
	if orientation < 1 || orientation > 8 {
		return turn{}
	}

	return exifTurns[orientation]
}

// size reads a picture's width and height from its header, without decoding it.
func size(kind string, f *os.File) (int, int, error) {
	if kind == "heic" || kind == "avif" {
		return readHEIF(f)
	}

	var cfg image.Config
	var err error
	r := bufio.NewReader(f)
	switch kind {
	case "jpeg":
		cfg, err = jpeg.DecodeConfig(r)
	case "png":
		cfg, err = png.DecodeConfig(r)
	case "gif":
		cfg, err = gif.DecodeConfig(r)
	case "webp":
		cfg, err = webp.DecodeConfig(r)
	default:
		err = errHeader
	}

	return cfg.Width, cfg.Height, err
}

// readHEIF reads the size of a HEIC or AVIF file's primary picture (its
// ispe property) from the meta box, without decoding anything.
func readHEIF(r io.ReaderAt) (int, int, error) {
	meta, err := findBox(r, "meta", 16<<20)
	if err != nil {
		return 0, 0, err
	}
	if len(meta) < 4 {
		return 0, 0, errHeader
	}

	var primary uint32
	var props [][]byte // ipco children, numbered from 1
	assoc := map[uint32][]int{}
	for typ, body := range boxes(meta[4:]) {
		switch typ {
		case "pitm":
			if len(body) >= 6 && body[0] == 0 {
				primary = uint32(binary.BigEndian.Uint16(body[4:]))
			} else if len(body) >= 8 {
				primary = binary.BigEndian.Uint32(body[4:])
			}
		case "iprp":
			for typ, body := range boxes(body) {
				switch typ {
				case "ipco":
					for typ, body := range boxes(body) {
						props = append(props, append([]byte(typ), body...))
					}
				case "ipma":
					readIPMA(body, assoc)
				}
			}
		}
	}

	for _, index := range assoc[primary] {
		if index < 1 || index > len(props) {
			continue
		}
		if p := props[index-1]; string(p[:4]) == "ispe" && len(p) >= 16 {
			w, h := int(binary.BigEndian.Uint32(p[8:])), int(binary.BigEndian.Uint32(p[12:]))
			if w > 0 && h > 0 {
				return w, h, nil
			}
		}
	}

	return 0, 0, errHeader
}

func readIPMA(body []byte, assoc map[uint32][]int) {
	if len(body) < 8 {
		return
	}
	version, flags := body[0], body[3]
	count := binary.BigEndian.Uint32(body[4:])
	p := body[8:]
	for range count {
		var id uint32
		if version < 1 {
			if len(p) < 3 {
				return
			}
			id, p = uint32(binary.BigEndian.Uint16(p)), p[2:]
		} else {
			if len(p) < 5 {
				return
			}
			id, p = binary.BigEndian.Uint32(p), p[4:]
		}
		n := int(p[0])
		p = p[1:]
		for range n {
			if flags&1 != 0 {
				if len(p) < 2 {
					return
				}
				assoc[id] = append(assoc[id], int(binary.BigEndian.Uint16(p)&0x7fff))
				p = p[2:]
			} else {
				if len(p) < 1 {
					return
				}
				assoc[id] = append(assoc[id], int(p[0]&0x7f))
				p = p[1:]
			}
		}
	}
}

// findBox returns the body of the first top-level box of the given type,
// skipping the others without reading them.
func findBox(r io.ReaderAt, want string, limit int64) ([]byte, error) {
	var off int64
	head := make([]byte, 16)
	for range 64 {
		if _, err := r.ReadAt(head[:8], off); err != nil {
			return nil, errHeader
		}
		size := int64(binary.BigEndian.Uint32(head))
		typ := string(head[4:8])
		hdr := int64(8)
		if size == 1 {
			if _, err := r.ReadAt(head[8:16], off+8); err != nil {
				return nil, errHeader
			}
			size = int64(binary.BigEndian.Uint64(head[8:]))
			hdr = 16
		}
		if size == 0 && typ != want {
			return nil, errHeader
		}
		if typ == want {
			if size == 0 || size-hdr > limit {
				size = hdr + limit
			}
			if size < hdr {
				return nil, errHeader
			}
			body := make([]byte, size-hdr)
			n, err := r.ReadAt(body, off+hdr)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, errHeader
			}

			return body[:n], nil
		}
		if size < hdr {
			return nil, errHeader
		}
		off += size
	}

	return nil, errHeader
}

// boxes walks the boxes in b, yielding each one's type and body.
func boxes(b []byte) func(yield func(string, []byte) bool) {
	return func(yield func(string, []byte) bool) {
		for len(b) >= 8 {
			size := uint64(binary.BigEndian.Uint32(b))
			typ := string(b[4:8])
			hdr := uint64(8)
			if size == 1 {
				if len(b) < 16 {
					return
				}
				size, hdr = binary.BigEndian.Uint64(b[8:]), 16
			} else if size == 0 {
				size = uint64(len(b))
			}
			if size < hdr || size > uint64(len(b)) {
				return
			}
			if !yield(typ, b[hdr:size]) {
				return
			}
			b = b[size:]
		}
	}
}

// jpegMeta reads the EXIF orientation and the ICC profile from a JPEG's
// segments before its picture data.
func jpegMeta(r io.Reader) (turn, []byte) {
	br := bufio.NewReader(r)
	var t turn
	var chunks [][]byte
	if soi, err := br.Peek(2); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return t, nil
	}
	_, _ = br.Discard(2)
	for range 256 {
		var m [4]byte
		if _, err := io.ReadFull(br, m[:2]); err != nil || m[0] != 0xFF {
			break
		}
		marker := m[1]
		if marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) || marker == 0x01 || marker == 0xFF {
			continue
		}
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		if _, err := io.ReadFull(br, m[2:4]); err != nil {
			break
		}
		n := int(binary.BigEndian.Uint16(m[2:])) - 2
		if n < 0 {
			break
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(br, seg); err != nil {
			break
		}
		switch {
		case marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")):
			t = exifTurn(exifOrientation(seg[6:]))
		case marker == 0xE2 && bytes.HasPrefix(seg, []byte("ICC_PROFILE\x00")) && len(seg) > 14:
			seq := int(seg[12])
			for len(chunks) < seq {
				chunks = append(chunks, nil)
			}
			if seq > 0 {
				chunks[seq-1] = seg[14:]
			}
		}
	}

	return t, bytes.Join(chunks, nil)
}

// webpMeta reads the EXIF orientation and the ICC profile from a WebP's chunks.
func webpMeta(r io.ReaderAt) (turn, []byte) {
	var t turn
	var icc []byte
	head := make([]byte, 12)
	if _, err := r.ReadAt(head, 0); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WEBP" {
		return t, nil
	}
	off := int64(12)
	for range 64 {
		if _, err := r.ReadAt(head[:8], off); err != nil {
			break
		}
		typ := string(head[:4])
		n := int64(binary.LittleEndian.Uint32(head[4:]))
		if typ == "EXIF" || typ == "ICCP" {
			if n > 4<<20 {
				break
			}
			body := make([]byte, n)
			if _, err := r.ReadAt(body, off+8); err != nil {
				break
			}
			if typ == "ICCP" {
				icc = body
			} else {
				body = bytes.TrimPrefix(body, []byte("Exif\x00\x00"))
				t = exifTurn(exifOrientation(body))
			}
		}
		off += 8 + n + n%2
	}

	return t, icc
}

// exifOrientation reads the orientation tag (0x0112) from a TIFF header and IFD0.
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0
	}
	count := int(order.Uint16(tiff[ifd:]))
	for i := range count {
		e := ifd + 2 + i*12
		if e+12 > len(tiff) {
			return 0
		}
		if order.Uint16(tiff[e:]) == 0x0112 {
			return int(order.Uint16(tiff[e+8:]))
		}
	}

	return 0
}
