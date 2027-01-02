package realtime

import (
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultHistorySize     = 512
	defaultSubscriberQueue = 64
	defaultDebounceWindow  = 150 * time.Millisecond
	defaultMaxCoalesceWait = 500 * time.Millisecond
)

// Options configures a realtime Hub.
type Options struct {
	HistorySize     int
	SubscriberQueue int
	DebounceWindow  time.Duration
	MaxCoalesceWait time.Duration
}

// HelloInfo summarizes the hub cursor and whether the client needs a catch-up refresh.
type HelloInfo struct {
	Seq      uint64
	ServerID string
	Resync   bool
}

// UserSubscription delivers live realtime events to one authenticated browser WebSocket.
type UserSubscription struct {
	// Messages receives ordered realtime events authorized for this user.
	Messages <-chan Message
	// Resync receives a coalesced signal if the subscriber fell behind and missed an event.
	Resync <-chan struct{}
	// Revoked receives a single revocation payload before the hub closes this subscription.
	Revoked <-chan RevokedPayload
	// Closed is closed when the hub shuts down or revokes this subscription.
	Closed <-chan struct{}
	// SessionID returns the subscriber's current session ID (updated across session regeneration).
	SessionID func() string
	// Close unsubscribes and releases resources. Safe to call more than once.
	Close func()
}

// ShareSubscription delivers live realtime events to one public share WebSocket (/s/{slug}/ws).
type ShareSubscription struct {
	Messages <-chan Message
	Resync   <-chan struct{}
	Revoked  <-chan RevokedPayload
	Closed   <-chan struct{}
	Close    func()
}

// AgentSubscription delivers push notifications to one connected skrin-agent SSE stream.
type AgentSubscription struct {
	// Updates receives a coalesced signal whenever the device's visible folders
	// or folder metadata may have changed on the server.
	Updates <-chan struct{}
	// Closed is closed when the server revokes this stream (device removed,
	// token replaced on re-pair, or account blocked/removed).
	Closed <-chan struct{}
	// Close unsubscribes and releases resources. Safe to call more than once.
	Close func()
}

type userSubscriber struct {
	userID    int64
	sessionMu sync.RWMutex
	sessionID string
	messages  chan Message
	resync    chan struct{}
	revoked   chan RevokedPayload
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *userSubscriber) getSessionID() string {
	s.sessionMu.RLock()
	defer s.sessionMu.RUnlock()
	return s.sessionID
}

func (s *userSubscriber) setSessionID(id string) {
	s.sessionMu.Lock()
	s.sessionID = id
	s.sessionMu.Unlock()
}

func (s *userSubscriber) revoke(payload RevokedPayload) {
	s.closeOnce.Do(func() {
		select {
		case s.revoked <- payload:
		default:
		}
		close(s.closed)
	})
}

func (s *userSubscriber) shutdown() {
	s.closeOnce.Do(func() {
		close(s.closed)
	})
}

func (s *userSubscriber) enqueue(msg Message) {
	if len(s.resync) > 0 {
		return
	}
	select {
	case s.messages <- msg:
	default:
		// Drain older queued frames so stale pre-overflow frames cannot be applied
		// after the client's resync catch-up refresh.
		for {
			select {
			case <-s.messages:
			default:
				select {
				case s.resync <- struct{}{}:
				default:
				}
				return
			}
		}
	}
}

type shareSubscriber struct {
	shareID   int64
	messages  chan Message
	resync    chan struct{}
	revoked   chan RevokedPayload
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *shareSubscriber) revoke(payload RevokedPayload) {
	s.closeOnce.Do(func() {
		select {
		case s.revoked <- payload:
		default:
		}
		close(s.closed)
	})
}

func (s *shareSubscriber) shutdown() {
	s.closeOnce.Do(func() {
		close(s.closed)
	})
}

func (s *shareSubscriber) enqueue(msg Message) {
	if len(s.resync) > 0 {
		return
	}
	select {
	case s.messages <- msg:
	default:
		for {
			select {
			case <-s.messages:
			default:
				select {
				case s.resync <- struct{}{}:
				default:
				}
				return
			}
		}
	}
}

