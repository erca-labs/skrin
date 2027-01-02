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

func TestHubRevokeFolderPurgesTrashAndSharesFromReplay(t *testing.T) {
	hub := NewHub(Options{HistorySize: 32})
	defer hub.Close()

	// Publish folder-scoped trash and shares events for users 1 and 2 on folder 10,
	// plus an unrelated event on folder 20.
	hub.PublishToUsers([]int64{1, 2}, Message{
		Type: TypeTrashChanged,
		Payload: TrashChangedPayload{
			FolderID: 10,
			Upserts: []TrashItemPayload{{
				ID: 1, FolderID: 10, Name: "secret.txt", OriginalPath: "secret.txt",
			}},
		},
	})
	hub.PublishToUsers([]int64{1, 2}, Message{
		Type: TypeSharesChanged,
		Payload: SharesChangedPayload{
			FolderID: 10,
			Upserts: []ShareItemPayload{{
				ID: 7, FolderID: 10, Name: "secret.txt", URL: "/s/secret-slug",
			}},
		},
	})
	hub.PublishToUsers([]int64{1, 2}, Message{
		Type: TypeSharesChanged,
		Payload: SharesChangedPayload{
			FolderID: 20,
			Upserts: []ShareItemPayload{{
				ID: 8, FolderID: 20, Name: "public.txt", URL: "/s/other-slug",
			}},
		},
	})

	// Revoke user 2 from folder 10.
	hub.RevokeFolderAccess(10, []int64{2}, ReasonFolderUnshared)

	// User 2 reconnects from seq 0 with server ID: must NOT receive folder 10 trash/share events,
	// MUST still receive folder 20 share event and folder 10 removal event.
	sub2, info2, replay2 := hub.SubscribeUser(2, "s2", 0, hub.ServerID())
	defer sub2.Close()
	if info2.Resync {
		t.Fatalf("unexpected resync: %+v", info2)
	}
	for _, m := range replay2 {
		switch p := m.Payload.(type) {
		case TrashChangedPayload:
			if p.FolderID == 10 {
				t.Fatalf("leaked folder 10 trash event after revocation: %+v", m)
			}
		case SharesChangedPayload:
			if p.FolderID == 10 {
				t.Fatalf("leaked folder 10 share event after revocation: %+v", m)
			}
		}
	}
	if len(replay2) != 2 {
		t.Fatalf("expected 2 replay frames (folder 20 share + folder 10 remove), got %d: %+v", len(replay2), replay2)
	}
}

func TestHubStaleAudienceGenRejectedAfterRevokeAndRegrantWorks(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  10 * time.Millisecond,
		MaxCoalesceWait: 20 * time.Millisecond,
	})
	defer hub.Close()

	// Capture audience generation before revocation.
	staleGen := hub.AudienceGen()

	// Revoke user 2 from folder 10.
	hub.RevokeFolderAccess(10, []int64{2}, ReasonFolderUnshared)

	// Subscribe user 1 and user 2 (e.g. user 2 reconnected with an active account).
	sub1, _, _ := hub.SubscribeUser(1, "s1", 0, "")
	defer sub1.Close()
	sub2, _, _ := hub.SubscribeUser(2, "s2", 0, "")
	defer sub2.Close()

	// Stale publish using staleGen must deliver to user 1 only, NOT user 2.
	hub.PublishFolderEntriesWithGen([]int64{1, 2}, staleGen, hub.RecoveryEpoch(), "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Removed:  []string{"private.txt"},
	})

	msg1 := recvMsgTimeout(t, sub1.Messages, time.Second)
	if msg1.Type != TypeFolderEntries {
		t.Fatalf("user 1 got %s, want folder.entries", msg1.Type)
	}
	select {
	case leaked := <-sub2.Messages:
		t.Fatalf("user 2 received stale-audience folder update after revocation: %+v", leaked)
	case <-time.After(60 * time.Millisecond):
	}

	// Simulate re-grant: a fresh AudienceGen captured AFTER revocation delivers to user 2 again.
	freshGen := hub.AudienceGen()
	hub.PublishFolderEntriesWithGen([]int64{1, 2}, freshGen, hub.RecoveryEpoch(), "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Removed:  []string{"regranted.txt"},
	})

	_ = recvMsgTimeout(t, sub1.Messages, time.Second)
	msg2 := recvMsgTimeout(t, sub2.Messages, time.Second)
	if msg2.Type != TypeFolderEntries {
		t.Fatalf("user 2 after re-grant got %s, want folder.entries", msg2.Type)
	}
}

