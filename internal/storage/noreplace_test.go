package storage

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unicode/utf8"
)

// filesystem stands in for one that answers the given errors; nil leaves the real call.
func filesystem(t *testing.T, renameErr, linkErr error) {
	t.Helper()
	oldRename, oldLink := exclusiveRename, hardLink
	t.Cleanup(func() { exclusiveRename, hardLink = oldRename, oldLink })
	if renameErr != nil {
		exclusiveRename = func(string, string) error { return renameErr }
	}
	if linkErr != nil {
		hardLink = func(string, string) error { return linkErr }
	}
}

func write(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, name, body string) {
	t.Helper()
	if got, err := os.ReadFile(name); err != nil || string(got) != body {
		t.Fatalf("%s = %q, %v; want %q", filepath.Base(name), got, err, body)
	}
}

func TestMoveNoReplaceOnEveryKindOfFilesystem(t *testing.T) {
	for name, errs := range map[string]struct{ rename, link error }{
		"atomic rename":              {},
		"no rename flag, as on NFS":  {syscall.EINVAL, nil},
		"no rename call":             {syscall.ENOSYS, nil},
		"rename call blocked":        {syscall.EPERM, nil},
		"no hard links, as on exFAT": {syscall.EINVAL, syscall.EPERM},
		"no hard links, as on SMB":   {syscall.ENOTSUP, syscall.EOPNOTSUPP},
	} {
		t.Run(name, func(t *testing.T) {
			filesystem(t, errs.rename, errs.link)
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
			write(t, src, "new")
			write(t, dst, "old")
			if err := MoveNoReplace(src, dst); !errors.Is(err, fs.ErrExist) {
				t.Fatalf("onto a file: %v, want fs.ErrExist", err)
			}
			holds(t, src, "new")
			holds(t, dst, "old")

			free := filepath.Join(dir, "free")
			if err := MoveNoReplace(src, free); err != nil {
				t.Fatal(err)
			}
			holds(t, free, "new")
			if _, err := os.Lstat(src); !os.IsNotExist(err) {
				t.Fatalf("source still there: %v", err)
			}

			// A restored directory, onto an empty one that a plain rename would replace.
			from, taken := filepath.Join(dir, "from"), filepath.Join(dir, "taken")
			for _, d := range []string{from, taken} {
				if err := os.Mkdir(d, 0o750); err != nil {
					t.Fatal(err)
				}
			}
			if err := MoveNoReplace(from, taken); !errors.Is(err, fs.ErrExist) {
				t.Fatalf("onto a directory: %v, want fs.ErrExist", err)
			}
			if err := MoveNoReplace(from, filepath.Join(dir, "moved")); err != nil {
				t.Fatal(err)
			}

			// Writers racing for one name: one gets it, the rest are told it's taken.
			race := filepath.Join(dir, "race")
			var wg sync.WaitGroup
			results := make([]error, 16)
			for i := range results {
				own := filepath.Join(dir, "own"+strconv.Itoa(i))
				write(t, own, own)
				wg.Go(func() { results[i] = MoveNoReplace(own, race) })
			}
			wg.Wait()
			won := 0
			for i, err := range results {
				own := filepath.Join(dir, "own"+strconv.Itoa(i))
				switch {
				case err == nil:
					won++
					holds(t, race, own)
				case errors.Is(err, fs.ErrExist):
					holds(t, own, own)
				default:
					t.Fatal(err)
				}
			}
			if won != 1 {
				t.Fatalf("%d writers got the name", won)
			}
		})
	}
}

func TestMoveNoReplaceDoesNotFallBackOnOtherErrors(t *testing.T) {
	for name, errs := range map[string]struct{ rename, link error }{
		"rename says exists":  {syscall.EEXIST, errors.New("link was tried")},
		"rename fails":        {syscall.EACCES, errors.New("link was tried")},
		"link says exists":    {syscall.EINVAL, syscall.EEXIST},
		"link fails":          {syscall.EINVAL, syscall.EIO},
		"disk is another one": {syscall.EXDEV, errors.New("link was tried")},
	} {
		t.Run(name, func(t *testing.T) {
			filesystem(t, errs.rename, errs.link)
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
			write(t, src, "new")
			want := errs.rename
			if want == syscall.EINVAL {
				want = errs.link
			}
			if err := MoveNoReplace(src, dst); !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
			holds(t, src, "new")
			if _, err := os.Lstat(dst); !os.IsNotExist(err) {
				t.Fatalf("destination was made: %v", err)
			}
		})
	}
}

