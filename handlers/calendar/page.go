package calendar

import (
	domain "app/calendar"
	"app/recurrence"
	"net/url"
	"sort"
	"strconv"
	"time"
)

const hourHeight = 44

type Link struct {
	Label, URL string
	Selected   bool
}
type EventView struct {
	ID                                               int64
	Title, Location, Person, Tone, When, URL, Repeat string
	AllDay                                           bool
}
type Block struct {
	Event                          EventView
	Top, Height, Left, Width, More int
	URL                            string
}
type DayView struct {
	Date, Label, FullLabel, AgendaURL, NowLabel string
	Today, Other                                bool
	Events, AllDay, Timed, MonthEvents          []EventView
	Blocks                                      []Block
	Count, AllDayMore, TimedMore, MonthMore     int
	NowTop                                      int
}
type Hour struct {
	Label string
	Top   int
}
type Page struct {
	Mode, Date, Timezone, MonthLabel, RangeLabel, ReadAt, Status, Scenario, ModePreference, DefaultLabel string
	BaseURL, TodayURL, PreviousURL, NextURL, AddURL, PreferenceURL, ReturnURL, ColumnClass               string
	Demo, CanWrite, Agenda, Timeline, Week, Month, Empty                                                 bool
	Days                                                                                                 []DayView
	Modes                                                                                                []Link
	Hours                                                                                                []Hour
	ScrollTop, EventCount                                                                                int
}

func ViewURL(mode, date string, demo bool, scenario string) string {
	base := "/calendar"
	if demo {
		base = "/preview/calendar"
	}
	v := url.Values{"mode": {mode}, "date": {date}}
	if demo && scenario != "" {
		v.Set("scenario", scenario)
	}
	return base + "?" + v.Encode()
}
func agendaURL(date string, demo bool, scenario string) string {
	return ViewURL("day", date, demo, scenario) + "&agenda=1"
}
func eventView(o domain.Occurrence, b domain.Board, demo bool, scenario string) EventView {
	v := EventView{ID: o.Event.ID, Title: o.Event.Title, Location: o.Event.Location, Person: o.Person, AllDay: o.AllDay, Repeat: recurrence.Label(domain.Rule(o.Event)), Tone: "household", When: "All day"}
	if o.Event.PersonID != nil {
		v.Tone = []string{"sage", "clay", "lavender", "blue"}[uint64(*o.Event.PersonID-1)%4]
	}
	if !o.AllDay {
		if t, e := time.Parse("15:04", o.Event.StartTime); e == nil {
			v.When = t.Format("3:04 PM")
		}
		if o.Event.EndTime != "" {
			if t, e := time.Parse("15:04", o.Event.EndTime); e == nil {
				v.When += " – " + t.Format("3:04 PM")
			}
		}
	}
	base := "/calendar"
	if demo {
		base = "/preview/calendar"
	}
	q := url.Values{"on": {o.Date}, "mode": {b.Mode}, "date": {b.Date}}
	if demo && scenario != "" {
		q.Set("scenario", scenario)
	}
	v.URL = base + "/events/" + strconv.FormatInt(o.Event.ID, 10) + "?" + q.Encode()
	return v
}
func makePage(b domain.Board, canWrite, demo bool, modePreference string, agenda bool, scenario string) Page {
	zone, e := time.LoadLocation(b.Timezone)
	if e != nil {
		zone = time.UTC
	}
	date, e := time.Parse("2006-01-02", b.Date)
	if e != nil {
		date = b.ReadAt.In(zone)
	}
	p := Page{Mode: b.Mode, Date: b.Date, Timezone: b.Timezone, MonthLabel: date.Format("January 2006"), ReadAt: b.ReadAt.In(zone).Format("3:04 PM MST"), Scenario: scenario, ModePreference: modePreference, Demo: demo, CanWrite: canWrite, Agenda: agenda, Timeline: !agenda && (b.Mode == "day" || b.Mode == "3day"), Week: !agenda && b.Mode == "week", Month: !agenda && b.Mode == "month", BaseURL: "/calendar", ScrollTop: 8 * hourHeight, Empty: true}
	if demo {
		p.BaseURL = "/preview/calendar"
	}
	p.PreferenceURL = p.BaseURL + "/preferences"
	p.TodayURL = ViewURL(b.Mode, b.Today, demo, scenario)
	p.ReturnURL = ViewURL(b.Mode, b.Date, demo, scenario)
	step := 1
	switch b.Mode {
	case "3day":
		step = 3
	case "week":
		step = 7
	}
	previous, next := date.AddDate(0, 0, -step), date.AddDate(0, 0, step)
	if b.Mode == "month" {
		first := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
		previous, next = first.AddDate(0, -1, 0), first.AddDate(0, 1, 0)
	}
	p.PreviousURL = ViewURL(b.Mode, previous.Format("2006-01-02"), demo, scenario)
	p.NextURL = ViewURL(b.Mode, next.Format("2006-01-02"), demo, scenario)
	if agenda {
		p.TodayURL += "&agenda=1"
		p.PreviousURL += "&agenda=1"
		p.NextURL += "&agenda=1"
	}
	p.RangeLabel = date.Format("Mon, Jan 2")
	if b.Mode == "3day" || b.Mode == "week" {
		p.RangeLabel += " – " + date.AddDate(0, 0, step-1).Format("Mon, Jan 2")
	}
	if b.Mode == "month" {
		p.RangeLabel = date.Format("January 2006")
	}
	if agenda {
		p.RangeLabel = date.Format("Monday, January 2, 2006")
	}
	p.AddURL = "/calendar/events/create?" + url.Values{"mode": {b.Mode}, "date": {b.Date}}.Encode()
	for _, m := range []struct{ key, label string }{{"day", "Day"}, {"3day", "3 days"}, {"week", "Week"}, {"month", "Month"}} {
		p.Modes = append(p.Modes, Link{Label: m.label, URL: ViewURL(m.key, b.Date, demo, scenario), Selected: b.Mode == m.key})
		if modePreference == m.key {
			p.DefaultLabel = m.label
		}
	}
	if p.DefaultLabel == "" {
		p.DefaultLabel = "Day"
	}
	p.ColumnClass = "calendar-cols-1"
	if b.Mode == "3day" {
		p.ColumnClass = "calendar-cols-3"
	}
	for _, d := range b.Days {
		at, _ := time.Parse("2006-01-02", d.Date)
		v := DayView{Date: d.Date, Label: at.Format("Monday 2"), FullLabel: at.Format("Monday, January 2, 2006"), AgendaURL: agendaURL(d.Date, demo, scenario), Today: d.Date == b.Today, Other: at.Month() != date.Month(), NowTop: -1}
		if b.Mode == "day" && !agenda {
			v.Label = "Everyone"
		}
		for _, o := range d.Events {
			item := eventView(o, b, demo, scenario)
			v.Events = append(v.Events, item)
			if o.AllDay {
				v.AllDay = append(v.AllDay, item)
			} else {
				v.Timed = append(v.Timed, item)
			}
		}
		v.Count = len(v.Events)
		p.EventCount += v.Count
		if v.Count > 0 {
			p.Empty = false
		}
		if len(v.AllDay) > 2 && !agenda {
			v.AllDayMore = len(v.AllDay) - 2
			v.AllDay = v.AllDay[:2]
		}
		if b.Mode == "week" && len(v.Timed) > 5 {
			v.TimedMore = len(v.Timed) - 5
			v.Timed = v.Timed[:5]
		}
		v.MonthEvents = v.Events
		if len(v.MonthEvents) > 3 {
			v.MonthMore = len(v.MonthEvents) - 3
			v.MonthEvents = v.MonthEvents[:3]
		}
		if v.Today {
			local := b.ReadAt.In(zone)
			v.NowTop = (local.Hour()*60 + local.Minute()) * hourHeight / 60
			v.NowLabel = local.Format("3:04 PM")
		}
		v.Blocks = layout(d.Events, b, demo, scenario, v.AgendaURL)
		p.Days = append(p.Days, v)
	}
	for h := 0; h <= 24; h++ {
		label := "Midnight"
		if h > 0 && h < 24 {
			label = time.Date(2000, 1, 1, h, 0, 0, 0, time.UTC).Format("3 PM")
		}
		p.Hours = append(p.Hours, Hour{label, h * hourHeight})
	}
	return p
}

