package chores

import (
	"app/models"
	"app/recurrence"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// Demo is transient fictional data. It never reads household records or providers.
func Demo(filter Filter, scenario string) Board {
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	if filter.Person == "" {
		filter.Person = "all"
	}
	if filter.Routine == "" {
		filter.Routine = "all"
	}
	if filter.Scope == "" {
		filter.Scope = "today"
	}
	a, j := int64(1), int64(2)
	b := Board{Day: "2026-12-02", Timezone: zone.String(), ReadAt: now, HouseholdVersion: 1, Filter: filter, People: []models.Person{{ID: a, Name: "Alex", ChoreEligible: true, Version: 1}, {ID: j, Name: "Jamie", ChoreEligible: true, Version: 1}}}
	rows := []models.Chore{
		{ID: 1, Title: "Schoolbags", Routine: "Morning", PersonID: &a, PersonName: "Alex", Date: "2026-12-01", Repeat: "weekdays", RepeatEvery: 1},
		{ID: 2, Title: "Feed pets", Routine: "Morning", PersonID: &j, PersonName: "Jamie", Date: "2026-12-01", Repeat: "daily", RepeatEvery: 1},
		{ID: 3, Title: "Water plants", Routine: "Afternoon", PersonName: "Household", Date: "2026-12-02", Repeat: "weekly", RepeatEvery: 1},
		{ID: 4, Title: "Kitchen reset", Routine: "Evening", PersonID: &j, PersonName: "Jamie", Date: "2026-12-01", Repeat: "daily", RepeatEvery: 1},
		{ID: 5, Title: "Take out recycling", Routine: "Morning", PersonID: &a, PersonName: "Alex", Date: "2026-12-02", RepeatEvery: 1},
		{ID: 6, Title: "Feed cat", Routine: "Morning", PersonName: "Household", Date: "2026-12-01", Repeat: "daily", RepeatEvery: 1},
		{ID: 7, Title: "Clean hallway cupboard", Routine: "Afternoon", PersonID: &a, PersonName: "Alex", Date: "2026-12-05", RepeatEvery: 1},
	}
	if scenario == "empty" {
		rows = nil
	}
	if scenario == "long" {
		rows[0].Title = "Pack schoolbags, library books and the permission slip for the morning trip"
		rows[0].PersonName = "Alex with a longer household display name"
		b.People[0].Name = rows[0].PersonName
	}
	for _, routine := range []string{"Morning", "Afternoon", "Evening"} {
		g := Group{Routine: routine}
		for _, c := range rows {
			if c.Routine != routine || filter.Routine != "all" && filter.Routine != routine || !personMatches(filter.Person, c.PersonID) {
				continue
			}
			c.EntryKey = fmt.Sprintf("%032x", c.ID)
			c.Version = 1
			isDue := due(c, b.Day)
			if filter.Scope == "today" && !isDue {
				continue
			}
			state := models.ChoreCompletion{ChoreID: c.ID, EntryKey: c.EntryKey, Cycle: cycleFor(c, b.Day), Day: b.Day}
			if c.ID == 5 || c.ID == 6 {
				state.Done = true
				state.Version = 1
				name, id, hour, minute := "Jamie", &j, 8, 10
				if c.ID == 6 {
					name, id, minute = "Alex", &a, 30
				}
				at := time.Date(2026, 12, 2, hour, minute, 0, 0, zone)
				state.CompletedByName = name
				state.CompletedByPersonID = id
				state.CompletedAt = &at
			}
			item := Item{Chore: c, Completion: state, Assignee: c.PersonName, AssigneeID: c.PersonID, RepeatLabel: recurrence.Label(Rule(c)), Due: isDue, Done: state.Done}
			if state.Done {
				g.Done = append(g.Done, item)
			} else {
				g.Pending = append(g.Pending, item)
				if isDue {
					b.DueCount++
				}
			}
		}
		b.Groups = append(b.Groups, g)
	}
	return b
}

// DemoCredits retains distinct assignee/completer snapshots, including unknown
// historical attribution. These synthetic rows never become household records.
func DemoCredits() []models.ChoreCredit {
	zone, _ := time.LoadLocation("America/New_York")
	a, j := int64(1), int64(2)
	out := []models.ChoreCredit{}
	id := int64(1)
	for d := time.Date(2026, 11, 1, 0, 0, 0, 0, zone); !d.After(time.Date(2026, 12, 2, 0, 0, 0, 0, zone)); d = d.AddDate(0, 0, 1) {
		if d.Format("2006-01-02") == "2026-12-02" {
			for _, sample := range []struct {
				key                       int
				title, name, assignedName string
				person, assigned          *int64
				minute                    int
			}{
				{5, "Take out recycling", "Jamie", "Alex", &j, &a, 10},
				{6, "Feed cat", "Alex", "Household", &a, nil, 30},
			} {
				at := time.Date(2026, 12, 2, 8, sample.minute, 0, 0, zone)
				cycle := "2026-12-02"
				if sample.key == 5 {
					cycle = "once"
				}
				out = append(out, models.ChoreCredit{ID: id, EntryKey: fmt.Sprintf("%032x", sample.key), Cycle: cycle, Day: "2026-12-02", Title: sample.title, PersonID: sample.person, PersonName: sample.name, AssignedPersonID: sample.assigned, AssignedPersonName: sample.assignedName, CompletedAt: &at})
				id++
			}
			continue
		}
		for n := 0; n < 1+d.Day()%3; n++ {
			if d.Day()%7 == 0 {
				continue
			}
			person, name := &a, "Alex"
			if (d.Day()+n)%2 == 0 {
				person, name = &j, "Jamie"
			}
			assigned, assignedName := &j, "Jamie"
			if n == 1 {
				assigned, assignedName = nil, "Household"
			}
			at := time.Date(d.Year(), d.Month(), d.Day(), 8, 10+n*10, 0, 0, zone)
			out = append(out, models.ChoreCredit{ID: id, EntryKey: fmt.Sprintf("%032x", n+1), Cycle: d.Format("2006-01-02"), Day: d.Format("2006-01-02"), Title: []string{"Schoolbags", "Kitchen reset", "Water plants"}[n], PersonID: person, PersonName: name, AssignedPersonID: assigned, AssignedPersonName: assignedName, CompletedAt: &at})
			id++
		}
	}
	out = append(out, models.ChoreCredit{ID: id, EntryKey: fmt.Sprintf("%032x", 99), Cycle: "once", Day: "2026-11-02", Title: "A retained chore since removed", PersonName: "", AssignedPersonName: ""})
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}
func DemoChart(f ChartFilter) Chart {
	if f.Period != "day" && f.Period != "year" {
		f.Period = "month"
	}
	if f.Person == "" {
		f.Person = "all"
	}
	d, e := time.Parse("2006-01-02", f.Date)
	if e != nil {
		d = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	}
	f.Date = d.Format("2006-01-02")
	start, end := d, d.AddDate(0, 0, 1)
	if f.Period == "month" {
		start = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		end = start.AddDate(0, 1, 0)
	}
	if f.Period == "year" {
		start = time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		end = start.AddDate(1, 0, 0)
	}
	scan := start
	if f.Period == "day" {
		scan = start.AddDate(0, 0, -6)
	}
	out := Chart{Period: f.Period, Date: f.Date, Timezone: "America/New_York", Start: start.Format("2006-01-02"), End: end.Format("2006-01-02")}
	counts := map[string]*chartCount{}
	for _, p := range Demo(Filter{}, "").People {
		if personMatches(f.Person, &p.ID) {
			counts[strconv.FormatInt(p.ID, 10)] = &chartCount{row: Contributor{PersonID: &p.ID, Name: p.Name}, days: map[string]bool{}}
		}
	}
	buckets, days := map[string]int{}, map[string]bool{}
	for _, c := range DemoCredits() {
		if c.Day < scan.Format("2006-01-02") || c.Day >= out.End || !personMatches(f.Person, c.PersonID) || f.Person == "household" && c.PersonID == nil && c.PersonName != "Household" && c.PersonName != "Anyone" {
			continue
		}
		key := c.Day
		if f.Period == "year" {
			key = key[:7]
		}
		buckets[key]++
		if c.Day < out.Start {
			continue
		}
		personKey, name := "household", "Household"
		if c.PersonID != nil {
			personKey, name = strconv.FormatInt(*c.PersonID, 10), c.PersonName
		} else if c.PersonName == "" {
			personKey, name = "unknown", "Unknown person"
		}
		v := counts[personKey]
		if v == nil {
			v = &chartCount{row: Contributor{PersonID: c.PersonID, Name: name}, days: map[string]bool{}}
			counts[personKey] = v
		}
		v.row.Count++
		v.days[c.Day] = true
		out.Total++
		days[c.Day] = true
	}
	if f.Person == "household" && counts["household"] == nil {
		counts["household"] = &chartCount{row: Contributor{Name: "Household"}, days: map[string]bool{}}
	}
	for _, v := range counts {
		v.row.Badge = badge(v.row.Count)
		if v.row.Name == "Household" && v.row.PersonID == nil {
			v.row.Badge = "Shared stars"
		}
		v.row.BestRun = bestRun(v.days)
		if v.row.Count > 0 && v.row.PersonID != nil {
			out.Helpers++
		}
		out.People = append(out.People, v.row)
	}
	sort.Slice(out.People, func(i, j int) bool { return out.People[i].Name < out.People[j].Name })
	out.BestRun = bestRun(days)
	for b := scan; b.Before(end); {
		key, label := b.Format("2006-01-02"), b.Format("2")
		if f.Period == "day" {
			label = b.Format("Mon")
		}
		if f.Period == "year" {
			key, label = b.Format("2006-01"), b.Format("Jan")
		}
		out.Buckets = append(out.Buckets, Bucket{Date: key, Label: label, Count: buckets[key]})
		if f.Period == "year" {
			b = b.AddDate(0, 1, 0)
		} else {
			b = b.AddDate(0, 0, 1)
		}
	}
	return out
}
