//go:build integration

package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strconv"
	"testing"
	"time"

	"app/accounts"
	"app/bootstrap"
	"app/calendar"
	"app/households"
	"app/models"
	"app/shopping"
	"app/sports"
	"app/weather"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func integrationShoppingInput() shopping.Input {
	return shopping.Input{Key: shopping.NewKey(), Title: "Public fictional grocery", Quantity: "two packages", HouseholdVersion: 1}
}
func integrationShoppingCreate(t *testing.T, ctx context.Context, in shopping.Input) models.ShoppingItem {
	t.Helper()
	item, e := shopping.Create(ctx, in, shopping.Actor{})
	checked(t, "create scratch shopping item", e)
	return item
}
func integrationShoppingStore(t *testing.T, ctx context.Context, name string) models.ShoppingStore {
	t.Helper()
	store, e := shopping.StoreCreate(ctx, shopping.StoreInput{Key: shopping.NewKey(), Name: name, HouseholdVersion: 1})
	checked(t, "create scratch shopping store", e)
	return store
}

func shoppingOneConflict(t *testing.T, outcomes []error) {
	t.Helper()
	success, conflict := 0, 0
	for _, err := range outcomes {
		if err == nil {
			success++
		} else if errors.Is(err, shopping.ErrConflict) {
			conflict++
		} else {
			checked(t, "shopping CAS race", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal("shopping CAS race must have one winner and one conflict")
	}
}

func TestShoppingPostgresConcurrentCreatePickupAndClearEdit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	_, two, first, second := calendarApplications(t, ctx)
	in := integrationShoppingInput()
	created := make([]models.ShoppingItem, 2)
	outcomes := calendarPair(t, ctx, func() error { var e error; created[0], e = shopping.Create(first, in, shopping.Actor{}); return e }, func() error { var e error; created[1], e = shopping.Create(second, in, shopping.Actor{}); return e })
	for _, e := range outcomes {
		checked(t, "concurrent shopping intent replay", e)
	}
	if created[0].ID != created[1].ID {
		t.Fatal("concurrent create duplicated stable intent")
	}
	item := created[0]
	picked := make([]models.ShoppingItem, 2)
	outcomes = calendarPair(t, ctx, func() error {
		var e error
		picked[0], e = shopping.SetPicked(first, item.ID, 1, 1, true, shopping.Actor{})
		return e
	}, func() error {
		var e error
		picked[1], e = shopping.SetPicked(second, item.ID, 1, 1, true, shopping.Actor{})
		return e
	})
	for _, e := range outcomes {
		checked(t, "concurrent desired pickup replay", e)
	}
	if picked[0].Version != 2 || !reflect.DeepEqual(picked[0], picked[1]) {
		t.Fatal("pickup replay rewrote first receipt")
	}
	board, e := shopping.Read(first, "all")
	checked(t, "read captured scratch shopping list", e)
	edit := in
	edit.Version = 2
	edit.Title = "Concurrent edited grocery"
	outcomes = calendarPair(t, ctx, func() error {
		_, e := shopping.ClearPicked(first, "all", 1, board.Captured, shopping.Actor{})
		return e
	}, func() error { _, e := shopping.Update(second, item.ID, edit, shopping.Actor{}); return e })
	shoppingOneConflict(t, outcomes)
	saved, e := model.Find[models.ShoppingItem](two.Context(ctx), item.ID)
	checked(t, "read clear/edit winner", e)
	if saved.Version != 3 {
		t.Fatal("clear/edit race committed more than one mutation")
	}
	activities, e := model.Query[models.EntryActivity]().WhereEq("entry_key", item.EntryKey).Count(two.Context(ctx))
	checked(t, "read shopping race activity count", e)
	if activities != 3 {
		t.Fatal("replayed/conflicted shopping operations appended activity")
	}
	householdCount(t, two.Context(ctx), "chore_credits", 0)
}

func TestShoppingPostgresCompetingEditRemoveAndHouseholdRevision(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	_, two, first, second := calendarApplications(t, ctx)
	in := integrationShoppingInput()
	item := integrationShoppingCreate(t, first, in)
	in.Version = 1
	in.Title = "Concurrent saved title"
	outcomes := calendarPair(t, ctx, func() error { _, e := shopping.Update(first, item.ID, in, shopping.Actor{}); return e }, func() error { return shopping.Remove(second, item.ID, 1, 1, shopping.Actor{}) })
	shoppingOneConflict(t, outcomes)
	item = integrationShoppingCreate(t, first, integrationShoppingInput())
	in = integrationShoppingInput()
	in.Version = 1
	in.Title = "Timezone race edit"
	outcomes = calendarPair(t, ctx, func() error { _, e := shopping.Update(first, item.ID, in, shopping.Actor{}); return e }, func() error {
		_, e := households.Update(second, households.UpdateInput{Name: "Calendar scratch home", Timezone: "America/New_York", Version: 1})
		return e
	})
	checked(t, "household revision race", outcomes[1])
	if outcomes[0] != nil && !errors.Is(outcomes[0], shopping.ErrConflict) {
		checked(t, "shopping household race", outcomes[0])
	}
	saved, e := model.Find[models.ShoppingItem](two.Context(ctx), item.ID)
	checked(t, "read household race item", e)
	if _, e = shopping.SetPicked(first, item.ID, saved.Version, 1, true, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household context picked item")
	}
	if _, e = shopping.ClearPicked(first, "all", 1, nil, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household context cleared list")
	}
}

func TestShoppingPostgresStoreIdentityArchiveAndAssignmentRaces(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	_, two, first, second := calendarApplications(t, ctx)
	candidates := []shopping.StoreInput{{Key: shopping.NewKey(), Name: "Market", HouseholdVersion: 1}, {Key: shopping.NewKey(), Name: "mArKeT", HouseholdVersion: 1}}
	outcomes := calendarPair(t, ctx, func() error { _, e := shopping.StoreCreate(first, candidates[0]); return e }, func() error { _, e := shopping.StoreCreate(second, candidates[1]); return e })
	success, invalid := 0, 0
	for _, e := range outcomes {
		if e == nil {
			success++
			continue
		}
		var input *web.InputError
		if errors.As(e, &input) {
			invalid++
		} else {
			checked(t, "concurrent case insensitive store creation", e)
		}
	}
	if success != 1 || invalid != 1 {
		t.Fatal("case insensitive store race did not retain one stable store")
	}
	store := integrationShoppingStore(t, first, "Archive fixture")
	in := integrationShoppingInput()
	in.StoreID = store.ID
	outcomes = calendarPair(t, ctx, func() error { return shopping.SetStoreArchived(first, store.ID, 1, 1, true) }, func() error { _, e := shopping.Create(second, in, shopping.Actor{}); return e })
	checked(t, "archive during shopping assignment", outcomes[0])
	if outcomes[1] != nil {
		var input *web.InputError
		if !errors.As(outcomes[1], &input) {
			checked(t, "assignment/archive serialization", outcomes[1])
		}
	}
	archived, e := model.Find[models.ShoppingStore](two.Context(ctx), store.ID)
	checked(t, "read archived shopping store", e)
	if archived.ArchivedAt == nil || archived.Version != 2 {
		t.Fatal("store archive failed")
	}
	board, e := shopping.Read(second, strconv.FormatInt(store.ID, 10))
	checked(t, "read archived store scope", e)
	if len(board.Groups) != 1 || !board.Groups[0].Archived {
		t.Fatal("archived store scope disappeared")
	}
	if e = shopping.SetStoreArchived(first, store.ID, 2, 1, false); e != nil {
		checked(t, "restore shopping store", e)
	}
	outcomes = calendarPair(t, ctx, func() error {
		_, e := shopping.StoreUpdate(first, store.ID, shopping.StoreInput{Name: "Renamed fixture", Version: 3, HouseholdVersion: 1})
		return e
	}, func() error { return shopping.SetStoreArchived(second, store.ID, 3, 1, true) })
	shoppingOneConflict(t, outcomes)
}

func TestShoppingPostgresCapturedClearRacesDoNotSweepNewItems(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	_, two, first, second := calendarApplications(t, ctx)
	item := integrationShoppingCreate(t, first, integrationShoppingInput())
	picked, e := shopping.SetPicked(first, item.ID, 1, 1, true, shopping.Actor{})
	checked(t, "pick captured shopping fixture", e)
	snapshot := []shopping.ItemVersion{{ID: item.ID, Version: picked.Version, Key: item.EntryKey}}
	later := integrationShoppingCreate(t, second, integrationShoppingInput())
	_, e = shopping.SetPicked(second, later.ID, 1, 1, true, shopping.Actor{})
	checked(t, "pick uncaptured shopping fixture", e)
	results := make([]int, 2)
	outcomes := calendarPair(t, ctx, func() error {
		var e error
		results[0], e = shopping.ClearPicked(first, "all", 1, snapshot, shopping.Actor{})
		return e
	}, func() error {
		var e error
		results[1], e = shopping.ClearPicked(second, "all", 1, snapshot, shopping.Actor{})
		return e
	})
	for _, e := range outcomes {
		checked(t, "concurrent captured clear replay", e)
	}
	if results[0]+results[1] != 1 {
		t.Fatal("concurrent clears removed snapshot more than once")
	}
	if _, e = shopping.Find(second, later.ID); e != nil {
		t.Fatal("captured clear swept newly completed item")
	}
	householdCount(t, two.Context(ctx), "shopping_items", 2)
}

func TestShoppingPostgresForwardMigrationPreservesCalendarChoresAndProviders(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	prior := []db.Migration{}
	for _, m := range options.Migrations {
		if m.Name < "2026_12_02_000007_create_shopping" {
			prior = append(prior, m)
		}
	}
	options.Migrations = prior
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, e := laravel.New(options)
	checked(t, "build pre-shopping migration fixture", e)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close pre-shopping fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	owner, e := accounts.CreateAdministrator(old.Context(ctx), "Retained tools owner", "tools-migration@example.invalid", householdPassword(t))
	checked(t, "create pre-shopping owner", e)
	actor := auth.WithUser(old.Context(ctx), &owner)
	_, e = households.Setup(actor, households.SetupInput{Name: "Retained tools home", Timezone: "America/New_York", CreateProfile: true})
	checked(t, "create pre-shopping household", e)
	event, e := calendar.Create(actor, integrationCalendarInput(), calendar.Actor{})
	checked(t, "create retained calendar series", e)
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	chore := models.Chore{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Retained chore", Routine: "morning", Date: "2026-12-02", Repeat: "daily", RepeatEvery: 1, OriginalCreatedAt: &at}
	checked(t, "create retained chore", model.Create(actor, &chore))
	completion := models.ChoreCompletion{ChoreID: chore.ID, EntryKey: chore.EntryKey, Cycle: "2026-12-02", Day: "2026-12-02", Version: 1, Done: true, CompletedAt: &at}
	checked(t, "create retained completion", model.Create(actor, &completion))
	credit := models.ChoreCredit{EntryKey: chore.EntryKey, Cycle: completion.Cycle, Day: completion.Day, Title: chore.Title, CompletedAt: &at}
	checked(t, "create retained credit", model.Create(actor, &credit))
	unknown := models.EntryActivity{EntryKey: chore.EntryKey, Kind: "chore", Action: "completed", Title: chore.Title, Cycle: completion.Cycle, EntryVersion: 1}
	checked(t, "create unknown retained history", model.Create(actor, &unknown))
	w := weather.NewService(&integrationWeatherProvider{}, &integrationWeatherProvider{}, &integrationWeatherProvider{})
	_, e = w.Configure(actor, 4930956, 0)
	checked(t, "configure retained shopping migration weather", e)
	checked(t, "refresh retained fake weather", w.Refresh(old.Context(ctx)))
	sp := sports.NewService(&integrationSportsProvider{})
	_, e = sp.Configure(actor, 0, []string{"nhl"}, nil)
	checked(t, "configure retained shopping migration sports", e)
	checked(t, "refresh retained fake sports", sp.Refresh(old.Context(ctx)))
	beforeWeather := integrationWeatherFeed(t, old.Context(ctx), weather.ForecastFeed)
	beforeSports, e := model.Query[models.SportsFeed]().Get(old.Context(ctx))
	checked(t, "read retained sports rows", e)
	closed := old
	old = nil
	checked(t, "close tools before shopping migration", closed.Close())
	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	after := upgraded.Context(ctx)
	afterEvent, e := model.Find[models.CalendarEvent](after, event.ID)
	checked(t, "read retained event after shopping upgrade", e)
	afterChore, e := model.Find[models.Chore](after, chore.ID)
	checked(t, "read retained chore after shopping upgrade", e)
	afterCompletion, e := model.Find[models.ChoreCompletion](after, completion.ID)
	checked(t, "read retained completion after shopping upgrade", e)
	afterCredit, e := model.Find[models.ChoreCredit](after, credit.ID)
	checked(t, "read retained credit after shopping upgrade", e)
	afterUnknown, e := model.Find[models.EntryActivity](after, unknown.ID)
	checked(t, "read unknown history after shopping upgrade", e)
	afterSports, e := model.Query[models.SportsFeed]().Get(after)
	checked(t, "read sports after shopping upgrade", e)
	if !reflect.DeepEqual(event, afterEvent) || !reflect.DeepEqual(chore, afterChore) || !reflect.DeepEqual(completion, afterCompletion) || !reflect.DeepEqual(credit, afterCredit) || !reflect.DeepEqual(unknown, afterUnknown) || !reflect.DeepEqual(beforeWeather, integrationWeatherFeed(t, after, weather.ForecastFeed)) || !reflect.DeepEqual(beforeSports, afterSports) {
		t.Fatal("shopping migration changed prior calendar/chore/credit/provider/history rows")
	}
	householdCount(t, after, "shopping_items", 0)
	householdCount(t, after, "shopping_stores", 0)
	integrationShoppingCreate(t, auth.WithUser(after, &owner), integrationShoppingInput())
}
