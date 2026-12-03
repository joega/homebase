//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var calendarInputControl = regexp.MustCompile(`<input\b[^>]*name="([^"]+)"[^>]*value="([^"]*)"[^>]*>`)

func calendarHTTPBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, e := cookiejar.New(nil)
	checked(t, "create calendar HTTP cookie jar", e)
	b := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(b.CloseIdleConnections)
	return b
}
func calendarHTTPControls(t *testing.T, r response) url.Values {
	t.Helper()
	r.status(t, 200)
	// The header attribution form has no value-bearing inputs; event inputs carry
	// the CSRF, immutable key and captured versions from the actual rendered form.
	f := url.Values{}
	for _, m := range calendarInputControl.FindAllStringSubmatch(r.body, -1) {
		f.Add(html.UnescapeString(m[1]), html.UnescapeString(m[2]))
	}
	f.Set("person_id", "0")
	f.Set("repeat", "")
	if len(f.Get("key")) != 32 || f.Get("_token") == "" {
		t.Fatal("calendar form omitted key or token")
	}
	return f
}
func calendarHTTPConcurrentPost(ctx context.Context, b *http.Client, origin, path string, f url.Values) (response, error) {
	request, e := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, strings.NewReader(f.Encode()))
	if e != nil {
		return response{}, e
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	result, e := b.Do(request)
	if e != nil {
		return response{}, e
	}
	defer result.Body.Close()
	// Status alone establishes the CAS outcome; persistence is checked through an
	// independent database pool below, without logging potentially sensitive data.
	return response{code: result.StatusCode, header: result.Header}, nil
}
func TestCalendarPostgresHTTPIndependentSessionsPersistAndRejectConcurrentStaleForms(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	password := householdPassword(t)
	owner, e := accounts.CreateAdministrator(one.Context(ctx), "Calendar owner", "owner@example.invalid", password)
	checked(t, "create calendar HTTP owner", e)
	_, e = households.Setup(auth.WithUser(one.Context(ctx), &owner), households.SetupInput{Name: "Calendar HTTP fixture", Timezone: "UTC"})
	checked(t, "create calendar HTTP household", e)
	member, e := accounts.Create(one.Context(ctx), "Calendar member", "member@example.invalid", password)
	checked(t, "create calendar HTTP member", e)
	first, second := httptest.NewServer(one), httptest.NewServer(two)
	defer first.Close()
	defer second.Close()
	browsers := []*http.Client{calendarHTTPBrowser(t), calendarHTTPBrowser(t)}
	origins := []string{first.URL, second.URL}
	for i, b := range browsers {
		login := exchange(t, ctx, b, origins[i], http.MethodGet, "/login", nil, false)
		exchange(t, ctx, b, origins[i], http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {member.Email}, "password": {password}}, false).status(t, 302)
	}
	form := calendarHTTPControls(t, exchange(t, ctx, browsers[0], origins[0], http.MethodGet, "/calendar/events/create?date=2026-12-02&mode=day", nil, false))
	form.Set("title", "Persisted HTTP appointment")
	form.Set("start", "10:00")
	bad := form.Clone()
	bad.Del("_token")
	exchange(t, ctx, browsers[0], origins[0], http.MethodPost, "/calendar/events", bad, false).status(t, 419)
	exchange(t, ctx, browsers[0], origins[0], http.MethodPost, "/calendar/events", form, false).status(t, 302)
	// Replaying the same actual form across an independent signed-in session/app
	// retains exactly one identity and one activity receipt.
	form.Set("_token", exchange(t, ctx, browsers[1], origins[1], http.MethodGet, "/calendar", nil, false).csrf(t))
	exchange(t, ctx, browsers[1], origins[1], http.MethodPost, "/calendar/events", form, false).status(t, 302)
	item, e := model.Query[models.CalendarEvent]().First(two.Context(ctx))
	checked(t, "read HTTP event through independent pool", e)
	if item.CreatedByAccountID == nil || *item.CreatedByAccountID != member.ID || item.CreatedByPersonID != nil {
		t.Fatal("HTTP account and attribution were conflated")
	}
	count, e := model.Query[models.CalendarEvent]().Count(two.Context(ctx))
	checked(t, "count replayed calendar intent", e)
	if count != 1 {
		t.Fatal("HTTP replay duplicated event")
	}
	path := "/calendar/events/" + strconv.FormatInt(item.ID, 10)
	edits := make([]url.Values, 2)
	for i, b := range browsers {
		exchange(t, ctx, b, origins[i], http.MethodGet, "/calendar?date=2026-12-02", nil, false).contains(t, item.Title)
		edits[i] = calendarHTTPControls(t, exchange(t, ctx, b, origins[i], http.MethodGet, path+"/edit?mode=day&date=2026-12-02", nil, false))
		if edits[i].Get("_method") != "PATCH" {
			t.Fatal("HTTP edit omitted PATCH spoofing")
		}
		edits[i].Set("title", fmt.Sprintf("Concurrent HTTP draft %d", i))
	}
	results := make([]response, 2)
	errors := calendarPair(t, ctx, func() error {
		var e error
		results[0], e = calendarHTTPConcurrentPost(ctx, browsers[0], origins[0], path, edits[0])
		return e
	}, func() error {
		var e error
		results[1], e = calendarHTTPConcurrentPost(ctx, browsers[1], origins[1], path, edits[1])
		return e
	})
	for _, e := range errors {
		checked(t, "submit concurrent calendar HTTP edit", e)
	}
	winner, loser := -1, -1
	for i, r := range results {
		switch r.code {
		case 302:
			winner = i
		case 409:
			loser = i
		default:
			t.Fatalf("calendar HTTP edit returned %d", r.code)
		}
	}
	if winner < 0 || loser < 0 {
		t.Fatal("concurrent HTTP edits did not yield one save and one conflict")
	}
	saved, e := model.Find[models.CalendarEvent](two.Context(ctx), item.ID)
	checked(t, "read winning HTTP edit", e)
	if saved.Version != 2 || saved.Title != edits[winner].Get("title") {
		t.Fatal("winning HTTP draft did not persist")
	}
	stale := exchange(t, ctx, browsers[loser], origins[loser], http.MethodPost, path, edits[loser], true)
	stale.status(t, 409)
	stale.contains(t, "Your changes haven’t been saved.", edits[loser].Get("title"))
	// Household revision is captured by real forms as well as the event version.
	staleTZ := calendarHTTPControls(t, exchange(t, ctx, browsers[loser], origins[loser], http.MethodGet, path+"/edit", nil, false))
	_, e = households.Update(auth.WithUser(two.Context(ctx), &owner), households.UpdateInput{Name: "Calendar HTTP fixture", Timezone: "America/New_York", Version: 1})
	checked(t, "change HTTP fixture household timezone", e)
	exchange(t, ctx, browsers[loser], origins[loser], http.MethodPost, path, staleTZ, false).status(t, 409)
	remove := calendarHTTPControls(t, exchange(t, ctx, browsers[winner], origins[winner], http.MethodGet, path+"/remove", nil, false))
	exchange(t, ctx, browsers[winner], origins[winner], http.MethodPost, path+"/remove", remove, false).status(t, 302)
	exchange(t, ctx, browsers[loser], origins[loser], http.MethodGet, path, nil, false).status(t, 404)
	removed, e := model.Find[models.CalendarEvent](one.Context(ctx), item.ID)
	checked(t, "read retained removed event", e)
	if removed.DeletedAt == nil || removed.Version != 3 || removed.EntryKey != form.Get("key") {
		t.Fatal("HTTP removal lost stable identity or row version")
	}
	activities, e := model.Query[models.EntryActivity]().WhereEq("entry_key", item.EntryKey).Count(two.Context(ctx))
	checked(t, "count committed HTTP calendar activities", e)
	if activities != 3 {
		t.Fatal("rejected/replayed HTTP requests appended activities")
	}
	jobs, e := db.Table("jobs").Count(two.Context(ctx))
	checked(t, "read isolated calendar HTTP jobs", e)
	if jobs != 0 {
		t.Fatal("calendar HTTP reads or writes queued provider work")
	}
}