type agentSubscriber struct {
	userID    int64
	deviceID  int64
	tokenHash string
	updates   chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

func (s *agentSubscriber) revoke() {
	s.closeOnce.Do(func() {
		close(s.closed)
	})
}

type historyEntry struct {
	seq      uint64
	allUsers bool
	users    map[int64]struct{}
	folderID int64 // non-zero for folder-scoped events that must be purged on access revocation
	shareID  int64
	msg      Message
}

// Hub is the shared in-process event bus backing browser WebSockets and skrin-agent SSE streams.
type Hub struct {
	serverID        string
	historySize     int
	subscriberQueue int
	debounceWindow  time.Duration
	maxCoalesceWait time.Duration

	mu          sync.Mutex
	closed      bool
	seq         uint64
	history     []historyEntry
	users       map[int64]map[*userSubscriber]struct{}
	shares      map[int64]map[*shareSubscriber]struct{}
	agents      map[int64]map[*agentSubscriber]struct{}
	pendingFold map[folderCoalesceKey]*pendingFolderDelta
	pendingShr  map[shareCoalesceKey]*pendingShareDelta
}

// NewHub creates a new realtime Hub.
func NewHub(opts Options) *Hub {
	historySize := opts.HistorySize
	if historySize <= 0 {
		historySize = defaultHistorySize
	}
	subQueue := opts.SubscriberQueue
	if subQueue <= 0 {
		subQueue = defaultSubscriberQueue
	}
	debounce := opts.DebounceWindow
	if debounce <= 0 {
		debounce = defaultDebounceWindow
	}
	maxWait := opts.MaxCoalesceWait
	if maxWait <= 0 {
		maxWait = defaultMaxCoalesceWait
	}
	if maxWait < debounce {
		maxWait = debounce
	}

	return &Hub{
		serverID:        uuid.NewString(),
		historySize:     historySize,
		subscriberQueue: subQueue,
		debounceWindow:  debounce,
		maxCoalesceWait: maxWait,
		users:           make(map[int64]map[*userSubscriber]struct{}),
		shares:          make(map[int64]map[*shareSubscriber]struct{}),
		agents:          make(map[int64]map[*agentSubscriber]struct{}),
		pendingFold:     make(map[folderCoalesceKey]*pendingFolderDelta),
		pendingShr:      make(map[shareCoalesceKey]*pendingShareDelta),
	}
}

// ServerID returns the unique boot ID for this Hub instance.
func (h *Hub) ServerID() string {
	return h.serverID
}

// CurrentSeq returns the latest assigned monotonic sequence ID.
func (h *Hub) CurrentSeq() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.seq
}

// SubscribeUser registers a browser WebSocket subscription for userID and sessionID.
// If since or clientServerID indicates a reconnect, it computes missed replay events
// or sets HelloInfo.Resync=true atomically under the hub lock.
func (h *Hub) SubscribeUser(userID int64, sessionID string, since uint64, clientServerID string) (*UserSubscription, HelloInfo, []Message) {
	sub := &userSubscriber{
		userID:    userID,
		sessionID: sessionID,
		messages:  make(chan Message, h.subscriberQueue),
		resync:    make(chan struct{}, 1),
		revoked:   make(chan RevokedPayload, 1),
		closed:    make(chan struct{}),
	}

	h.mu.Lock()
	if h.closed {
		seq := h.seq
		h.mu.Unlock()
		sub.shutdown()
		return &UserSubscription{
			Messages:  sub.messages,
			Resync:    sub.resync,
			Revoked:   sub.revoked,
			Closed:    sub.closed,
			SessionID: sub.getSessionID,
			Close:     func() {},
		}, HelloInfo{Seq: seq, ServerID: h.serverID}, nil
	}

	info, replay := h.replayLocked(since, clientServerID, func(entry historyEntry) bool {
		if entry.shareID != 0 {
			return false
		}
		if entry.allUsers {
			return true
		}
		_, ok := entry.users[userID]
		return ok
	})

	subs := h.users[userID]
	if subs == nil {
		subs = make(map[*userSubscriber]struct{})
		h.users[userID] = subs
	}
	subs[sub] = struct{}{}
	h.mu.Unlock()

	var unsubOnce sync.Once
	return &UserSubscription{
		Messages:  sub.messages,
		Resync:    sub.resync,
		Revoked:   sub.revoked,
		Closed:    sub.closed,
		SessionID: sub.getSessionID,
		Close: func() {
			unsubOnce.Do(func() {
				h.mu.Lock()
				if subs := h.users[userID]; subs != nil {
					delete(subs, sub)
					if len(subs) == 0 {
						delete(h.users, userID)
					}
				}
				h.mu.Unlock()
			})
		},
	}, info, replay
}

