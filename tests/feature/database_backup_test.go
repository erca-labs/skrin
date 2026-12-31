package feature

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

// Tests use a database in memory, which has no file to copy. That's enough to
// see whether the command tried: internal/dbbackup tests the copies, and
// scripts/smoke-image.sh a backup and a restore of a real server.
func TestDailyBackupRunsOnlyWhenDueAndSwitchedOn(t *testing.T) {
	const tried = "nothing to back up"
	dir := t.TempDir()
	on := tests.NewWithDataDir(t, dir)
	on.Command("database:backup --daily").AssertFailed().AssertErrorOutputContains(tried)

	off := tests.NewWithDataDir(t, dir, laraveltest.Env(map[string]string{"SKRIN_DATABASE_BACKUPS": "false"}))
	off.Command("database:backup --daily").AssertSuccessful()
	// One made by hand always runs.
	off.Command("database:backup").AssertFailed().AssertErrorOutputContains(tried)

	// Someone else, or Skrin before a restart, made one just now.
	if err := os.MkdirAll(filepath.Join(dir, ".backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".backups", "skrin.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	on.Command("database:backup --daily").AssertSuccessful()
	on.Command("database:backup").AssertFailed().AssertErrorOutputContains(tried)
}
