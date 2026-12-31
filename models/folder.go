package models

import "time"

const (
	FolderKindPersonal = "personal"
	FolderKindShared   = "shared"

	MemberRoleViewer = "viewer"
	MemberRoleEditor = "editor"
)

// Folder maps a top-level folder ("My files", "Desktop", or a shared one) to a plain directory on disk.
type Folder struct {
	ID        int64      `json:"id"`
	OwnerID   *int64     `json:"owner_id"`
	Kind      string     `json:"kind"`
	Name      string     `json:"name"`
	DiskPath  string     `json:"-"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (f Folder) IsDeleted() bool {
	return f.DeletedAt != nil
}

// FolderMember grants a household member Viewer or Editor access to a shared folder.
type FolderMember struct {
	ID        int64     `json:"id"`
	FolderID  int64     `json:"folder_id"`
	UserID    int64     `json:"user_id"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
