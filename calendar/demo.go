package calendar

import (
	"app/models"
	"app/recurrence"
	"fmt"
	"time"
)

// Demo builds only fictional transient data. No household/cache/provider access.
func Demo(mode, selected, scenario string) (Board, error) {
	if scenario == "" {
		scenario = "ready"
	}
	if scenario != "ready" && scenario != "empty" && scenario != "busy" && scenario != "long" {
		return Board{}, fmt.Errorf("unknown calendar preview")
	}
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	if selected == "" {
		selected = "2026-12-02"
	}
	start, count, e := Window(mode, selected)
	if e != nil {
		return Board{}, e
	}
	events := DemoEvents(scenario)
	board := Board{Mode: mode, Date: selected, Timezone: zone.String(), Today: "2026-12-02", HouseholdVersion: 1, ReadAt: now}
	for i := range count {
		key := start.AddDate(0, 0, i).Format("2006-01-02")
		day := Day{Date: key, Events: []Occurrence{}}
		for _, item := range events {
			if !recurrence.Matches(Rule(item), key) {
				continue
			}
			begin, end, allDay, e := recurrence.EventTimes(key, item.StartTime, item.EndTime, zone)
			if e != nil {
				continue
			}
			day.Events = append(day.Events, Occurrence{Event: item, Date: key, Person: item.PersonName, StartAt: begin, EndAt: end, AllDay: allDay})
		}
		board.Days = append(board.Days, day)
	}
	return board, nil
}
func DemoEvents(scenario string) []models.CalendarEvent {
	if scenario == "empty" {
		return nil
	}
	a, j := int64(1), int64(2)
	list := []models.CalendarEvent{
		{ID: 1, Title: "Morning walk", Date: "2026-12-02", StartTime: "10:00", EndTime: "11:00", Location: "Community park", PersonID: &a, PersonName: "Alex"},
		{ID: 2, Title: "School pickup", Date: "2026-12-02", StartTime: "15:00", Location: "School entrance", PersonID: &j, PersonName: "Jamie"},
		{ID: 3, Title: "Family dinner", Date: "2026-12-02", StartTime: "18:00", PersonName: "Household"},
		{ID: 4, Title: "Library books due", Date: "2026-12-02", PersonName: "Household"},
		{ID: 5, Title: "Weekly planning", Date: "2026-12-03", StartTime: "09:00", PersonName: "Household"},
		{ID: 6, Title: "Piano lesson", Date: "2026-12-03", StartTime: "16:00", PersonID: &j, PersonName: "Jamie"},
		{ID: 7, Title: "Dentist", Date: "2026-12-04", StartTime: "11:00", PersonID: &a, PersonName: "Alex"},
		{ID: 8, Title: "School closed", Date: "2026-12-04", PersonName: "Household"},
	}
	if scenario == "busy" {
		for i := 0; i < 8; i++ {
			list = append(list, models.CalendarEvent{ID: int64(20 + i), Title: fmt.Sprintf("Overlapping sample %d", i+1), Date: "2026-12-02", StartTime: "12:00", EndTime: "13:00", PersonName: "Household"})
		}
		for i := 0; i < 4; i++ {
			list = append(list, models.CalendarEvent{ID: int64(40 + i), Title: fmt.Sprintf("All-day sample %d", i+1), Date: "2026-12-02", PersonName: "Household"})
		}
	}
	if scenario == "long" {
		list[0].Title = "A longer household appointment with a clear location and assignment for this calendar screen"
		list[0].Location = "The community center meeting room near the main entrance"
	}
	for i := range list {
		list[i].EntryKey = fmt.Sprintf("%032x", list[i].ID)
		list[i].HouseholdID = 1
		list[i].Version = 1
		list[i].RepeatEvery = 1
	}
	return list
}
