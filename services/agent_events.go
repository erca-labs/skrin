package services

import (
	"context"
	"log/slog"

	"go.laravel.com/model"

	"app/internal/realtime"
	"app/models"
)

// AgentSubscription delivers push notifications to one connected skrin-agent
// event stream, backed by the shared internal realtime Hub.
type AgentSubscription = realtime.AgentSubscription

// SubscribeAgent registers a connected skrin-agent event stream for a device.
func (s *Services) SubscribeAgent(userID, deviceID int64, tokenHash string) *AgentSubscription {
	if s == nil || s.Realtime == nil {
		closed := make(chan struct{})
		close(closed)
		return &AgentSubscription{
			Updates: make(chan struct{}),
			Closed:  closed,
			Close:   func() {},
		}
	}

	return s.Realtime.SubscribeAgent(userID, deviceID, tokenHash)
}

// NotifyAgentUsers wakes connected skrin-agent streams belonging to any of userIDs.
func (s *Services) NotifyAgentUsers(userIDs ...int64) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.NotifyAgentUsers(userIDs...)
}

// NotifyAgentFolder wakes connected skrin-agent streams for everyone who has
// access to folder (its owner and, for shared folders, all folder members).
func (s *Services) NotifyAgentFolder(ctx context.Context, folder models.Folder) {
	if s == nil || s.Realtime == nil {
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

	s.Realtime.NotifyAgentUsers(userIDs...)
}

// DisconnectAgentUser closes active skrin-agent event streams for userID.
func (s *Services) DisconnectAgentUser(userID int64) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.DisconnectAgentUser(userID)
}

// DisconnectAgentDevice closes active skrin-agent event streams for deviceID.
func (s *Services) DisconnectAgentDevice(deviceID int64) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.DisconnectAgentDevice(deviceID, "")
}

// DisconnectAgentDeviceExceptToken closes active skrin-agent event streams for
// deviceID whose token hash does not match tokenHash (used when re-pairing).
func (s *Services) DisconnectAgentDeviceExceptToken(deviceID int64, tokenHash string) {
	if s == nil || s.Realtime == nil {
		return
	}
	s.Realtime.DisconnectAgentDevice(deviceID, tokenHash)
}

// AgentSubscriberCount returns the number of active skrin-agent event streams.
func (s *Services) AgentSubscriberCount() int {
	if s == nil || s.Realtime == nil {
		return 0
	}
	return s.Realtime.AgentSubscriberCount()
}
