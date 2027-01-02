package services

import (
	"context"
	"log/slog"
	"sync"

	"go.laravel.com/model"

	"app/models"
)

// AgentSubscription delivers push notifications to one connected skrin-agent
// event stream.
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

type agentHub struct {
	mu     sync.Mutex
	byUser map[int64]map[*agentSubscriber]struct{}
}

func newAgentHub() *agentHub {
	return &agentHub{
		byUser: make(map[int64]map[*agentSubscriber]struct{}),
	}
}

func (h *agentHub) subscribe(userID, deviceID int64, tokenHash string) *AgentSubscription {
	sub := &agentSubscriber{
		userID:    userID,
		deviceID:  deviceID,
		tokenHash: tokenHash,
		updates:   make(chan struct{}, 1),
		closed:    make(chan struct{}),
	}

	h.mu.Lock()
	subs := h.byUser[userID]
	if subs == nil {
		subs = make(map[*agentSubscriber]struct{})
		h.byUser[userID] = subs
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
				if subs := h.byUser[userID]; subs != nil {
					delete(subs, sub)
					if len(subs) == 0 {
						delete(h.byUser, userID)
					}
				}
				h.mu.Unlock()
			})
		},
	}
}

func (h *agentHub) notifyUsers(userIDs ...int64) {
	if len(userIDs) == 0 {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for _, uid := range userIDs {
		for sub := range h.byUser[uid] {
			select {
			case sub.updates <- struct{}{}:
			default:
			}
		}
	}
}

func (h *agentHub) disconnectUser(userID int64) {
	h.mu.Lock()
	subs := h.byUser[userID]
	delete(h.byUser, userID)
	h.mu.Unlock()

	for sub := range subs {
		sub.revoke()
	}
}

func (h *agentHub) disconnectDevice(deviceID int64, keepTokenHash string) {
	var revoked []*agentSubscriber

	h.mu.Lock()
	for uid, subs := range h.byUser {
		for sub := range subs {
			if sub.deviceID == deviceID && (keepTokenHash == "" || sub.tokenHash != keepTokenHash) {
				delete(subs, sub)
				revoked = append(revoked, sub)
			}
		}
		if len(subs) == 0 {
			delete(h.byUser, uid)
		}
	}
	h.mu.Unlock()

	for _, sub := range revoked {
		sub.revoke()
	}
}

func (h *agentHub) subscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	n := 0
	for _, subs := range h.byUser {
		n += len(subs)
	}
	return n
}

// SubscribeAgent registers a connected skrin-agent event stream for a device.
func (s *Services) SubscribeAgent(userID, deviceID int64, tokenHash string) *AgentSubscription {
	if s == nil || s.agents == nil {
		closed := make(chan struct{})
		close(closed)
		return &AgentSubscription{
			Updates: make(chan struct{}),
			Closed:  closed,
			Close:   func() {},
		}
	}

	return s.agents.subscribe(userID, deviceID, tokenHash)
}

// NotifyAgentUsers wakes connected skrin-agent streams belonging to any of userIDs.
func (s *Services) NotifyAgentUsers(userIDs ...int64) {
	if s == nil || s.agents == nil {
		return
	}
	s.agents.notifyUsers(userIDs...)
}

// NotifyAgentFolder wakes connected skrin-agent streams for everyone who has
// access to folder (its owner and, for shared folders, all folder members).
func (s *Services) NotifyAgentFolder(ctx context.Context, folder models.Folder) {
	if s == nil || s.agents == nil {
		return
	}

	var userIDs []int64
	if folder.OwnerID != nil {
		userIDs = append(userIDs, *folder.OwnerID)
	}
	if folder.Kind == models.FolderKindShared {
		members, err := model.Query[models.FolderMember]().
			WhereEq("folder_id", folder.ID).
			Get(ctx)
		if err != nil {
			slog.WarnContext(ctx, "could not look up folder members to notify agents", "folder", folder.ID, "error", err)
		} else {
			for _, m := range members {
				userIDs = append(userIDs, m.UserID)
			}
		}
	}

	s.agents.notifyUsers(userIDs...)
}

// DisconnectAgentUser closes active skrin-agent event streams for userID.
func (s *Services) DisconnectAgentUser(userID int64) {
	if s == nil || s.agents == nil {
		return
	}
	s.agents.disconnectUser(userID)
}

// DisconnectAgentDevice closes active skrin-agent event streams for deviceID.
func (s *Services) DisconnectAgentDevice(deviceID int64) {
	if s == nil || s.agents == nil {
		return
	}
	s.agents.disconnectDevice(deviceID, "")
}

// DisconnectAgentDeviceExceptToken closes active skrin-agent event streams for
// deviceID whose token hash does not match tokenHash (used when re-pairing).
func (s *Services) DisconnectAgentDeviceExceptToken(deviceID int64, tokenHash string) {
	if s == nil || s.agents == nil {
		return
	}
	s.agents.disconnectDevice(deviceID, tokenHash)
}

// AgentSubscriberCount returns the number of active skrin-agent event streams.
func (s *Services) AgentSubscriberCount() int {
	if s == nil || s.agents == nil {
		return 0
	}
	return s.agents.subscriberCount()
}
