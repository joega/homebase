package models

import "time"

type CalendarEvent struct {
	ID, HouseholdID, Version                  int64
	EntryKey, CreateFingerprint               string
	Title, Date, StartTime, EndTime, Location string
	Repeat, RepeatUntil                       string
	RepeatEvery, RepeatDays                   int
	PersonID                                  *int64
	PersonName                                string
	CreatedByAccountID, CreatedByPersonID     *int64
	CreatedByName                             string
	OriginalCreatedAt                         *time.Time
	DeletedAt                                 *time.Time
	CreatedAt, UpdatedAt                      time.Time
}

// EntryActivity is an append-only attribution snapshot; it is never chore credit.
type EntryActivity struct {
	ID, EntryVersion                                 int64
	EntryKey, Kind, Action, Title, PersonName, Cycle string
	PersonID, AccountID                              *int64
	OccurredAt                                       *time.Time
}
