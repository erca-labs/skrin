// Package engine defines the boundary between Skrin and its underlying
// transfer engine (e.g. a Syncthing sidecar or rclone).
package engine

import (
	"context"
	"time"
)

// EventKind identifies a normalized change reported by the sync engine.
type EventKind string

const (
	EventFilesChanged       EventKind = "files_changed"
	EventFolderStatus       EventKind = "folder_status"
	EventDeviceConnected    EventKind = "device_connected"
	EventDeviceDisconnected EventKind = "device_disconnected"
)

// Event is an engine-agnostic change event streamed from the transfer engine.
type Event struct {
	ID       int64
	Kind     EventKind
	FolderID string   // engine folder key (e.g. "skrin-1")
	DeviceID string   // engine device ID for device events
	Paths    []string // slash-separated paths relative to the folder root
	Action   string   // optional engine hint ("added", "modified", "deleted", "update")
	State    string   // folder state for EventFolderStatus
}

// DeviceStatus summarizes a paired device's sync state for the UI.
type DeviceStatus struct {
	DeviceID  string
	Connected bool
	LastSeen  int64
	Pending   int64
	Paused    bool
}

// FolderStatus summarizes a synced folder's state for the UI.
type FolderStatus struct {
	FolderID  string
	State     string // "idle", "syncing", "error"
	NeedBytes int64
	// Errors counts items that can't sync. Their texts stay inside the engine.
	Errors int
	// Sequence changes whenever a file in the folder does. Reading it doesn't
	// touch the files.
	Sequence  int64
	Conflicts []string
}

// SyncEngine hides engine-specific device IDs, configs, and protocols from
// handlers and frontend components.
type SyncEngine interface {
	EnsureRunning(ctx context.Context) error
	EnsureOptions(ctx context.Context) error
	Ping(ctx context.Context) bool
	DeviceID(ctx context.Context) (string, error)
	AddDevice(ctx context.Context, externalID, label string) error
	RemoveDevice(ctx context.Context, externalID string) error
	ListDevices(ctx context.Context) ([]string, error)
	ShareFolder(ctx context.Context, folderID, diskPath, externalDeviceID string, sendReceive bool) error
	UnshareFolder(ctx context.Context, folderID, externalDeviceID string) error
	SyncFolder(ctx context.Context, folderID, diskPath string, externalDeviceIDs []string, sendReceive bool) error
	ScanUnwatched(ctx context.Context, folderID string) error
	RemoveFolder(ctx context.Context, folderID string) error
	ListFolders(ctx context.Context) ([]string, error)
	PauseFolder(ctx context.Context, folderID string, paused bool) error
	DeviceStatus(ctx context.Context, externalID string) (DeviceStatus, error)
	FolderStatus(ctx context.Context, folderID string) (FolderStatus, error)
	ListConflicts(ctx context.Context, folderID string) ([]string, error)
	// PollEvents waits up to timeout for normalized engine events newer than since.
	// Passing since < 0 anchors to the current latest filtered event ID without replaying older history.
	PollEvents(ctx context.Context, since int64, timeout time.Duration) ([]Event, int64, error)
}
