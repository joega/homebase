package chores

import (
	"app/attribution"
	domain "app/chores"
	"app/models"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Link struct {
	Label, URL string
	Selected   bool
}
type ItemView struct {
	Title, Assignee, Initial, Tone, Schedule, Completion, ActionURL, EditURL    string
	ID, Version, HouseholdVersion, CompletionVersion, ActorPerson, ActorVersion int64
	Day, Person, Routine, Scope                                                 string
	Done, CanComplete, CanWrite, Demo                                           bool
}
type GroupView struct {
	Routine string
	Pending []ItemView
}
type Page struct {
	Title, DateLabel, Day, Timezone, ReadAt, Status, BaseURL, AddURL, SettingsURL, ChartsURL, HistoryURL, Scenario string
	Demo, CanWrite, CanManage, Empty                                                                               bool
	DueCount, DoneCount                                                                                            int
	Filter                                                                                                         domain.Filter
	People, Routines, Scopes                                                                                       []Option
	Groups                                                                                                         []GroupView
	Done                                                                                                           []ItemView
}

func baseURL(demo bool) string {
	if demo {
		return "/preview/chores"
	}
	return "/chores"
}
func normalFilter(f domain.Filter) domain.Filter {
	if f.Person == "" {
		f.Person = "all"
	}
	if f.Routine == "" {
		f.Routine = "all"
	}
	if f.Scope == "" {
		f.Scope = "today"
	}
	return f
}
func filterValues(f domain.Filter) url.Values {
	f = normalFilter(f)
	return url.Values{"person": {f.Person}, "routine": {f.Routine}, "scope": {f.Scope}}
}
func initial(name string) string {
	if name == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(name)
	return strings.ToUpper(string(r))
}
func tone(id *int64) string {
	if id == nil {
		return "household"
	}
	return []string{"blue", "clay", "sage", "lavender"}[uint64(*id-1)%4]
}
func personOptions(people []models.Person, selected string) []Option {
	out := []Option{{"all", "Everyone", selected == "all"}, {"household", "Household", selected == "household"}}
	for _, p := range people {
		if p.ChoreEligible {
			label := p.Name
			if p.ArchivedAt != nil {
				label += " (archived)"
			}
			id := strconv.FormatInt(p.ID, 10)
			out = append(out, Option{id, label, selected == id})
		}
	}
	return out
}
func makePage(b domain.Board, canWrite, demo bool, actor attribution.Actor, scenario string) Page {
	f := normalFilter(b.Filter)
	zone, e := time.LoadLocation(b.Timezone)
	if e != nil {
		zone = time.UTC
	}
	day, _ := time.Parse("2006-01-02", b.Day)
	p := Page{Title: "Chores", DateLabel: day.Format("Monday, January 2"), Day: b.Day, Timezone: b.Timezone, ReadAt: b.ReadAt.In(zone).Format("3:04 PM MST"), BaseURL: baseURL(demo), Demo: demo, CanWrite: canWrite, DueCount: b.DueCount, Filter: f, Scenario: scenario, Empty: true}
	q := filterValues(f)
	p.AddURL = "/chores/create?" + q.Encode()
	p.SettingsURL = "/chores/settings?" + q.Encode()
	if demo {
		q.Set("scenario", scenario)
	}
	p.ChartsURL = p.BaseURL + "/charts?" + q.Encode()
	p.HistoryURL = p.BaseURL + "/history"
	p.People = personOptions(b.People, f.Person)
	for _, r := range []string{"all", "Morning", "Afternoon", "Evening"} {
		label := r
		if r == "all" {
			label = "All routines"
		}
		p.Routines = append(p.Routines, Option{r, label, r == f.Routine})
	}
	p.Scopes = []Option{{"today", "Today", f.Scope == "today"}, {"all", "All schedules", f.Scope == "all"}}
	for _, g := range b.Groups {
		v := GroupView{Routine: g.Routine}
		for _, i := range g.Pending {
			v.Pending = append(v.Pending, itemView(i, b, actor, canWrite, demo))
		}
		for _, i := range g.Done {
			p.Done = append(p.Done, itemView(i, b, actor, canWrite, demo))
		}
		if len(v.Pending) > 0 {
			p.Groups = append(p.Groups, v)
			p.Empty = false
		}
	}
	p.DoneCount = len(p.Done)
	if p.DoneCount > 0 {
		p.Empty = false
	}
	return p
}
func itemView(i domain.Item, b domain.Board, actor attribution.Actor, canWrite, demo bool) ItemView {
	c := i.Chore
	f := normalFilter(b.Filter)
	q := filterValues(f)
	v := ItemView{Title: c.Title, Assignee: i.Assignee, Initial: initial(i.Assignee), Tone: tone(i.AssigneeID), Schedule: i.RepeatLabel, ID: c.ID, Version: c.Version, HouseholdVersion: b.HouseholdVersion, CompletionVersion: i.Completion.Version, ActorPerson: actor.PersonID, ActorVersion: actor.Version, Day: b.Day, Person: f.Person, Routine: f.Routine, Scope: f.Scope, Done: i.Done, CanComplete: canWrite && !demo && i.Due, CanWrite: canWrite && !demo, Demo: demo, ActionURL: "/chores/" + strconv.FormatInt(c.ID, 10) + "/complete", EditURL: "/chores/" + strconv.FormatInt(c.ID, 10) + "/edit?" + q.Encode()}
	if v.Schedule == "" {
		v.Schedule = "One time"
	}
	if !i.Due {
		if c.Date > b.Day {
			v.Schedule += " · From " + c.Date
		} else {
			v.Schedule += " · Not due today"
		}
	}
	if i.Done {
		name := i.Completion.CompletedByName
		if name == "" {
			name = "Unknown person"
		}
		v.Completion = "Completed by " + name
		if i.Completion.CompletedAt != nil {
			zone, e := time.LoadLocation(b.Timezone)
			if e != nil {
				zone = time.UTC
			}
			at := i.Completion.CompletedAt.In(zone)
			if at.Format("2006-01-02") == b.Day {
				v.Completion += " at " + at.Format("3:04 PM")
			} else {
				v.Completion += " on " + at.Format("Jan 2, 2006 · 3:04 PM MST")
			}
		} else {
			v.Completion += " · Time unknown"
		}
	}
	return v
}

type Bar struct {
	Label, Date   string
	Count, Height int
}
type ContributorView struct {
	Name, Initial, Tone, Badge string
	Count, BestRun, Width      int
	Archived                   bool
}
type ChartPage struct {
	Title, BaseURL, ListURL, HistoryURL, Period, Date, DateLabel, Timezone, Status, Person, PreviousURL, NextURL string
	Demo                                                                                                         bool
	Total, Helpers, BestRun                                                                                      int
	People                                                                                                       []Option
	Periods                                                                                                      []Link
	Bars                                                                                                         []Bar
	Contributors                                                                                                 []ContributorView
	ReturnFilter                                                                                                 domain.Filter
}

func makeChartsPage(c domain.Chart, demo bool) ChartPage {
	d, _ := time.Parse("2006-01-02", c.Date)
	label := d.Format("January 2006")
	if c.Period == "day" {
		label = d.Format("Monday, January 2, 2006")
	}
	if c.Period == "year" {
		label = d.Format("2006")
	}
	p := ChartPage{Title: "Contributions", BaseURL: baseURL(demo), Demo: demo, Period: c.Period, Date: c.Date, DateLabel: label, Timezone: c.Timezone, Total: c.Total, Helpers: c.Helpers, BestRun: c.BestRun}
	maximum := 1
	for _, b := range c.Buckets {
		maximum = max(maximum, b.Count)
	}
	for _, b := range c.Buckets {
		p.Bars = append(p.Bars, Bar{b.Label, b.Date, b.Count, b.Count * 100 / maximum})
	}
	maximum = 1
	for _, v := range c.People {
		maximum = max(maximum, v.Count)
	}
	for _, v := range c.People {
		p.Contributors = append(p.Contributors, ContributorView{v.Name, initial(v.Name), tone(v.PersonID), v.Badge, v.Count, v.BestRun, v.Count * 100 / maximum, v.Archived})
	}
	p.SetFilters(domain.Filter{}, "all", nil)
	return p
}
func (p *ChartPage) SetFilters(f domain.Filter, person string, people []models.Person) {
	p.ReturnFilter = normalFilter(f)
	if person == "" {
		person = "all"
	}
	p.Person = person
	p.People = personOptions(people, person)
	q := filterValues(f)
	p.ListURL = p.BaseURL + "?" + q.Encode()
	p.HistoryURL = p.BaseURL + "/history"
	q.Set("date", p.Date)
	q.Set("chart_person", person)
	p.Periods = nil
	for _, period := range []string{"day", "month", "year"} {
		q.Set("period", period)
		p.Periods = append(p.Periods, Link{strings.ToUpper(period[:1]) + period[1:], p.BaseURL + "/charts?" + q.Encode(), period == p.Period})
	}
	d, _ := time.Parse("2006-01-02", p.Date)
	previous, next := d.AddDate(0, 0, -1), d.AddDate(0, 0, 1)
	if p.Period == "month" {
		d = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
		previous, next = d.AddDate(0, -1, 0), d.AddDate(0, 1, 0)
	}
	if p.Period == "year" {
		d = time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		previous, next = d.AddDate(-1, 0, 0), d.AddDate(1, 0, 0)
	}
	q.Set("period", p.Period)
	q.Set("date", previous.Format("2006-01-02"))
	p.PreviousURL = p.BaseURL + "/charts?" + q.Encode()
	q.Set("date", next.Format("2006-01-02"))
	p.NextURL = p.BaseURL + "/charts?" + q.Encode()
}

type CreditView struct{ Title, Person, Assignee, Day, Time string }
type HistoryPage struct {
	Title, BaseURL, ListURL, ChartsURL, NextURL, EntryKey, Status string
	Demo                                                          bool
	Credits                                                       []CreditView
	NextID                                                        int64
}

func makeHistoryPage(credits []models.ChoreCredit, nextID int64, demo bool) HistoryPage {
	p := HistoryPage{Title: "History", BaseURL: baseURL(demo), ListURL: baseURL(demo), ChartsURL: baseURL(demo) + "/charts", Demo: demo, NextID: nextID}
	for _, c := range credits {
		person, assignee := c.PersonName, c.AssignedPersonName
		if person == "" {
			person = "Unknown person"
		}
		if assignee == "" {
			assignee = "Unknown assignee"
		}
		if c.PersonID == nil && person != "Household" && person != "Anyone" && person != "Unknown person" {
			person += " (unknown person)"
		}
		if c.AssignedPersonID == nil && assignee != "Household" && assignee != "Anyone" && assignee != "Unknown assignee" {
			assignee += " (unknown person)"
		}
		when := "Time unknown"
		if c.CompletedAt != nil {
			when = c.CompletedAt.UTC().Format("Jan 2, 2006 · 3:04 PM UTC")
		}
		p.Credits = append(p.Credits, CreditView{c.Title, person, assignee, c.Day, when})
	}
	p.SetEntryKey("")
	return p
}
func (p *HistoryPage) SetEntryKey(key string) {
	p.EntryKey = key
	if p.NextID > 0 {
		q := url.Values{"before": {strconv.FormatInt(p.NextID, 10)}}
		if key != "" {
			q.Set("key", key)
		}
		p.NextURL = p.BaseURL + "/history?" + q.Encode()
	}
}
