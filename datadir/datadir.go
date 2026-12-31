// Package datadir manages Skrin's data and state directories and persistent encryption key.
package datadir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/crypt"
)

const (
	database = "skrin.sqlite"
	keyFile  = "app.key"
)

// Dir returns SKRIN_DATA_DIR when set.
func Dir() string { return os.Getenv("SKRIN_DATA_DIR") }

// StateDir returns SKRIN_STATE_DIR when set, falling back to SKRIN_DATA_DIR.
func StateDir() string {
	if dir := strings.TrimSpace(os.Getenv("SKRIN_STATE_DIR")); dir != "" {
		return dir
	}
	return Dir()
}

// LoadKey populates APP_KEY from StateDir()/app.key if APP_KEY is unset.
func LoadKey() error {
	dir := StateDir()
	if dir == "" || os.Getenv("APP_KEY") != "" {
		return nil
	}

	path := filepath.Join(dir, keyFile)
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	value := strings.TrimSpace(string(contents))
	if value == "" {
		return fmt.Errorf("%s is empty: restore it from a backup", path)
	}

	return os.Setenv("APP_KEY", value)
}

// Prepare ensures the state directory (and data directory when separate) is
// writable and generates app.key on first boot.
func Prepare() error {
	dir := StateDir()
	if dir == "" {
		return errors.New("set SKRIN_DATA_DIR to the folder where Skrin keeps its data")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return unwritableError(dir, err)
	}
	if dataDir := Dir(); dataDir != "" && dataDir != dir {
		if err := os.MkdirAll(dataDir, 0o750); err != nil {
			return unwritableError(dataDir, err)
		}
		if err := checkWritable(dataDir); err != nil {
			return err
		}
	}

	file, err := os.CreateTemp(dir, ".app.key-*")
	if err != nil {
		return unwritableError(dir, err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	defer func() { _ = file.Close() }()

	if os.Getenv("APP_KEY") != "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, database)); err == nil {
		return fmt.Errorf("%s has a database but no %s: restore the key from a backup, or set APP_KEY", dir, keyFile)
	}

	if _, err := file.WriteString(crypt.GenerateKey(crypt.AES256CBC) + "\n"); err != nil {
		return err
	}
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}

	if err := os.Rename(file.Name(), filepath.Join(dir, keyFile)); err != nil {
		return err
	}

	return LoadKey()
}

func checkWritable(path string) error {
	file, err := os.CreateTemp(path, ".skrin-write-check-*")
	if err != nil {
		return unwritableError(path, err)
	}
	name := file.Name()
	_ = file.Close()
	_ = os.Remove(name)
	return nil
}

func unwritableError(path string, err error) error {
	uid, gid := os.Getuid(), os.Getgid()
	return fmt.Errorf(
		"skrin runs as user %d:%d and can't write to %s: %w (fix permissions on the host folder, e.g. mkdir -p ./data && sudo chown -R %d:%d ./data, or chown -R %d:%d %s)",
		uid, gid, path, err, uid, gid, uid, gid, path,
	)
}
