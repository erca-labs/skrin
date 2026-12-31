package handover_test

import (
	"context"
	"testing"
	"time"

	"app/internal/handover"
)

func TestSecondSkrinWaitsUntilTheFirstReleases(t *testing.T) {
	dir := t.TempDir()
	first, err := handover.Acquire(t.Context(), dir, func() { t.Error("the first should not wait") })
	if err != nil {
		t.Fatal(err)
	}

	waiting, acquired := make(chan struct{}), make(chan error, 1)
	go func() {
		second, err := handover.Acquire(context.Background(), dir, func() { close(waiting) })
		if err == nil {
			second.Release()
		}
		acquired <- err
	}()

	<-waiting
	select {
	case <-acquired:
		t.Fatal("the second took a held lock")
	case <-time.After(300 * time.Millisecond):
	}

	first.Release()
	select {
	case err := <-acquired:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the second never took the released lock")
	}
}

func TestWaitingEndsWhenStopped(t *testing.T) {
	dir := t.TempDir()
	first, err := handover.Acquire(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()

	ctx, cancel := context.WithCancel(t.Context())
	if _, err := handover.Acquire(ctx, dir, cancel); err == nil {
		t.Fatal("expected waiting to stop with the context")
	}
}
