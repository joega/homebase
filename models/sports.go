package models

import "time"

type SportsSetting struct {
	ID, HouseholdID, Version int64
	Followed, Favorites      string
	CreatedAt, UpdatedAt     time.Time
}
type SportsFeed struct {
	ID                                  int64
	Key, Request, Kind, League, Payload string
	FetchedAt, FreshUntil, ExpiresAt    *time.Time
	DesiredUntil, NextAttemptAt         time.Time
	FailureCount                        int64
	LastError, LeaseToken               string
	LeaseUntil                          *time.Time
	CreatedAt, UpdatedAt                time.Time
}
