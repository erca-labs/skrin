package alerts

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// BackupPath is where the newest database backup is, whether Skrin or another job makes it.
func BackupPath(stateDir string) string {
	return filepath.Join(stateDir, ".backups", "skrin.sqlite")
}

// BackupMemo is what earlier checks learned about the backup, kept between
// checks so each new file is checked once.
type BackupMemo struct {
	// Seen is true once a backup file has been found.
	Seen    bool      `json:"seen"`
	ModTime time.Time `json:"mod_time,omitzero"`
	Size    int64     `json:"size,omitempty"`
	// Checked is true when the file with ModTime and Size was checked, and OK says how it went.
	Checked bool `json:"checked,omitempty"`
	OK      bool `json:"ok,omitempty"`
}

// BackupReading turns the backup file's state into a reading, updating memo.
// stat and check are passed in so slow disks can be given a timeout.
func BackupReading(memo *BackupMemo, info fs.FileInfo, statErr error, check func() (bool, error), now time.Time) Reading {
	r := Reading{Key: "backup", Kind: KindBackup}
	if statErr != nil {
		if !errors.Is(statErr, fs.ErrNotExist) {
			return r // Couldn't look: Unknown.
		}
		if !memo.Seen {
			// There never was a backup. The page says so, but that's no news.
			r.Condition = Good
			return r
		}
		r.Condition, r.Reason = Bad, BackupMissing
		return r
	}

	memo.Seen = true
	mod, size := info.ModTime(), info.Size()
	if !mod.Equal(memo.ModTime) || size != memo.Size {
		memo.ModTime, memo.Size, memo.Checked, memo.OK = mod, size, false, false
	}

	if now.Sub(mod) > BackupMaxAge {
		r.Condition, r.Reason = Bad, BackupOld
		return r
	}
	if now.Sub(mod) < BackupSettle {
		// Probably still being written.
		return r
	}
	if !memo.Checked {
		ok, err := check()
		if err != nil {
			return r
		}
		memo.Checked, memo.OK = true, ok
	}
	if !memo.OK {
		r.Condition, r.Reason = Bad, BackupDamaged
		return r
	}
	r.Condition = Good

	return r
}

// CheckBackup runs PRAGMA quick_check on the file at path. It opens the file
// read-only and immutable, so no -wal or -shm files appear next to it. A file
// that isn't a database or is damaged returns false; an error means the check
// couldn't run and should be tried again.
func CheckBackup(ctx context.Context, path string) (bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	dsn := "file:" + (&url.URL{Path: filepath.ToSlash(abs)}).EscapedPath() + "?mode=ro&immutable=1"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	conn.SetMaxOpenConns(1)

	rows, err := conn.QueryContext(ctx, "PRAGMA quick_check")
	if err != nil {
		return damaged(err)
	}
	defer func() { _ = rows.Close() }()
	ok := true
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return damaged(err)
		}
		if strings.TrimSpace(line) != "ok" {
			ok = false
		}
	}
	if err := rows.Err(); err != nil {
		return damaged(err)
	}

	return ok, nil
}

func damaged(err error) (bool, error) {
	var e *sqlite.Error
	if errors.As(err, &e) {
		switch e.Code() & 0xff {
		case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
			return false, nil
		}
	}

	return false, err
}

// StatBackup looks at the backup file.
func StatBackup(path string) (fs.FileInfo, error) {
	return os.Stat(path)
}
