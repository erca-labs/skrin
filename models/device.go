package models

import "time"

// Device represents a paired Mac or phone connected to Skrin.
type Device struct {
	ID             int64      `json:"id"`
	UserID         int64      `json:"user_id"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	EngineDeviceID string     `json:"-"`
	TokenHash      string     `json:"-"`
	LastSeenAt     *time.Time `json:"last_seen_at"`
	Paused         bool       `json:"paused"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// PairingToken is a short-lived code used to connect a device without exposing engine IDs.
type PairingToken struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"user_id"`
	TokenHash  string     `json:"-"`
	DeviceName string     `json:"device_name"`
	ExpiresAt  time.Time  `json:"expires_at"`
	UsedAt     *time.Time `json:"used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (p PairingToken) IsUsed() bool {
	return p.UsedAt != nil
}

func (p PairingToken) IsExpired(now time.Time) bool {
	return !p.ExpiresAt.After(now)
}