func minutes(clock string) int {
	t, e := time.Parse("15:04", clock)
	if e != nil {
		return 0
	}
	return t.Hour()*60 + t.Minute()
}

// Layout uses visual target intervals too: two short adjacent events must not
// create overlapping touch targets. More than two columns has an explicit
// complete-day link rather than silently hiding overlapping household events.
func layout(events []domain.Occurrence, b domain.Board, demo bool, scenario, agenda string) []Block {
	type item struct {
		o               domain.Occurrence
		start, end, col int
	}
	list := []item{}
	for _, o := range events {
		if o.AllDay {
			continue
		}
		start := minutes(o.Event.StartTime)
		end := start + 60
		if o.Event.EndTime != "" {
			end = minutes(o.Event.EndTime)
		}
		end = max(end, start+60)
		list = append(list, item{o: o, start: start, end: end})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].start == list[j].start {
			return list[i].o.Event.ID < list[j].o.Event.ID
		}
		return list[i].start < list[j].start
	})
	out := []Block{}
	for len(list) > 0 {
		n, finish := 1, list[0].end
		for n < len(list) && list[n].start < finish {
			finish = max(finish, list[n].end)
			n++
		}
		group := list[:n]
		list = list[n:]
		ends := []int{}
		for i := range group {
			col := 0
			for col < len(ends) && ends[col] > group[i].start {
				col++
			}
			if col == len(ends) {
				ends = append(ends, 0)
			}
			ends[col] = group[i].end
			group[i].col = col
		}
		cols := min(len(ends), 2)
		extra, start, end := 0, 1440, 0
		for _, it := range group {
			if len(ends) > 2 && it.col > 0 {
				extra++
				start = min(start, it.start)
				end = max(end, it.end)
				continue
			}
			height := max(44, (min(it.end, 1440)-it.start)*hourHeight/60-2)
			out = append(out, Block{Event: eventView(it.o, b, demo, scenario), Top: it.start * hourHeight / 60, Height: height, Left: it.col * 100 / cols, Width: 100 / cols})
		}
		if extra > 0 {
			out = append(out, Block{Top: start * hourHeight / 60, Height: max(44, (min(end, 1440)-start)*hourHeight/60-2), Left: 50, Width: 50, More: extra, URL: agenda})
		}
	}
	return out
}
