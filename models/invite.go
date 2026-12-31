package models

import "time"

// Invite is an expiring single-use link to join Skrin (optionally tied to a shared folder).
type Invite struct {
	ID         int64      `json:"id"`
	Email      string     `json:"email"`
	TokenHash  string     `json:"-"`
	InvitedBy  int64      `json:"invited_by"`
	FolderID   *int64     `json:"folder_id"`
	FolderRole *string    `json:"folder_role"`
	ExpiresAt  time.Time  `json:"expires_at"`
	AcceptedAt *time.Time `json:"accepted_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (i Invite) IsAccepted() bool {
	return i.AcceptedAt != nil
}

func (i Invite) IsExpired(now time.Time) bool {
	return !i.ExpiresAt.After(now)
}
