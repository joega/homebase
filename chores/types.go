// Package chores owns due cycles, completion state and retained household credit.
package chores

import (
	"app/attribution"
	"app/models"
	"app/recurrence"
	"errors"
	"time"
)

var ErrConflict = errors.New("chore, completion or household context changed")
var ErrActorChanged = attribution.ErrActorChanged

type Actor = attribution.Actor
type Input struct {
	Key, Title, Routine, Date, Repeat, RepeatUntil string
	RepeatEvery, RepeatDays                        int
	PersonID, Version, HouseholdVersion            int64
}
type Filter struct{ Person, Routine, Scope string }
type Item struct {
	Chore                 models.Chore
	Completion            models.ChoreCompletion
	Assignee, RepeatLabel string
	AssigneeID            *int64
	Due, Done             bool
}
type Group struct {
	Routine       string
	Pending, Done []Item
}
type Board struct {
	Day, Timezone    string
	HouseholdVersion int64
	ReadAt           time.Time
	Filter           Filter
	Groups           []Group
	People           []models.Person
	DueCount         int
}
type Eligibility struct {
	PersonID, Version int64
	Eligible          bool
}
type ChartFilter struct{ Period, Date, Person string }
type Bucket struct {
	Label, Date string
	Count       int
}
type Contributor struct {
	PersonID       *int64
	Name           string
	Count, BestRun int
	Badge          string
	Archived       bool
}
type Chart struct {
	Period, Date, Timezone, Start, End string
	Buckets                            []Bucket
	People                             []Contributor
	Total, Helpers, BestRun            int
}

func Rule(c models.Chore) recurrence.Rule {
	return recurrence.Rule{Date: c.Date, Repeat: c.Repeat, Every: c.RepeatEvery, Days: c.RepeatDays, Until: c.RepeatUntil}
}
