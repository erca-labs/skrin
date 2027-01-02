package services

import (
	"testing"

	"app/internal/realtime"
)

func TestAgentHubCoalescesAndIsolatesUsers(t *testing.T) {
	hub := realtime.NewHub(realtime.Options{})
	defer hub.Close()

	svc := &Services{Realtime: hub}

	subA1 := svc.SubscribeAgent(1, 10, "hash-10")
	subA2 := svc.SubscribeAgent(1, 11, "hash-11")
	subB := svc.SubscribeAgent(2, 20, "hash-20")

	if got := svc.AgentSubscriberCount(); got != 3 {
		t.Fatalf("AgentSubscriberCount() = %d, want 3", got)
	}

	// Burst of notifications coalesces without blocking and reaches only user 1.
	for range 10 {
		svc.NotifyAgentUsers(1)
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
	svc.DisconnectAgentDeviceExceptToken(10, "hash-10-new")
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
	if got := svc.AgentSubscriberCount(); got != 2 {
		t.Fatalf("AgentSubscriberCount() = %d, want 2", got)
	}

	// Calling Close multiple times is safe and cleans up empty user buckets.
	subA1.Close()
	subA1.Close()
	subA2.Close()
	subB.Close()
	if got := svc.AgentSubscriberCount(); got != 0 {
		t.Fatalf("AgentSubscriberCount() = %d, want 0", got)
	}
}