// SubscribeShare registers a public share WebSocket subscription for shareID.
func (h *Hub) SubscribeShare(shareID int64, since uint64, clientServerID string) (*ShareSubscription, HelloInfo, []Message) {
	sub := &shareSubscriber{
		shareID:  shareID,
		messages: make(chan Message, h.subscriberQueue),
		resync:   make(chan struct{}, 1),
		revoked:  make(chan RevokedPayload, 1),
		closed:   make(chan struct{}),
	}

	h.mu.Lock()
	if h.closed {
		seq := h.seq
		h.mu.Unlock()
		sub.shutdown()
		return &ShareSubscription{
			Messages: sub.messages,
			Resync:   sub.resync,
			Revoked:  sub.revoked,
			Closed:   sub.closed,
			Close:    func() {},
		}, HelloInfo{Seq: seq, ServerID: h.serverID}, nil
	}

	info, replay := h.replayLocked(since, clientServerID, func(entry historyEntry) bool {
		return entry.shareID == shareID
	})

	subs := h.shares[shareID]
	if subs == nil {
		subs = make(map[*shareSubscriber]struct{})
		h.shares[shareID] = subs
	}
	subs[sub] = struct{}{}
	h.mu.Unlock()

	var unsubOnce sync.Once
	return &ShareSubscription{
		Messages: sub.messages,
		Resync:   sub.resync,
		Revoked:  sub.revoked,
		Closed:   sub.closed,
		Close: func() {
			unsubOnce.Do(func() {
				h.mu.Lock()
				if subs := h.shares[shareID]; subs != nil {
					delete(subs, sub)
					if len(subs) == 0 {
						delete(h.shares, shareID)
					}
				}
				h.mu.Unlock()
			})
		},
	}, info, replay
}

func (h *Hub) replayLocked(since uint64, clientServerID string, match func(historyEntry) bool) (HelloInfo, []Message) {
	info := HelloInfo{
		Seq:      h.seq,
		ServerID: h.serverID,
	}

	if clientServerID != "" && clientServerID != h.serverID {
		info.Resync = true
		return info, nil
	}
	// A fresh connection sends neither a cursor nor a server ID.
	// A reconnect that initially connected at seq=0 carries clientServerID and must replay events > 0.
	if since == 0 && clientServerID == "" {
		return info, nil
	}
	if since > h.seq {
		info.Resync = true
		return info, nil
	}
	if since == h.seq {
		return info, nil
	}
	if len(h.history) == 0 || since+1 < h.history[0].seq {
		info.Resync = true
		return info, nil
	}

	var replay []Message
	for _, entry := range h.history {
		if entry.seq <= since {
			continue
		}
		if match(entry) {
			replay = append(replay, entry.msg)
		}
	}
	// Advertise the client's resumed cursor in hello when replay frames follow so
	// dropping mid-replay resumes from the last actually delivered frame.
	if len(replay) > 0 {
		info.Seq = since
	}

	return info, replay
}

// PublishToUsers broadcasts msg immediately to the listed user IDs.
func (h *Hub) PublishToUsers(userIDs []int64, msg Message) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.publishToUsersLocked(userIDs, msg, folderIDOfMessage(msg))
}

func (h *Hub) publishToUsersLocked(userIDs []int64, msg Message, folderID int64) uint64 {
	if h.closed || len(userIDs) == 0 {
		return 0
	}

	userSet := make(map[int64]struct{}, len(userIDs))
	for _, uid := range userIDs {
		if uid > 0 {
			userSet[uid] = struct{}{}
		}
	}
	if len(userSet) == 0 {
		return 0
	}

	h.seq++
	msg.Seq = h.seq
	h.appendHistoryLocked(historyEntry{
		seq:      h.seq,
		users:    userSet,
		folderID: folderID,
		msg:      msg,
	})

	for uid := range userSet {
		for sub := range h.users[uid] {
			sub.enqueue(msg)
		}
	}

	return h.seq
}

