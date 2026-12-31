//go:build !unix

package storage

// DiskUsage returns false on platforms where statfs is unavailable.
func (b *Box) DiskUsage() (DiskUsage, bool) {
	return DiskUsage{}, false
}

// DiskUsageAt returns false on platforms where statfs is unavailable.
func DiskUsageAt(string) (DiskUsage, bool) {
	return DiskUsage{}, false
}

// SameDisk can't tell on platforms without stat device numbers.
func SameDisk(a, b string) (same, ok bool) {
	return a == b, true
}
