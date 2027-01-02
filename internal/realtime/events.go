// Package realtime provides an in-process pub/sub event hub with monotonic
// sequence numbers, bounded replay for gap detection, burst coalescing, and
// immediate revocation for both browser WebSockets and paired skrin-agent SSE streams.
package realtime

import "app/internal/storage"

// Event type constants transmitted over WebSockets.
const (
	TypeHello            = "hello"
	TypeResync           = "resync"
	TypeRevoked          = "revoked"
	TypeFolderEntries    = "folder.entries"
	TypeFoldersChanged   = "folders.changed"
	TypeEngineStatus     = "engine.status"
	TypeTrashChanged     = "trash.changed"
	TypeHistoryChanged   = "history.changed"
	TypeConflictsChanged = "conflicts.changed"
	TypeDevicesChanged   = "devices.changed"
	TypeSharesChanged    = "shares.changed"
	TypeShareEntries     = "share.entries"
	TypeShareDrop        = "share.drop"
)

// Revocation scopes and reasons.
const (
	ScopeAccount = "account"
	ScopeSession = "session"
	ScopeFolder  = "folder"
	ScopeShare   = "share"

	ReasonAccountBlocked       = "account_blocked"
	ReasonAccountRemoved       = "account_removed"
	ReasonSessionRevoked       = "session_revoked"
	ReasonFolderDeleted        = "folder_deleted"
	ReasonFolderUnshared       = "folder_unshared"
	ReasonShareDeleted         = "share_deleted"
	ReasonShareExpired         = "share_expired"
	ReasonSharePasswordChanged = "share_password_changed"
	ReasonShareUnavailable     = "share_unavailable"
)

// Message is the JSON envelope sent over WebSocket connections.
type Message struct {
	Type     string `json:"type"`
	Seq      uint64 `json:"seq,omitempty"`
	ServerID string `json:"server_id,omitempty"`
	Origin   string `json:"origin,omitempty"`
	Payload  any    `json:"payload,omitempty"`
}

// HelloPayload is sent immediately after a WebSocket connects.
type HelloPayload struct {
	Resync bool `json:"resync"`
}

// ResyncPayload instructs a client to perform a single catch-up refresh.
type ResyncPayload struct {
	Reason string `json:"reason"`
}

// RevokedPayload is sent immediately before closing a revoked WebSocket connection.
type RevokedPayload struct {
	Scope    string `json:"scope"`
	FolderID int64  `json:"folder_id,omitempty"`
	Reason   string `json:"reason"`
}

// ChangeSummary describes a user-facing summary of file changes for calm toast notifications.
type ChangeSummary struct {
	Action string `json:"action"` // "added", "removed", "changed", "renamed", "moved"
	Count  int    `json:"count"`
	Name   string `json:"name,omitempty"`
	ToName string `json:"to_name,omitempty"`
}

// RenameDelta records a file or directory rename/move from one relative path to another.
type RenameDelta struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// FolderEntriesPayload carries typed entry deltas for a folder.
type FolderEntriesPayload struct {
	FolderID       int64            `json:"folder_id"`
	FolderName     string           `json:"folder_name"`
	Upserts        []storage.Entry  `json:"upserts,omitempty"`
	Removed        []string         `json:"removed,omitempty"`
	Renames        []RenameDelta    `json:"renames,omitempty"`
	FolderBytes    *int64           `json:"folder_bytes,omitempty"`
	DirSizes       map[string]int64 `json:"dir_sizes,omitempty"`
	ConflictsCount *int             `json:"conflicts_count,omitempty"`
	Summary        *ChangeSummary   `json:"summary,omitempty"`
}

// FolderCardPayload matches the Home page's folder card and sidebar folder fields.
type FolderCardPayload struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Role     string `json:"role"`
	Mine     bool   `json:"mine"`
	CanTrash bool   `json:"can_trash"`
}

// FoldersChangedPayload carries top-level folder creation, update, or removal deltas.
type FoldersChangedPayload struct {
	Action     string             `json:"action"` // "upsert" or "remove"
	Folder     *FolderCardPayload `json:"folder,omitempty"`
	FolderID   int64              `json:"folder_id"`
	FolderName string             `json:"folder_name,omitempty"`
}

// EngineStatusPayload carries live sync-engine health and/or unresolved conflict count updates.
type EngineStatusPayload struct {
	EngineRunning  *bool `json:"engine_running,omitempty"`
	ConflictsCount *int  `json:"conflicts_count,omitempty"`
}

// TrashItemPayload matches the Trash page's item shape.
type TrashItemPayload struct {
	ID           int64  `json:"id"`
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	Name         string `json:"name"`
	OriginalPath string `json:"original_path"`
	Kind         string `json:"kind"`
	Size         int64  `json:"size"`
	DeletedAt    string `json:"deleted_at"`
}

// SyncedTrashItemPayload matches a Mac-deleted file in Trash.
type SyncedTrashItemPayload struct {
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	Name         string `json:"name"`
	OriginalPath string `json:"original_path"`
	Kind         string `json:"kind"`
	Size         int64  `json:"size"`
	DeletedAt    string `json:"deleted_at"`
}

