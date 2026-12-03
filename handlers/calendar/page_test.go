package calendar

import (
	domain "app/calendar"
	"app/models"
	"net/url"
	"strings"
	"testing"
	"time"
)

func boardFixture(mode, date string) domain.Board {
	zone, _ := time.LoadLocation("America/New_York")
	start, count, _ := domain.Window(mode, date)
	b := domain.Board{Mode: mode, Date: date, Timezone: zone.String(), Today: "2026-12-02", ReadAt: time.Date(2026, 12, 2, 9, 40, 0, 0, zone)}
	for i := range count {
		b.Days = append(b.Days, domain.Day{Date: start.AddDate(0, 0, i).Format("2006-01-02")})
	}
	return b
}
func occurrence(id int64, date, start, end string, allDay bool) domain.Occurrence {
	return domain.Occurrence{Event: models.CalendarEvent{ID: id, Title: "Household plan", Date: "2026-11-01", StartTime: start, EndTime: end}, Date: date, Person: "Household", AllDay: allDay}
}
func TestCalendarPageKeepsRollingWeekAndMonthNavigation(t *testing.T) {
	p := makePage(boardFixture("week", "2026-12-02"), false, false, "day", false, "")
	if len(p.Days) != 7 || p.Days[0].Date != "2026-12-02" || p.Days[6].Date != "2026-12-08" {
		t.Fatal("rolling week changed to Monday anchor")
	}
	if !strings.Contains(p.NextURL, "date=2026-12-09") {
		t.Fatal("week navigation did not step seven days")
	}
	p = makePage(boardFixture("month", "2026-01-31"), false, false, "day", false, "")
	if len(p.Days) != 42 || p.Days[0].Date != "2025-12-29" || p.Days[41].Date != "2026-02-08" {
		t.Fatal("month lost Monday-first 42-cell context")
	}
	if !strings.Contains(p.NextURL, "date=2026-02-01") {
		t.Fatal("month-end navigation skipped February")
	}
	if !p.Days[0].Other || p.Days[3].Other {
		t.Fatal("adjacent-month styling did not follow selected month")
	}
}
func TestCalendarOccurrenceURLsKeepSeriesAnchorAndOccurrenceDateSeparate(t *testing.T) {
	b := boardFixture("3day", "2026-12-02")
	b.Days[1].Events = []domain.Occurrence{occurrence(7, "2026-12-03", "15:00", "15:15", false)}
	p := makePage(b, true, true, "3day", false, "busy")
	v := p.Days[1].Events[0]
	u, e := url.Parse(v.URL)
	if e != nil || u.Path != "/preview/calendar/events/7" || u.Query().Get("on") != "2026-12-03" || u.Query().Get("date") != "2026-12-02" || u.Query().Get("scenario") != "busy" {
		t.Fatalf("occurrence link lost read-only identity/return context: %s", v.URL)
	}
	if b.Days[1].Events[0].Event.Date != "2026-11-01" {
		t.Fatal("presentation mutated stored recurrence anchor")
	}
	if p.Days[0].NowTop != 9*hourHeight+40*hourHeight/60 || p.Days[1].NowTop != -1 {
		t.Fatal("read-as-of marker placed on wrong household day")
	}
}
func TestCalendarOverflowAlwaysReachesCompleteAgenda(t *testing.T) {
	b := boardFixture("day", "2026-12-02")
	for i := range 8 {
		b.Days[0].Events = append(b.Days[0].Events, occurrence(int64(i+1), b.Date, "10:00", "10:15", false))
	}
	p := makePage(b, true, false, "day", false, "")
	shown, more := 0, 0
	for _, block := range p.Days[0].Blocks {
		if block.Height < 44 {
			t.Fatal("overlap target below minimum")
		}
		if block.More > 0 {
			more += block.More
			if !strings.Contains(block.URL, "agenda=1") {
				t.Fatal("overflow cannot reach complete day")
			}
		} else {
			shown++
		}
	}
	if shown+more != 8 || shown != 1 {
		t.Fatalf("overlap lost events: shown=%d more=%d", shown, more)
	}
	agenda := makePage(b, false, false, "day", true, "")
	if len(agenda.Days[0].Events) != 8 || !agenda.Agenda || agenda.Timeline {
		t.Fatal("full agenda truncated household events")
	}
}
func TestCalendarShortAdjacentEventsHaveSeparateTouchColumns(t *testing.T) {
	b := boardFixture("day", "2026-12-02")
	b.Days[0].Events = []domain.Occurrence{occurrence(1, b.Date, "10:00", "10:10", false), occurrence(2, b.Date, "10:30", "10:40", false)}
	p := makePage(b, true, false, "day", false, "")
	a, c := p.Days[0].Blocks[0], p.Days[0].Blocks[1]
	if a.Width != 50 || c.Width != 50 || a.Left == c.Left {
		t.Fatal("minimum-height targets overlap instead of separate columns")
	}
	if a.Height < 44 || c.Height < 44 {
		t.Fatal("short event hit area below44px")
	}
}
func TestCalendarWeekAndMonthTruncationKeepExactMoreCounts(t *testing.T) {
	b := boardFixture("week", "2026-12-02")
	for i := range 4 {
		b.Days[0].Events = append(b.Days[0].Events, occurrence(int64(i+1), b.Date, "", "", true))
	}
	for i := range 8 {
		b.Days[0].Events = append(b.Days[0].Events, occurrence(int64(i+10), b.Date, "10:00", "", false))
	}
	p := makePage(b, false, false, "week", false, "")
	d := p.Days[0]
	if d.Count != 12 || len(d.Events) != 12 || len(d.AllDay) != 2 || d.AllDayMore != 2 || len(d.Timed) != 5 || d.TimedMore != 3 || len(d.MonthEvents) != 3 || d.MonthMore != 9 {
		t.Fatalf("bounded previews lost complete counts: %#v", d)
	}
}
