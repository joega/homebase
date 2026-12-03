package calendar

import (
	"app/today"
	"context"
	"fmt"
	"go.laravel.com/date"
	"strings"
	"time"
)

// TodaySummary reads current local occurrences; it never materializes them or
// runs provider work. Original blank end times remain blank in stored series.
func TodaySummary(ctx context.Context) (today.Snapshot, []today.Event, int, error) {
	board, e := Read(ctx, "day", "")
	if e != nil {
		return today.Snapshot{}, nil, 0, e
	}
	zone, _ := time.LoadLocation(board.Timezone)
	now := date.Now(ctx)
	local := now.In(zone)
	midnight := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, zone)
	expires := now.Add(5 * time.Minute)
	if midnight.Before(expires) {
		expires = midnight
	}
	fresh := now.Add(time.Minute)
	if !fresh.Before(expires) {
		fresh = now.Add(expires.Sub(now) / 2)
	}
	snapshot := today.Snapshot{State: today.Empty, Source: "Household calendar", ObservedAt: board.ReadAt, FreshUntil: fresh, ExpiresAt: expires}
	events := []today.Event{}
	total := 0
	for _, o := range board.Days[0].Events {
		if !o.AllDay && !now.Before(o.EndAt) {
			continue
		}
		total++
		if len(events) >= 8 {
			continue
		}
		label := "All day"
		deadline := midnight
		if !o.AllDay {
			label = o.StartAt.In(zone).Format("3:04 PM")
			deadline = o.EndAt
		}
		initials := ""
		tone := "household"
		if o.Event.PersonID != nil {
			for _, word := range strings.Fields(o.Person) {
				if word != "" {
					initials += string([]rune(word)[0])
					if len([]rune(initials)) == 2 {
						break
					}
				}
			}
			tone = []string{"sage", "clay", "lavender", "blue"}[uint64(*o.Event.PersonID-1)%4]
		}
		events = append(events, today.Event{Time: label, Title: o.Event.Title, Detail: o.Event.Location, Person: o.Person, Initials: initials, Tone: tone, URL: fmt.Sprintf("/calendar/events/%d?on=%s&mode=day&date=%s", o.Event.ID, o.Date, o.Date), ExpiresAt: deadline.UnixMilli()})
	}
	if total > 0 {
		snapshot.State = today.Ready
	}
	return snapshot, events, max(total-len(events), 0), nil
}
