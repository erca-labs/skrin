package datadir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/config"
)

// LoadDatabase points DATABASE_URL at StateDir()/skrin.sqlite if it is unset.
// It fails when Skrin would leave an existing database in the data or state
// directory behind, since it would then start empty and open for setup.
func LoadDatabase() error {
	dir := StateDir()
	if dir == "" {
		return nil
	}
	// These directories are relative to the working directory, but a relative
	// DATABASE_URL isn't, so the default has to be absolute.
	path, err := filepath.Abs(filepath.Join(dir, database))
	if err != nil {
		return err
	}
	places := []string{path}
	if dataDir := Dir(); dataDir != "" {
		inData, err := filepath.Abs(filepath.Join(dataDir, database))
		if err != nil {
			return err
		}
		places = append(places, inData)
	}

	root := config.Root()
	env := config.ReadEnv(root)
	if err := env.Err(); err != nil {
		return err
	}
	url := env.String("DATABASE_URL", "")
	chosen := url != ""
	if chosen {
		basePath := env.String("APP_BASE_PATH", ".")
		if !filepath.IsAbs(basePath) {
			basePath = filepath.Join(root, basePath)
		}
		var ok bool
		if path, ok = sqlitePath(url, basePath); !ok {
			return nil
		}
	}

	used, err := stat(path)
	if err != nil {
		return err
	}
	for _, other := range places {
		found, err := stat(other)
		if err != nil {
			return err
		}
		if found == nil || (used != nil && (chosen || os.SameFile(used, found))) {
			continue
		}
		if used != nil {
			return fmt.Errorf("there is a database in both %s and %s: move the one you don't use to another folder, or set DATABASE_URL to the one to use", path, other)
		}
		return fmt.Errorf("skrin is set to keep its database in %s, but there is none there and there is one in %s: move it as the README says under \"Data on a NAS\", or set DATABASE_URL=sqlite:%s to keep using it where it is", path, other, other)
	}

	if chosen {
		return nil
	}
	return os.Setenv("DATABASE_URL", "sqlite:"+path)
}

// sqlitePath returns the file a sqlite: URL names, resolved like the framework
// does. It's false for other databases and for one in memory.
func sqlitePath(url, basePath string) (string, bool) {
	rest, ok := strings.CutPrefix(url, "sqlite:")
	if !ok {
		return "", false
	}
	path, _, _ := strings.Cut(strings.TrimPrefix(rest, "//"), "?")
	if path == ":memory:" {
		return "", false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(basePath, path)
	}
	return path, true
}

// stat returns nil when there is no file at path.
func stat(path string) (fs.FileInfo, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}
