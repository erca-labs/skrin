// Package dbbackup copies Skrin's database while it's in use, so there is a
// sound copy to go back to.
package dbbackup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"

	"app/internal/alerts"
)

const (
	// Every is how old the newest backup gets before the daily one is made.
	Every = 24 * time.Hour
	// KeepOlder is how many backups are kept besides the newest.
	KeepOlder = 6

	olderPrefix = "skrin-"
	olderSuffix = ".sqlite"
	olderLayout = "20060102-150405"
	tempPrefix  = ".skrin-"
	tempMaxAge  = time.Hour
)

// ErrDamaged means the copy failed SQLite's check and was thrown away.
var ErrDamaged = errors.New("the new copy failed SQLite's check, so the last backup was kept: the database itself may be damaged")

// Due reports whether the newest backup in stateDir is missing or a day old.
// It looks at the file, so restarts don't add backups and another job that
// writes the same file counts too.
func Due(stateDir string, now time.Time) (bool, error) {
	info, err := os.Stat(alerts.BackupPath(stateDir))
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	age := now.Sub(info.ModTime())

	// A date well into the future comes from a clock that was wrong.
	return age >= Every || age < -Every, nil
}

// Run copies the database at source with SQLite's online backup, checks the
// copy, and only then puts it in place of the newest backup, which joins the
// older ones. It returns the path of the new backup.
func Run(ctx context.Context, source, stateDir string, now time.Time) (string, error) {
	path := alerts.BackupPath(stateDir)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	removeLeftovers(dir, now)

	// Only Skrin's own user can read it: the database holds password hashes.
	file, err := os.CreateTemp(dir, tempPrefix+"*.tmp")
	if err != nil {
		return "", err
	}
	temp := file.Name()
	defer func() { removeWithJournals(temp) }()
	if err := file.Close(); err != nil {
		return "", err
	}

	if err := copyDatabase(ctx, source, temp); err != nil {
		return "", fmt.Errorf("copy the database: %w", err)
	}
	ok, err := alerts.CheckBackup(ctx, temp)
	if err != nil {
		return "", fmt.Errorf("check the copy: %w", err)
	}
	if !ok {
		return "", ErrDamaged
	}
	if err := syncFile(temp); err != nil {
		return "", err
	}

	if err := keepNewest(path); err != nil {
		return "", err
	}
	if err := os.Rename(temp, path); err != nil {
		return "", err
	}
	// Best effort: not every file system can flush a folder.
	_ = syncFile(dir)

	return path, removeOld(dir)
}

func copyDatabase(ctx context.Context, source, target string) error {
	// mode=rw, so a wrong path is an error and not a new, empty database.
	db, err := sql.Open("sqlite", fileURI(source)+"?mode=rw&_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	return conn.Raw(func(driver any) error {
		c, ok := driver.(interface {
			NewBackup(target string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the SQLite driver has no online backup")
		}
		backup, err := c.NewBackup(fileURI(target))
		if err != nil {
			return err
		}
		// All pages in one step: a write in between would start it over. The
		// database is in WAL mode, so nobody waits for this.
		_, stepErr := backup.Step(-1)

		return errors.Join(stepErr, backup.Finish())
	})
}

func fileURI(path string) string {
	return "file:" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
}

// keepNewest gives the newest backup a second, dated name, so it's still there
// after the new one takes its place and there's never a moment without any.
func keepNewest(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	older := filepath.Join(filepath.Dir(path), olderPrefix+info.ModTime().UTC().Format(olderLayout)+olderSuffix)
	err = os.Link(path, older)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return nil
	}

	// Not every file system has links.
	return os.Rename(path, older)
}

// removeOld deletes all but the newest KeepOlder dated backups. It leaves files
// with any other name alone.
func removeOld(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var older []string
	for _, e := range entries {
		date, ok := strings.CutPrefix(e.Name(), olderPrefix)
		if !ok {
			continue
		}
		date, ok = strings.CutSuffix(date, olderSuffix)
		if !ok {
			continue
		}
		if _, err := time.Parse(olderLayout, date); err == nil {
			older = append(older, e.Name())
		}
	}
	slices.Sort(older)
	var errs []error
	for _, name := range older[:max(0, len(older)-KeepOlder)] {
		errs = append(errs, os.Remove(filepath.Join(dir, name)))
	}

	return errors.Join(errs...)
}

// removeLeftovers deletes half-made copies from a backup that was cut off.
func removeLeftovers(dir string, now time.Time) {
	temps, _ := filepath.Glob(filepath.Join(dir, tempPrefix+"*.tmp"))
	for _, temp := range temps {
		if info, err := os.Stat(temp); err == nil && now.Sub(info.ModTime()) > tempMaxAge {
			removeWithJournals(temp)
		}
	}
}

func removeWithJournals(path string) {
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		_ = os.Remove(path + suffix)
	}
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	return errors.Join(f.Sync(), f.Close())
}
