package realtime

import (
	"testing"
	"time"

	"app/internal/storage"
)

func TestHubMonotonicSeqIsolationAndReplay(t *testing.T) {
	hub := NewHub(Options{HistorySize: 4, SubscriberQueue: 8})
	defer hub.Close()

	subA, helloA, replayA := hub.SubscribeUser(1, "sess-a", 0, "")
	defer subA.Close()
	if helloA.Seq != 0 || helloA.Resync || len(replayA) != 0 {
		t.Fatalf("unexpected initial hello: %+v replay=%d", helloA, len(replayA))
	}

	subB, _, _ := hub.SubscribeUser(2, "sess-b", 0, "")
	defer subB.Close()

	seq1 := hub.PublishToUsers([]int64{1}, Message{Type: TypeFoldersChanged, Payload: FoldersChangedPayload{Action: "upsert", FolderID: 10}})
	seq2 := hub.PublishToUsers([]int64{2}, Message{Type: TypeFoldersChanged, Payload: FoldersChangedPayload{Action: "upsert", FolderID: 20}})
	seq3 := hub.PublishToAllUsers(Message{Type: TypeEngineStatus, Payload: EngineStatusPayload{}})

	if !(seq1 == 1 && seq2 == 2 && seq3 == 3) {
		t.Fatalf("seqs = (%d,%d,%d), want (1,2,3)", seq1, seq2, seq3)
	}

	// User 1 should receive seq1 and seq3, never seq2.
	m1 := recvMsg(t, subA.Messages)
	m3 := recvMsg(t, subA.Messages)
	if m1.Seq != 1 || m3.Seq != 3 {
		t.Fatalf("user 1 got seqs %d, %d, want 1, 3", m1.Seq, m3.Seq)
	}
	select {
	case extra := <-subA.Messages:
		t.Fatalf("user 1 got unexpected extra message: %+v", extra)
	default:
	}

	// Reconnecting user 1 from seq 1 with matching server ID replays only seq 3 (not user 2's seq 2),
	// and advertises since (1) in hello so dropping mid-replay never skips undelivered frames.
	subA2, helloA2, replayA2 := hub.SubscribeUser(1, "sess-a", 1, hub.ServerID())
	defer subA2.Close()
	if helloA2.Resync || helloA2.Seq != 1 {
		t.Fatalf("expected no resync and hello.Seq=1 before replay, got %+v", helloA2)
	}
	if len(replayA2) != 1 || replayA2[0].Seq != 3 {
		t.Fatalf("replayA2 = %+v, want single seq 3", replayA2)
	}

	// Reconnecting from seq=0 WITH a matching server ID must still replay events > 0.
	subZero, helloZero, replayZero := hub.SubscribeUser(1, "sess-a", 0, hub.ServerID())
	defer subZero.Close()
	if helloZero.Resync || len(replayZero) != 2 || replayZero[0].Seq != 1 || replayZero[1].Seq != 3 {
		t.Fatalf("zero-cursor reconnect got hello=%+v replay=%+v", helloZero, replayZero)
	}

	// Reconnecting after server restart (different server ID) forces resync.
	subRestart, helloRestart, replayRestart := hub.SubscribeUser(1, "sess-a", 3, "old-server-id")
	defer subRestart.Close()
	if !helloRestart.Resync || len(replayRestart) != 0 {
		t.Fatalf("expected resync on server restart, got hello=%+v replay=%d", helloRestart, len(replayRestart))
	}

	// Push past HistorySize (4) so since=1 falls out of buffer and forces resync.
	for range 5 {
		hub.PublishToUsers([]int64{2}, Message{Type: TypeDevicesChanged})
	}
	subGap, helloGap, _ := hub.SubscribeUser(1, "sess-a", 1, hub.ServerID())
	defer subGap.Close()
	if !helloGap.Resync {
		t.Fatalf("expected resync when since falls behind replay buffer")
	}
}

func TestHubSlowConsumerSignalsResync(t *testing.T) {
	hub := NewHub(Options{SubscriberQueue: 2})
	defer hub.Close()

	sub, _, _ := hub.SubscribeUser(1, "sess-1", 0, "")
	defer sub.Close()

	for range 5 {
		hub.PublishToUsers([]int64{1}, Message{Type: TypeDevicesChanged})
	}

	// Overflow drains stale queued messages before signaling resync.
	if len(sub.Messages) != 0 {
		t.Fatalf("expected stale queued messages to be drained on overflow, got %d", len(sub.Messages))
	}
	select {
	case <-sub.Resync:
	default:
		t.Fatal("expected Resync signal after subscriber queue overflow")
	}
}

