package feature_test

import (
	"app/chores"
	"app/households"
	"app/models"
	"app/people"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"golang.org/x/net/html"
)

// Submit the controls actually rendered for this action, including the CSRF,
// actor, local-day and revision fields that a no-JavaScript browser submits.
func choreHTTPForm(t *testing.T, body, action string) url.Values {
	t.Helper()
	root, e := html.Parse(strings.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	out := url.Values{}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, selected bool) {
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		if n.Type == html.ElementNode && n.Data == "form" {
			selected = attrs["action"] == action
		}
		if selected && n.Type == html.ElementNode {
			_, disabled := attrs["disabled"]
			if name := attrs["name"]; name != "" && !disabled {
				switch n.Data {
				case "input":
					_, checked := attrs["checked"]
					if attrs["type"] != "submit" && ((attrs["type"] != "checkbox" && attrs["type"] != "radio") || checked) {
						out.Add(name, attrs["value"])
					}
				case "select":
					first, value := "", ""
					found := false
					for o := n.FirstChild; o != nil; o = o.NextSibling {
						if o.Type != html.ElementNode || o.Data != "option" {
							continue
						}
						raw := ""
						chosen := false
						for _, a := range o.Attr {
							if a.Key == "value" {
								raw = a.Val
							}
							if a.Key == "selected" {
								chosen = true
							}
						}
						if !found {
							first = raw
							found = true
						}
						if chosen {
							value = raw
						}
					}
					if value == "" {
						value = first
					}
					out.Add(name, value)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, selected)
		}
	}
	walk(root, false)
	if out.Get("_token") == "" {
		t.Fatalf("action %s omitted its actual CSRF controls", action)
	}
	return out
}
func choreHTTPNew(t *testing.T, b *laraveltest.Client) url.Values {
	t.Helper()
	r := b.Get("/chores/create?person=all&routine=Evening&scope=all").AssertOK().AssertHeader("Cache-Control", "no-store").AssertSee("Assignment and attribution are separate.")
	f := choreHTTPForm(t, r.Body, "/chores")
	f.Set("title", "HTTP household routine")
	return f
}
func choreHTTPLast(t *testing.T, b *laraveltest.Client) models.Chore {
	t.Helper()
	c, e := model.Query[models.Chore]().OrderByDesc("id").First(b.Context())
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func choreHTTPPath(c models.Chore) string { return fmt.Sprintf("/chores/%d", c.ID) }
func choreHTTPCompletion(t *testing.T, b *laraveltest.Client, c models.Chore) url.Values {
	t.Helper()
	return choreHTTPForm(t, b.Get("/chores?scope=all").AssertOK().Body, choreHTTPPath(c)+"/complete")
}

func TestChoresHTTPActualMemberFormReplayEditRemovalKeepsCredit(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := choreHTTPNew(t, b)
	if f.Get("person_id") != "0" || f.Get("actor_person_id") != "0" || f.Get("routine_filter") != "Evening" {
		t.Fatal("create did not retain neutral actor and independent return filter")
	}
	back := "/chores?person=all&routine=Evening&scope=all"
	b.Post("/chores", f).AssertRedirect(back)
	b.Post("/chores", f).AssertRedirect(back)
	item := choreHTTPLast(t, b)
	path := choreHTTPPath(item)
	c.AssertDatabaseCount("chores", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	if item.CreatedByAccountID == nil || *item.CreatedByAccountID != m.ID || item.CreatedByPersonID != nil || item.OriginalCreatedAt == nil {
		t.Fatal("creator lost authenticated account or invented person")
	}
	complete := choreHTTPCompletion(t, b, item)
	b.Post(path+"/complete", complete).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 1)
	edit := choreHTTPForm(t, b.Get(path+"/edit?person=all&routine=Evening&scope=all").AssertOK().AssertSee("Originally added by Household").Body, path)
	if edit.Get("_method") != "PATCH" {
		t.Fatal("edit omitted no-JavaScript method spoofing")
	}
	edit.Set("title", "Renamed active chore")
	edit.Set("routine", "Evening")
	b.Post(path, edit).AssertRedirect(back)
	edit.Set("title", "Retained stale edit")
	b.WithHeader("HX-Request", "true").Post(path, edit).AssertStatus(409).AssertSeeHTML(`value="Retained stale edit"`).AssertSee("Load the saved chore and current context").AssertSee("Originally added by Household").AssertSeeHTML(`type="submit" disabled`)
	saved := choreHTTPLast(t, b)
	if saved.EntryKey != item.EntryKey || !saved.OriginalCreatedAt.Equal(*item.OriginalCreatedAt) || *saved.CreatedByAccountID != m.ID {
		t.Fatal("editing changed stable identity or original creator")
	}
	remove := choreHTTPForm(t, b.Get(path+"/remove?person=all&routine=Evening&scope=all").AssertOK().Body, path+"/remove")
	c.AssertDatabaseHas("chores", db.Values{"id": item.ID, "deleted_at": nil, "version": 2})
	b.Post(path+"/remove", remove).AssertRedirect(back)
	b.Post(path+"/remove", remove).AssertStatus(409)
	b.Get("/chores?scope=all").AssertOK().AssertDontSee("Renamed active chore")
	b.Get(path + "/edit").AssertNotFound()
	b.Get("/chores/history").AssertOK().AssertSee("HTTP household routine").AssertSee("Completed by Household").AssertDontSee("Renamed active chore")
	c.AssertDatabaseCount("chores", 1)
	c.AssertDatabaseCount("chore_credits", 1)
	c.AssertDatabaseCount("entry_activities", 4)
	c.AssertDatabaseCount("jobs", 0)
}

func TestChoresHTTPValidationRetainsDraftIdentityCreatorAndTime(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	original := choreHTTPNew(t, b)
	for _, test := range []struct{ field, value string }{{"repeat_every", "1.5"}, {"person_id", "abc"}, {"household_version", "1e0"}, {"version", "-1"}, {"date", "2026-02-30"}, {"repeat", "daily"}} {
		t.Run(test.field, func(t *testing.T) {
			f := original.Clone()
			f.Set(test.field, test.value)
			f.Set("title", "Draft <with> punctuation")
			r := b.WithHeader("HX-Request", "true").Post("/chores", f).AssertUnprocessable().AssertSeeHTML(`value="Draft &lt;with&gt; punctuation"`)
			retained := choreHTTPForm(t, r.Body, "/chores")
			if retained.Get("key") != original.Get("key") || retained.Get(test.field) != test.value {
				t.Fatal("validation discarded intent or draft field", test.field)
			}
		})
	}
	b.Post("/chores", original).AssertStatus(302)
	item := choreHTTPLast(t, b)
	path := choreHTTPPath(item)
	edit := choreHTTPForm(t, b.Get(path+"/edit").AssertOK().Body, path)
	edit.Set("title", "")
	b.WithHeader("HX-Request", "true").Post(path, edit).AssertUnprocessable().AssertSee("Originally added by Household").AssertSee(item.OriginalCreatedAt.UTC().Format(time.RFC3339))
	original.Set("title", "A different create intent")
	b.Post("/chores", original).AssertStatus(409).AssertSeeHTML(`value="A different create intent"`)
	c.AssertDatabaseCount("chores", 1)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestChoresHTTPApprovedDeviceAndSelectedPersonCannotWrite(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	member := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := choreHTTPNew(t, member)
	member.Post("/chores", f).AssertStatus(302)
	item := choreHTTPLast(t, member)
	path := choreHTTPPath(item)
	for _, p := range []string{"/chores", "/chores/charts", "/chores/history", "/chores/create"} {
		c.NewBrowser().WithoutRedirects().Get(p).AssertRedirect("/login")
	}
	manager := c.NewBrowser().ActingAs(&a)
	display, pending := requestedBrowser(t, c, "Chores frame")
	display.WithoutRedirects().Get("/chores").AssertRedirect("/device")
	approveBrowser(t, manager, pending, true)
	for _, p := range []string{"/chores", "/chores/charts", "/chores/history"} {
		display.Get(p).AssertOK().AssertHeader("Cache-Control", "no-store").AssertDontSeeHTML(`action="` + path + `/complete"`).AssertDontSeeHTML(`href="/chores/create`).AssertDontSeeHTML(`href="/chores/settings`)
	}
	profile, e := model.Query[models.Person]().First(manager.Context())
	if e != nil {
		t.Fatal(e)
	}
	display.WithoutRedirects().Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	for _, p := range []string{"/chores/create", path + "/edit", path + "/remove", "/chores/settings"} {
		display.Get(p).AssertRedirect("/login")
	}
	for _, p := range []string{"/chores", path, path + "/remove", path + "/complete", "/chores/settings"} {
		forged := f.Clone()
		if p == path {
			forged.Set("_method", "PATCH")
		}
		display.Post(p, forged).AssertRedirect("/login")
	}
	member.Get("/chores/settings").AssertForbidden()
	member.Post("/chores/settings", url.Values{}).AssertForbidden()
	member.Get("/chores").AssertOK().AssertDontSeeHTML(`href="/chores/settings`)
	member.WithHeader("Sec-Fetch-Site", "").Post("/chores", url.Values{"title": {"No CSRF token"}}).AssertStatus(419)
	c.AssertDatabaseCount("chores", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestChoresHTTPCompletionReplayReopenAndMidnightConflict(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	c.TravelTo(time.Date(2026, 12, 2, 23, 59, 0, 0, time.UTC))
	manager := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	helper := chorePerson(t, manager.Context(), "Actual HTTP helper")
	assigned := chorePerson(t, manager.Context(), "Assigned HTTP person")
	f := choreHTTPNew(t, b)
	f.Set("person_id", strconv.FormatInt(assigned.ID, 10))
	f.Set("date", "2026-12-01")
	f.Set("repeat", "daily")
	b.Post("/chores", f).AssertStatus(302)
	item := choreHTTPLast(t, b)
	path := choreHTTPPath(item)
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(helper.ID, 10)}}).AssertStatus(302)
	complete := choreHTTPCompletion(t, b, item)
	b.Post(path+"/complete", complete).AssertStatus(302)
	b.Post(path+"/complete", complete).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 1)
	c.AssertDatabaseCount("entry_activities", 2)
	b.Get("/chores").AssertOK().AssertSee("Assigned HTTP person").AssertSee("Completed by Actual HTTP helper")
	credit, e := model.Query[models.ChoreCredit]().First(b.Context())
	if e != nil || credit.PersonID == nil || *credit.PersonID != helper.ID || credit.AssignedPersonID == nil || *credit.AssignedPersonID != assigned.ID {
		t.Fatal("HTTP complete confused actor and assignment", e)
	}
	stale := complete.Clone()
	stale.Set("done", "false")
	b.Post(path+"/complete", stale).AssertStatus(409).AssertSee("was not saved")
	c.AssertDatabaseCount("chore_credits", 1)
	reopen := choreHTTPCompletion(t, b, item)
	if reopen.Get("done") != "false" {
		t.Fatal("saved completion did not render explicit reopen intent")
	}
	b.Post(path+"/complete", reopen).AssertStatus(302)
	b.Post(path+"/complete", reopen).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 0)
	again := choreHTTPCompletion(t, b, item)
	b.Post(path+"/complete", again).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 1)
	oldDay := choreHTTPCompletion(t, b, item)
	c.TravelTo(time.Date(2026, 12, 3, 0, 1, 0, 0, time.UTC))
	b.Post(path+"/complete", oldDay).AssertStatus(409).AssertSee("household date changed")
	b.Get("/chores").AssertOK().AssertSee("1 due today")
	today := choreHTTPCompletion(t, b, item)
	b.Post(path+"/complete", today).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 2)
	b.Post(path+"/complete", choreHTTPCompletion(t, b, item)).AssertStatus(302)
	c.AssertDatabaseCount("chore_credits", 1)
	b.Get("/chores/history").AssertOK().AssertSee("2026-12-02").AssertDontSee("2026-12-03 ·")
}

