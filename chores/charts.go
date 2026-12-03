// Chart calculations are adapted from Home HQ; see LICENSE.
package chores

import (
	"app/devices"
	"app/models"
	"app/people"
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func badge(count int) string {
	for _, b := range []struct {
		n    int
		name string
	}{{100, "Chore champion"}, {50, "Household hero"}, {25, "Team star"}, {10, "Super helper"}, {5, "Helping hand"}, {1, "First star"}} {
		if count >= b.n {
			return b.name
		}
	}
	return "Your first star awaits"
}
func bestRun(days map[string]bool) int {
	ordered := make([]string, 0, len(days))
	for d := range days {
		ordered = append(ordered, d)
	}
	sort.Strings(ordered)
	best, run := 0, 0
	var previous time.Time
	for _, raw := range ordered {
		d, e := time.Parse("2006-01-02", raw)
		if e != nil {
			continue
		}
		if !previous.IsZero() && previous.AddDate(0, 0, 1).Equal(d) {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
		previous = d
	}
	return best
}

type chartCount struct {
	row  Contributor
	days map[string]bool
}

func ChartRead(ctx context.Context, filter ChartFilter) (Chart, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return Chart{}, e
	}
	var out Chart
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
		if filter.Period == "" {
			filter.Period = "month"
		}
		if filter.Period != "day" && filter.Period != "month" && filter.Period != "year" {
			return field("period", "Choose day, month or year.")
		}
		today := date.Now(ctx).In(zone).Format("2006-01-02")
		if filter.Date == "" {
			filter.Date = today
		}
		selected, e := time.Parse("2006-01-02", filter.Date)
		if e != nil || selected.Year() < 1 || selected.Year() > 9998 || selected.Format("2006-01-02") != filter.Date {
			return field("date", "Choose a valid chart date.")
		}
		start, end := selected, selected.AddDate(0, 0, 1)
		if filter.Period == "month" {
			start = time.Date(selected.Year(), selected.Month(), 1, 0, 0, 0, 0, time.UTC)
			end = start.AddDate(0, 1, 0)
		}
		if filter.Period == "year" {
			start = time.Date(selected.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
			end = start.AddDate(1, 0, 0)
		}
		scanStart := start
		if filter.Period == "day" {
			scanStart = start.AddDate(0, 0, -6)
		}
		scanEnd := end
		t, _ := time.Parse("2006-01-02", today)
		if tomorrow := t.AddDate(0, 0, 1); scanEnd.After(tomorrow) {
			scanEnd = tomorrow
		}
		out = Chart{Period: filter.Period, Date: filter.Date, Timezone: house.Timezone, Start: start.Format("2006-01-02"), End: end.Format("2006-01-02"), Buckets: []Bucket{}, People: []Contributor{}}
		credits, e := model.Query[models.ChoreCredit]().WhereGe("day", scanStart.Format("2006-01-02")).WhereLt("day", scanEnd.Format("2006-01-02")).OrderBy("id").Limit(100001).Get(ctx)
		if e != nil {
			return e
		}
		if len(credits) > 100000 {
			return ErrCapacity
		}
		persons := map[int64]models.Person{}
		counts := map[string]*chartCount{}
		for _, p := range members {
			persons[p.ID] = p
			if p.ChoreEligible && personMatches(filter.Person, &p.ID) {
				counts[strconv.FormatInt(p.ID, 10)] = &chartCount{row: Contributor{PersonID: &p.ID, Name: p.Name, Archived: p.ArchivedAt != nil}, days: map[string]bool{}}
			}
		}
		buckets, allDays := map[string]int{}, map[string]bool{}
		for _, c := range credits {
			if c.PersonID != nil {
				p, ok := persons[*c.PersonID]
				if !ok || !p.ChoreEligible {
					continue
				}
			}
			if !personMatches(filter.Person, c.PersonID) || filter.Person == "household" && c.PersonID == nil && c.PersonName != "Household" && c.PersonName != "Anyone" {
				continue
			}
			d, e := time.Parse("2006-01-02", c.Day)
			if e != nil || d.Format("2006-01-02") != c.Day {
				return field("history", "A retained credit has an invalid local date; reconcile history before charting.")
			}
			bucket := c.Day
			if filter.Period == "year" {
				bucket = d.Format("2006-01")
			}
			buckets[bucket]++
			if c.Day < out.Start || c.Day >= out.End {
				continue
			}
			key, name := "household", "Household"
			if c.PersonID != nil {
				key = strconv.FormatInt(*c.PersonID, 10)
				name = persons[*c.PersonID].Name
			} else if c.PersonName == "" {
				key, name = "unknown", "Unknown historical attribution"
			} else if c.PersonName != "Household" && c.PersonName != "Anyone" {
				// A historical name with no identity must stay unattributed.
				key, name = "unknown:"+c.PersonName, c.PersonName+" (unknown person)"
			}
			v := counts[key]
			if v == nil {
				v = &chartCount{row: Contributor{PersonID: c.PersonID, Name: name}, days: map[string]bool{}}
				counts[key] = v
			}
			v.row.Count++
			v.days[c.Day] = true
			out.Total++
			allDays[c.Day] = true
		}
		if filter.Person == "household" && counts["household"] == nil {
			counts["household"] = &chartCount{row: Contributor{Name: "Household"}, days: map[string]bool{}}
		}
		for key, v := range counts {
			if v.row.Archived && v.row.Count == 0 && key != filter.Person {
				continue
			}
			v.row.BestRun, v.row.Badge = bestRun(v.days), badge(v.row.Count)
			if key == "household" {
				v.row.Badge = "Shared stars"
			}
			if v.row.Count > 0 && v.row.PersonID != nil {
				out.Helpers++
			}
			out.People = append(out.People, v.row)
		}
		sort.Slice(out.People, func(i, j int) bool {
			a, b := out.People[i], out.People[j]
			if (a.PersonID == nil) != (b.PersonID == nil) {
				return a.PersonID != nil
			}
			if strings.ToLower(a.Name) != strings.ToLower(b.Name) {
				return strings.ToLower(a.Name) < strings.ToLower(b.Name)
			}
			if a.PersonID != nil && b.PersonID != nil {
				return *a.PersonID < *b.PersonID
			}
			return a.Name < b.Name
		})
		out.BestRun = bestRun(allDays)
		for d := scanStart; d.Before(end); {
			key, label := d.Format("2006-01-02"), d.Format("2")
			if filter.Period == "day" {
				label = d.Format("Mon")
			}
			if filter.Period == "year" {
				key, label = d.Format("2006-01"), d.Format("Jan")
			}
			out.Buckets = append(out.Buckets, Bucket{Date: key, Label: label, Count: buckets[key]})
			if filter.Period == "year" {
				d = d.AddDate(0, 1, 0)
			} else {
				d = d.AddDate(0, 0, 1)
			}
		}
		return nil
	})
	return out, e
}
