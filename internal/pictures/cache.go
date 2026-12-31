package pictures

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// The cache holds <key>-320.jpg, <key>-2048.jpg and <key>.bad for a failed
// picture, and temporary files starting with ".tmp-". Versions before keys
// carried a version made <sha256>.jpg and ".thumb-*" temporary files.
var (
	cacheName = regexp.MustCompile(`^([0-9a-f]{64})(-320\.jpg|-2048\.jpg|\.bad)$`)
	oldName   = regexp.MustCompile(`^[0-9a-f]{64}\.jpg$`)
	tmpName   = regexp.MustCompile(`^\.(tmp|thumb)-`)
)

// Key names what is cached of src as it is now: a changed file gets a new key.
func Key(src string, info fs.FileInfo) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "v2|%s|%d|%d", src, info.Size(), info.ModTime().UnixNano()))

	return hex.EncodeToString(sum[:])
}

// oldKey is the key thumbnails had before version 2, which weren't upright.
func oldKey(src string, info fs.FileInfo) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d", src, info.Size(), info.ModTime().UnixNano()))

	return hex.EncodeToString(sum[:])
}

func (m *Maker) file(key string, side int) string {
	return filepath.Join(m.dir, key+"-"+strconv.Itoa(side)+".jpg")
}

func (m *Maker) badFile(key string) string {
	return filepath.Join(m.dir, key+".bad")
}

// badMemory is how long a failure is remembered for an unchanged file: it may
// have failed for a passing reason, such as a full disk.
const badMemory = 7 * 24 * time.Hour

// Forget deletes everything cached of src as it is now, also by older versions.
func (m *Maker) Forget(src string, info fs.FileInfo) error {
	key := Key(src, info)
	for _, p := range []string{
		m.file(key, ThumbSide),
		m.file(key, PreviewSide),
		m.badFile(key),
		filepath.Join(m.dir, oldKey(src, info)+".jpg"),
	} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	return nil
}

// Prune deletes cached files older than before: temporary files, files of
// older versions, and, when keep is complete, files whose key isn't in it.
// It also deletes failures remembered for a week, so they're tried again.
// It never touches a file whose name the cache doesn't use.
func (m *Maker) Prune(keep map[string]bool, complete bool, before time.Time) (int, error) {
	entries, err := os.ReadDir(m.dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		match := cacheName.FindStringSubmatch(name)
		stale := tmpName.MatchString(name) || oldName.MatchString(name) ||
			(complete && match != nil && !keep[match[1]])
		limit := before
		if !stale {
			if match == nil || match[2] != ".bad" {
				continue
			}
			limit = before.Add(-badMemory)
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(limit) {
			continue
		}
		if err := os.Remove(filepath.Join(m.dir, name)); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		removed++
	}

	return removed, nil
}
