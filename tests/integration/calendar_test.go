//go:build integration

package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/bootstrap"
	"app/calendar"
	"app/households"
	"app/models"
	"app/sports"
	"app/weather"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func calendarApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, context.Context, context.Context) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	admin, e := accounts.CreateAdministrator(one.Context(ctx), "Calendar administrator", "calendar-admin@example.invalid", householdPassword(t))
	checked(t, "create calendar administrator", e)
	first, second := auth.WithUser(one.Context(ctx), &admin), auth.WithUser(two.Context(ctx), &admin)
	_, e = households.Setup(first, households.SetupInput{Name: "Calendar scratch home", Timezone: "UTC"})
	checked(t, "configure calendar scratch household", e)
	return one, two, first, second
}
func integrationCalendarInput() calendar.Input {
	return calendar.Input{Key: calendar.NewKey(), Title: "Public fictional appointment", Date: "2026-12-02", Start: "10:00", RepeatEvery: 1, HouseholdVersion: 1}
}
func calendarPair(t *testing.T, ctx context.Context, first, second func() error) []error {
	t.Helper()
	type result struct {
		index int
		err   error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	for i, f := range []func() error{first, second} {
		go func() { <-start; done <- result{i, f()} }()
	}
	close(start)
	out := make([]error, 2)
	for range 2 {
		select {
		case v := <-done:
			out[v.index] = v.err
		case <-ctx.Done():
			t.Fatal("calendar operations did not finish before deadline")
		}
	}
	return out
}

func TestCalendarPostgresCreateReplayAcrossIndependentPools(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, two, a, b := calendarApplications(t, ctx)
	in := integrationCalendarInput()
	var results [2]models.CalendarEvent
	outcomes := calendarPair(t, ctx, func() error { var e error; results[0], e = calendar.Create(a, in, calendar.Actor{}); return e }, func() error { var e error; results[1], e = calendar.Create(b, in, calendar.Actor{}); return e })
	for _, e := range outcomes {
		checked(t, "same-intent concurrent calendar create", e)
	}
	if results[0].ID != results[1].ID || results[0].EntryKey != in.Key || results[1].Version != 1 {
		t.Fatal("concurrent replay duplicated identity")
	}
	householdCount(t, one.Context(ctx), "calendar_events", 1)
	householdCount(t, two.Context(ctx), "entry_activities", 1)
	changed := in
	changed.Title = "Different payload under existing key"
	_, e := calendar.Create(b, changed, calendar.Actor{})
	if !reflect.DeepEqual(results[0], results[1]) || !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("replay read inconsistent persisted event or changed payload did not conflict")
	}
}

func TestCalendarPostgresCompetingEditsAndRemovalHaveOneWinner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, _, a, b := calendarApplications(t, ctx)
	in := integrationCalendarInput()
	event, e := calendar.Create(a, in, calendar.Actor{})
	checked(t, "create competing calendar event", e)
	in.Version = 1
	drafts := []calendar.Input{in, in}
	drafts[0].Title = "First draft"
	drafts[1].Title = "Second draft"
	winner := conflictingEdits(t, ctx, calendar.ErrConflict, func() error { _, e := calendar.Update(a, event.ID, drafts[0], calendar.Actor{}); return e }, func() error { _, e := calendar.Update(b, event.ID, drafts[1], calendar.Actor{}); return e })
	saved, e := calendar.Find(b, event.ID)
	checked(t, "read calendar edit winner", e)
	if saved.Title != drafts[winner].Title || saved.Version != 2 {
		t.Fatal("event edits combined or lost winner")
	}
	update := in
	update.Version = 2
	update.Title = "Edit competing with removal"
	winner = conflictingEdits(t, ctx, calendar.ErrConflict, func() error { _, e := calendar.Update(a, event.ID, update, calendar.Actor{}); return e }, func() error { return calendar.Remove(b, event.ID, 2, 1, calendar.Actor{}) })
	stored, e := model.Find[models.CalendarEvent](one.Context(ctx), event.ID)
	checked(t, "read edit/removal winner", e)
	if stored.Version != 3 || stored.EntryKey != in.Key || winner == 0 && (stored.DeletedAt != nil || stored.Title != update.Title) || winner == 1 && stored.DeletedAt == nil {
		t.Fatal("edit/removal partially committed")
	}
	householdCount(t, one.Context(ctx), "entry_activities", 3)
}

