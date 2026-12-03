package legacysnapshot

import "errors"

var ErrCapacity = errors.New("snapshot exceeds bounded import read capacity")
var ErrExpectedHash = errors.New("a matching canonical SHA-256 snapshot identity is required")

// Data contains private source records for validation and import. Do not print,
// marshal to public output, or log it. Missing old columns stay unknown; Variant
// in the accompanying Report determines their explicit import interpretation.
type Data struct {
	Entries     []Entry
	People      []Person
	Completions []Completion
	Credits     []Credit
	Activities  []Activity
	Stores      []Store
	Preferences []Preference
	Settings    []Setting
}
type Entry struct {
	ID, Daily, Done, RepeatEvery, RepeatDays                          int64
	PersonID, CreatedByID, CompletedByID, ShopID                      *int64
	EntryKey, Kind, Title, Owner, Routine, Quantity, Date, Start, End string
	Repeat, RepeatUntil, Location                                     string
	CreatedByName, CreatedAt, CompletedByName, CompletedAt            string
}
type Person struct {
	ID, Active, ChoreEligible int64
	Name                      string
	Photo                     []byte
	PhotoPresent              bool
}
type Completion struct {
	EntryID int64
	Day     string
}
type Credit struct {
	ID, EntryID                                                              int64
	EntryKey, Cycle, Day, CompletedAt, PersonName, Title, AssignedPersonName string
	PersonID, AssignedPersonID                                               *int64
}
type Activity struct {
	SourceID, EntryID                                           int64
	EntryKey, Kind, Action, ActorName, Title, OccurredAt, Cycle string
	ActorID                                                     *int64
}
type Store struct {
	ID, Active int64
	Name       string
}
type Preference struct {
	PersonID     int64
	CalendarMode string
}
type Setting struct {
	Key   string
	Value []byte
	Blob  bool
}
