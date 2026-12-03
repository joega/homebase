// Package calendar owns household event series and transient occurrences.
package calendar

import (
	"app/attribution"
	"app/models"
	"app/recurrence"
	"errors"
	"time"
)

var ErrConflict = errors.New("event or household settings changed while editing")
var ErrActorChanged = attribution.ErrActorChanged
var ErrCapacity = errors.New("too many events in this calendar window; choose a smaller view")

type Actor = attribution.Actor
type Input struct {
	Key, Title, Date, Start, End, Location, Repeat, RepeatUntil string
	PersonID                                                    int64
	RepeatEvery, RepeatDays                                     int
	Version, HouseholdVersion                                   int64
}
type Occurrence struct {
	Event          models.CalendarEvent
	Date, Person   string
	StartAt, EndAt time.Time
	AllDay         bool
}
type Day struct {
	Date   string
	Events []Occurrence
}
type Board struct {
	Mode, Date, Timezone, Today string
	HouseholdVersion            int64
	Days                        []Day
	ReadAt                      time.Time
}

func Rule(e models.CalendarEvent) recurrence.Rule {
	return recurrence.Rule{Date: e.Date, Repeat: e.Repeat, Until: e.RepeatUntil, Every: e.RepeatEvery, Days: e.RepeatDays}
}
func ValidMode(s string) bool { return s == "day" || s == "3day" || s == "week" || s == "month" }
func Window(mode, date string) (time.Time, int, error) {
	d, e := time.Parse("2006-01-02", date)
	if e != nil || !ValidMode(mode) {
		return time.Time{}, 0, errors.New("invalid calendar view")
	}
	count := 1
	switch mode {
	case "3day":
		count = 3
	case "week":
		count = 7
	case "month":
		d = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		d = d.AddDate(0, 0, -(int(d.Weekday())+6)%7)
		count = 42
	}
	return d, count, nil
}