// PublishToAllUsers broadcasts msg immediately to every connected authenticated user.
func (h *Hub) PublishToAllUsers(msg Message) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return 0
	}

	h.seq++
	msg.Seq = h.seq
	h.appendHistoryLocked(historyEntry{
		seq:      h.seq,
		allUsers: true,
		msg:      msg,
	})

	for _, subs := range h.users {
		for sub := range subs {
			sub.enqueue(msg)
		}
	}

	return h.seq
}

// PublishToShare broadcasts msg immediately to all WebSocket subscribers watching shareID.
func (h *Hub) PublishToShare(shareID int64, msg Message) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.publishToShareLocked(shareID, msg)
}

func (h *Hub) publishToShareLocked(shareID int64, msg Message) uint64 {
	if h.closed || shareID <= 0 {
		return 0
	}

	h.seq++
	msg.Seq = h.seq
	h.appendHistoryLocked(historyEntry{
		seq:     h.seq,
		shareID: shareID,
		msg:     msg,
	})

	for sub := range h.shares[shareID] {
		sub.enqueue(msg)
	}

	return h.seq
}

func (h *Hub) appendHistoryLocked(entry historyEntry) {
	if len(h.history) >= h.historySize {
		copy(h.history, h.history[1:])
		h.history[len(h.history)-1] = entry
		return
	}
	h.history = append(h.history, entry)
}

