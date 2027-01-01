package datadir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// split sets up separate data and state directories, without a DATABASE_URL.
func split(t *testing.T) (dataDir, stateDir string) {
	t.Helper()
	dataDir, stateDir = t.TempDir(), t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("SKRIN_DATA_DIR", dataDir)
	t.Setenv("SKRIN_STATE_DIR", stateDir)
	t.Setenv("DATABASE_URL", "")
	return dataDir, stateDir
}

func TestDatabaseIsInStateDirByDefault(t *testing.T) {
	_, stateDir := split(t)

	if err := LoadDatabase(); err != nil {
		t.Fatalf("LoadDatabase() error = %v", err)
	}
	if got, want := os.Getenv("DATABASE_URL"), "sqlite:"+stateDir+"/skrin.sqlite"; got != want {
		t.Fatalf("DATABASE_URL = %q, want %q", got, want)
	}
}

func TestDatabaseIsInDataDirWithoutStateDir(t *testing.T) {
	dataDir, _ := split(t)
	t.Setenv("SKRIN_STATE_DIR", "")
	writeDatabase(t, filepath.Join(dataDir, "skrin.sqlite"))

	if err := LoadDatabase(); err != nil {
		t.Fatalf("LoadDatabase() error = %v", err)
	}
	if got, want := os.Getenv("DATABASE_URL"), "sqlite:"+dataDir+"/skrin.sqlite"; got != want {
		t.Fatalf("DATABASE_URL = %q, want %q", got, want)
	}
}

func writeDatabase(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesToStartWithoutTheExistingDatabase(t *testing.T) {
	for name, test := range map[string]struct {
		url      func(dataDir, stateDir string) string
		existing func(dataDir, stateDir string) []string
	}{
		"state dir added to an existing install": {
			url:      func(_, _ string) string { return "" },
			existing: func(data, _ string) []string { return []string{data} },
		},
		"a database in both": {
			url:      func(_, _ string) string { return "" },
			existing: func(data, state string) []string { return []string{data, state} },
		},
		"DATABASE_URL points at the state dir before the move": {
			url:      func(_, state string) string { return "sqlite:" + state + "/skrin.sqlite" },
			existing: func(data, _ string) []string { return []string{data} },
		},
		"DATABASE_URL still points at the data dir after the move": {
			url:      func(data, _ string) string { return "sqlite://" + data + "/skrin.sqlite?_pragma=cache_size(1)" },
			existing: func(_, state string) []string { return []string{state} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			dataDir, stateDir := split(t)
			t.Setenv("DATABASE_URL", test.url(dataDir, stateDir))
			for _, dir := range test.existing(dataDir, stateDir) {
				writeDatabase(t, filepath.Join(dir, "skrin.sqlite"))
			}

			err := LoadDatabase()
			if err == nil {
				t.Fatalf("LoadDatabase() accepted %s", os.Getenv("DATABASE_URL"))
			}
			for _, dir := range test.existing(dataDir, stateDir) {
				if path := filepath.Join(dir, "skrin.sqlite"); !strings.Contains(err.Error(), path) {
					t.Errorf("error doesn't name %s: %v", path, err)
				}
			}
		})
	}
}

func TestKeepsAWorkingDatabaseURL(t *testing.T) {
	for name, url := range map[string]func(dataDir, stateDir string) string{
		"in the data dir":       func(data, _ string) string { return "sqlite:" + data + "/skrin.sqlite" },
		"in the state dir":      func(_, state string) string { return "sqlite:" + state + "/skrin.sqlite" },
		"in memory":             func(_, _ string) string { return "sqlite::memory:" },
		"not a SQLite database": func(_, _ string) string { return "postgres://db/skrin" },
	} {
		t.Run(name, func(t *testing.T) {
			dataDir, stateDir := split(t)
			writeDatabase(t, filepath.Join(dataDir, "skrin.sqlite"))
			writeDatabase(t, filepath.Join(stateDir, "skrin.sqlite"))
			want := url(dataDir, stateDir)
			t.Setenv("DATABASE_URL", want)

			if err := LoadDatabase(); err != nil {
				t.Fatalf("LoadDatabase() error = %v", err)
			}
			if got := os.Getenv("DATABASE_URL"); got != want {
				t.Fatalf("DATABASE_URL = %q, want %q", got, want)
			}
		})
	}
}

func TestStateDirMayLinkToDataDir(t *testing.T) {
	dataDir, _ := split(t)
	link := filepath.Join(t.TempDir(), "state")
	if err := os.Symlink(dataDir, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKRIN_STATE_DIR", link)
	writeDatabase(t, filepath.Join(dataDir, "skrin.sqlite"))

	if err := LoadDatabase(); err != nil {
		t.Fatalf("LoadDatabase() error = %v", err)
	}
}

func TestDatabaseURLInDotEnvIsKept(t *testing.T) {
	split(t)
	t.Setenv("APP_BASE_PATH", t.TempDir())
	// A blank variable in the environment would win over .env.
	if err := os.Unsetenv("DATABASE_URL"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(".env", []byte("DATABASE_URL=sqlite:storage/skrin.sqlite\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := LoadDatabase(); err != nil {
		t.Fatalf("LoadDatabase() error = %v", err)
	}
	if got := os.Getenv("DATABASE_URL"); got != "" {
		t.Fatalf("DATABASE_URL = %q, want the one in .env", got)
	}
}

func TestRefusesWhenTheDataDirIsTheWorkingDirectory(t *testing.T) {
	split(t)
	t.Setenv("SKRIN_DATA_DIR", ".")
	writeDatabase(t, "skrin.sqlite")

	if err := LoadDatabase(); err == nil {
		t.Fatalf("LoadDatabase() accepted %s", os.Getenv("DATABASE_URL"))
	}
}

func TestRelativeStateDirIsNotResolvedAgainstTheBasePath(t *testing.T) {
	split(t)
	t.Setenv("SKRIN_STATE_DIR", "state")
	t.Setenv("APP_BASE_PATH", t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if err := LoadDatabase(); err != nil {
		t.Fatalf("LoadDatabase() error = %v", err)
	}
	if got, want := os.Getenv("DATABASE_URL"), "sqlite:"+cwd+"/state/skrin.sqlite"; got != want {
		t.Fatalf("DATABASE_URL = %q, want %q", got, want)
	}
}