func TestCalendarPostgresTimezoneChangeSerializesAgainstEventWrite(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	_, two, a, b := calendarApplications(t, ctx)
	in := integrationCalendarInput()
	event, e := calendar.Create(a, in, calendar.Actor{})
	checked(t, "create event before timezone race", e)
	in.Version = 1
	in.Title = "Calendar edit before timezone change"
	results := calendarPair(t, ctx, func() error { _, e := calendar.Update(a, event.ID, in, calendar.Actor{}); return e }, func() error {
		_, e := households.Update(b, households.UpdateInput{Name: "Calendar scratch home", Timezone: "America/New_York", Version: 1})
		return e
	})
	checked(t, "concurrent timezone update", results[1])
	if results[0] != nil && !errors.Is(results[0], calendar.ErrConflict) {
		t.Fatalf("calendar timezone race returned unexpected %T", results[0])
	}
	house, e := households.Current(two.Context(ctx))
	checked(t, "read timezone winner", e)
	if house.Version != 2 || house.Timezone != "America/New_York" {
		t.Fatal("timezone update did not persist")
	}
	stored, e := calendar.Find(b, event.ID)
	checked(t, "read event after timezone race", e)
	if results[0] == nil && (stored.Title != in.Title || stored.Version != 2) || results[0] != nil && (stored.Title == in.Title || stored.Version != 1) {
		t.Fatal("failed timezone race partially changed event")
	}
	in.Version = stored.Version
	if _, e = calendar.Update(a, event.ID, in, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("stale household context overwrote event after race")
	}
	if e = calendar.Remove(b, event.ID, stored.Version, 1, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("stale timezone removal succeeded")
	}
	board, e := calendar.Read(b, "day", in.Date)
	checked(t, "read local calendar after timezone change", e)
	if board.Timezone != "America/New_York" || len(board.Days[0].Events) != 1 || board.Days[0].Events[0].StartAt.Format("15:04") != "10:00" {
		t.Fatal("timezone migration changed event wall time")
	}
}

func TestCalendarPostgresForwardMigrationPreservesM3ProvidersAndAuthority(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	prior := []db.Migration{}
	for _, m := range options.Migrations {
		if strings.Contains(m.Name, "create_calendar") {
			break
		}
		prior = append(prior, m)
	}
	options.Migrations = prior
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, e := laravel.New(options)
	checked(t, "build M3 migration fixture", e)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close M3 calendar fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	admin, e := accounts.CreateAdministrator(old.Context(ctx), "Retained calendar admin", "calendar-migration@example.invalid", householdPassword(t))
	checked(t, "create retained M3 account", e)
	actor := auth.WithUser(old.Context(ctx), &admin)
	_, e = households.Setup(actor, households.SetupInput{Name: "Retained M3 home", Timezone: "America/New_York"})
	checked(t, "set up retained M3 home", e)
	w := weather.NewService(&integrationWeatherProvider{}, &integrationWeatherProvider{}, &integrationWeatherProvider{})
	_, e = w.Configure(actor, 4930956, 0)
	checked(t, "configure retained M3 weather", e)
	checked(t, "refresh fake retained weather", w.Refresh(old.Context(ctx)))
	sp := sports.NewService(&integrationSportsProvider{})
	_, e = sp.Configure(actor, 0, []string{"nhl"}, nil)
	checked(t, "configure retained M3 sports", e)
	checked(t, "refresh fake retained sports", sp.Refresh(old.Context(ctx)))
	beforeUser, e := model.Find[models.User](old.Context(ctx), admin.ID)
	checked(t, "read M3 account", e)
	beforeWeather := integrationWeatherFeed(t, old.Context(ctx), weather.ForecastFeed)
	beforeSettings, e := sports.CurrentSettings(old.Context(ctx))
	checked(t, "read retained sports following", e)
	beforeFeeds, e := model.Query[models.SportsFeed]().Get(old.Context(ctx))
	checked(t, "read retained sports snapshots", e)
	closed := old
	old = nil
	checked(t, "close M3 before calendar upgrade", closed.Close())
	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	afterUser, e := model.Find[models.User](upgraded.Context(ctx), admin.ID)
	checked(t, "read upgraded account", e)
	afterWeather := integrationWeatherFeed(t, upgraded.Context(ctx), weather.ForecastFeed)
	afterSettings, e := sports.CurrentSettings(upgraded.Context(ctx))
	checked(t, "read upgraded sports following", e)
	afterFeeds, e := model.Query[models.SportsFeed]().Get(upgraded.Context(ctx))
	checked(t, "read upgraded sports snapshots", e)
	if !reflect.DeepEqual(beforeUser, afterUser) || !reflect.DeepEqual(beforeWeather, afterWeather) || !reflect.DeepEqual(beforeSettings, afterSettings) || !reflect.DeepEqual(beforeFeeds, afterFeeds) {
		t.Fatal("calendar migration changed prior authority/provider snapshots")
	}
	householdCount(t, upgraded.Context(ctx), "calendar_events", 0)
	householdCount(t, upgraded.Context(ctx), "entry_activities", 0)
	in := integrationCalendarInput()
	_, e = calendar.Create(auth.WithUser(upgraded.Context(ctx), &afterUser), in, calendar.Actor{})
	checked(t, "write first calendar event after forward migration", e)
}
