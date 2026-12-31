package pictures

import (
	"runtime/debug"

	"golang.org/x/sys/unix"
)

// limitMemory makes this process, and avifdec started by it, fail rather than
// use more than n bytes. Without it one huge picture could use up the
// container's memory, which stops Skrin itself.
func limitMemory(n uint64) {
	debug.SetMemoryLimit(int64(n / 10 * 8))
	_ = unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: n, Max: n})
}
