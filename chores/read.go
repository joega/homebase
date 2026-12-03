package chores

import (
	"app/devices"
	"app/models"
	"app/people"
	"app/recurrence"
	"context"
	"errors"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var ErrCapacity = errors.New("too much chore history for this view; choose a smaller period")

func due(c models.Chore, day string) bool {
	if recurrence.Validate(Rule(c), true) != nil {
		return false
	}
	if c.Repeat == "" {
		return c.Date == "" || c.Date <= day
	}
	return recurrence.Matches(Rule(c), day)
}
func cycleFor(c models.Chore, day string) string {
	if c.Repeat == "" {
		return "once"
	}
	return day
}
func Find(ctx context.Context, id int64) (models.Chore, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return models.Chore{}, e
	}
	return model.Query[models.Chore]().WhereEq("household_id", int64(1)).WhereNull("deleted_at").Find(ctx, id)
}
func normalizePerson(value string, members []models.Person) (string, error) {
	if value == "" {
		value = "all"
	}
	if value == "all" || value == "household" {
		return value, nil
	}
	id, e := strconv.ParseInt(value, 10, 64)
	if e == nil && id > 0 && strconv.FormatInt(id, 10) == value {
		for _, p := range members {
			if p.ID == id && p.ChoreEligible {
				return value, nil
			}
		}
	}
	return "", field("person", "Choose an eligible household person, Household or All.")
}
func personMatches(filter string, id *int64) bool {
	return filter == "all" || filter == "household" && id == nil || id != nil && filter == strconv.FormatInt(*id, 10)
}
func Read(ctx context.Context, filter Filter) (Board, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return Board{}, e
	}
	var out Board
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := model.Query[models.Household]().WhereEq("id", int64(1)).SharedLock().First(ctx)
		if e != nil {
			return e
		}
		zone, e := time.LoadLocation(house.Timezone)
		if e != nil {
			return e
		}
		members, e := people.List(ctx, true)
		if e != nil {
			return e
		}
		filter.Person, e = normalizePerson(filter.Person, members)
		if e != nil {
			return e
		}
		if filter.Scope == "" {
			filter.Scope = "today"
		}
		if filter.Scope != "today" && filter.Scope != "all" {
			return field("scope", "Choose Today or All chores.")
		}
		if filter.Routine == "" {
			filter.Routine = "all"
		}
		if filter.Routine != "all" && !validRoutine(filter.Routine) {
			return field("routine", "Choose a valid routine.")
		}
		now := date.Now(ctx)
		out = Board{Day: now.In(zone).Format("2006-01-02"), Timezone: house.Timezone, HouseholdVersion: house.Version, ReadAt: now, Filter: filter}
		byID := map[int64]models.Person{}
		for _, p := range members {
			byID[p.ID] = p
			if p.ChoreEligible {
				out.People = append(out.People, p)
			}
		}
		query := model.Query[models.Chore]().WhereEq("household_id", int64(1)).WhereNull("deleted_at")
		if filter.Routine != "all" {
			query = query.WhereEq("routine", filter.Routine)
		}
		if filter.Person == "household" {
			excluded := []int64{}
			for _, p := range members {
				if !p.ChoreEligible {
					excluded = append(excluded, p.ID)
				}
			}
			query = query.WhereGroup(func(q *model.Builder[models.Chore]) *model.Builder[models.Chore] {
				return q.WhereNull("person_id").OrWhereGroup(func(other *model.Builder[models.Chore]) *model.Builder[models.Chore] {
					return other.WhereIn("person_id", excluded)
				})
			})
		} else if filter.Person != "all" {
			id, _ := strconv.ParseInt(filter.Person, 10, 64)
			query = query.WhereEq("person_id", id)
		}
		rows, e := query.OrderBy("id").Limit(10001).Get(ctx)
		if e != nil {
			return e
		}
		if len(rows) > 10000 {
			return ErrCapacity
		}
		keys := make([]string, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, row.EntryKey)
		}
		// At most two unique cycles per active chore are relevant. Retained
		// orphan and removed-chore history must not enlarge a board read.
		states, e := model.Query[models.ChoreCompletion]().WhereIn("entry_key", keys).WhereGroup(func(q *model.Builder[models.ChoreCompletion]) *model.Builder[models.ChoreCompletion] {
			return q.WhereEq("cycle", "once").OrWhereEq("cycle", out.Day)
		}).Get(ctx)
		if e != nil {
			return e
		}
		stateMap := map[string]models.ChoreCompletion{}
		for _, s := range states {
			stateMap[s.EntryKey+":"+s.Cycle] = s
		}
		for _, routine := range []string{"Morning", "Afternoon", "Evening"} {
			group := Group{Routine: routine, Pending: []Item{}, Done: []Item{}}
			for _, c := range rows {
				if c.Routine != routine || filter.Routine != "all" && c.Routine != filter.Routine {
					continue
				}
				name, id := "Household", (*int64)(nil)
				if c.PersonID != nil {
					if p, ok := byID[*c.PersonID]; ok && p.ChoreEligible {
						id, name = &p.ID, p.Name
					}
				}
				if !personMatches(filter.Person, id) {
					continue
				}
				isDue := due(c, out.Day)
				if filter.Scope == "today" && !isDue {
					continue
				}
				s, ok := stateMap[c.EntryKey+":"+cycleFor(c, out.Day)]
				if !ok {
					s = models.ChoreCompletion{ChoreID: c.ID, EntryKey: c.EntryKey, Cycle: cycleFor(c, out.Day), Day: out.Day}
				}
				item := Item{Chore: c, Completion: s, Assignee: name, AssigneeID: id, RepeatLabel: recurrence.Label(Rule(c)), Due: isDue, Done: s.Done}
				if isDue && !s.Done {
					out.DueCount++
				}
				if s.Done {
					group.Done = append(group.Done, item)
				} else {
					group.Pending = append(group.Pending, item)
				}
			}
			out.Groups = append(out.Groups, group)
		}
		return nil
	})
	return out, e
}

// Credits paginates retained history independently of a chore's current state.
func Credits(ctx context.Context, entryKey string, beforeID int64) ([]models.ChoreCredit, int64, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return nil, 0, e
	}
	if beforeID < 0 || entryKey != "" && !keyValid(entryKey) {
		return nil, 0, field("history", "Choose a valid history cursor.")
	}
	query := model.Query[models.ChoreCredit]()
	if entryKey != "" {
		query = query.WhereEq("entry_key", entryKey)
	}
	if beforeID > 0 {
		query = query.WhereLt("id", beforeID)
	}
	rows, e := query.OrderByDesc("id").Limit(51).Get(ctx)
	if e != nil {
		return nil, 0, e
	}
	next := int64(0)
	if len(rows) > 50 {
		rows = rows[:50]
		next = rows[49].ID
	}
	return rows, next, nil
}
