package models

import "time"

// Alert is one problem the owner is told about. It holds no names of files,
// folders, devices or people: a device problem names the device by its ID in Key.
type Alert struct {
	ID            int64      `json:"id"`
	Key           string     `json:"key"`
	Kind          string     `json:"kind"`
	Reason        string     `json:"reason"`
	Amount        int64      `json:"amount"`
	FirstSeenAt   time.Time  `json:"first_seen_at"`
	OpenedAt      *time.Time `json:"opened_at"`
	SolvedAt      *time.Time `json:"solved_at"`
	StartDelivery string     `json:"start_delivery"`
	SolveDelivery string     `json:"solve_delivery"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
