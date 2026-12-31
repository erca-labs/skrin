package alerts

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// makeBackup writes a small SQLite database at path that's still marked as WAL,
// as a copy made with SQLite's backup API from a live one is.
func makeBackup(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"PRAGMA journal_mode=WAL", "CREATE TABLE t (x)", "INSERT INTO t VALUES (1)", "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckBackupReadsOnlyAndLeavesNoFiles(t *testing.T) {
	dir := t.TempDir()
	path := BackupPath(dir)
	makeBackup(t, path)
	before, _ := os.ReadDir(filepath.Dir(path))

	ok, err := CheckBackup(t.Context(), path)
	if err != nil || !ok {
		t.Fatalf("check = %v, %v", ok, err)
	}
	after, _ := os.ReadDir(filepath.Dir(path))
	if len(after) != len(before) {
		t.Fatalf("files next to the backup: %v", after)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s exists", suffix)
		}
	}
}

func TestCheckBackupCatchesDamage(t *testing.T) {
	dir := t.TempDir()
	path := BackupPath(dir)
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	if err := os.WriteFile(path, []byte("not a database at all, just some text that is long enough to have a header"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok, err := CheckBackup(t.Context(), path)
	if err != nil || ok {
		t.Fatalf("garbage: %v, %v", ok, err)
	}

	// A real database with its pages overwritten in the middle.
	_ = os.Remove(path)
	makeBackup(t, path)
	data, _ := os.ReadFile(path)
	for i := 100; i < len(data); i++ {
		data[i] = 0xff
	}
	_ = os.WriteFile(path, data, 0o600)
	ok, err = CheckBackup(t.Context(), path)
	if err != nil || ok {
		t.Fatalf("damaged: %v, %v", ok, err)
	}
}

type fileInfo struct {
	mod  time.Time
	size int64
}

func (f fileInfo) Name() string       { return "skrin.sqlite" }
func (f fileInfo) Size() int64        { return f.size }
func (f fileInfo) Mode() fs.FileMode  { return 0o600 }
func (f fileInfo) ModTime() time.Time { return f.mod }
func (f fileInfo) IsDir() bool        { return false }
func (f fileInfo) Sys() any           { return nil }

func TestBackupReadings(t *testing.T) {
	missing := fs.ErrNotExist
	checks := 0
	pass := func() (bool, error) { checks++; return true, nil }
	fail := func() (bool, error) { checks++; return false, nil }
	var memo BackupMemo

	// Never any backup: fine, no message.
	if r := BackupReading(&memo, nil, missing, pass, t0); r.Condition != Good || memo.Seen {
		t.Fatalf("never: %+v", r)
	}

	// Being written: neither good nor bad, and not checked yet.
	fresh := fileInfo{mod: t0.Add(-time.Minute), size: 100}
	if r := BackupReading(&memo, fresh, nil, pass, t0); r.Condition != Unknown || checks != 0 {
		t.Fatalf("being written: %+v, %d checks", r, checks)
	}

	// Settled: checked once, then never again for the same file.
	for i := range 3 {
		r := BackupReading(&memo, fresh, nil, pass, t0.Add(time.Duration(10+i)*time.Minute))
		if r.Condition != Good {
			t.Fatalf("settled: %+v", r)
		}
	}
	if checks != 1 {
		t.Fatalf("%d checks, want 1", checks)
	}

	// A new file that fails its check.
	next := fileInfo{mod: t0.Add(time.Hour), size: 120}
	if r := BackupReading(&memo, next, nil, fail, t0.Add(time.Hour+10*time.Minute)); r.Condition != Bad || r.Reason != BackupDamaged || checks != 2 {
		t.Fatalf("damaged: %+v", r)
	}
	if r := BackupReading(&memo, next, nil, pass, t0.Add(time.Hour+11*time.Minute)); r.Reason != BackupDamaged || checks != 2 {
		t.Fatalf("checked again: %+v", r)
	}

	// Too old.
	if r := BackupReading(&memo, next, nil, pass, t0.Add(time.Hour+37*time.Hour)); r.Condition != Bad || r.Reason != BackupOld {
		t.Fatalf("old: %+v", r)
	}

	// Gone after there was one.
	if r := BackupReading(&memo, nil, missing, pass, t0.Add(40*time.Hour)); r.Condition != Bad || r.Reason != BackupMissing {
		t.Fatalf("missing: %+v", r)
	}

	// A check that couldn't run is tried again.
	var again BackupMemo
	broken := func() (bool, error) { return false, errors.New("disk busy") }
	if r := BackupReading(&again, fresh, nil, broken, t0.Add(time.Hour)); r.Condition != Unknown || again.Checked {
		t.Fatalf("broken check: %+v %+v", r, again)
	}

	// A folder that couldn't be looked at.
	if r := BackupReading(&again, nil, errors.New("timeout"), pass, t0); r.Condition != Unknown {
		t.Fatalf("stat failed: %+v", r)
	}
}
