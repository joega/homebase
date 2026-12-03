package calendar

import (
	"app/devices"
	"app/models"
	"app/people"
	"app/recurrence"
	"context"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"sort"
	"time"
)

func Find(ctx context.Context, id int64) (models.CalendarEvent, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return models.CalendarEvent{}, e
	}
	return model.Query[models.CalendarEvent]().WhereEq("household_id", int64(1)).WhereNull("deleted_at").Find(ctx, id)
}
func Read(ctx context.Context, mode, selected string) (Board, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return Board{}, e
	}
	var out Board
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.Household]().WhereEq("id", int64(1)).SharedLock().First(ctx); e != nil {
			return e
		}
		var e error
		out, e = read(ctx, mode, selected)
		return e
	})
	return out, err
}
func read(ctx context.Context, mode, selected string) (Board, error) {
	house, e := model.Find[models.Household](ctx, int64(1))
	if e != nil {
		return Board{}, e
	}
	zone, e := time.LoadLocation(house.Timezone)
	if e != nil {
		return Board{}, e
	}
	now := date.Now(ctx)
	if selected == "" {
		selected = now.In(zone).Format("2006-01-02")
	}
	start, count, e := Window(mode, selected)
	if e != nil {
		return Board{}, e
	}
	end := start.AddDate(0, 0, count-1).Format("2006-01-02")
	rows, e := model.Query[models.CalendarEvent]().WhereEq("household_id", int64(1)).WhereNull("deleted_at").WhereLe("date", end).WhereGroup(func(q *model.Builder[models.CalendarEvent]) *model.Builder[models.CalendarEvent] {
		return q.WhereGroup(func(q *model.Builder[models.CalendarEvent]) *model.Builder[models.CalendarEvent] {
			return q.WhereEq("repeat", "").WhereGe("date", start.Format("2006-01-02"))
		}).OrWhereGroup(func(q *model.Builder[models.CalendarEvent]) *model.Builder[models.CalendarEvent] {
			return q.WhereNe("repeat", "").WhereGroup(func(q *model.Builder[models.CalendarEvent]) *model.Builder[models.CalendarEvent] {
				return q.WhereEq("repeat_until", "").OrWhereGe("repeat_until", start.Format("2006-01-02"))
			})
		})
	}).OrderBy("start_time").OrderBy("id").Limit(1001).Get(ctx)
	if e != nil {
		return Board{}, e
	}
	if len(rows) > 1000 {
		return Board{}, ErrCapacity
	}
	members, e := people.List(ctx, true)
	if e != nil {
		return Board{}, e
	}
	names := map[int64]string{}
	for _, p := range members {
		names[p.ID] = p.Name
	}
	board := Board{Mode: mode, Date: selected, Timezone: house.Timezone, Today: now.In(zone).Format("2006-01-02"), HouseholdVersion: house.Version, ReadAt: now}
	for i := range count {
		key := start.AddDate(0, 0, i).Format("2006-01-02")
		day := Day{Date: key, Events: []Occurrence{}}
		for _, item := range rows {
			if !recurrence.Matches(Rule(item), key) {
				continue
			}
			begin, finish, allDay, e := recurrence.EventTimes(key, item.StartTime, item.EndTime, zone)
			if e != nil {
				continue
			}
			name := item.PersonName
			if item.PersonID != nil && names[*item.PersonID] != "" {
				name = names[*item.PersonID]
			}
			if name == "" || name == "Anyone" {
				name = "Household"
			}
			day.Events = append(day.Events, Occurrence{Event: item, Date: key, Person: name, StartAt: begin, EndAt: finish, AllDay: allDay})
		}
		sort.SliceStable(day.Events, func(i, j int) bool {
			a, b := day.Events[i], day.Events[j]
			if a.AllDay != b.AllDay {
				return !a.AllDay
			}
			if a.Event.StartTime != b.Event.StartTime {
				return a.Event.StartTime < b.Event.StartTime
			}
			return a.Event.ID < b.Event.ID
		})
		board.Days = append(board.Days, day)
	}
	return board, nil
}
