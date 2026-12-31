package models

import "time"

const (
	ShareModeView = "view"
	ShareModeDrop = "drop"

	// DefaultDropMaxBytes caps total bytes a drop link can receive when no custom limit is set (5 GiB).
	DefaultDropMaxBytes int64 = 5 << 30
	// MaxDropMaxBytes is the maximum total size limit allowed when creating a drop link (50 GiB).
	MaxDropMaxBytes int64 = 50 << 30
)

// Share represents a revocable view/download link or upload-only drop link.
type Share struct {
	ID            int64      `json:"id"`
	FolderID      int64      `json:"folder_id"`
	CreatedBy     int64      `json:"created_by"`
	Path          string     `json:"path"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"` // "file" or "dir"
	Mode          string     `json:"mode"` // "view" or "drop"
	Slug          string     `json:"slug"`
	PasswordHash  *string    `json:"-"`
	ExpiresAt     *time.Time `json:"expires_at"`
	MaxBytes      int64      `json:"max_bytes"`
	UploadedBytes int64      `json:"uploaded_bytes"`
	DownloadCount int64      `json:"download_count"`
	UploadCount   int64      `json:"upload_count"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (s Share) HasPassword() bool {
	return s.PasswordHash != nil && *s.PasswordHash != ""
}

func (s Share) IsExpired(now time.Time) bool {
	return s.ExpiresAt != nil && !s.ExpiresAt.After(now)
}

// EffectiveDropMaxBytes returns the drop link's byte limit, applying DefaultDropMaxBytes when unset.
func (s Share) EffectiveDropMaxBytes() int64 {
	if s.Mode != ShareModeDrop {
		return 0
	}
	if s.MaxBytes <= 0 {
		return DefaultDropMaxBytes
	}

	return s.MaxBytes
}