func TestChoresHTTPChangedHouseholdAndActorRequireFreshReview(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	manager := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := choreHTTPNew(t, b)
	_, e := households.Update(manager.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/chores", f).AssertStatus(409).AssertSeeHTML(`value="HTTP household routine"`).AssertSee("Draft time zone: UTC").AssertSee("America/New_York")
	profile, e := model.Query[models.Person]().First(manager.Context())
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	f = choreHTTPNew(t, b)
	b.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	b.Post("/chores", f).AssertStatus(409)
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	f = choreHTTPNew(t, b)
	profile, e = people.Update(manager.Context(), profile.ID, profile.Version, "Renamed HTTP actor")
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/chores", f).AssertStatus(409)
	f = choreHTTPNew(t, b)
	b.Post("/chores", f).AssertStatus(302)
	item := choreHTTPLast(t, b)
	complete := choreHTTPCompletion(t, b, item)
	b.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	b.Post(choreHTTPPath(item)+"/complete", complete).AssertStatus(409).AssertSee("Attribution changed")
	complete = choreHTTPCompletion(t, b, item)
	_, e = households.Update(manager.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 2})
	if e != nil {
		t.Fatal(e)
	}
	b.Post(choreHTTPPath(item)+"/complete", complete).AssertStatus(409)
	c.AssertDatabaseCount("chore_credits", 0)
	c.AssertDatabaseCount("chores", 1)
}

