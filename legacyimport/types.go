// Package legacyimport validates and imports a finalized, explicitly identified
// legacy snapshot. Plans contain private household data and must never be logged.
package legacyimport

import (
	"app/legacysnapshot"
	"app/models"
	"errors"
)

var ErrValidation = errors.New("legacy snapshot records require reconciliation before import")
var ErrOptions = errors.New("an explicit source namespace, snapshot identity, source timezone and household name are required")
var ErrTargetNotEmpty = errors.New("target household is not empty; no automatic merge is supported")
var ErrReconcile = errors.New("this source namespace already imported a different snapshot or plan; explicit reconciliation is required")
var ErrTarget = errors.New("target import failed; the transaction was rolled back")

type Options struct{ Namespace, SnapshotSHA256, SourceTimezone, HouseholdName string }
type PersonRecord struct {
	Record                 models.Person
	Archived, PhotoPresent bool
	Photo                  []byte
}
type StoreRecord struct {
	Record   models.ShoppingStore
	Archived bool
}
type Record struct {
	Entity                    string
	SourceID                  int64
	SourceKey, TargetTable    string
	TargetID                  int64
	TargetKey, Cycle, Payload string
}
type Plan struct {
	Options     Options
	Source      legacysnapshot.Report
	Household   models.Household
	People      []PersonRecord
	Stores      []StoreRecord
	Events      []models.CalendarEvent
	Chores      []models.Chore
	Completions []models.ChoreCompletion
	Credits     []models.ChoreCredit
	Items       []models.ShoppingItem
	Activities  []models.EntryActivity
	Records     []Record
	Settings    []legacysnapshot.Setting
	Preferences []legacysnapshot.Preference
	Counts      map[string]int
	Warnings    []string
	Digest      string
}

// Summary contains only hashes, aggregate counts and fixed policy messages.
// Keep even these inventory reports private; no household strings are included.
type Summary struct {
	SnapshotSHA256, SchemaSHA256, PlanSHA256, Variant string
	Counts                                            map[string]int
	Warnings                                          []string
	AlreadyImported                                   bool
}
