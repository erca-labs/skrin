// Package handover lets a new Skrin serve pages while the old one still runs
// Syncthing and background work, so a deploy can replace one with the other.
package handover

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	lockFile = ".skrin-leader.lock"

	// MarkerEnv names the file that says this Skrin is waiting for the lock.
	// It is local to one container, unlike the lock, which both share.
	MarkerEnv = "SKRIN_STANDBY_FILE"
)

// Lock is held by the one Skrin that runs Syncthing and background work. The
// system releases it when the process exits, however it exits.
type Lock struct{ file *os.File }

// Acquire waits until this process holds the lock in dir. It calls waiting
// once if another process holds it.
func Acquire(ctx context.Context, dir string, waiting func()) (*Lock, error) {
	file, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{file: file}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = file.Close()
			return nil, err
		}
		if waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// Release gives the lock to whoever waits for it.
func (l *Lock) Release() { _ = l.file.Close() }

// Standby reports whether this Skrin is waiting for another to hand over.
func Standby() bool {
	path := os.Getenv(MarkerEnv)
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
