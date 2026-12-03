package feature_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"app/calendar"
	"app/devices"
	"app/households"
	"app/models"
	"app/people"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func calendarDomainFixture(t *testing.T) (*laraveltest.Client, models.User, models.User) {
	t.Helper()
	c, a, m := preferencesHTTPFixture(t)
	c.TravelTo(time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC))
	return c, a, m
}
func calendarInput() calendar.Input {
	return calendar.Input{Key: calendar.NewKey(), Title: "Fictional appointment", Date: "2026-12-02", Start: "10:00", Location: "Community room", RepeatEvery: 1, HouseholdVersion: 1}
}
func calendarMustCreate(t *testing.T, ctx context.Context, in calendar.Input, actor calendar.Actor) models.CalendarEvent {
	t.Helper()
	v, e := calendar.Create(ctx, in, actor)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func calendarActivities(t *testing.T, ctx context.Context, key string) []models.EntryActivity {
	t.Helper()
	rows, e := model.Query[models.EntryActivity]().WhereEq("entry_key", key).OrderBy("id").Get(ctx)
	if e != nil {
		t.Fatal(e)
	}
	return rows
}

func TestCalendarDomainAccountAuthorityPrecedesInputAndDeviceAttribution(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	bad := calendar.Input{Title: "", PersonID: -1, HouseholdVersion: -1}
	device := models.Device{ID: 99, HouseholdID: 1, State: "approved", AllowAttribution: true, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	anonymous := auth.WithUser(c.Context(), (*models.User)(nil))
	for _, ctx := range []context.Context{anonymous, devices.WithCurrent(anonymous, &device)} {
		_, e := calendar.Create(ctx, bad, calendar.Actor{PersonID: 1, Version: 1})
		if !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatalf("unauthenticated create must fail before validation: %T", e)
		}
		_, e = calendar.Update(ctx, 999, bad, calendar.Actor{})
		if !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatalf("unauthenticated update: %T", e)
		}
		if e = calendar.Remove(ctx, 999, -1, -1, calendar.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatalf("unauthenticated remove: %T", e)
		}
	}
	if _, e := calendar.Read(anonymous, "day", "2026-12-02"); e == nil {
		t.Fatal("unapproved anonymous reader accepted")
	}
	in := calendarInput()
	event := calendarMustCreate(t, c.ActingAs(&member).Context(), in, calendar.Actor{})
	board, e := calendar.Read(devices.WithCurrent(anonymous, &device), "day", in.Date)
	if e != nil || len(board.Days) != 1 || len(board.Days[0].Events) != 1 || board.Days[0].Events[0].Event.ID != event.ID {
		t.Fatal("approved display did not retain read-only access", e)
	}
	if event.CreatedByAccountID == nil || *event.CreatedByAccountID != member.ID || event.CreatedByPersonID != nil || event.CreatedByName != "Household" {
		t.Fatal("member authority and neutral attribution were conflated")
	}
	if _, e = calendar.Find(c.ActingAs(&admin).Context(), event.ID); e != nil {
		t.Fatal(e)
	}
	c.AssertDatabaseCount("calendar_events", 1)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestCalendarDomainCreateReplayIsStableAndDoesNotResurrectSeries(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&member).Context()
	in := calendarInput()
	first := calendarMustCreate(t, ctx, in, calendar.Actor{})
	if first.OriginalCreatedAt == nil || !first.OriginalCreatedAt.Equal(time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC)) {
		t.Fatal("new event omitted its actual original creation time")
	}
	repeat := calendarMustCreate(t, ctx, in, calendar.Actor{})
	if repeat.ID != first.ID || repeat.EntryKey != in.Key || repeat.Version != 1 {
		t.Fatal("same create intent duplicated event identity")
	}
	other := in
	other.Title = "Different request under same key"
	if _, e := calendar.Create(ctx, other, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatalf("reused key with changed payload must conflict: %T", e)
	}
	if _, e := calendar.Create(c.ActingAs(&admin).Context(), in, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("another account claimed an existing create intent")
	}
	edited := in
	edited.Key = calendar.NewKey()
	edited.Version = 1
	edited.Title = "Updated appointment"
	saved, e := calendar.Update(ctx, first.ID, edited, calendar.Actor{})
	if e != nil || saved.EntryKey != in.Key || saved.Version != 2 {
		t.Fatal("update changed stable key or lost saved revision", e)
	}
	if saved.OriginalCreatedAt == nil || !saved.OriginalCreatedAt.Equal(*first.OriginalCreatedAt) || !saved.CreatedAt.Equal(first.CreatedAt) {
		t.Fatal("update rewrote original/internal creation metadata")
	}
	if e = calendar.Remove(ctx, saved.ID, saved.Version, 1, calendar.Actor{}); e != nil {
		t.Fatal(e)
	}
	replay := calendarMustCreate(t, ctx, in, calendar.Actor{})
	if replay.DeletedAt == nil || replay.ID != first.ID || replay.Version != 3 {
		t.Fatal("replayed create resurrected a removed event")
	}
	if _, e = calendar.Find(ctx, first.ID); !db.IsNotFound(e) {
		t.Fatal("removed series remained discoverable")
	}
	activities := calendarActivities(t, ctx, in.Key)
	if len(activities) != 3 || activities[0].Action != "added" || activities[1].Action != "updated" || activities[2].Action != "removed" {
		t.Fatal("replay duplicated or erased lifecycle history")
	}
	c.AssertDatabaseCount("calendar_events", 1)
}