func TestHubCoalesceDropsDeletedRenameTargetAndPurgesRevokedFolderHistory(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  25 * time.Millisecond,
		MaxCoalesceWait: 100 * time.Millisecond,
	})
	defer hub.Close()

	sub, _, _ := hub.SubscribeUser(1, "sess-1", 0, "")
	defer sub.Close()

	// Rename A -> B then delete B in the same burst must not keep stale rename A -> B.
	hub.PublishFolderEntries([]int64{1, 2}, "tab-1", FolderEntriesPayload{
		FolderID:   9,
		FolderName: "Shared",
		Upserts:    []storage.Entry{{Name: "B", Path: "B", Kind: "file", Size: 10}},
		Removed:    []string{"A"},
		Renames:    []RenameDelta{{From: "A", To: "B"}},
	})
	hub.PublishFolderEntries([]int64{1, 2}, "tab-1", FolderEntriesPayload{
		FolderID:   9,
		FolderName: "Shared",
		Removed:    []string{"B"},
	})

	// Revoke user 2's access to folder 9 BEFORE the pending batch flushes!
	hub.RevokeFolderAccess(9, []int64{2}, ReasonFolderUnshared)

	msg := recvMsgTimeout(t, sub.Messages, time.Second)
	p := msg.Payload.(FolderEntriesPayload)
	if len(p.Renames) != 0 {
		t.Fatalf("expected stale rename A->B pruned after deleting B, got %+v", p.Renames)
	}

	// Disconnected user 2 reconnecting from seq=0 must receive folder removal and NEVER folder 9 entries.
	sub2, hello2, replay2 := hub.SubscribeUser(2, "sess-2", 0, hub.ServerID())
	defer sub2.Close()
	if hello2.Resync {
		t.Fatalf("unexpected resync: %+v", hello2)
	}
	sawRemoval := false
	for _, rm := range replay2 {
		if rm.Type == TypeFolderEntries {
			t.Fatalf("revoked user 2 received leaked folder entries in replay: %+v", rm)
		}
		if rm.Type == TypeFoldersChanged {
			fp := rm.Payload.(FoldersChangedPayload)
			if fp.Action == "remove" && fp.FolderID == 9 {
				sawRemoval = true
			}
		}
	}
	if !sawRemoval {
		t.Fatalf("expected disconnected revoked user 2 to receive folder removal in replay, got %+v", replay2)
	}
}

func TestHubCoalescesFolderEntryBursts(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  25 * time.Millisecond,
		MaxCoalesceWait: 100 * time.Millisecond,
	})
	defer hub.Close()

	sub, _, _ := hub.SubscribeUser(1, "sess-1", 0, "")
	defer sub.Close()

	size1 := int64(100)
	size2 := int64(250)
	hub.PublishFolderEntries([]int64{1}, "", FolderEntriesPayload{
		FolderID:    5,
		FolderName:  "Photos",
		Upserts:     []storage.Entry{{Name: "a.jpg", Path: "a.jpg", Kind: "file", Size: 100}},
		FolderBytes: &size1,
		DirSizes:    map[string]int64{"": 100},
		Summary:     &ChangeSummary{Action: "added", Count: 1, Name: "a.jpg"},
	})
	hub.PublishFolderEntries([]int64{1}, "", FolderEntriesPayload{
		FolderID:    5,
		FolderName:  "Photos",
		Upserts:     []storage.Entry{{Name: "b.jpg", Path: "b.jpg", Kind: "file", Size: 150}},
		Removed:     []string{"old.jpg"},
		Renames:     []RenameDelta{{From: "old.jpg", To: "b.jpg"}},
		FolderBytes: &size2,
		DirSizes:    map[string]int64{"": 250},
		Summary:     &ChangeSummary{Action: "changed", Count: 1, Name: "b.jpg"},
	})
	// Different origin must NOT coalesce with the remote burst above.
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID:   5,
		FolderName: "Photos",
		Upserts:    []storage.Entry{{Name: "c.jpg", Path: "c.jpg", Kind: "file", Size: 10}},
		Summary:    &ChangeSummary{Action: "added", Count: 1, Name: "c.jpg"},
	})

	got := []Message{
		recvMsgTimeout(t, sub.Messages, time.Second),
		recvMsgTimeout(t, sub.Messages, time.Second),
	}
	var remotePayload FolderEntriesPayload
	var tabPayload FolderEntriesPayload
	for _, m := range got {
		if m.Type != TypeFolderEntries {
			t.Fatalf("unexpected message type: %s", m.Type)
		}
		p := m.Payload.(FolderEntriesPayload)
		if m.Origin == "" {
			remotePayload = p
		} else if m.Origin == "tab-a" {
			tabPayload = p
		}
	}

	if len(remotePayload.Upserts) != 2 || len(remotePayload.Removed) != 1 || remotePayload.Removed[0] != "old.jpg" {
		t.Fatalf("unexpected coalesced remote payload: %+v", remotePayload)
	}
	if remotePayload.FolderBytes == nil || *remotePayload.FolderBytes != 250 {
		t.Fatalf("expected latest folder bytes 250, got %+v", remotePayload.FolderBytes)
	}
	if remotePayload.Summary == nil || remotePayload.Summary.Count != 2 || remotePayload.Summary.Action != "changed" {
		t.Fatalf("unexpected coalesced summary: %+v", remotePayload.Summary)
	}
	if len(tabPayload.Upserts) != 1 || tabPayload.Upserts[0].Path != "c.jpg" {
		t.Fatalf("unexpected tab-a payload: %+v", tabPayload)
	}
}