// RebindSession updates active WebSocket subscriptions for userID from oldSessionID to newSessionID
// when a session ID is regenerated (e.g. during password change).
func (h *Hub) RebindSession(userID int64, oldSessionID, newSessionID string) {
	if oldSessionID == "" || newSessionID == "" || oldSessionID == newSessionID {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	for sub := range h.users[userID] {
		if sub.getSessionID() == oldSessionID {
			sub.setSessionID(newSessionID)
		}
	}
}

// RevokeUser sends a revoked event and closes all browser WebSockets and skrin-agent streams for userID.
func (h *Hub) RevokeUser(userID int64, reason string) {
	h.mu.Lock()
	wsSubs := h.users[userID]
	delete(h.users, userID)
	agentSubs := h.agents[userID]
	delete(h.agents, userID)
	h.purgeUserFromPendingAndHistoryLocked(userID, 0)
	h.mu.Unlock()

	payload := RevokedPayload{Scope: ScopeAccount, Reason: reason}
	for sub := range wsSubs {
		sub.revoke(payload)
	}
	for sub := range agentSubs {
		sub.revoke()
	}
}

// RevokeSession sends a revoked event and closes browser WebSockets belonging to sessionID.
func (h *Hub) RevokeSession(userID int64, sessionID, reason string) {
	if sessionID == "" {
		return
	}
	var revoked []*userSubscriber

	h.mu.Lock()
	if subs := h.users[userID]; subs != nil {
		for sub := range subs {
			if sub.getSessionID() == sessionID {
				delete(subs, sub)
				revoked = append(revoked, sub)
			}
		}
		if len(subs) == 0 {
			delete(h.users, userID)
		}
	}
	h.mu.Unlock()

	payload := RevokedPayload{Scope: ScopeSession, Reason: reason}
	for _, sub := range revoked {
		sub.revoke(payload)
	}
}

// RevokeOtherSessions sends a revoked event and closes all browser WebSockets for userID
// except those matching keepSessionID.
func (h *Hub) RevokeOtherSessions(userID int64, keepSessionID, reason string) {
	var revoked []*userSubscriber

	h.mu.Lock()
	if subs := h.users[userID]; subs != nil {
		for sub := range subs {
			if keepSessionID == "" || sub.getSessionID() != keepSessionID {
				delete(subs, sub)
				revoked = append(revoked, sub)
			}
		}
		if len(subs) == 0 {
			delete(h.users, userID)
		}
	}
	h.mu.Unlock()

	payload := RevokedPayload{Scope: ScopeSession, Reason: reason}
	for _, sub := range revoked {
		sub.revoke(payload)
	}
}

// RevokeFolderAccess sends a folder-scoped revoked event, closes browser WebSockets
// for the affected users, removes them from any pending or retained folder events,
// and records a replayable folder-removal event so disconnected users reconcile on reconnect.
func (h *Hub) RevokeFolderAccess(folderID int64, userIDs []int64, reason string) {
	cleanUsers := dedupeUserIDs(userIDs)
	if len(cleanUsers) == 0 {
		return
	}
	var revoked []*userSubscriber

	h.mu.Lock()
	for _, uid := range cleanUsers {
		if subs := h.users[uid]; subs != nil {
			for sub := range subs {
				revoked = append(revoked, sub)
			}
			delete(h.users, uid)
		}
		h.purgeUserFromPendingAndHistoryLocked(uid, folderID)
	}
	// Record a replayable folder removal for disconnected users (does not carry file metadata).
	userSet := make(map[int64]struct{}, len(cleanUsers))
	for _, uid := range cleanUsers {
		userSet[uid] = struct{}{}
	}
	if !h.closed {
		h.seq++
		h.appendHistoryLocked(historyEntry{
			seq:   h.seq,
			users: userSet,
			msg: Message{
				Type: TypeFoldersChanged,
				Seq:  h.seq,
				Payload: FoldersChangedPayload{
					Action:   "remove",
					FolderID: folderID,
				},
			},
		})
	}
	h.mu.Unlock()

	payload := RevokedPayload{Scope: ScopeFolder, FolderID: folderID, Reason: reason}
	for _, sub := range revoked {
		sub.revoke(payload)
	}
}

// purgeUserFromPendingAndHistoryLocked strips userID from pending coalesced folder batches
// and retained replay history entries matching folderID (or all folders when folderID == 0).
func (h *Hub) purgeUserFromPendingAndHistoryLocked(userID, folderID int64) {
	for key, pending := range h.pendingFold {
		if folderID != 0 && key.folderID != folderID {
			continue
		}
		filtered := pending.userIDs[:0]
		for _, uid := range pending.userIDs {
			if uid != userID {
				filtered = append(filtered, uid)
			}
		}
		pending.userIDs = filtered
		if len(pending.userIDs) == 0 {
			if pending.timer != nil {
				pending.timer.Stop()
			}
			delete(h.pendingFold, key)
		}
	}
	for i := range h.history {
		entry := &h.history[i]
		if entry.shareID != 0 {
			continue
		}
		if folderID != 0 && entry.folderID != folderID {
			continue
		}
		delete(entry.users, userID)
	}
}

// RevokeShare sends a share-scoped revoked event and closes all WebSockets watching shareID.
func (h *Hub) RevokeShare(shareID int64, reason string) {
	h.mu.Lock()
	subs := h.shares[shareID]
	delete(h.shares, shareID)
	for key, pending := range h.pendingShr {
		if key.shareID == shareID {
			if pending.timer != nil {
				pending.timer.Stop()
			}
			delete(h.pendingShr, key)
		}
	}
	for i := range h.history {
		if h.history[i].shareID == shareID {
			h.history[i].shareID = -1 // never replay revoked share data
		}
	}
	h.mu.Unlock()

	payload := RevokedPayload{Scope: ScopeShare, Reason: reason}
	for sub := range subs {
		sub.revoke(payload)
	}
}

// SubscribeAgent registers a connected skrin-agent event stream for a device.
func (h *Hub) SubscribeAgent(userID, deviceID int64, tokenHash string) *AgentSubscription {
	sub := &agentSubscriber{
		userID:    userID,
		deviceID:  deviceID,
		tokenHash: tokenHash,
		updates:   make(chan struct{}, 1),
		closed:    make(chan struct{}),
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		sub.revoke()
		return &AgentSubscription{
			Updates: sub.updates,
			Closed:  sub.closed,
			Close:   func() {},
		}
	}
	subs := h.agents[userID]
	if subs == nil {
		subs = make(map[*agentSubscriber]struct{})
		h.agents[userID] = subs
	}
	subs[sub] = struct{}{}
	h.mu.Unlock()

	var unsubOnce sync.Once
	return &AgentSubscription{
		Updates: sub.updates,
		Closed:  sub.closed,
		Close: func() {
			unsubOnce.Do(func() {
				h.mu.Lock()
				if subs := h.agents[userID]; subs != nil {
					delete(subs, sub)
					if len(subs) == 0 {
						delete(h.agents, userID)
					}
				}
				h.mu.Unlock()
			})
		},
	}
}

// NotifyAgentUsers wakes connected skrin-agent streams belonging to any of userIDs.
func (h *Hub) NotifyAgentUsers(userIDs ...int64) {
	if len(userIDs) == 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}

	for _, uid := range userIDs {
		for sub := range h.agents[uid] {
			select {
			case sub.updates <- struct{}{}:
			default:
			}
		}
	}
}