func TestCalendarDomainCASAndHouseholdRevisionRetainSavedEvent(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&member).Context()
	in := calendarInput()
	event := calendarMustCreate(t, ctx, in, calendar.Actor{})
	in.Version = 1
	in.Title = "First saved edit"
	saved, e := calendar.Update(ctx, event.ID, in, calendar.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	in.Title = "Stale draft"
	if _, e = calendar.Update(ctx, event.ID, in, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("stale event edit accepted")
	}
	if e = calendar.Remove(ctx, event.ID, 1, 1, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("stale deletion accepted")
	}
	_, e = households.Update(c.ActingAs(&admin).Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	in.Version = saved.Version
	if _, e = calendar.Update(ctx, event.ID, in, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("pre-timezone form overwrote newer household context")
	}
	if e = calendar.Remove(ctx, event.ID, saved.Version, 1, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("pre-timezone removal accepted")
	}
	newInput := calendarInput()
	if _, e = calendar.Create(ctx, newInput, calendar.Actor{}); !errors.Is(e, calendar.ErrConflict) {
		t.Fatal("stale household create accepted")
	}
	after, e := calendar.Find(ctx, event.ID)
	if e != nil || after.Title != saved.Title || after.Version != saved.Version || !after.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatal("failed mutation changed saved event", e)
	}
	if len(calendarActivities(t, ctx, event.EntryKey)) != 2 {
		t.Fatal("failed edits created activity")
	}
}

func TestCalendarDomainAttributionIsDistinctAndActorChangesRollback(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	adminCtx := c.ActingAs(&admin).Context()
	ctx := c.ActingAs(&member).Context()
	creator, e := model.Query[models.Person]().First(ctx)
	if e != nil {
		t.Fatal(e)
	}
	assignee, e := people.Create(adminCtx, "Taylor")
	if e != nil {
		t.Fatal(e)
	}
	in := calendarInput()
	in.PersonID = assignee.ID
	actor := calendar.Actor{PersonID: creator.ID, Version: creator.Version}
	event := calendarMustCreate(t, ctx, in, actor)
	if event.PersonID == nil || *event.PersonID != assignee.ID || event.CreatedByPersonID == nil || *event.CreatedByPersonID != creator.ID || event.CreatedByName != creator.Name || event.PersonName != assignee.Name || event.CreatedByAccountID == nil || *event.CreatedByAccountID != member.ID {
		t.Fatal("creator/assignee/account identity mixed")
	}
	renamed, e := people.Update(adminCtx, creator.ID, creator.Version, "Alex renamed")
	if e != nil {
		t.Fatal(e)
	}
	in.Version = 1
	in.Title = "Should not save"
	if _, e = calendar.Update(ctx, event.ID, in, actor); !errors.Is(e, calendar.ErrActorChanged) {
		t.Fatal("stale renamed actor accepted")
	}
	in.Title = "Saved with current attribution"
	saved, e := calendar.Update(ctx, event.ID, in, calendar.Actor{PersonID: renamed.ID, Version: renamed.Version})
	if e != nil {
		t.Fatal(e)
	}
	if saved.CreatedByName != creator.Name || saved.CreatedByPersonID == nil || *saved.CreatedByPersonID != creator.ID {
		t.Fatal("edit rewrote original creator snapshot")
	}
	if e = people.Archive(adminCtx, renamed.ID, renamed.Version); e != nil {
		t.Fatal(e)
	}
	in.Version = saved.Version
	if _, e = calendar.Update(ctx, event.ID, in, calendar.Actor{PersonID: renamed.ID, Version: renamed.Version}); !errors.Is(e, calendar.ErrActorChanged) {
		t.Fatal("archived actor accepted")
	}
	if len(calendarActivities(t, ctx, event.EntryKey)) != 2 {
		t.Fatal("invalid actor partially wrote activity")
	}
}

