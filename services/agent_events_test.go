package services

import (
	"testing"
)

func TestAgentHubCoalescesAndIsolatesUsers(t *testing.T) {
	hub := newAgentHub()

	subA1 := hub.subscribe(1, 10, "hash-10")
	subA2 := hub.subscribe(1, 11, "hash-11")
	subB := hub.subscribe(2, 20, "hash-20")

	if got := hub.subscriberCount(); got != 3 {
		t.Fatalf("subscriberCount() = %d, want 3", got)
	}

	// Burst of notifications coalesces without blocking and reaches only user 1.
	for range 10 {
		hub.notifyUsers(1)
	}
	for i, sub := range []*AgentSubscription{subA1, subA2} {
		select {
		case <-sub.Updates:
		default:
			t.Fatalf("subscriber A%d missed update", i+1)
		}
		select {
		case <-sub.Updates:
			t.Fatalf("subscriber A%d received uncoalesced duplicate update", i+1)
		default:
		}
	}
	select {
	case <-subB.Updates:
		t.Fatal("unrelated user B received user A's notification")
	default:
	}

	// Re-pair revokes only streams with an old token hash.
	hub.disconnectDevice(10, "hash-10-new")
	select {
	case <-subA1.Closed:
	default:
		t.Fatal("expected subA1 closed after token replacement")
	}
	select {
	case <-subA2.Closed:
		t.Fatal("subA2 should remain open when device 10 is re-paired")
	default:
	}
	if got := hub.subscriberCount(); got != 2 {
		t.Fatalf("subscriberCount() = %d, want 2", got)
	}

	// Calling Close multiple times is safe and cleans up empty user buckets.
	subA1.Close()
	subA1.Close()
	subA2.Close()
	subB.Close()
	if got := hub.subscriberCount(); got != 0 {
		t.Fatalf("subscriberCount() = %d, want 0", got)
	}
	if len(hub.byUser) != 0 {
		t.Fatalf("byUser map leaked empty entries: %d", len(hub.byUser))
	}
}