func TestWithSuffixFitsAFileName(t *testing.T) {
	long := strings.Repeat("a", 251) + ".txt"
	for _, c := range []struct{ name, want string }{
		{"note.txt", "note (2).txt"},
		{"README", "README (2)"},
		{long, strings.Repeat("a", 247) + " (2).txt"},
		{strings.Repeat("a", 255), strings.Repeat("a", 251) + " (2)"},
		// "å" is two bytes, so the cut falls inside one and moves back.
		{strings.Repeat("å", 125) + ".jpg", strings.Repeat("å", 123) + " (2).jpg"},
		{strings.Repeat("🙂", 62) + ".jpg", strings.Repeat("🙂", 61) + " (2).jpg"},
		// No room beside an extension this long, so the name is cut instead.
		{"a." + strings.Repeat("b", 253), "a." + strings.Repeat("b", 249) + " (2)"},
	} {
		got := withSuffix(c.name, " (2)")
		if got != c.want || len(got) > maxNameBytes || !utf8.ValidString(got) {
			t.Errorf("withSuffix(%q) = %q (%d bytes), want %q", c.name, got, len(got), c.want)
		}
	}
}

// fill takes name and every restored form of it.
func fill(t *testing.T, dir, name string) (taken []string) {
	t.Helper()
	_, err := TakeName(filepath.Join(dir, name), restoredSuffix, func(candidate string) error {
		taken = append(taken, candidate)
		write(t, candidate, "existing")

		return fs.ErrExist
	})
	if !errors.Is(err, ErrNoFreeName) || len(taken) != 1000 {
		t.Fatalf("filled %d names, err = %v", len(taken), err)
	}

	return taken
}

func TestRestoresAndConflictsNeverReplaceAFile(t *testing.T) {
	long := strings.Repeat("n", 251) + ".txt"
	const conflict = "note.sync-conflict-20260102-030405-ABCDEFG.txt"

	setup := func(t *testing.T) (*Box, string) {
		t.Helper()
		box, err := New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		root := filepath.Join(box.Root(), "folder")
		for _, d := range []string{root, filepath.Join(root, versionsDirName)} {
			if err := os.MkdirAll(d, 0o750); err != nil {
				t.Fatal(err)
			}
		}

		return box, root
	}
	trash := func(t *testing.T, box *Box, root, name string) string {
		t.Helper()
		write(t, filepath.Join(root, name), "trashed")
		key, _, _, _, err := box.MoveToTrash(root, name)
		if err != nil {
			t.Fatal(err)
		}

		return key
	}

	t.Run("long names get a suffix", func(t *testing.T) {
		box, root := setup(t)
		key := trash(t, box, root, long)
		write(t, filepath.Join(root, long), "current")
		rel, err := box.RestoreFromTrash(root, key, long)
		if err != nil || rel != withSuffix(long, " (restored)") {
			t.Fatalf("RestoreFromTrash = %q, %v", rel, err)
		}
		holds(t, filepath.Join(root, long), "current")
		holds(t, filepath.Join(root, rel), "trashed")

		// A version's own name has a timestamp in it, so its original is shorter.
		name := strings.Repeat("v", 235) + ".txt"
		version := strings.Repeat("v", 235) + "~20260102-030405.txt"
		write(t, filepath.Join(root, versionsDirName, version), "earlier")
		write(t, filepath.Join(root, name), "current")
		rel, err = box.RestoreVersion(root, version)
		if err != nil || rel != withSuffix(name, " (restored)") {
			t.Fatalf("RestoreVersion = %q, %v", rel, err)
		}
		holds(t, filepath.Join(root, name), "current")
		holds(t, filepath.Join(root, rel), "earlier")
	})

	t.Run("no free name", func(t *testing.T) {
		box, root := setup(t)
		key := trash(t, box, root, "note.txt")
		taken := fill(t, root, "note.txt")
		fill(t, root, "note (conflict copy 2 Jan).txt")
		write(t, filepath.Join(root, conflict), "theirs")
		write(t, filepath.Join(root, versionsDirName, "note~20260102-030405.txt"), "earlier")

		if _, err := box.RestoreFromTrash(root, key, "note.txt"); !errors.Is(err, ErrNoFreeName) {
			t.Fatalf("RestoreFromTrash: %v", err)
		}
		if _, err := box.RestoreVersion(root, "note~20260102-030405.txt"); !errors.Is(err, ErrNoFreeName) {
			t.Fatalf("RestoreVersion: %v", err)
		}
		if _, _, _, _, err := box.ResolveConflict(root, conflict, ConflictKeepBoth); !errors.Is(err, ErrNoFreeName) {
			t.Fatalf("ResolveConflict: %v", err)
		}
		for _, name := range taken {
			holds(t, name, "existing")
		}
		holds(t, filepath.Join(box.Root(), trashDirName, key), "trashed")
		holds(t, filepath.Join(root, conflict), "theirs")
	})
}