func TestCalendarDomainArchivedAssignmentCanStayButCannotReceiveNewEvents(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	a := c.ActingAs(&admin).Context()
	ctx := c.ActingAs(&member).Context()
	person, e := people.Create(a, "Calendar person")
	if e != nil {
		t.Fatal(e)
	}
	in := calendarInput()
	in.PersonID = person.ID
	event := calendarMustCreate(t, ctx, in, calendar.Actor{})
	person, e = people.Update(a, person.ID, person.Version, "Renamed calendar person")
	if e != nil {
		t.Fatal(e)
	}
	if e = people.Archive(a, person.ID, person.Version); e != nil {
		t.Fatal(e)
	}
	in.Version = 1
	in.Title = "Retained assignment"
	saved, e := calendar.Update(ctx, event.ID, in, calendar.Actor{})
	if e != nil || saved.PersonID == nil || *saved.PersonID != person.ID {
		t.Fatal("editing unrelated field lost archived assignee", e)
	}
	board, e := calendar.Read(ctx, "day", in.Date)
	if e != nil || board.Days[0].Events[0].Person != "Renamed calendar person" {
		t.Fatal("calendar lost archived name/identity", e)
	}
	fresh := calendarInput()
	fresh.PersonID = person.ID
	_, e = calendar.Create(ctx, fresh, calendar.Actor{})
	var invalid *web.InputError
	if !errors.As(e, &invalid) {
		t.Fatalf("new archived assignment must be validation error: %T", e)
	}
	in.Version = saved.Version
	in.PersonID = 0
	saved, e = calendar.Update(ctx, event.ID, in, calendar.Actor{})
	if e != nil || saved.PersonID != nil || saved.PersonName != "Household" {
		t.Fatal("explicit neutral assignment failed", e)
	}
}

