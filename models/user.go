package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
)

const (
	UserRoleOwner  = "owner"
	UserRoleMember = "member"
)

// User represents an account in the household.
type User struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Password      *string    `json:"-"`
	Role          string     `json:"role"`
	Provider      *string    `json:"provider,omitempty"`
	ProviderID    *string    `json:"-"`
	RememberToken *string    `json:"-"`
	BlockedAt     *time.Time `json:"blocked_at"`
	RemovedAt     *time.Time `json:"-"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	if u.Password == nil {
		return ""
	}

	return *u.Password
}

func (u User) HasPassword() bool {
	return u.Password != nil && *u.Password != ""
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func (u User) IsOwner() bool {
	return u.Role == UserRoleOwner
}

// IsBlocked reports whether the owner has blocked this account.
func (u User) IsBlocked() bool {
	return u.BlockedAt != nil
}

// IsRemoved reports whether the owner has removed this account. It's blocked
// as well, and deleted for good after 30 days unless the owner undoes it.
func (u User) IsRemoved() bool {
	return u.RemovedAt != nil
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
