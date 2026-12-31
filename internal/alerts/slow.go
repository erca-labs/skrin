package alerts

import (
	"sync"
	"time"
)

// LookTimeout is how long a page or check waits for one look at a disk,
// which may be a slow network disk.
const LookTimeout = 2 * time.Second

var (
	busyMu sync.Mutex
	busy   = map[string]bool{}
)

// Within runs fn and waits at most d for it. A look that's still stuck from
// an earlier call isn't started again, so a hung disk never piles up
// goroutines. ok is false when fn didn't finish in time.
func Within[T any](key string, d time.Duration, fn func() T) (T, bool) {
	var zero T
	busyMu.Lock()
	if busy[key] {
		busyMu.Unlock()
		return zero, false
	}
	busy[key] = true
	busyMu.Unlock()

	done := make(chan T, 1)
	go func() {
		defer func() {
			busyMu.Lock()
			delete(busy, key)
			busyMu.Unlock()
		}()
		done <- fn()
	}()

	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case v := <-done:
		return v, true
	case <-timer.C:
		return zero, false
	}
}
