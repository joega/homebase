package models

import "time"

// Person is household attribution, not an authenticated account or role.
type Person struct {
	ID            int64      `json:"id"`
	HouseholdID   int64      `json:"household_id"`
	Name          string     `json:"name"`
	ChoreEligible bool       `json:"chore_eligible" db:",default"`
	Version       int64      `json:"version" db:",default"`
	ArchivedAt    *time.Time `json:"archived_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
