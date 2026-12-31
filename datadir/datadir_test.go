package datadir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateDirDefaultsToDataDir(t *testing.T) {
	t.Setenv("SKRIN_DATA_DIR", "/tmp/data")
	t.Setenv("SKRIN_STATE_DIR", "")

	if got := StateDir(); got != "/tmp/data" {
		t.Fatalf("StateDir() = %q, want /tmp/data", got)
	}
}

func TestPrepareAndLoadKeyUseStateDir(t *testing.T) {
	dataDir := t.TempDir()
	stateDir := filepath.Join(t.TempDir(), "state")

	t.Setenv("SKRIN_DATA_DIR", dataDir)
	t.Setenv("SKRIN_STATE_DIR", stateDir)
	t.Setenv("APP_KEY", "")

	if err := Prepare(); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}

	keyPath := filepath.Join(stateDir, keyFile)
	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("expected app.key in state dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, keyFile)); !os.IsNotExist(err) {
		t.Fatalf("expected no app.key in data dir, got err = %v", err)
	}
	if got := os.Getenv("APP_KEY"); got != strings.TrimSpace(string(data)) {
		t.Fatalf("APP_KEY mismatch: got %q", got)
	}
}

func TestPrepareRefusesDatabaseWithoutKeyInStateDir(t *testing.T) {
	dataDir := t.TempDir()
	stateDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(stateDir, database), []byte("sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SKRIN_DATA_DIR", dataDir)
	t.Setenv("SKRIN_STATE_DIR", stateDir)
	t.Setenv("APP_KEY", "")

	err := Prepare()
	if err == nil || !strings.Contains(err.Error(), keyFile) {
		t.Fatalf("expected missing app.key error, got %v", err)
	}
}

func TestPrepareReportsActionableErrorForUnwritableStateDir(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root bypasses directory permissions")
	}

	parent := t.TempDir()
	stateDir := filepath.Join(parent, "state")
	if err := os.Mkdir(stateDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stateDir, 0o755) })

	t.Setenv("SKRIN_DATA_DIR", stateDir)
	t.Setenv("SKRIN_STATE_DIR", "")
	t.Setenv("APP_KEY", "")

	err := Prepare()
	if err == nil {
		t.Fatal("expected Prepare() to fail for unwritable state dir")
	}

	wantUIDGID := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if !strings.Contains(err.Error(), wantUIDGID) {
		t.Fatalf("expected error to include %q, got %v", wantUIDGID, err)
	}
	if !strings.Contains(err.Error(), "chown -R "+wantUIDGID) {
		t.Fatalf("expected error to include chown hint, got %v", err)
	}
	if !strings.Contains(err.Error(), stateDir) {
		t.Fatalf("expected error to include %q, got %v", stateDir, err)
	}
}

func TestPrepareReportsActionableErrorForUnwritableSeparateDataDir(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root bypasses directory permissions")
	}

	stateDir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dataDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dataDir, 0o755) })

	t.Setenv("SKRIN_DATA_DIR", dataDir)
	t.Setenv("SKRIN_STATE_DIR", stateDir)
	t.Setenv("APP_KEY", "")

	err := Prepare()
	if err == nil {
		t.Fatal("expected Prepare() to fail for unwritable data dir")
	}

	wantUIDGID := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	if !strings.Contains(err.Error(), wantUIDGID) {
		t.Fatalf("expected error to include %q, got %v", wantUIDGID, err)
	}
	if !strings.Contains(err.Error(), "chown -R "+wantUIDGID) {
		t.Fatalf("expected error to include chown hint, got %v", err)
	}
	if !strings.Contains(err.Error(), dataDir) {
		t.Fatalf("expected error to include %q, got %v", dataDir, err)
	}
}