func TestChoresHTTPAdminEligibilityCASPreservesAndRestoresCredit(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a).WithoutRedirects()
	member := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	helper := chorePerson(t, admin.Context(), "Eligibility HTTP helper")
	f := choreHTTPNew(t, member)
	f.Set("person_id", strconv.FormatInt(helper.ID, 10))
	member.Post("/chores", f).AssertStatus(302)
	item := choreHTTPLast(t, member)
	member.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(helper.ID, 10)}}).AssertStatus(302)
	member.Post(choreHTTPPath(item)+"/complete", choreHTTPCompletion(t, member, item)).AssertStatus(302)
	member.Get("/chores/charts?period=day&date=2026-12-02").AssertOK().AssertSee("Eligibility HTTP helper").AssertSee("First star")
	settings := choreHTTPForm(t, admin.Get("/chores/settings").AssertOK().Body, "/chores/settings")
	settings.Del("eligible[]")
	admin.Post("/chores/settings", settings).AssertRedirect("/chores")
	c.AssertDatabaseCount("chore_credits", 1)
	member.Get("/chores?scope=all").AssertOK().AssertDontSee("Assigned to </span>Eligibility HTTP helper").AssertSee("Household")
	// Excluding chore credit does not clear the independently selected identity.
	// Switch the header to neutral before checking the entire rendered document.
	member.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	member.Get("/chores/charts?period=day&date=2026-12-02").AssertOK().AssertDontSee("Eligibility HTTP helper")
	member.Get("/chores/history").AssertOK().AssertSee("Completed by Eligibility HTTP helper").AssertSee("Assigned to Eligibility HTTP helper")
	settings.Add("eligible[]", strconv.FormatInt(helper.ID, 10))
	admin.WithHeader("HX-Request", "true").Post("/chores/settings", settings).AssertStatus(409).AssertSee("Your choices are retained").AssertSeeHTML(`type="submit" disabled`)
	c.AssertDatabaseHas("people", db.Values{"id": helper.ID, "chore_eligible": false})
	fresh := choreHTTPForm(t, admin.Get("/chores/settings").AssertOK().Body, "/chores/settings")
	fresh.Set("eligible[]", strconv.FormatInt(helper.ID, 10))
	admin.Post("/chores/settings", fresh).AssertRedirect("/chores")
	member.Get("/chores/charts?period=day&date=2026-12-02").AssertOK().AssertSee("Eligibility HTTP helper").AssertSee("First star")
	c.AssertDatabaseCount("chore_credits", 1)
}