func TestHubCoalesceNestedRenameFlushesSequentially(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  40 * time.Millisecond,
		MaxCoalesceWait: 120 * time.Millisecond,
	})
	defer hub.Close()

	sub, _, _ := hub.SubscribeUser(1, "s1", 0, "")
	defer sub.Close()

	// Nested rename: A -> B followed by B/x -> D/x must flush sequentially.
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "A", To: "B"}},
	})
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "B/x", To: "D/x"}},
	})

	first := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	second := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	if len(first.Renames) != 1 || first.Renames[0] != (RenameDelta{From: "A", To: "B"}) {
		t.Fatalf("first rename batch = %+v, want [A->B]", first.Renames)
	}
	if len(second.Renames) != 1 || second.Renames[0] != (RenameDelta{From: "B/x", To: "D/x"}) {
		t.Fatalf("second rename batch = %+v, want [B/x->D/x]", second.Renames)
	}

	// Chained rename X -> Y then Y -> Z flushes sequentially so a viewer who opened Y follows Y -> Z.
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "X", To: "Y"}},
	})
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "Y", To: "Z"}},
	})
	chain1 := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	chain2 := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	if len(chain1.Renames) != 1 || chain1.Renames[0] != (RenameDelta{From: "X", To: "Y"}) {
		t.Fatalf("chain batch 1 = %+v, want [X->Y]", chain1.Renames)
	}
	if len(chain2.Renames) != 1 || chain2.Renames[0] != (RenameDelta{From: "Y", To: "Z"}) {
		t.Fatalf("chain batch 2 = %+v, want [Y->Z]", chain2.Renames)
	}

	// Name swap A -> tmp, B -> A, tmp -> B delivers three sequential batches without collapsing.
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "A", To: "tmp"}},
	})
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "B", To: "A"}},
	})
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Renames:  []RenameDelta{{From: "tmp", To: "B"}},
	})
	swap1 := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	swap2 := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	swap3 := recvMsgTimeout(t, sub.Messages, time.Second).Payload.(FolderEntriesPayload)
	if len(swap1.Renames) != 1 || swap1.Renames[0] != (RenameDelta{From: "A", To: "tmp"}) ||
		len(swap2.Renames) != 1 || swap2.Renames[0] != (RenameDelta{From: "B", To: "A"}) ||
		len(swap3.Renames) != 1 || swap3.Renames[0] != (RenameDelta{From: "tmp", To: "B"}) {
		t.Fatalf("swap batches = %+v / %+v / %+v", swap1.Renames, swap2.Renames, swap3.Renames)
	}
}

func TestHubRequestResyncAllSignalsSubscribersAndInvalidatesReplay(t *testing.T) {
	hub := NewHub(Options{HistorySize: 16})
	defer hub.Close()

	seqBefore := hub.PublishToUsers([]int64{1}, Message{Type: TypeDevicesChanged})

	userSub, _, _ := hub.SubscribeUser(1, "s1", 0, "")
	defer userSub.Close()
	shareSub, _, _ := hub.SubscribeShare(5, 0, "")
	defer shareSub.Close()

	hub.RequestResyncAll()

	select {
	case <-userSub.Resync:
	default:
		t.Fatal("expected user subscriber resync signal")
	}
	select {
	case <-shareSub.Resync:
	default:
		t.Fatal("expected share subscriber resync signal")
	}

	// Offline client reconnecting with seqBefore must receive Resync=true.
	offlineSub, info, replay := hub.SubscribeUser(1, "s2", seqBefore, hub.ServerID())
	defer offlineSub.Close()
	if !info.Resync || len(replay) != 0 {
		t.Fatalf("expected resync for offline client after RequestResyncAll, got info=%+v replay=%d", info, len(replay))
	}
}

func TestHubRequestResyncAllDiscardsPendingBatches(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  40 * time.Millisecond,
		MaxCoalesceWait: 100 * time.Millisecond,
	})
	defer hub.Close()

	userSub, _, _ := hub.SubscribeUser(1, "s1", 0, "")
	defer userSub.Close()
	shareSub, _, _ := hub.SubscribeShare(5, 0, "")
	defer shareSub.Close()

	// Queue pending folder and share batches that haven't flushed yet.
	hub.PublishFolderEntries([]int64{1}, "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Removed:  []string{"stale.txt"},
	})
	hub.PublishShareEntries(5, "tab-a", ShareEntriesPayload{
		Kind:    "dir",
		Removed: []string{"stale.txt"},
	})

	// RequestResyncAll must discard both pending batches so their timers never publish stale deltas.
	hub.RequestResyncAll()

	select {
	case <-userSub.Resync:
	default:
		t.Fatal("expected user resync signal")
	}
	select {
	case <-shareSub.Resync:
	default:
		t.Fatal("expected share resync signal")
	}

	// Wait past debounceWindow and verify no stale messages flush.
	select {
	case msg := <-userSub.Messages:
		t.Fatalf("stale pending folder batch flushed after RequestResyncAll: %+v", msg)
	case msg := <-shareSub.Messages:
		t.Fatalf("stale pending share batch flushed after RequestResyncAll: %+v", msg)
	case <-time.After(90 * time.Millisecond):
	}
}

