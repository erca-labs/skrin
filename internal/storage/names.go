package storage

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxNameBytes is the longest file name the usual filesystems accept.
const maxNameBytes = 255

// ErrNoFreeName is returned when a name and all its suffixed forms are taken.
var ErrNoFreeName = errors.New("no free file name")

// TakeName calls take with target and then, while it answers fs.ErrExist, with suffixed names beside it.
// suffix is asked from 2 on and ends the search with "". It returns the path that take accepted.
func TakeName(target string, suffix func(int) string, take func(string) error) (string, error) {
	candidate := target
	for i := 2; ; i++ {
		err := take(candidate)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		next := suffix(i)
		if next == "" {
			return "", ErrNoFreeName
		}
		candidate = filepath.Join(filepath.Dir(target), withSuffix(filepath.Base(target), next))
	}
}

// withSuffix puts suffix before name's extension, shortening the stem so that the result fits in a file name.
func withSuffix(name, suffix string) string {
	ext := path.Ext(name)
	stem := truncate(strings.TrimSuffix(name, ext), maxNameBytes-len(suffix)-len(ext))
	if stem == "" && ext != name {
		// The extension alone leaves no room, so it's shortened along with the rest.
		stem, ext = truncate(name, maxNameBytes-len(suffix)), ""
	}

	return stem + suffix + ext
}

// truncate cuts s to at most limit bytes without splitting a character.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	limit = max(limit, 0)
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}

	return s[:limit]
}