// DisconnectAgentUser closes active skrin-agent event streams for userID.
func (h *Hub) DisconnectAgentUser(userID int64) {
	h.mu.Lock()
	subs := h.agents[userID]
	delete(h.agents, userID)
	h.mu.Unlock()

	for sub := range subs {
		sub.revoke()
	}
}

// DisconnectAgentDevice closes active skrin-agent event streams for deviceID,
// keeping any stream matching keepTokenHash when non-empty.
func (h *Hub) DisconnectAgentDevice(deviceID int64, keepTokenHash string) {
	var revoked []*agentSubscriber

	h.mu.Lock()
	for uid, subs := range h.agents {
		for sub := range subs {
			if sub.deviceID == deviceID && (keepTokenHash == "" || sub.tokenHash != keepTokenHash) {
				delete(subs, sub)
				revoked = append(revoked, sub)
			}
		}
		if len(subs) == 0 {
			delete(h.agents, uid)
		}
	}
	h.mu.Unlock()

	for _, sub := range revoked {
		sub.revoke()
	}
}

// UserSubscriberCount returns the number of active browser WebSocket connections.
func (h *Hub) UserSubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	n := 0
	for _, subs := range h.users {
		n += len(subs)
	}
	return n
}

// ShareSubscriberCount returns the number of active public share WebSocket connections.
func (h *Hub) ShareSubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	n := 0
	for _, subs := range h.shares {
		n += len(subs)
	}
	return n
}

// AgentSubscriberCount returns the number of active skrin-agent SSE streams.
func (h *Hub) AgentSubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	n := 0
	for _, subs := range h.agents {
		n += len(subs)
	}
	return n
}

// Close shuts down the hub, stops all coalescing timers, and closes every active subscriber.
func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true

	var userSubs []*userSubscriber
	for _, subs := range h.users {
		for sub := range subs {
			userSubs = append(userSubs, sub)
		}
	}
	clear(h.users)

	var shareSubs []*shareSubscriber
	for _, subs := range h.shares {
		for sub := range subs {
			shareSubs = append(shareSubs, sub)
		}
	}
	clear(h.shares)

	var agentSubs []*agentSubscriber
	for _, subs := range h.agents {
		for sub := range subs {
			agentSubs = append(agentSubs, sub)
		}
	}
	clear(h.agents)

	for _, pending := range h.pendingFold {
		if pending.timer != nil {
			pending.timer.Stop()
		}
	}
	clear(h.pendingFold)

	for _, pending := range h.pendingShr {
		if pending.timer != nil {
			pending.timer.Stop()
		}
	}
	clear(h.pendingShr)
	h.mu.Unlock()

	for _, sub := range userSubs {
		sub.shutdown()
	}
	for _, sub := range shareSubs {
		sub.shutdown()
	}
	for _, sub := range agentSubs {
		sub.revoke()
	}
}

func folderIDOfMessage(msg Message) int64 {
	switch p := msg.Payload.(type) {
	case FolderEntriesPayload:
		return p.FolderID
	case *FolderEntriesPayload:
		if p != nil {
			return p.FolderID
		}
	case HistoryChangedPayload:
		return p.FolderID
	case ConflictsChangedPayload:
		return p.FolderID
	case FoldersChangedPayload:
		if p.Action == "upsert" {
			return p.FolderID
		}
	}
	return 0
}

func dedupeUserIDs(ids []int64) []int64 {
	if len(ids) <= 1 {
		return slices.Clone(ids)
	}
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