// SyncedTrashKey identifies a synced Trash item to remove.
type SyncedTrashKey struct {
	FolderID     int64  `json:"folder_id"`
	OriginalPath string `json:"original_path"`
}

// TrashFolderPayload matches a soft-deleted top-level folder in Trash.
type TrashFolderPayload struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	DeletedAt string `json:"deleted_at"`
}

// TrashChangedPayload carries Trash upserts/removals for items, synced-deleted files, and folders.
type TrashChangedPayload struct {
	FolderID         int64                    `json:"folder_id,omitempty"`
	Upserts          []TrashItemPayload       `json:"upserts,omitempty"`
	RemovedIDs       []int64                  `json:"removed_ids,omitempty"`
	FolderUpserts    []TrashFolderPayload     `json:"folder_upserts,omitempty"`
	RemovedFolderIDs []int64                  `json:"removed_folder_ids,omitempty"`
	SyncedFolderID   *int64                   `json:"synced_folder_id,omitempty"`
	SyncedItems      []SyncedTrashItemPayload `json:"synced_items,omitempty"`
	RemovedSynced    []SyncedTrashKey         `json:"removed_synced,omitempty"`
	FolderSizes      map[int64]int64          `json:"folder_sizes,omitempty"`
}

// VersionPayload matches History page's version entry shape.
type VersionPayload struct {
	FolderID     int64  `json:"folder_id"`
	FolderName   string `json:"folder_name"`
	VersionPath  string `json:"version_path"`
	OriginalPath string `json:"original_path"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	SavedAt      string `json:"saved_at"`
}

// HistoryChangedPayload replaces version entries for one folder.
type HistoryChangedPayload struct {
	FolderID int64            `json:"folder_id"`
	Versions []VersionPayload `json:"versions"`
}

// ConflictPayload matches Conflicts page's conflict entry shape.
type ConflictPayload struct {
	FolderID         int64  `json:"folder_id"`
	FolderName       string `json:"folder_name"`
	ConflictPath     string `json:"conflict_path"`
	OriginalPath     string `json:"original_path"`
	Name             string `json:"name"`
	ConflictSize     int64  `json:"conflict_size"`
	OriginalSize     int64  `json:"original_size"`
	OriginalExists   bool   `json:"original_exists"`
	ConflictModified string `json:"conflict_modified"`
	OriginalModified string `json:"original_modified"`
	CreatedLabel     string `json:"created_label"`
}

// ConflictsChangedPayload replaces conflicts for one folder.
type ConflictsChangedPayload struct {
	FolderID       int64             `json:"folder_id"`
	Conflicts      []ConflictPayload `json:"conflicts"`
	TotalConflicts *int              `json:"total_conflicts,omitempty"`
}

// DevicePayload matches Devices page's device entry shape.
type DevicePayload struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Connected  bool   `json:"connected"`
	Paused     bool   `json:"paused"`
	LastSeenAt string `json:"last_seen_at"`
}

// DevicesChangedPayload carries device upserts and removals.
type DevicesChangedPayload struct {
	Upserts    []DevicePayload `json:"upserts,omitempty"`
	RemovedIDs []int64         `json:"removed_ids,omitempty"`
}

// ShareItemPayload matches Shares page's share entry shape.
type ShareItemPayload struct {
	ID            int64  `json:"id"`
	FolderID      int64  `json:"folder_id"`
	FolderName    string `json:"folder_name"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Mode          string `json:"mode"`
	URL           string `json:"url"`
	HasPassword   bool   `json:"has_password"`
	ExpiresAt     string `json:"expires_at"`
	DownloadCount int64  `json:"download_count"`
	UploadCount   int64  `json:"upload_count"`
	MaxBytes      int64  `json:"max_bytes"`
	UploadedBytes int64  `json:"uploaded_bytes"`
}

// SharesChangedPayload carries authenticated share list upserts/removals.
type SharesChangedPayload struct {
	FolderID   int64              `json:"folder_id,omitempty"`
	Upserts    []ShareItemPayload `json:"upserts,omitempty"`
	RemovedIDs []int64            `json:"removed_ids,omitempty"`
}

// ShareEntriesPayload carries public share entry deltas.
// It intentionally excludes folder_id and any path prefix outside the share root.
type ShareEntriesPayload struct {
	Kind    string          `json:"kind"` // "file" or "dir"
	Size    *int64          `json:"size,omitempty"`
	Upserts []storage.Entry `json:"upserts,omitempty"`
	Removed []string        `json:"removed,omitempty"`
	Renames []RenameDelta   `json:"renames,omitempty"`
	Summary *ChangeSummary  `json:"summary,omitempty"`
}

// ShareDropPayload carries live drop-box quota updates for /s/{slug}.
type ShareDropPayload struct {
	MaxBytes       int64 `json:"max_bytes"`
	UploadedBytes  int64 `json:"uploaded_bytes"`
	RemainingBytes int64 `json:"remaining_bytes"`
}
