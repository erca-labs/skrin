// Package engine defines the boundary between Skrin and its underlying
// transfer engine (e.g. a Syncthing sidecar or rclone).
package engine

import "context"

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
}
