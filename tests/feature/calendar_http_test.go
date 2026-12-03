package feature_test

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/calendar"
	"app/households"
	"app/models"
	"app/people"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"golang.org/x/net/html"
)

// Read the event form's successful controls, including its actual CSRF/context
// fields. This catches missing controls and no-JavaScript submission regressions.
func calendarHTTPForm(t *testing.T, body string) url.Values {
	t.Helper()
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	values := url.Values{}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inForm bool) {
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		if n.Type == html.ElementNode && n.Data == "form" {
			inForm = strings.HasPrefix(attrs["action"], "/calendar/events")
		}
		if inForm && n.Type == html.ElementNode {
			_, disabled := attrs["disabled"]
			if name := attrs["name"]; name != "" && !disabled {
				switch n.Data {
				case "input":
					typ := attrs["type"]
					_, checked := attrs["checked"]
					if typ != "submit" && ((typ != "checkbox" && typ != "radio") || checked) {
						values.Add(name, attrs["value"])
					}
				case "select":
					var first, selected string
					found := false
					for o := n.FirstChild; o != nil; o = o.NextSibling {
						if o.Type != html.ElementNode || o.Data != "option" {
							continue
						}
						for _, a := range o.Attr {
							if a.Key == "value" {
								if !found {
									first = a.Val
									found = true
								}
								for _, b := range o.Attr {
									if b.Key == "selected" {
										selected = a.Val
									}
								}
							}
						}
					}
					if selected == "" {
						selected = first
					}
					values.Add(name, selected)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, inForm)
		}
	}
	walk(root, false)
	if values.Get("key") == "" || values.Get("_token") == "" {
		t.Fatal("event form omitted identity or CSRF control")
	}
	return values
}
func calendarHTTPNew(t *testing.T, b *laraveltest.Client) url.Values {
	t.Helper()
	r := b.Get("/calendar/events/create?mode=week&date=2026-12-02").AssertOK().AssertHeader("Cache-Control", "no-store").AssertSee("Add event").AssertSee("Assignment and attribution are separate.")
	f := calendarHTTPForm(t, r.Body)
	f.Set("title", "An actual form event")
	f.Set("start", "10:00")
	f.Set("location", "Community room")
	return f
}
func calendarHTTPLast(t *testing.T, b *laraveltest.Client) models.CalendarEvent {
	t.Helper()
	item, e := model.Query[models.CalendarEvent]().OrderByDesc("id").First(b.Context())
	if e != nil {
		t.Fatal(e)
	}
	return item
}
func calendarHTTPPath(e models.CalendarEvent) string { return fmt.Sprintf("/calendar/events/%d", e.ID) }

func TestCalendarHTTPActualMemberFormCreateReplayEditAndRemove(t *testing.T) {
	c, _, member := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&member).WithoutRedirects().WithHeader("Sec-Fetch-Site", "")
	f := calendarHTTPNew(t, b)
	if f.Get("person_id") != "0" || f.Get("actor_person_id") != "0" || f.Get("household_version") != "1" {
		t.Fatal("member form did not capture neutral actor and household revision")
	}
	b.Post("/calendar/events", f).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	b.Post("/calendar/events", f).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	item := calendarHTTPLast(t, b)
	path := calendarHTTPPath(item)
	if item.CreatedByAccountID == nil || *item.CreatedByAccountID != member.ID || item.CreatedByPersonID != nil {
		t.Fatal("HTTP create confused account authority and person attribution")
	}
	b.Get(path).AssertOK().AssertSee("An actual form event").AssertSee("Household").AssertSee("Edit entire event series")
	r := b.Get(path + "/edit?mode=week&date=2026-12-02").AssertOK().AssertSee("Originally added by Household")
	edit := calendarHTTPForm(t, r.Body)
	if edit.Get("_method") != "PATCH" {
		t.Fatal("edit form needs method spoofing for no-JS browsers")
	}
	edit.Set("title", "Saved revised event")
	b.Post(path, edit).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	edit.Set("title", "Retained stale draft")
	b.WithHeader("HX-Request", "true").Post(path, edit).AssertStatus(409).AssertSee("Your changes haven’t been saved.").AssertSeeHTML(`value="Retained stale draft"`).AssertSee("Load the saved event and current context").AssertSeeHTML(`type="submit" disabled`)
	remove := calendarHTTPForm(t, b.Get(path+"/remove?mode=week&date=2026-12-02").AssertOK().AssertSee("Remove entire event series").Body)
	b.Get(path + "/remove").AssertOK()
	c.AssertDatabaseHas("calendar_events", db.Values{"id": item.ID, "deleted_at": nil, "version": 2})
	b.Post(path+"/remove", remove).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	b.Post(path+"/remove", remove).AssertStatus(409)
	b.Get(path).AssertNotFound()
	b.Get("/calendar?date=2026-12-02").AssertOK().AssertDontSee("Saved revised event")
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 3)
	c.AssertDatabaseCount("jobs", 0)
}

