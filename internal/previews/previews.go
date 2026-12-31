// Package previews serves files for looking at in the browser, in a way that
// never lets what's in them run as a web page.
package previews

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"unicode/utf8"

	"go.laravel.com/web"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"app/internal/storage"
)

const (
	// TextLimit is how much of a text file is shown.
	TextLimit = 512 << 10
	// CutHeader is on the response when a text file was longer than that.
	CutHeader = "X-Preview-Cut"
)

var errNotText = errors.New("not a text file")

// Response serves the file at target, an absolute path from Resolve that the
// caller has checked access to. name decides how it's shown: types that aren't
// safe to show are downloaded instead. HEIC needs a picture made from it, which
// is up to the caller.
func Response(target, name string) *web.Response {
	kind, contentType := storage.PreviewType(name)
	var out *web.Response
	switch kind {
	case "":
		out = web.Download(target, name)
	case "text":
		text, cut, err := readText(target)
		if errors.Is(err, errNotText) {
			return web.Abort(http.StatusUnsupportedMediaType)
		}
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		out = web.Text(text)
		out.Header.Set("Content-Type", contentType)
		out.Header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		out.Header.Set("Cache-Control", "private, no-cache")
		if cut {
			out.Header.Set(CutHeader, "true")
		}
	default:
		out = web.File(target)
		// Always set. Without it Go guesses from the contents, and a web page
		// named clip.mov would be one.
		out.Header.Set("Content-Type", contentType)
	}
	out.Header.Set("X-Content-Type-Options", "nosniff")

	return out
}

// readText returns the start of a text file as UTF-8, and whether there's more.
func readText(target string) (string, bool, error) {
	f, err := os.Open(target)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, TextLimit+1))
	if err != nil {
		return "", false, err
	}
	cut := len(data) > TextLimit
	if cut {
		data = data[:TextLimit]
	}
	text, err := decode(data, cut)

	return text, cut, err
}

func decode(data []byte, cut bool) (string, error) {
	// Windows' Notepad used to call this "Unicode". Its marker says which way
	// round the bytes are.
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(data)

		return string(out), err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errNotText
	}

	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	whole := data
	if cut {
		whole = trimPartialRune(data)
	}
	if utf8.Valid(whole) {
		return string(whole), nil
	}
	// Older files from Windows, where å, ä and ö are one byte each.
	out, err := charmap.Windows1252.NewDecoder().Bytes(data)

	return string(out), err
}

// trimPartialRune drops a character that was cut in half at the end.
func trimPartialRune(data []byte) []byte {
	for i := 1; i < utf8.UTFMax && i <= len(data); i++ {
		b := data[len(data)-i]
		if utf8.RuneStart(b) {
			if !utf8.FullRune(data[len(data)-i:]) {
				return data[:len(data)-i]
			}

			break
		}
	}

	return data
}