func TestCalendarDomainViewsPreserveRecurrenceLocalDatesAndDefaultDuration(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	a := c.ActingAs(&admin).Context()
	ctx := c.ActingAs(&member).Context()
	_, e := households.Update(a, households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	add := func(title, date, start, end, repeat string) {
		in := calendarInput()
		in.Title, in.Date, in.Start, in.End, in.Repeat, in.HouseholdVersion = title, date, start, end, repeat, 2
		calendarMustCreate(t, ctx, in, calendar.Actor{})
	}
	add("Daily gap series", "2026-03-07", "02:30", "", "daily")
	add("Wall-duration series", "2026-03-07", "01:30", "", "daily")
	add("All day", "2026-03-08", "", "", "")
	add("Month-end series", "2026-01-31", "09:00", "09:30", "monthly")
	board, e := calendar.Read(ctx, "3day", "2026-03-07")
	if e != nil || len(board.Days) != 3 {
		t.Fatal(e)
	}
	if len(board.Days[0].Events) != 2 || len(board.Days[1].Events) != 2 || len(board.Days[2].Events) != 2 {
		t.Fatal("DST gap occurrence disappeared from wrong date")
	}
	gapDay := board.Days[1].Events
	for _, o := range gapDay {
		if o.Event.Title == "Daily gap series" {
			t.Fatal("nonexistent local occurrence silently shifted")
		}
		if o.Event.Title == "Wall-duration series" && (o.StartAt.Format("15:04") != "01:30" || o.EndAt.Format("15:04") != "03:00" || o.Event.EndTime != "") {
			t.Fatal("default duration lost wall semantics or rewrote stored end")
		}
	}
	board, e = calendar.Read(ctx, "day", "2026-02-28")
	if e != nil || len(board.Days[0].Events) != 1 || board.Days[0].Events[0].Event.Title != "Month-end series" {
		t.Fatal("month-end clamp changed", e)
	}
	board, e = calendar.Read(ctx, "week", "2026-12-02")
	if e != nil || len(board.Days) != 7 || board.Days[0].Date != "2026-12-02" || board.Days[6].Date != "2026-12-08" {
		t.Fatal("rolling week changed", e)
	}
	board, e = calendar.Read(ctx, "month", "2026-12-15")
	if e != nil || len(board.Days) != 42 || board.Days[0].Date != "2026-11-30" || board.Days[41].Date != "2027-01-10" {
		t.Fatal("Monday-first six-week month changed", e)
	}
	if _, e = calendar.Read(ctx, "bad", "2026-12-02"); e == nil {
		t.Fatal("invalid mode accepted")
	}
	if _, e = calendar.Read(ctx, "day", "2026-02-30"); e == nil {
		t.Fatal("invalid date accepted")
	}
}

func TestCalendarDomainValidationAndSoftRemovalDoNotChangeHistoricalActivity(t *testing.T) {
	c, _, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&member).Context()
	for _, mutate := range []func(*calendar.Input){func(in *calendar.Input) { in.Title = " " }, func(in *calendar.Input) { in.Title = strings.Repeat("界", 121) }, func(in *calendar.Input) { in.Location = strings.Repeat("x", 161) }, func(in *calendar.Input) { in.Date = "2026-02-30" }, func(in *calendar.Input) { in.Start = ""; in.End = "10:00" }, func(in *calendar.Input) { in.End = "09:59" }, func(in *calendar.Input) { in.Repeat = "custom"; in.RepeatDays = 0 }, func(in *calendar.Input) { in.Repeat = "daily"; in.RepeatEvery = 100 }} {
		in := calendarInput()
		mutate(&in)
		if _, e := calendar.Create(ctx, in, calendar.Actor{}); e == nil {
			t.Fatal("invalid event accepted")
		}
	}
	c.AssertDatabaseCount("calendar_events", 0)
	c.AssertDatabaseCount("entry_activities", 0)
	in := calendarInput()
	in.Repeat = "daily"
	in.RepeatUntil = "2026-12-05"
	event := calendarMustCreate(t, ctx, in, calendar.Actor{})
	if e := calendar.Remove(ctx, event.ID, 1, 1, calendar.Actor{}); e != nil {
		t.Fatal(e)
	}
	for _, date := range []string{"2026-12-02", "2026-12-05"} {
		b, e := calendar.Read(ctx, "day", date)
		if e != nil || len(b.Days[0].Events) != 0 {
			t.Fatal("removed series still expanded", e)
		}
	}
	row, e := model.Find[models.CalendarEvent](ctx, event.ID)
	if e != nil || row.DeletedAt == nil || row.EntryKey != in.Key {
		t.Fatal("soft removal lost stable series", e)
	}
	acts := calendarActivities(t, ctx, in.Key)
	if len(acts) != 2 || acts[0].Title != in.Title || acts[0].EntryVersion != 1 || acts[1].EntryVersion != 2 {
		t.Fatal("soft removal rewrote prior attribution/activity")
	}
}

func TestCalendarDomainUnknownImportedAttributionStaysUnknownAfterEditAndRemoval(t *testing.T) {
	c, _, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&member).Context()
	legacy := models.CalendarEvent{HouseholdID: 1, Version: 1, EntryKey: calendar.NewKey(), CreateFingerprint: strings.Repeat("a", 64), Title: "Imported event with unknown creator", Date: "2026-12-02", StartTime: "11:00", RepeatEvery: 1, PersonName: "Household"}
	if e := model.Create(ctx, &legacy); e != nil {
		t.Fatal(e)
	}
	other := models.EntryActivity{EntryKey: calendar.NewKey(), Kind: "chore", Action: "completed", Title: "Retained unrelated historical task", EntryVersion: 1}
	if e := model.Create(ctx, &other); e != nil {
		t.Fatal(e)
	}
	in := calendarInput()
	in.Title = "Edited imported event"
	in.Start = "11:00"
	in.Version = 1
	saved, e := calendar.Update(ctx, legacy.ID, in, calendar.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if saved.CreatedByAccountID != nil || saved.CreatedByPersonID != nil || saved.CreatedByName != "" || saved.OriginalCreatedAt != nil {
		t.Fatal("editing fabricated unknown creator or original timestamp")
	}
	if e = calendar.Remove(ctx, saved.ID, saved.Version, 1, calendar.Actor{}); e != nil {
		t.Fatal(e)
	}
	retained, e := model.Find[models.EntryActivity](ctx, other.ID)
	if e != nil || retained.PersonID != nil || retained.AccountID != nil || retained.OccurredAt != nil || retained.Title != other.Title {
		t.Fatal("calendar removal altered unrelated historical attribution", e)
	}
	activities := calendarActivities(t, ctx, legacy.EntryKey)
	if len(activities) != 2 || activities[0].AccountID == nil || *activities[0].AccountID != member.ID || activities[0].OccurredAt == nil {
		t.Fatal("new edits failed to record their known actor/time separately")
	}
}
