package models

import "time"

// Device is a browser credential and its explicit household capabilities. It
// never represents an authenticated account or grants administrator authority.
type Device struct {
	ID                 int64      `json:"id"`
	HouseholdID        int64      `json:"household_id"`
	Name               string     `json:"name"`
	TokenHash          string     `json:"-"`
	PairingCode        string     `json:"pairing_code"`
	State              string     `json:"state"`
	AllowAttribution   bool       `json:"allow_attribution"`
	Version            int64      `json:"version" db:",default"`
	Layout             string     `json:"layout" db:",default"`
	PreferencesVersion int64      `json:"preferences_version" db:",default"`
	RequestedAt        time.Time  `json:"requested_at"`
	PendingUntil       time.Time  `json:"pending_until"`
	ExpiresAt          time.Time  `json:"expires_at"`
	ApprovedBy         *int64     `json:"approved_by"`
	ApprovedAt         *time.Time `json:"approved_at"`
	RevokedAt          *time.Time `json:"revoked_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}
