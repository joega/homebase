//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/calendar"
	"app/chores"
	"app/households"
	"app/people"
	"app/shopping"
	"go.laravel.com/auth"
	"golang.org/x/net/html"
)

func householdTodayRequest(ctx context.Context, browser *http.Client, origin, method, path string, form url.Values) (response, error) {
	request, e := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(form.Encode()))
	if e != nil {
		return response{}, e
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	result, e := browser.Do(request)
	if e != nil {
		return response{}, e
	}
	defer result.Body.Close()
	body, e := io.ReadAll(io.LimitReader(result.Body, 1<<20))
	return response{code: result.StatusCode, header: result.Header, body: string(body)}, e
}
func householdTodayTexts(t *testing.T, body string) map[string]string {
	t.Helper()
	doc, e := html.Parse(strings.NewReader(body))
	checked(t, "parse household Today HTML", e)
	out := map[string]string{}
	var text func(*html.Node) string
	text = func(n *html.Node) string {
		if n.Type == html.TextNode {
			return n.Data
		}
		var b strings.Builder
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			b.WriteString(text(child))
			b.WriteByte(' ')
		}
		return strings.Join(strings.Fields(b.String()), " ")
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for _, a := range n.Attr {
			if a.Key == "id" && (a.Val == "calendar" || a.Val == "chores" || a.Val == "shopping") {
				out[a.Val] = text(n)
			}
			if a.Key == "class" {
				for _, class := range strings.Fields(a.Val) {
					if class == "today-zone" {
						out["timezone"] = text(n)
					}
					if class == "today-heading" {
						for child := n.FirstChild; child != nil; child = child.NextSibling {
							if child.Type == html.ElementNode && child.Data == "h1" {
								out["date"] = text(child)
							}
						}
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return out
}

func TestHouseholdPostgresHTTPTodayKeepsOneTimezoneAcrossPassiveSummaries(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	// These real-clock zones stay one calendar date apart at every instant. A
	// standalone App has no public frozen-clock API; avoid private framework hooks.
	eastName, westName := "Pacific/Kiritimati", "Pacific/Honolulu"
	now := time.Now().UTC()
	east, _ := time.LoadLocation(eastName)
	local := now.In(east)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, east)
	if next.Sub(now) < time.Minute {
		eastName, westName = "Pacific/Apia", "Pacific/Pago_Pago"
	}
	east, _ = time.LoadLocation(eastName)
	west, _ := time.LoadLocation(westName)
	eastDate, westDate := now.In(east).Format("2006-01-02"), now.In(west).Format("2006-01-02")
	if eastDate == westDate {
		t.Fatal("timezone coherence fixture did not span two dates")
	}
	password := householdPassword(t)
	owner, e := accounts.CreateAdministrator(one.Context(ctx), "Coherence owner", "coherence@example.invalid", password)
	checked(t, "create Today coherence owner", e)
	actor := auth.WithUser(one.Context(ctx), &owner)
	_, e = households.Setup(actor, households.SetupInput{Name: "Coherent household fixture", Timezone: eastName})
	checked(t, "create Today coherence household", e)
	eastPerson, e := people.Create(actor, "East fixture person")
	checked(t, "create eastern chore assignment", e)
	westPerson, e := people.Create(actor, "West fixture person")
	checked(t, "create western chore assignment", e)
	for _, entry := range []struct {
		day, title, routine string
		personID            int64
	}{{eastDate, "Eastern local-date appointment", "Evening", eastPerson.ID}, {westDate, "Western local-date appointment", "Morning", westPerson.ID}} {
		_, e = calendar.Create(actor, calendar.Input{Key: calendar.NewKey(), Title: entry.title, Date: entry.day, RepeatEvery: 1, HouseholdVersion: 1}, calendar.Actor{})
		checked(t, "create coherence calendar fixture", e)
		_, e = chores.Create(actor, chores.Input{Key: chores.NewKey(), Title: "Coherent fictional routine", Routine: entry.routine, PersonID: entry.personID, Date: entry.day, Repeat: "daily", RepeatUntil: entry.day, RepeatEvery: 1, HouseholdVersion: 1}, chores.Actor{})
		checked(t, "create coherence chore fixture", e)
	}
	_, e = shopping.Create(actor, shopping.Input{Key: shopping.NewKey(), Title: "Coherent fictional grocery", HouseholdVersion: 1}, shopping.Actor{})
	checked(t, "create coherence shopping fixture", e)
	first, second := httptest.NewServer(one), httptest.NewServer(two)
	defer first.Close()
	defer second.Close()
	reader, writer := calendarHTTPBrowser(t), calendarHTTPBrowser(t)
	for _, pair := range []struct {
		client *http.Client
		origin string
	}{{reader, first.URL}, {writer, second.URL}} {
		login := exchange(t, ctx, pair.client, pair.origin, http.MethodGet, "/login", nil, false)
		exchange(t, ctx, pair.client, pair.origin, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {password}}, false).status(t, http.StatusFound)
	}
	assertCoherent := func(r response) {
		t.Helper()
		r.status(t, 200)
		if r.header.Get("Cache-Control") != "no-store" {
			t.Fatal("Today coherence response permitted caching")
		}
		parts := householdTodayTexts(t, r.body)
		var expectedDate, expectedEvent, oppositeEvent, expectedRoutine, oppositeRoutine string
		switch parts["timezone"] {
		case eastName:
			expectedDate = now.In(east).Format("Monday, January 2")
			expectedEvent, oppositeEvent = "Eastern local-date appointment", "Western local-date appointment"
			expectedRoutine, oppositeRoutine = "East fixture person", "West fixture person"
		case westName:
			expectedDate = now.In(west).Format("Monday, January 2")
			expectedEvent, oppositeEvent = "Western local-date appointment", "Eastern local-date appointment"
			expectedRoutine, oppositeRoutine = "West fixture person", "East fixture person"
		default:
			t.Fatal("Today rendered an unexpected household timezone")
		}
		if parts["date"] != expectedDate || !strings.Contains(parts["calendar"], expectedEvent) || strings.Contains(parts["calendar"], oppositeEvent) || !strings.Contains(parts["chores"], expectedRoutine) || strings.Contains(parts["chores"], oppositeRoutine) || !strings.Contains(parts["chores"], "1 due today") || !strings.Contains(parts["shopping"], "1 needed") {
			t.Fatalf("Today mixed household-local date, agenda or chore summaries across timezone revisions: zone=%q date=%q expectedDate=%q agenda=%q chores=%q shopping=%q", parts["timezone"], parts["date"], expectedDate, parts["calendar"], parts["chores"], parts["shopping"])
		}
	}
	assertCoherent(exchange(t, ctx, reader, first.URL, http.MethodGet, "/", nil, false))
	settings := exchange(t, ctx, writer, second.URL, http.MethodGet, "/settings/household", nil, false)
	token := settings.csrf(t)
	update := func(version int, zone string) error {
		r, e := householdTodayRequest(ctx, writer, second.URL, http.MethodPost, "/settings/household", url.Values{"_token": {token}, "_method": {"PATCH"}, "version": {fmt.Sprint(version)}, "name": {"Coherent household fixture"}, "timezone": {zone}})
		if e != nil {
			return e
		}
		if r.code != http.StatusFound {
			return fmt.Errorf("timezone HTTP update returned status %d", r.code)
		}
		return nil
	}
	checked(t, "switch coherence fixture to western date", update(1, westName))
	assertCoherent(exchange(t, ctx, reader, first.URL, http.MethodGet, "/", nil, false))
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		<-start
		for i := range 80 {
			zone := eastName
			if i%2 == 1 {
				zone = westName
			}
			if e := update(i+2, zone); e != nil {
				done <- e
				return
			}
		}
		done <- nil
	}()
	close(start)
	for range 80 {
		assertCoherent(exchange(t, ctx, reader, first.URL, http.MethodGet, "/", nil, false))
	}
	select {
	case e := <-done:
		checked(t, "concurrent timezone HTTP updates", e)
	case <-ctx.Done():
		t.Fatal("Today/timezone HTTP race did not finish before its deadline")
	}
	assertCoherent(exchange(t, ctx, reader, first.URL, http.MethodGet, "/", nil, false))
	householdCount(t, one.Context(ctx), "calendar_events", 2)
	householdCount(t, two.Context(ctx), "chores", 2)
	householdCount(t, two.Context(ctx), "shopping_items", 1)
	householdCount(t, two.Context(ctx), "entry_activities", 5)
	householdCount(t, two.Context(ctx), "jobs", 0)
}