func TestHubRevocationsAndShutdown(t *testing.T) {
	hub := NewHub(Options{})

	sub1, _, _ := hub.SubscribeUser(1, "sess-1", 0, "")
	sub2, _, _ := hub.SubscribeUser(1, "sess-2", 0, "")
	subOther, _, _ := hub.SubscribeUser(2, "sess-3", 0, "")
	shareSub, _, _ := hub.SubscribeShare(99, 0, "")
	agentSub := hub.SubscribeAgent(1, 50, "tok")

	// Revoking session 1 closes only sub1.
	hub.RevokeSession(1, "sess-1", ReasonSessionRevoked)
	rev := recvRevoked(t, sub1.Revoked)
	if rev.Scope != ScopeSession || rev.Reason != ReasonSessionRevoked {
		t.Fatalf("unexpected session revocation: %+v", rev)
	}
	select {
	case <-sub2.Closed:
		t.Fatal("sess-2 should stay open when only sess-1 is revoked")
	default:
	}

	// Revoking folder access sends folder scope and closes affected user's WS.
	hub.RevokeFolderAccess(7, []int64{2}, ReasonFolderUnshared)
	revFolder := recvRevoked(t, subOther.Revoked)
	if revFolder.Scope != ScopeFolder || revFolder.FolderID != 7 || revFolder.Reason != ReasonFolderUnshared {
		t.Fatalf("unexpected folder revocation: %+v", revFolder)
	}

	// Revoking share closes share subscriber.
	hub.RevokeShare(99, ReasonShareDeleted)
	revShare := recvRevoked(t, shareSub.Revoked)
	if revShare.Scope != ScopeShare || revShare.Reason != ReasonShareDeleted {
		t.Fatalf("unexpected share revocation: %+v", revShare)
	}

	// Revoking user 1 closes both WS sub2 and agent stream.
	hub.RevokeUser(1, ReasonAccountBlocked)
	revUser := recvRevoked(t, sub2.Revoked)
	if revUser.Scope != ScopeAccount || revUser.Reason != ReasonAccountBlocked {
		t.Fatalf("unexpected account revocation: %+v", revUser)
	}
	select {
	case <-agentSub.Closed:
	default:
		t.Fatal("expected agent stream closed on user revoke")
	}

	// Hub.Close cleans up cleanly and rejects future subscriptions as already closed.
	hub.Close()
	if hub.UserSubscriberCount() != 0 || hub.ShareSubscriberCount() != 0 || hub.AgentSubscriberCount() != 0 {
		t.Fatal("expected zero subscribers after Close")
	}
	afterSub, _, _ := hub.SubscribeUser(3, "sess-after", 0, "")
	select {
	case <-afterSub.Closed:
	default:
		t.Fatal("expected subscription on closed hub to be closed immediately")
	}
}

func recvMsg(t *testing.T, ch <-chan Message) Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	default:
		t.Fatal("expected message immediately")
		return Message{}
	}
}

func recvMsgTimeout(t *testing.T, ch <-chan Message, d time.Duration) Message {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(d):
		t.Fatalf("timed out after %s waiting for message", d)
		return Message{}
	}
}

func recvRevoked(t *testing.T, ch <-chan RevokedPayload) RevokedPayload {
	t.Helper()
	select {
	case r := <-ch:
		return r
	default:
		t.Fatal("expected revocation payload immediately")
		return RevokedPayload{}
	}
}
