package dbbackup

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"app/internal/alerts"
)

var t0 = time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

// openLive opens a database in WAL mode, as Skrin does.
func openLive(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func animals(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM animals").Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}

	return out
}

func TestABackupOfADatabaseInUseCanBeRestored(t *testing.T) {
	// The odd name proves that the path is escaped.
	state := filepath.Join(t.TempDir(), "state 100% #1?")
	if err := os.Mkdir(state, 0o750); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(state, "skrin.sqlite")
	live, err := sql.Open("sqlite", fileURI(source)+"?_pragma=journal_mode(wal)")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, live, "CREATE TABLE animals (name TEXT)")
	exec(t, live, "INSERT INTO animals VALUES ('wombat'), ('narwhal')")

	// Someone is in the middle of a change, which isn't part of the backup.
	tx, err := live.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO animals VALUES ('half a quokka')"); err != nil {
		t.Fatal(err)
	}
	path, err := Run(t.Context(), source, state, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if path != alerts.BackupPath(state) {
		t.Fatalf("path = %s", path)
	}
	if got := names(t, filepath.Dir(path)); len(got) != 1 || got[0] != "skrin.sqlite" {
		t.Fatalf("files: %v", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode())
	}

	// The database breaks. Restore it as the README says: move it and its
	// journals away, and copy the backup in.
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(source + suffix)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, data, 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := sql.Open("sqlite", fileURI(source)+"?_pragma=journal_mode(wal)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	if n := animals(t, restored); n != 2 {
		t.Fatalf("%d animals after the restore, want 2", n)
	}
	exec(t, restored, "INSERT INTO animals VALUES ('axolotl')")
}

func TestAFewOlderBackupsAreKept(t *testing.T) {
	state := t.TempDir()
	source := filepath.Join(state, "skrin.sqlite")
	live := openLive(t, source)
	exec(t, live, "CREATE TABLE animals (name TEXT)")
	dir := filepath.Dir(alerts.BackupPath(state))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "skrin-before-the-move.sqlite")
	if err := os.WriteFile(mine, []byte("the owner's own file"), 0o600); err != nil {
		t.Fatal(err)
	}

	days := KeepOlder + 3
	for day := range days {
		exec(t, live, "INSERT INTO animals VALUES ('wombat')")
		now := t0.AddDate(0, 0, day)
		path, err := Run(t.Context(), source, state, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now, now); err != nil {
			t.Fatal(err)
		}
	}

	got := names(t, dir)
	// The dated ones, the newest and the owner's own.
	if len(got) != KeepOlder+2 {
		t.Fatalf("files: %v", got)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatal("a file that isn't a backup of Skrin's was deleted")
	}
	oldest := filepath.Join(dir, "skrin-"+t0.AddDate(0, 0, days-1-KeepOlder).Format(olderLayout)+".sqlite")
	copies := map[string]int{oldest: days - KeepOlder, alerts.BackupPath(state): days}
	for path, want := range copies {
		db, err := sql.Open("sqlite", fileURI(path)+"?mode=ro&immutable=1")
		if err != nil {
			t.Fatal(err)
		}
		if n := animals(t, db); n != want {
			t.Errorf("%s has %d animals, want %d", path, n, want)
		}
		_ = db.Close()
	}
}

func TestAFailedBackupKeepsTheLastOne(t *testing.T) {
	state := t.TempDir()
	source := filepath.Join(state, "skrin.sqlite")
	live := openLive(t, source)
	exec(t, live, "CREATE TABLE animals (name TEXT)")
	exec(t, live, `INSERT INTO animals
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2000)
		SELECT hex(randomblob(50)) FROM n`)
	path, err := Run(t.Context(), source, state, t0)
	if err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(path)
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}

	unchanged := func(t *testing.T) {
		t.Helper()
		if got := names(t, filepath.Dir(path)); len(got) != 1 {
			t.Fatalf("files: %v", got)
		}
		if now, _ := os.ReadFile(path); string(now) != string(good) {
			t.Fatal("the last backup changed")
		}
	}

	t.Run("damaged database", func(t *testing.T) {
		data, _ := os.ReadFile(source)
		for i := len(data) / 2; i < len(data)*3/4; i++ {
			data[i] = 0xff
		}
		if err := os.WriteFile(source, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(t.Context(), source, state, t0); !errors.Is(err, ErrDamaged) {
			t.Fatalf("err = %v", err)
		}
		unchanged(t)
	})

	t.Run("no database", func(t *testing.T) {
		gone := filepath.Join(state, "gone.sqlite")
		if _, err := Run(t.Context(), gone, state, t0); err == nil {
			t.Fatal("no error")
		}
		if _, err := os.Stat(gone); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("an empty database was made")
		}
		unchanged(t)
	})
}

func TestLeftoversOfACutOffBackupAreRemoved(t *testing.T) {
	state := t.TempDir()
	source := filepath.Join(state, "skrin.sqlite")
	exec(t, openLive(t, source), "CREATE TABLE animals (name TEXT)")
	dir := filepath.Dir(alerts.BackupPath(state))
	_ = os.Mkdir(dir, 0o700)
	for name, age := range map[string]time.Duration{".skrin-1.tmp": 2 * time.Hour, ".skrin-1.tmp-journal": 2 * time.Hour, ".skrin-2.tmp": time.Minute} {
		_ = os.WriteFile(filepath.Join(dir, name), nil, 0o600)
		_ = os.Chtimes(filepath.Join(dir, name), t0.Add(-age), t0.Add(-age))
	}
	if _, err := Run(t.Context(), source, state, t0); err != nil {
		t.Fatal(err)
	}
	// The recent one may belong to a backup that's still running.
	if got := names(t, dir); len(got) != 2 || got[0] != ".skrin-2.tmp" || got[1] != "skrin.sqlite" {
		t.Fatalf("files: %v", got)
	}
}

func TestDue(t *testing.T) {
	state := t.TempDir()
	path := alerts.BackupPath(state)
	check := func(want bool, why string) {
		t.Helper()
		if due, err := Due(state, t0); err != nil || due != want {
			t.Fatalf("%s: due = %v, %v", why, due, err)
		}
	}
	check(true, "never")
	_ = os.Mkdir(filepath.Dir(path), 0o700)
	_ = os.WriteFile(path, nil, 0o600)
	for _, c := range []struct {
		made time.Time
		want bool
		why  string
	}{
		{t0.Add(-23 * time.Hour), false, "less than a day"},
		{t0.Add(-24 * time.Hour), true, "a day"},
		{t0.Add(time.Minute), false, "a clock that's a bit off"},
		{t0.AddDate(1, 0, 0), true, "made in the future"},
	} {
		_ = os.Chtimes(path, c.made, c.made)
		check(c.want, c.why)
	}
}
