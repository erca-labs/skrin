//go:build unix

package storage

import (
	"math"
	"syscall"
)

// DiskUsage returns free and total bytes on the filesystem containing the box root.
func (b *Box) DiskUsage() (DiskUsage, bool) {
	return DiskUsageAt(b.root)
}

// DiskUsageAt returns free and total bytes on the filesystem containing path.
func DiskUsageAt(path string) (DiskUsage, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskUsage{}, false
	}

	bsize := uint64(st.Bsize)
	if bsize == 0 || st.Blocks == 0 {
		return DiskUsage{}, false
	}

	return DiskUsage{
		FreeBytes:  clampInt64(st.Bavail, bsize),
		TotalBytes: clampInt64(st.Blocks, bsize),
	}, true
}

func clampInt64(blocks, bsize uint64) int64 {
	if blocks > math.MaxInt64/bsize {
		return math.MaxInt64
	}

	return int64(blocks * bsize)
}

// SameDisk reports whether a and b are on one filesystem. ok is false when
// either can't be looked at.
func SameDisk(a, b string) (same, ok bool) {
	var sa, sb syscall.Stat_t
	if syscall.Stat(a, &sa) != nil || syscall.Stat(b, &sb) != nil {
		return false, false
	}

	return sa.Dev == sb.Dev, true
}
