package feature_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/services"
	"app/tests"
)

// An open Home page asks for /status every 30 seconds. It must not make Skrin
// read every file each time, but still notice what sync brings.
func TestStatusCountsFilesAgainOnlyWhenSyncChangedSomething(t *testing.T) {
	engine := newFakeEngine(t)
	engine.sequence = 41
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir, laraveltest.Env(map[string]string{
		"SKRIN_SYNCTHING_URL": engine.srv.URL, "SKRIN_SYNCTHING_API_KEY": "k",
	}))
	setupOwner(t, owner)
	services.From(owner.Context()).Box.SetStatsTTL(0)

	conflicts := func() int {
		t.Helper()

		return owner.Get("/status").AssertOK().JSON[struct {
			ConflictsCount int `json:"conflicts_count"`
		}]().ConflictsCount
	}
	if got := conflicts(); got != 0 {
		t.Fatalf("conflicts = %d, want 0", got)
	}

	conflict := filepath.Join(dataDir, "users", "1", "Budget.sync-conflict-20261225-120000-MAC1.txt")
	if err := os.WriteFile(conflict, []byte("mac"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if got := conflicts(); got != 0 {
			t.Fatalf("the files were read again although nothing was synced: %d conflicts", got)
		}
		time.Sleep(5 * time.Millisecond)
	}

	engine.mu.Lock()
	engine.sequence++
	engine.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for conflicts() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("a synced conflict never showed up")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
