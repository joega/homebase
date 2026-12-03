// Package recurrence matches household calendar dates and resolves local wall
// times. It owns no persistence, occurrence materialization or framework state.
// Adapted from Home HQ; see LICENSE for the retained MIT notice.
package recurrence

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Rule retains the original series anchor. Days uses Sunday bit 0 through
// Saturday bit 6; custom week intervals are anchored to Monday.
type Rule struct {
	Date, Repeat, Until string
	Every, Days         int
}

// Normalize preserves legacy defaults and ignores irrelevant one-time fields.
// An unanchored legacy daily chore must be converted to Repeat="daily" by its
// caller; there is deliberately no event/chore distinction in this package.
func Normalize(rule Rule) Rule {
	if rule.Every == 0 {
		rule.Every = 1
	}
	if rule.Repeat == "" {
		rule.Every, rule.Days, rule.Until = 1, 0, ""
	}
	if rule.Repeat == "weekdays" {
		rule.Every = 1
	}
	return rule
}

func calendarDate(value string) (time.Time, error) {
	date, err := time.Parse("2006-01-02", value)
	if err != nil || date.Year() < 1 || date.Year() > 9999 || date.Format("2006-01-02") != value {
		return time.Time{}, errors.New("Choose a valid calendar date.")
	}
	return date, nil
}

// Validate permits an empty date for one-time chores, whose due rule is owned
// by the chore domain. Calendar events must require their own anchor date.
// Only the explicit flag permits an unanchored, every-day legacy chore.
func Validate(rule Rule, allowUnanchoredDaily bool) error {
	rule = Normalize(rule)
	switch rule.Repeat {
	case "", "daily", "weekdays", "weekly", "custom", "monthly", "yearly":
	default:
		return errors.New("Choose a valid repeat schedule.")
	}
	if rule.Every < 1 || rule.Every > 99 {
		return errors.New("Repeat every 1–99 days, weeks, months or years.")
	}
	if rule.Days < 0 || rule.Days > 127 {
		return errors.New("Choose valid days of the week.")
	}
	if rule.Repeat == "custom" && rule.Days == 0 {
		return errors.New("Select at least one day of the week.")
	}
	if rule.Date != "" {
		if _, err := calendarDate(rule.Date); err != nil {
			return errors.New("Choose a valid start date.")
		}
	} else if rule.Repeat != "" && !(allowUnanchoredDaily && rule.Repeat == "daily" && rule.Every == 1) {
		return errors.New("Choose when this schedule starts.")
	}
	if rule.Until != "" {
		if _, err := calendarDate(rule.Until); err != nil {
			return errors.New("Choose a valid end date.")
		}
		if rule.Date != "" && rule.Until < rule.Date {
			return errors.New("The end date must be on or after the start date.")
		}
	}
	return nil
}