func TestCalendarHTTPLexicalValidationRetainsDraftAndStableIntent(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	original := calendarHTTPNew(t, b)
	for _, tc := range []struct{ field, value, message string }{{"repeat_every", "1.5", "whole repeat interval"}, {"person_id", "abc", "valid value"}, {"household_version", "1e0", "valid value"}, {"version", "-1", "valid value"}, {"days[]", "seven", "valid weekdays"}, {"date", "2026-02-30", "valid event date"}, {"end", "09:00", "after the start"}} {
		t.Run(tc.field, func(t *testing.T) {
			f := original.Clone()
			f.Set(tc.field, tc.value)
			f.Set("title", "Draft <with> punctuation")
			r := b.WithHeader("HX-Request", "true").Post("/calendar/events", f).AssertUnprocessable().AssertSee(tc.message).AssertSeeHTML(`value="Draft &lt;with&gt; punctuation"`)
			retained := calendarHTTPForm(t, r.Body)
			if retained.Get("key") != original.Get("key") || (tc.field != "days[]" && retained.Get(tc.field) != tc.value) {
				t.Fatal("validation discarded draft or create identity")
			}
		})
	}
	b.Post("/calendar/events", original).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	original.Set("title", "Changed intent")
	b.Post("/calendar/events", original).AssertStatus(409).AssertSeeHTML(`value="Changed intent"`)
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestCalendarHTTPReadAuthorityDeviceAttributionCannotWrite(t *testing.T) {
	c, admin, m := calendarDomainFixture(t)
	signed := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := calendarHTTPNew(t, signed)
	signed.Post("/calendar/events", f).AssertStatus(302)
	event := calendarHTTPLast(t, signed)
	path := calendarHTTPPath(event)
	c.NewBrowser().WithoutRedirects().Get("/calendar").AssertRedirect("/login")
	manager := c.NewBrowser().ActingAs(&admin)
	display, pending := requestedBrowser(t, c, "Calendar frame")
	display.WithoutRedirects().Get("/calendar").AssertRedirect("/device")
	approveBrowser(t, manager, pending, true)
	display.Get("/calendar?date=2026-12-02").AssertOK().AssertSee(event.Title).AssertDontSeeHTML(`class="calendar-add"`)
	display.Get(path).AssertOK().AssertSee("Calendar changes require a signed-in household account.").AssertDontSee("Edit entire event series")
	profile, err := model.Query[models.Person]().First(manager.Context())
	if err != nil {
		t.Fatal(err)
	}
	display.WithoutRedirects().Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertRedirect("/")
	for _, p := range []string{"/calendar/events/create", path + "/edit", path + "/remove"} {
		display.WithoutRedirects().Get(p).AssertRedirect("/login")
	}
	for _, p := range []string{"/calendar/events", path, path + "/remove"} {
		forged := f.Clone()
		if p == path {
			forged.Set("_method", "PATCH")
		}
		display.WithoutRedirects().Post(p, forged).AssertRedirect("/login")
	}
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	signed.WithHeader("Sec-Fetch-Site", "").Post("/calendar/events", url.Values{"title": {"No token"}}).AssertStatus(419)
}

func TestCalendarHTTPChangedTimezoneAndActorRequireFreshContext(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	manager := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := calendarHTTPNew(t, b)
	_, err := households.Update(manager.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	b.Post("/calendar/events", f).AssertStatus(409).AssertSeeHTML(`value="An actual form event"`).AssertSee("America/New_York")
	profile, err := model.Query[models.Person]().First(manager.Context())
	if err != nil {
		t.Fatal(err)
	}
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	f = calendarHTTPNew(t, b)
	b.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	b.Post("/calendar/events", f).AssertStatus(409).AssertSee("Your changes haven’t been saved.")
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	f = calendarHTTPNew(t, b)
	manager.WithoutRedirects().Post("/people/"+strconv.FormatInt(profile.ID, 10), url.Values{"_method": {"PATCH"}, "version": {"1"}, "name": {"Renamed Alex"}}).AssertStatus(302)
	b.Post("/calendar/events", f).AssertStatus(409)
	f = calendarHTTPNew(t, b)
	if err = people.Archive(manager.Context(), profile.ID, 2); err != nil {
		t.Fatal(err)
	}
	b.Post("/calendar/events", f).AssertStatus(409)
	fresh := calendarHTTPNew(t, b)
	b.Post("/calendar/events", fresh).AssertStatus(302)
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestCalendarHTTPViewsDetailsPreserveRecurringAnchorAndCompleteAgenda(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	in := calendarInput()
	in.Title = "Month end recurring series"
	in.Date = "2026-01-31"
	in.Repeat = "monthly"
	event := calendarMustCreate(t, b.Context(), in, calendar.Actor{})
	for _, mode := range []string{"day", "3day", "week", "month"} {
		b.Get("/calendar?date=2026-02-28&mode="+mode).AssertOK().AssertSee(in.Title).AssertHeader("Cache-Control", "no-store")
	}
	path := calendarHTTPPath(event)
	b.Get(path + "?on=2026-02-28&date=2026-02-28&mode=month").AssertOK().AssertSee("Saturday, February 28, 2026").AssertSee("Series anchor").AssertSee("2026-01-31")
	b.Get(path + "?on=2026-02-27").AssertNotFound()
	f := calendarHTTPForm(t, b.Get(path+"/edit?date=2026-02-28&mode=month").AssertOK().Body)
	if f.Get("date") != "2026-01-31" {
		t.Fatal("editing occurrence silently rebased recurrence anchor")
	}
	f.Set("title", "Renamed monthly series")
	b.Post(path, f).AssertStatus(302)
	saved, err := calendar.Find(b.Context(), event.ID)
	if err != nil || saved.Date != "2026-01-31" {
		t.Fatal("HTTP edit rebased series", err)
	}
	for _, bad := range []string{"/calendar?mode=year", "/calendar?date=2026-2-1", "/calendar?date=2026-02-30", "/calendar/events/999999"} {
		b.Get(bad).AssertNotFound()
	}
	b.Get("/preview/calendar?scenario=busy&mode=day").AssertOK().AssertSee("overlapping events").AssertSee("Open full day agenda")
	agenda := b.Get("/preview/calendar?scenario=busy&mode=day&agenda=1").AssertOK().AssertSee("Complete day agenda")
	for i := 1; i <= 8; i++ {
		agenda.AssertSee(fmt.Sprintf("Overlapping sample %d", i))
	}
	for i := 1; i <= 4; i++ {
		agenda.AssertSee(fmt.Sprintf("All-day sample %d", i))
	}
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 2)
}

func TestCalendarHTTPDefaultIsExplicitBrowserPreferenceWithoutGETWrites(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	one := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	two := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	one.Get("/calendar?mode=month&date=2026-12-02").AssertOK().AssertSee("Default view: Day").AssertSeeHTML(`method="post" action="/calendar/preferences"`)
	one.Get("/calendar").AssertOK().AssertSeeHTML(`aria-label="Household timeline, scroll horizontally on smaller screens"`).AssertSee("Default view: Day")
	one.Post("/calendar/preferences", url.Values{"mode": {"week"}, "date": {"2026-12-02"}}).AssertRedirect("/calendar?date=2026-12-02&mode=week")
	one.Get("/calendar").AssertOK().AssertSee("Default view: Week").AssertSeeHTML(`aria-label="Week calendar, scroll horizontally on smaller screens"`)
	two.Get("/calendar").AssertOK().AssertSee("Default view: Day").AssertDontSee("Default view: Week")
	one.Post("/calendar/preferences", url.Values{"mode": {"year"}}).AssertUnprocessable()
	one.WithHeader("Sec-Fetch-Site", "").Post("/calendar/preferences", url.Values{"mode": {"month"}}).AssertStatus(419)
	c.AssertDatabaseCount("calendar_events", 0)
	c.AssertDatabaseCount("entry_activities", 0)
	profile, err := model.Query[models.Person]().First(one.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.AssertDatabaseHas("people", db.Values{"id": profile.ID, "version": 1})
	c.AssertDatabaseHas("households", db.Values{"id": 1, "version": 1})
}

func TestCalendarHTTPPreviewStatesAreFictional(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	b.Get("/preview/calendar").AssertOK().AssertSee("Demo calendar").AssertSee("Morning walk").AssertSee("School pickup").AssertSee("fictional and read-only")
	b.Get("/preview/calendar?scenario=empty").AssertOK().AssertSee("No events scheduled in this calendar window.").AssertDontSee("Morning walk")
	b.Get("/preview/calendar?scenario=long").AssertOK().AssertSee("A longer household appointment").AssertSee("The community center meeting room")
	b.Get("/preview/calendar/events/1?scenario=ready&on=2026-12-02").AssertOK().AssertSee("Fictional and read-only.").AssertSee("Unknown historical attribution").AssertSee("Unknown original creation time").AssertDontSee("Edit entire event series")
	b.Get("/preview/calendar?scenario=invalid").AssertNotFound()
	b.Get("/calendar?demo=1&scenario=busy").AssertOK().AssertDontSee("Morning walk").AssertDontSee("Overlapping sample")
	c.AssertDatabaseCount("calendar_events", 0)
	c.AssertDatabaseCount("entry_activities", 0)
	c.AssertDatabaseCount("jobs", 0)
}

func TestCalendarHTTPPreviewAbsentInProduction(t *testing.T) {
	for _, env := range []string{"production", "staging"} {
		t.Run(env, func(t *testing.T) {
			prod := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": env}))
			admin, err := accounts.CreateAdministrator(prod.Context(), "Owner", "owner@example.invalid", "administrator test password")
			if err != nil {
				t.Fatal(err)
			}
			signed := prod.ActingAs(&admin)
			_, err = households.Setup(signed.Context(), households.SetupInput{Name: "Real home", Timezone: "UTC"})
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/preview/calendar", "/preview/calendar/events/1"} {
				signed.Get(path).AssertNotFound()
				prod.NewBrowser().WithoutRedirects().Get(path).AssertNotFound()
			}
			signed.Post("/preview/calendar/preferences", url.Values{"mode": {"week"}}).AssertNotFound()
		})
	}
}

func TestCalendarHTTPTodayFiltersRemainingEventsAndPublishesLocalExpiry(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	_, err := households.Update(c.NewBrowser().ActingAs(&a).Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	c.TravelTo(time.Date(2026, 12, 3, 1, 30, 0, 0, time.UTC)) // Dec 2, 20:30 EST
	for _, v := range []struct{ title, date, start, end string }{{"Ended default duration", "2026-12-02", "19:30", ""}, {"Ends after now", "2026-12-02", "20:00", "21:00"}, {"All day retained", "2026-12-02", "", ""}, {"Tomorrow local date", "2026-12-03", "", ""}, {"Yesterday local date", "2026-12-01", "", ""}} {
		in := calendarInput()
		in.Title, in.Date, in.Start, in.End, in.HouseholdVersion = v.title, v.date, v.start, v.end, 2
		calendarMustCreate(t, b.Context(), in, calendar.Actor{})
	}
	r := b.Get("/").AssertOK().AssertSee("Wednesday, December 2").AssertSee("Ends after now").AssertSee("All day retained").AssertDontSee("Ended default duration").AssertDontSee("Tomorrow local date").AssertDontSee("Yesterday local date").AssertSeeHTML(`data-item-expires="` + strconv.FormatInt(time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC).UnixMilli(), 10) + `"`).AssertSeeHTML(`data-item-expires="` + strconv.FormatInt(time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC).UnixMilli(), 10) + `"`)
	if strings.Index(r.Body, "Ends after now") > strings.Index(r.Body, "All day retained") {
		t.Fatal("Today no longer puts timed events before all-day")
	}
	c.TravelTo(time.Date(2026, 12, 3, 4, 59, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertSeeHTML(`data-snapshot-expires="` + strconv.FormatInt(time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC).UnixMilli(), 10) + `"`)
	c.TravelTo(time.Date(2026, 12, 4, 4, 59, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertSee("Tomorrow local date")
	c.TravelTo(time.Date(2026, 12, 4, 5, 0, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertSee("No events today").AssertSeeHTML(`data-snapshot-clear`).AssertSeeHTML(`data-snapshot-expires="` + strconv.FormatInt(time.Date(2026, 12, 4, 5, 5, 0, 0, time.UTC).UnixMilli(), 10) + `"`).AssertSee("Saved agenda has expired.")
	c.AssertDatabaseCount("jobs", 0)
}

func TestCalendarHTTPTodayDSTGapUsesWallDurationAndSkipsInvalidStart(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	_, err := households.Update(c.NewBrowser().ActingAs(&a).Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct{ title, start string }{{"Wall hour through spring gap", "01:30"}, {"Invalid gap start", "02:30"}} {
		in := calendarInput()
		in.Title, in.Date, in.Start, in.Repeat, in.HouseholdVersion = v.title, "2026-03-07", v.start, "daily", 2
		calendarMustCreate(t, b.Context(), in, calendar.Actor{})
	}
	c.TravelTo(time.Date(2026, 3, 8, 6, 45, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertSee("Wall hour through spring gap").AssertDontSee("Invalid gap start").AssertSeeHTML(`data-item-expires="` + strconv.FormatInt(time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC).UnixMilli(), 10) + `"`)
	c.TravelTo(time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertDontSee("Wall hour through spring gap").AssertDontSee("Invalid gap start").AssertSee("No events today")
}

func TestCalendarHTTPAttributionAndArchivedAssignmentStayDistinct(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	manager := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	actor, err := model.Query[models.Person]().First(manager.Context())
	if err != nil {
		t.Fatal(err)
	}
	assigned, err := people.Create(manager.Context(), "Taylor")
	if err != nil {
		t.Fatal(err)
	}
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(actor.ID, 10)}}).AssertStatus(302)
	form := calendarHTTPNew(t, b)
	form.Set("person_id", strconv.FormatInt(assigned.ID, 10))
	b.Post("/calendar/events", form).AssertStatus(302)
	item := calendarHTTPLast(t, b)
	if item.PersonID == nil || *item.PersonID != assigned.ID || item.CreatedByPersonID == nil || *item.CreatedByPersonID != actor.ID || item.CreatedByName != "Alex" || item.CreatedByAccountID == nil || *item.CreatedByAccountID != m.ID {
		t.Fatal("HTTP assignment replaced actual creator/account attribution")
	}
	if err = people.Archive(manager.Context(), assigned.ID, assigned.Version); err != nil {
		t.Fatal(err)
	}
	path := calendarHTTPPath(item)
	page := b.Get(path + "/edit").AssertOK().AssertSee("Taylor (archived)").AssertSee("Originally added by Alex")
	edit := calendarHTTPForm(t, page.Body)
	if edit.Get("person_id") != strconv.FormatInt(assigned.ID, 10) {
		t.Fatal("archived existing assignment was discarded")
	}
	edit.Set("title", "Unrelated title edit")
	b.Post(path, edit).AssertStatus(302)
	fresh := calendarHTTPNew(t, b)
	fresh.Set("person_id", strconv.FormatInt(assigned.ID, 10))
	b.Post("/calendar/events", fresh).AssertUnprocessable().AssertSee("Taylor (archived)").AssertSeeHTML(`value="An actual form event"`)
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 2)
}

func TestCalendarHTTPTodayOverflowHasCompleteCalendarLink(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	for i := range 10 {
		in := calendarInput()
		in.Title = fmt.Sprintf("Actual agenda item %02d", i+1)
		in.Start = ""
		calendarMustCreate(t, b.Context(), in, calendar.Actor{})
	}
	page := b.Get("/").AssertOK().AssertSee("8 shown").AssertSee("More events in the full calendar.").AssertSeeHTML(`data-agenda-more="2"`).AssertSeeHTML(`href="/calendar"`)
	if strings.Count(page.Body, `data-agenda-event`) != 8 {
		t.Fatal("Today agenda did not keep its bounded preview")
	}
	complete := b.Get("/calendar?mode=day&date=2026-12-02&agenda=1").AssertOK()
	for i := range 10 {
		complete.AssertSee(fmt.Sprintf("Actual agenda item %02d", i+1))
	}
	c.AssertDatabaseCount("calendar_events", 10)
	c.AssertDatabaseCount("jobs", 0)
}
