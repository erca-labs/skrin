package storage

import (
	"errors"
	"io/fs"
	"os"
	"sync"
	"syscall"
)

var (
	// Variables so tests can stand in for filesystems that lack these.
	exclusiveRename = renameExclusive
	hardLink        = os.Link

	// checkedRename keeps our own writers apart where the filesystem can't.
	checkedRename sync.Mutex
)

// MoveNoReplace renames src to dst and answers fs.ErrExist instead of replacing anything there.
// It is atomic where the filesystem allows it, which includes against other programs such as Syncthing.
func MoveNoReplace(src, dst string) error {
	err := exclusiveRename(src, dst)
	// NFS, for one, answers EINVAL to the flag, and some sandboxes EPERM to the call.
	if err == nil || !unsupported(err) && !errors.Is(err, syscall.EINVAL) {
		return err
	}

	// A hard link can't replace anything either. Directories can't have one.
	err = hardLink(src, dst)
	if err == nil {
		if err := os.Remove(src); err != nil {
			return errors.Join(err, os.Remove(dst))
		}

		return nil
	}
	if !unsupported(err) {
		return err
	}

	// Neither works here (exFAT, some SMB and FUSE mounts), so check and then rename.
	checkedRename.Lock()
	defer checkedRename.Unlock()

	if _, err := os.Lstat(dst); err == nil {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: fs.ErrExist}
	} else if !os.IsNotExist(err) {
		return err
	}

	return os.Rename(src, dst)
}

// unsupported says that the filesystem or the system can't do an operation at all.
func unsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, syscall.EPERM)
}
