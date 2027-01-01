package feature_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"app/internal/storage"
	"app/tests"
)

func TestHistoryConflictsAndStatusEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	owner := tests.NewWithDataDir(t, dataDir)

	owner.Post("/setup", url.Values{
		"name":     {"Pat"},
		"email":    {"pat@family.local"},
		"password": {"correct horse battery"},
	}).AssertRedirect("/")

	folderID := owner.Get("/").AssertOK().Prop[int64]("folders.0.id")
	personalDir := filepath.Join(dataDir, "users", "1")
	verDir := filepath.Join(personalDir, ".stversions")
	if err := os.MkdirAll(verDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verDir, "Plan~20261224-101500.txt"), []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personalDir, "Budget.txt"), []byte("server"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personalDir, "Plan.txt"), []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	conflictName := "Budget.sync-conflict-20261225-120000-MAC1.txt"
	if err := os.WriteFile(filepath.Join(personalDir, conflictName), []byte("mac"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Status reports offline engine gracefully and accurate conflict count.
	var statusBody struct {
		ConflictsCount int `json:"conflicts_count"`
	}
	statusBody = owner.Get("/status").AssertOK().JSON[struct {
		ConflictsCount int `json:"conflicts_count"`
	}]()
	if statusBody.ConflictsCount != 1 {
		t.Fatalf("conflicts_count = %d, want 1", statusBody.ConflictsCount)
	}

	// History lists and restores previous copy.
	owner.Get("/history").AssertOK().AssertInertia("History").AssertPropCount("versions", 1)
	owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/history/restore", url.Values{
		"version_path": {"Plan~20261224-101500.txt"},
	}).AssertRedirect("/history")
	if _, err := os.Stat(filepath.Join(personalDir, "Plan (restored).txt")); err != nil {
		t.Fatalf("expected restored Plan (restored).txt: %v", err)
	}

	// Conflicts lists conflict and moves discarded copy to Trash.
	owner.Get("/conflicts").AssertOK().AssertInertia("Conflicts").AssertPropCount("conflicts", 1)
	owner.Post("/folders/"+strconv.FormatInt(folderID, 10)+"/conflicts/resolve", url.Values{
		"conflict_path": {conflictName},
		"choice":        {storage.ConflictKeepOriginal},
	}).AssertRedirect("/conflicts")

	owner.Get("/conflicts").AssertOK().AssertPropCount("conflicts", 0)
	owner.Get("/trash").AssertOK().AssertPropCount("items", 1)
}
