package models

import "time"

type Chore struct {
	ID, HouseholdID, Version                                               int64
	EntryKey, CreateFingerprint, Title, Routine, Date, Repeat, RepeatUntil string
	RepeatEvery, RepeatDays                                                int
	PersonID                                                               *int64
	PersonName                                                             string
	CreatedByAccountID, CreatedByPersonID                                  *int64
	CreatedByName                                                          string
	OriginalCreatedAt, DeletedAt                                           *time.Time
	CreatedAt, UpdatedAt                                                   time.Time
}
type ChoreCompletion struct {
	ID, ChoreID, Version                      int64
	EntryKey, Cycle, Day                      string
	Done                                      bool
	CompletedByAccountID, CompletedByPersonID *int64
	CompletedByName                           string
	CompletedAt                               *time.Time
	CreatedAt, UpdatedAt                      time.Time
}

// ChoreCredit is retained independently of task deletion and mutable assignment.
type ChoreCredit struct {
	ID                             int64
	EntryKey, Cycle, Day, Title    string
	PersonID, AssignedPersonID     *int64
	PersonName, AssignedPersonName string
	CompletedAt                    *time.Time
}
