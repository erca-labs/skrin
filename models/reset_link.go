package models

import "time"

// ResetLink is a single-use, expiring link that lets someone set a new password.
// CreatedBy is the owner who made it, or nil when the console command did.
type ResetLink struct {
	ID        int64      `json:"id"`
	UserID    int64      `json:"user_id"`
	CreatedBy *int64     `json:"created_by"`
	TokenHash string     `json:"-"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}
