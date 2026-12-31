package previews

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadText(t *testing.T) {
	long := strings.Repeat("å", TextLimit/2)
	for _, c := range []struct {
		name, data, want string
		cut              bool
	}{
		{"UTF-8", "Smörgås 🥪\r\n", "Smörgås 🥪\r\n", false},
		{"UTF-8 with a marker", "\ufeffhej", "hej", false},
		{"Windows", "Sm\xf6rg\xe5s \x80 5", "Smörgås € 5", false},
		{"UTF-16", "\xff\xfeh\x00\xe5\x00", "hå", false},
		{"UTF-16 the other way round", "\xfe\xff\x00h\x00\xe5", "hå", false},
		{"empty", "", "", false},
		{"exactly at the limit", long, long, false},
		{"over the limit", long + "x", long, true},
		// The limit falls in the middle of the last letter.
		{"cut in the middle of a letter", "x" + long, "x" + long[:len(long)-2], true},
	} {
		path := filepath.Join(t.TempDir(), "note.txt")
		if err := os.WriteFile(path, []byte(c.data), 0o600); err != nil {
			t.Fatal(err)
		}
		got, cut, err := readText(path)
		if err != nil || got != c.want || cut != c.cut {
			t.Errorf("%s: %d characters, cut %v, %v", c.name, len(got), cut, err)
		}
	}

	path := filepath.Join(t.TempDir(), "photo.txt")
	if err := os.WriteFile(path, []byte("\x89PNG\x00\x01"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readText(path); !errors.Is(err, errNotText) {
		t.Errorf("a picture named .txt: %v", err)
	}
}