func TestChoresHTTPFiltersChartsAndRetainedHistoryPagination(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	helper := chorePerson(t, admin.Context(), "Filtered HTTP helper")
	for _, sample := range []struct{ title, routine, date, repeat string }{{"Due morning task", "Morning", "", ""}, {"Due evening task", "Evening", "2026-12-01", "daily"}, {"Future afternoon task", "Afternoon", "2026-12-05", ""}, {"Weekly off-day task", "Morning", "2026-12-01", "weekly"}} {
		in := choreInput()
		in.Title, in.Routine, in.Date, in.Repeat = sample.title, sample.routine, sample.date, sample.repeat
		in.PersonID = helper.ID
		mustChore(t, admin.Context(), in, chores.Actor{})
	}
	b.Get("/chores").AssertOK().AssertSee("2 due today").AssertSee("Due morning task").AssertSee("Due evening task").AssertDontSee("Future afternoon task").AssertDontSee("Weekly off-day task")
	b.Get("/chores?scope=all&routine=Afternoon&person=" + strconv.FormatInt(helper.ID, 10)).AssertOK().AssertSee("Future afternoon task").AssertSee("From 2026-12-05").AssertDontSee("Due morning task").AssertDontSeeHTML(`/complete"`)
	for _, path := range []string{"/chores?scope=anything", "/chores?routine=morning", "/chores?person=bogus", "/chores/charts?period=week", "/chores/charts?date=2026-02-30", "/chores/charts?chart_person=bogus", "/chores/history?before=abc", "/chores/history?key=invalid"} {
		b.Get(path).AssertUnprocessable()
	}
	key := chores.NewKey()
	for n := 0; n < 55; n++ {
		credit := models.ChoreCredit{EntryKey: key, Cycle: fmt.Sprintf("legacy-%d", n), Day: "2026-12-02", Title: "Retained removed HTTP chore", PersonName: "Unknown historical name"}
		if e := model.Create(admin.Context(), &credit); e != nil {
			t.Fatal(e)
		}
	}
	first := b.Get("/chores/history?key=" + key).AssertOK().AssertSee("Unknown historical name (unknown person)").AssertSee("Unknown assignee").AssertSee("Time unknown").AssertSee("Older completions")
	if strings.Count(first.Body, "<h2>Retained removed HTTP chore</h2>") != 50 {
		t.Fatal("history did not render a bounded first page")
	}
	root, e := html.Parse(strings.NewReader(first.Body))
	if e != nil {
		t.Fatal(e)
	}
	next := ""
	var find func(*html.Node)
	find = func(n *html.Node) {
		if n.Data == "a" {
			class, href := "", ""
			for _, a := range n.Attr {
				if a.Key == "class" {
					class = a.Val
				}
				if a.Key == "href" {
					href = a.Val
				}
			}
			if strings.Contains(class, "chores-history-next") {
				next = href
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(root)
	u, e := url.Parse(next)
	if e != nil || u.Query().Get("key") != key || u.Query().Get("before") == "" {
		t.Fatal("rendered next link lost exact history context", next, e)
	}
	second := b.Get(next).AssertOK().AssertDontSee("Older completions")
	if strings.Count(second.Body, "<h2>Retained removed HTTP chore</h2>") != 5 {
		t.Fatal("history next page skipped or duplicated retained rows")
	}
	for _, period := range []string{"day", "month", "year"} {
		b.Get("/chores/charts?period=" + period + "&date=2026-12-02&chart_person=" + strconv.FormatInt(helper.ID, 10) + "&person=household&routine=Evening&scope=all").AssertOK().AssertSeeHTML(`name="chart_person"`).AssertSeeHTML(`name="person" value="household"`).AssertSeeHTML(`name="routine" value="Evening"`).AssertSeeHTML(`name="scope" value="all"`).AssertSee("Filtered HTTP helper")
	}
	c.AssertDatabaseCount("chore_credits", 55)
	c.AssertDatabaseCount("jobs", 0)
}

func TestChoresHTTPTodayDueCountsAreHouseholdLocalAndExpireAtMidnight(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	_, e := households.Update(admin.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	c.TravelTo(time.Date(2026, 12, 3, 4, 59, 0, 0, time.UTC)) // Dec2, 23:59 EST
	for _, sample := range []struct{ title, date, repeat string }{{"Due one time", "", ""}, {"Due local recurring", "2026-12-02", "daily"}, {"Future local task", "2026-12-03", ""}} {
		in := choreInput()
		in.Title, in.Date, in.Repeat, in.HouseholdVersion = sample.title, sample.date, sample.repeat, 2
		mustChore(t, admin.Context(), in, chores.Actor{})
	}
	r := b.Get("/").AssertOK().AssertSee("2 due today").AssertSee("Open Chores")
	root, e := html.Parse(strings.NewReader(r.Body))
	if e != nil {
		t.Fatal(e)
	}
	var attrs map[string]string
	var find func(*html.Node)
	find = func(n *html.Node) {
		a := map[string]string{}
		for _, x := range n.Attr {
			a[x.Key] = x.Val
		}
		if a["id"] == "chores" {
			attrs = a
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(root)
	if attrs["data-state"] != "fresh" && attrs["data-state"] != "ready" {
		t.Fatal("due household summary not ready", attrs["data-state"])
	}
	deadline := strconv.FormatInt(time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC).UnixMilli(), 10)
	if attrs["data-snapshot-expires"] != deadline {
		t.Fatal("saved chore claims survive household midnight", attrs["data-snapshot-expires"])
	}
	board, e := chores.Read(b.Context(), chores.Filter{})
	if e != nil {
		t.Fatal(e)
	}
	for _, g := range board.Groups {
		for _, item := range g.Pending {
			b.Post(choreHTTPPath(item.Chore)+"/complete", choreHTTPCompletion(t, b, item.Chore)).AssertStatus(302)
		}
	}
	b.Get("/").AssertOK().AssertSee("None due today").AssertSee("No chores are due for this household date.")
	c.TravelTo(time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC))
	b.Get("/").AssertOK().AssertSee("2 due today")
	b.Get("/chores").AssertOK().AssertSee("Future local task").AssertSee("Due local recurring")
	c.AssertDatabaseCount("jobs", 0)
}