// Matches compares abstract calendar dates in UTC, so a DST transition cannot
// turn a recurring calendar day into a 23- or 25-hour interval. It neither
// changes the anchor nor resolves event wall times. Invalid rules match nothing.
func Matches(rule Rule, date string) bool {
	rule = Normalize(rule)
	if Validate(rule, true) != nil {
		return false
	}
	day, err := calendarDate(date)
	if err != nil {
		return false
	}
	if rule.Repeat == "" {
		return rule.Date == date
	}
	if rule.Until != "" && date > rule.Until {
		return false
	}
	if rule.Date == "" {
		return rule.Repeat == "daily" && rule.Every == 1
	}
	if date < rule.Date {
		return false
	}
	start, err := calendarDate(rule.Date)
	if err != nil {
		return false
	}
	delta := (day.Unix() - start.Unix()) / 86400
	switch rule.Repeat {
	case "daily":
		return delta%int64(rule.Every) == 0
	case "weekdays":
		return day.Weekday() != time.Saturday && day.Weekday() != time.Sunday
	case "weekly":
		return day.Weekday() == start.Weekday() && (delta/7)%int64(rule.Every) == 0
	case "custom":
		startMonday := start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		dayMonday := day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
		weeks := (dayMonday.Unix() - startMonday.Unix()) / (7 * 86400)
		return rule.Days&(1<<int(day.Weekday())) != 0 && weeks%int64(rule.Every) == 0
	case "monthly":
		months := (day.Year()-start.Year())*12 + int(day.Month()) - int(start.Month())
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		return months%rule.Every == 0 && day.Day() == min(start.Day(), last)
	case "yearly":
		last := time.Date(day.Year(), start.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		return (day.Year()-start.Year())%rule.Every == 0 && day.Month() == start.Month() && day.Day() == min(start.Day(), last)
	}
	return false
}

func Label(rule Rule) string {
	rule = Normalize(rule)
	if Validate(rule, true) != nil {
		return "Invalid schedule"
	}
	if rule.Repeat == "" {
		return "One time"
	}
	if rule.Repeat == "weekdays" {
		return "Weekdays"
	}
	if rule.Repeat == "custom" {
		names := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
		var days []string
		for _, day := range []int{1, 2, 3, 4, 5, 6, 0} {
			if rule.Days&(1<<day) != 0 {
				days = append(days, names[day])
			}
		}
		label := strings.Join(days, ", ")
		if rule.Every > 1 {
			label += fmt.Sprintf(" · every %d weeks", rule.Every)
		}
		return label
	}
	if rule.Every > 1 {
		unit := map[string]string{"daily": "day", "weekly": "week", "monthly": "month", "yearly": "year"}[rule.Repeat]
		return fmt.Sprintf("Every %d %ss", rule.Every, unit)
	}
	return map[string]string{"daily": "Daily", "weekly": "Weekly", "monthly": "Monthly", "yearly": "Yearly"}[rule.Repeat]
}

// WallTime resolves one local occurrence using Go's standard fold selection.
// Round-tripping the complete local date and clock rejects gaps, including an
// IANA transition that skipped an entire date; it never silently shifts a time.
func WallTime(date, clock string, zone *time.Location) (time.Time, error) {
	if zone == nil {
		return time.Time{}, errors.New("Choose a household time zone.")
	}
	if _, err := calendarDate(date); err != nil {
		return time.Time{}, err
	}
	parsed, err := time.Parse("15:04", clock)
	if err != nil || parsed.Format("15:04") != clock {
		return time.Time{}, errors.New("Choose a valid local time.")
	}
	value := date + "T" + clock
	at, err := time.ParseInLocation("2006-01-02T15:04", value, zone)
	if err != nil || at.Format("2006-01-02T15:04") != value {
		return time.Time{}, errors.New("That local time does not exist in the household time zone.")
	}
	return at, nil
}

// EventTimes validates a transient occurrence. All-day events retain date-only
// meaning and return zero instants. Explicit ends stay on the same local date.
// A missing end uses the legacy effective 60 wall-clock minutes; its gap target
// advances to the first valid minute instead of invalidating a valid event.
func EventTimes(date, start, end string, zone *time.Location) (startAt, endAt time.Time, allDay bool, err error) {
	if zone == nil {
		return startAt, endAt, false, errors.New("Choose a household time zone.")
	}
	if _, err = calendarDate(date); err != nil {
		return startAt, endAt, false, err
	}
	if start == "" {
		if end != "" {
			return startAt, endAt, false, errors.New("Set a start time before an end time.")
		}
		return startAt, endAt, true, nil
	}
	if startAt, err = WallTime(date, start, zone); err != nil {
		return startAt, endAt, false, errors.New("Choose a valid start time in the household time zone.")
	}
	if end != "" {
		endAt, err = WallTime(date, end, zone)
		if err != nil || !endAt.After(startAt) {
			return startAt, endAt, false, errors.New("The end time must exist and be after the start time on the same date.")
		}
		return startAt, endAt, false, nil
	}
	// Arithmetic in UTC here is deliberate: it advances wall coordinates, not
	// the resolved instant across a 23-/25-hour household day.
	wall, _ := time.Parse("2006-01-02T15:04", date+"T"+start)
	wall = wall.Add(time.Hour)
	for minute := 0; minute <= 48*60; minute++ {
		candidate := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, zone)
		if candidate.Year() == wall.Year() && candidate.Month() == wall.Month() && candidate.Day() == wall.Day() && candidate.Hour() == wall.Hour() && candidate.Minute() == wall.Minute() && candidate.After(startAt) {
			return startAt, candidate, false, nil
		}
		wall = wall.Add(time.Minute)
	}
	return startAt, endAt, false, errors.New("The effective end time could not be resolved in the household time zone.")
}