func TestHubDemoteFolderMemberPurgesEditorOnlyAndPreservesViewerEntries(t *testing.T) {
	hub := NewHub(Options{
		HistorySize:     32,
		DebounceWindow:  10 * time.Millisecond,
		MaxCoalesceWait: 20 * time.Millisecond,
	})
	defer hub.Close()

	genBeforeDemote := hub.AudienceGen()

	// Publish editor-only events AND a viewer-visible folder.entries event for user 2.
	hub.PublishToEditorsForFolder([]int64{1, 2}, 10, genBeforeDemote, Message{
		Type:    TypeTrashChanged,
		Payload: TrashChangedPayload{FolderID: 10, RemovedIDs: []int64{1}},
	})
	hub.PublishToEditorsForFolder([]int64{1, 2}, 10, genBeforeDemote, Message{
		Type:    TypeHistoryChanged,
		Payload: HistoryChangedPayload{FolderID: 10},
	})
	hub.PublishToEditorsForFolder([]int64{1, 2}, 10, genBeforeDemote, Message{
		Type:    TypeConflictsChanged,
		Payload: ConflictsChangedPayload{FolderID: 10},
	})
	hub.PublishToUsersForFolder([]int64{1, 2}, 10, genBeforeDemote, Message{
		Type:    TypeFolderEntries,
		Payload: FolderEntriesPayload{FolderID: 10, Removed: []string{"visible.txt"}},
	})

	sub2, _, _ := hub.SubscribeUser(2, "s2", 0, "")
	defer sub2.Close()

	// Demote user 2 to viewer on folder 10.
	hub.DemoteFolderMember(10, 2)

	// Socket must NOT be revoked or closed.
	select {
	case rev := <-sub2.Revoked:
		t.Fatalf("demotion must not revoke socket, got %+v", rev)
	case <-sub2.Closed:
		t.Fatal("demotion must not close socket")
	default:
	}

	// Stale-audience editor-only publish must be dropped for user 2.
	hub.PublishToEditorsForFolder([]int64{2}, 10, genBeforeDemote, Message{
		Type:    TypeHistoryChanged,
		Payload: HistoryChangedPayload{FolderID: 10},
	})
	select {
	case leaked := <-sub2.Messages:
		t.Fatalf("demoted user received stale editor-only event: %+v", leaked)
	case <-time.After(30 * time.Millisecond):
	}

	// Viewer-visible folder.entries with genBeforeDemote still delivers to user 2.
	hub.PublishFolderEntriesWithGen([]int64{2}, genBeforeDemote, hub.RecoveryEpoch(), "tab-a", FolderEntriesPayload{
		FolderID: 10,
		Removed:  []string{"still-visible.txt"},
	})
	msg := recvMsgTimeout(t, sub2.Messages, time.Second)
	if msg.Type != TypeFolderEntries {
		t.Fatalf("demoted viewer got %s, want folder.entries", msg.Type)
	}

	// Reconnecting user 2 from seq 0 must replay folder.entries ONLY (no trash/history/conflicts).
	reconn, _, replay := hub.SubscribeUser(2, "s2b", 0, hub.ServerID())
	defer reconn.Close()
	for _, m := range replay {
		if m.Type == TypeTrashChanged || m.Type == TypeHistoryChanged || m.Type == TypeConflictsChanged {
			t.Fatalf("demoted user replayed editor-only event %s: %+v", m.Type, m)
		}
	}
	if len(replay) != 2 {
		t.Fatalf("expected 2 folder.entries replay frames for demoted viewer, got %d: %+v", len(replay), replay)
	}
}

func TestHubRecoveryEpochFencesStalePublish(t *testing.T) {
	hub := NewHub(Options{
		DebounceWindow:  10 * time.Millisecond,
		MaxCoalesceWait: 20 * time.Millisecond,
	})
	defer hub.Close()

	sub, _, _ := hub.SubscribeUser(1, "s1", 0, "")
	defer sub.Close()

	staleEpoch := hub.RecoveryEpoch()
	gen := hub.AudienceGen()

	// Recovery resync advances recoveryEpoch.
	hub.RequestResyncAll()
	<-sub.Resync

	// Delayed publish captured before recovery must be dropped.
	staleBytes := int64(10)
	hub.PublishFolderEntriesWithGen([]int64{1}, gen, staleEpoch, "tab-a", FolderEntriesPayload{
		FolderID:    10,
		FolderBytes: &staleBytes,
		Removed:     []string{"old.txt"},
	})
	select {
	case leaked := <-sub.Messages:
		t.Fatalf("pre-recovery publish was not fenced: %+v", leaked)
	case <-time.After(60 * time.Millisecond):
	}

	// Fresh publish captured AFTER recovery delivers normally.
	freshBytes := int64(20)
	hub.PublishFolderEntriesWithGen([]int64{1}, hub.AudienceGen(), hub.RecoveryEpoch(), "tab-a", FolderEntriesPayload{
		FolderID:    10,
		FolderBytes: &freshBytes,
		Removed:     []string{"new.txt"},
	})
	msg := recvMsgTimeout(t, sub.Messages, time.Second)
	if msg.Type != TypeFolderEntries {
		t.Fatalf("fresh publish got %s, want folder.entries", msg.Type)
	}
}
