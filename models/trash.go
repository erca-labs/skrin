package models

import "time"

const (
	EntryKindFile = "file"
	EntryKindDir  = "dir"
)

// TrashItem records a soft-deleted file or folder stored under <data>/.skrin-trash/<trash_key>.
type TrashItem struct {
	ID           int64     `json:"id"`
	FolderID     int64     `json:"folder_id"`
	DeletedBy    int64     `json:"deleted_by"`
	OriginalPath string    `json:"original_path"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	Size         int64     `json:"size"`
	TrashKey     string    `json:"-"`
	DeletedAt    time.Time `json:"deleted_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
