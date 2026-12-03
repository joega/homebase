package feature_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/attribution"
	"app/devices"
	"app/households"
	"app/models"
	"app/people"
	"app/shopping"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func shoppingInput() shopping.Input {
	return shopping.Input{Key: shopping.NewKey(), Title: "Fictional grocery", Quantity: "2 bags", HouseholdVersion: 1}
}
func shoppingMustCreate(t *testing.T, ctx context.Context, in shopping.Input, actor shopping.Actor) models.ShoppingItem {
	t.Helper()
	out, e := shopping.Create(ctx, in, actor)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func shoppingMustStore(t *testing.T, ctx context.Context, name string) models.ShoppingStore {
	t.Helper()
	s, e := shopping.StoreCreate(ctx, shopping.StoreInput{Key: shopping.NewKey(), Name: name, HouseholdVersion: 1})
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func shoppingMustPick(t *testing.T, ctx context.Context, item models.ShoppingItem, actor shopping.Actor) models.ShoppingItem {
	t.Helper()
	out, e := shopping.SetPicked(ctx, item.ID, item.Version, 1, true, actor)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func shoppingAssertInput(t *testing.T, e error) {
	t.Helper()
	var target *web.InputError
	if !errors.As(e, &target) {
		t.Fatalf("expected input validation error, got %T", e)
	}
}

func TestShoppingDomainAccountAndDeviceAuthorityPrecedeValidation(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	anonymous := auth.WithUser(c.Context(), (*models.User)(nil))
	device := devices.WithCurrent(anonymous, &models.Device{ID: 99, HouseholdID: 1, State: "approved", AllowAttribution: true, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)})
	for _, ctx := range []context.Context{anonymous, device} {
		if _, e := shopping.Create(ctx, shopping.Input{}, shopping.Actor{PersonID: 999}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous create validated before authority")
		}
		if _, e := shopping.Update(ctx, 999, shopping.Input{}, shopping.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous update validated before authority")
		}
		if e := shopping.Remove(ctx, 999, 0, 0, shopping.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous remove validated before authority")
		}
		if _, e := shopping.SetPicked(ctx, 999, 0, 0, true, shopping.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("device attribution granted pickup authority")
		}
		if _, e := shopping.ClearPicked(ctx, "invalid", 0, nil, shopping.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous clear validated before authority")
		}
	}
	ctx := c.ActingAs(&m).Context()
	item := shoppingMustCreate(t, ctx, shoppingInput(), shopping.Actor{})
	if _, e := shopping.Read(device, "all"); e != nil {
		t.Fatal(e)
	}
	if _, e := shopping.Find(device, item.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := shopping.Stores(device, true); e != nil {
		t.Fatal(e)
	}
	if _, e := shopping.Read(anonymous, "all"); e == nil {
		t.Fatal("unapproved reader accepted")
	}
	if _, e := shopping.StoreCreate(ctx, shopping.StoreInput{}); e == nil {
		t.Fatal("member created store")
	}
	if _, e := shopping.StoreUpdate(ctx, 999, shopping.StoreInput{}); e == nil {
		t.Fatal("member renamed store")
	}
	if e := shopping.SetStoreArchived(ctx, 999, 0, 0, true); e == nil {
		t.Fatal("member archived store")
	}
	shoppingMustStore(t, c.ActingAs(&a).Context(), "Market")
	c.AssertDatabaseCount("shopping_items", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainCreateReplayDuplicateTitlesAndImmutableCreator(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	ctx := c.ActingAs(&m).Context()
	admin := c.ActingAs(&a).Context()
	profile, e := model.Query[models.Person]().First(admin)
	if e != nil {
		t.Fatal(e)
	}
	actor := shopping.Actor{PersonID: profile.ID, Version: profile.Version}
	in := shoppingInput()
	first := shoppingMustCreate(t, ctx, in, actor)
	replay := shoppingMustCreate(t, ctx, in, actor)
	if first.ID != replay.ID || first.Version != 1 || first.OriginalCreatedAt == nil || first.CreatedByAccountID == nil || *first.CreatedByAccountID != m.ID || first.CreatedByPersonID == nil || *first.CreatedByPersonID != profile.ID || first.CreatedByName != "Alex" {
		t.Fatal("creator/replay metadata incorrect")
	}
	changed := in
	changed.Title = "Changed intent"
	if _, e = shopping.Create(ctx, changed, actor); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("changed intent claimed key")
	}
	if _, e = shopping.Create(admin, in, actor); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("other account claimed key")
	}
	duplicate := in
	duplicate.Key = shopping.NewKey()
	second := shoppingMustCreate(t, ctx, duplicate, shopping.Actor{})
	if second.ID == first.ID {
		t.Fatal("manual duplicate title was merged")
	}
	edit := in
	edit.Key = shopping.NewKey()
	edit.Version = 1
	edit.Title = "Renamed grocery"
	edit.Quantity = "one large package"
	updated, e := shopping.Update(ctx, first.ID, edit, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if updated.EntryKey != first.EntryKey || updated.CreatedByName != first.CreatedByName || !reflect.DeepEqual(updated.OriginalCreatedAt, first.OriginalCreatedAt) || !updated.CreatedAt.Equal(first.CreatedAt) {
		t.Fatal("edit rewrote immutable identity or creator")
	}
	if e = shopping.Remove(ctx, first.ID, updated.Version, 1, shopping.Actor{}); e != nil {
		t.Fatal(e)
	}
	receipt := shoppingMustCreate(t, ctx, in, actor)
	if receipt.DeletedAt == nil || receipt.ID != first.ID {
		t.Fatal("create replay resurrected removed item")
	}
	c.AssertDatabaseCount("shopping_items", 2)
	c.AssertDatabaseCount("entry_activities", 4)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainPickupIdempotenceReopenAndUnknownHistoricalMetadata(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.ActingAs(&a).Context()
	ctx := c.ActingAs(&m).Context()
	p, e := model.Query[models.Person]().First(admin)
	if e != nil {
		t.Fatal(e)
	}
	actor := shopping.Actor{PersonID: p.ID, Version: p.Version}
	item := shoppingMustCreate(t, ctx, shoppingInput(), shopping.Actor{})
	picked := shoppingMustPick(t, ctx, item, actor)
	if !picked.Done || picked.CompletedByPersonID == nil || *picked.CompletedByPersonID != p.ID || picked.CompletedByAccountID == nil || *picked.CompletedByAccountID != m.ID || picked.CompletedAt == nil || picked.CreatedByPersonID != nil {
		t.Fatal("picker and creator attribution conflated")
	}
	c.TravelTo(time.Date(2026, 12, 2, 15, 40, 0, 0, time.UTC))
	repeat, e := shopping.SetPicked(admin, item.ID, item.Version, 1, true, shopping.Actor{})
	if e != nil || !reflect.DeepEqual(repeat, picked) {
		t.Fatal("pickup replay changed first actor/time", e)
	}
	if _, e = shopping.SetPicked(ctx, item.ID, item.Version, 1, false, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("stale opposite state overwrote newer pickup")
	}
	reopened, e := shopping.SetPicked(ctx, item.ID, picked.Version, 1, false, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if reopened.Done || reopened.CompletedAt != nil || reopened.CompletedByPersonID != nil || reopened.CompletedByAccountID != nil || reopened.CompletedByName != "" {
		t.Fatal("reopen retained completion metadata")
	}
	again := shoppingMustPick(t, admin, reopened, shopping.Actor{})
	if again.CompletedByName != "Household" || again.CompletedByAccountID == nil || *again.CompletedByAccountID != a.ID || again.CompletedAt.Equal(*picked.CompletedAt) {
		t.Fatal("new pickup did not capture its actual actor/time")
	}
	old := models.ShoppingItem{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Imported unknown pickup", Done: true}
	if e = model.Create(ctx, &old); e != nil {
		t.Fatal(e)
	}
	unknown, e := shopping.SetPicked(ctx, old.ID, old.Version, 1, true, actor)
	if e != nil {
		t.Fatal(e)
	}
	if unknown.CompletedAt != nil || unknown.CompletedByAccountID != nil || unknown.CompletedByPersonID != nil || unknown.CompletedByName != "" || unknown.OriginalCreatedAt != nil {
		t.Fatal("idempotent historical pickup fabricated attribution")
	}
	c.AssertDatabaseCount("entry_activities", 4)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainScopedClearIsCapturedAtomicAndReplaySafe(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.ActingAs(&a).Context()
	ctx := c.ActingAs(&m).Context()
	store := shoppingMustStore(t, admin, "Market")
	other := shoppingMustStore(t, admin, "Warehouse")
	makeItem := func(title string, storeID int64, done bool) models.ShoppingItem {
		in := shoppingInput()
		in.Title, in.StoreID = title, storeID
		item := shoppingMustCreate(t, ctx, in, shopping.Actor{})
		if done {
			return shoppingMustPick(t, ctx, item, shopping.Actor{})
		}
		return item
	}
	first := makeItem("First captured", store.ID, true)
	second := makeItem("Second captured", store.ID, true)
	pending := makeItem("Keep pending", store.ID, false)
	outside := makeItem("Keep other store", other.ID, true)
	any := makeItem("Keep any store", 0, true)
	scope := strconv.FormatInt(store.ID, 10)
	board, e := shopping.Read(ctx, scope)
	if e != nil || board.PickedCount != 2 || board.PendingCount != 1 || len(board.Captured) != 2 {
		t.Fatal("scope snapshot incorrect", e)
	}
	later := makeItem("Picked after snapshot", store.ID, true)
	bad := append([]shopping.ItemVersion{}, board.Captured...)
	bad = append(bad, shopping.ItemVersion{ID: outside.ID, Version: outside.Version, Key: outside.EntryKey})
	if _, e = shopping.ClearPicked(ctx, scope, 1, bad, shopping.Actor{}); e == nil {
		t.Fatal("out of scope ID broadened clear")
	}
	if _, e = shopping.Find(ctx, first.ID); e != nil {
		t.Fatal("failed clear partially removed earlier row")
	}
	changed, e := shopping.SetPicked(ctx, second.ID, second.Version, 1, false, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.ClearPicked(ctx, scope, 1, board.Captured, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("clear ignored concurrently reopened row")
	}
	if _, e = shopping.Find(ctx, first.ID); e != nil {
		t.Fatal("conflicted clear was not atomic")
	}
	second = shoppingMustPick(t, ctx, changed, shopping.Actor{})
	captured := []shopping.ItemVersion{{ID: first.ID, Version: first.Version, Key: first.EntryKey}, {ID: second.ID, Version: second.Version, Key: second.EntryKey}}
	if n, e := shopping.ClearPicked(ctx, scope, 1, captured, shopping.Actor{}); e != nil || n != 2 {
		t.Fatal("captured clear failed", n, e)
	}
	if n, e := shopping.ClearPicked(ctx, scope, 1, captured, shopping.Actor{}); e != nil || n != 0 {
		t.Fatal("repeat clear was not idempotent", n, e)
	}
	for _, keep := range []models.ShoppingItem{pending, outside, any, later} {
		if _, e = shopping.Find(ctx, keep.ID); e != nil {
			t.Fatal("clear removed uncaptured/pending/other item", e)
		}
	}
	if _, e = shopping.ClearPicked(ctx, scope, 1, []shopping.ItemVersion{{ID: later.ID, Version: later.Version, Key: shopping.NewKey()}}, shopping.Actor{}); e == nil {
		t.Fatal("tampered key cleared row")
	}
	if _, e = shopping.ClearPicked(ctx, "invalid", 1, nil, shopping.Actor{}); e == nil {
		t.Fatal("invalid empty clear became all")
	}
	if _, e = shopping.ClearPicked(ctx, scope, 1, []shopping.ItemVersion{{ID: later.ID, Version: later.Version, Key: later.EntryKey}, {ID: later.ID, Version: later.Version, Key: later.EntryKey}}, shopping.Actor{}); e == nil {
		t.Fatal("duplicate snapshot accepted")
	}
	c.AssertDatabaseCount("shopping_items", 6)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainStoresStableCaseInsensitiveAndArchivedAssignmentsRetained(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.ActingAs(&a).Context()
	ctx := c.ActingAs(&m).Context()
	in := shopping.StoreInput{Key: shopping.NewKey(), Name: "  Market  ", HouseholdVersion: 1}
	store, e := shopping.StoreCreate(admin, in)
	if e != nil {
		t.Fatal(e)
	}
	replay, e := shopping.StoreCreate(admin, in)
	if e != nil || replay.ID != store.ID {
		t.Fatal("store create not replay safe", e)
	}
	if _, e = shopping.StoreCreate(admin, shopping.StoreInput{Key: shopping.NewKey(), Name: "mArKeT", HouseholdVersion: 1}); e == nil {
		t.Fatal("case duplicate store created")
	}
	if e = shopping.SetStoreArchived(admin, store.ID, 1, 1, true); e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.StoreCreate(admin, shopping.StoreInput{Key: shopping.NewKey(), Name: "MARKET", HouseholdVersion: 1}); e == nil {
		t.Fatal("archive freed store identity/name")
	}
	itemIn := shoppingInput()
	itemIn.StoreID = store.ID
	if _, e = shopping.Create(ctx, itemIn, shopping.Actor{}); e == nil {
		t.Fatal("new item assigned archived store")
	}
	if e = shopping.SetStoreArchived(admin, store.ID, 2, 1, false); e != nil {
		t.Fatal(e)
	}
	item := shoppingMustCreate(t, ctx, itemIn, shopping.Actor{})
	renamed, e := shopping.StoreUpdate(admin, store.ID, shopping.StoreInput{Name: "Corner Market", Version: 3, HouseholdVersion: 1})
	if e != nil || renamed.ID != store.ID {
		t.Fatal("store rename changed ID", e)
	}
	if _, e = shopping.StoreUpdate(admin, store.ID, shopping.StoreInput{Name: "Stale", Version: 3, HouseholdVersion: 1}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("stale store rename won")
	}
	if e = shopping.SetStoreArchived(admin, store.ID, 4, 1, true); e != nil {
		t.Fatal(e)
	}
	edit := itemIn
	edit.Version = item.Version
	edit.Quantity = "3 packages"
	saved, e := shopping.Update(ctx, item.ID, edit, shopping.Actor{})
	if e != nil || saved.StoreID == nil || *saved.StoreID != store.ID {
		t.Fatal("existing archived assignment was discarded", e)
	}
	board, e := shopping.Read(ctx, strconv.FormatInt(store.ID, 10))
	if e != nil || board.ScopeName != "Corner Market" || len(board.Groups) != 1 || !board.Groups[0].Archived {
		t.Fatal("archived scope lost stable label", e)
	}
	active, e := shopping.Stores(ctx, false)
	if e != nil || len(active) != 0 {
		t.Fatal("archived store appears active", e)
	}
	all, e := shopping.Stores(ctx, true)
	if e != nil || len(all) != 1 {
		t.Fatal("archived store lost", e)
	}
	edit.Version = saved.Version
	edit.StoreID = 0
	if _, e = shopping.Update(ctx, item.ID, edit, shopping.Actor{}); e != nil {
		t.Fatal("explicit Any store choice failed", e)
	}
}

func TestShoppingDomainCASAttributionAndHouseholdRevisionRollback(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.ActingAs(&a).Context()
	ctx := c.ActingAs(&m).Context()
	item := shoppingMustCreate(t, ctx, shoppingInput(), shopping.Actor{})
	in := shoppingInput()
	in.Version = 1
	in.Title = "Saved title"
	saved, e := shopping.Update(ctx, item.ID, in, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.Update(ctx, item.ID, in, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("stale edit won")
	}
	if e = shopping.Remove(ctx, item.ID, 1, 1, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("stale removal won")
	}
	p, e := model.Query[models.Person]().First(admin)
	if e != nil {
		t.Fatal(e)
	}
	actor := shopping.Actor{PersonID: p.ID, Version: p.Version}
	if _, e = people.Update(admin, p.ID, p.Version, "Renamed actor"); e != nil {
		t.Fatal(e)
	}
	in.Version = saved.Version
	if _, e = shopping.Update(ctx, item.ID, in, actor); !errors.Is(e, attribution.ErrActorChanged) {
		t.Fatal("stale actor edit won")
	}
	actor.Version++
	if e = people.Archive(admin, p.ID, actor.Version); e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.SetPicked(ctx, item.ID, saved.Version, 1, true, actor); !errors.Is(e, attribution.ErrActorChanged) {
		t.Fatal("archived actor pickup won")
	}
	_, e = households.Update(admin, households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.Update(ctx, item.ID, in, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household edit won")
	}
	if _, e = shopping.SetPicked(ctx, item.ID, saved.Version, 1, true, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household pickup won")
	}
	if e = shopping.Remove(ctx, item.ID, saved.Version, 1, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household remove won")
	}
	if _, e = shopping.ClearPicked(ctx, "all", 1, nil, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("old household clear won")
	}
	c.AssertDatabaseCount("entry_activities", 2)
	c.AssertDatabaseHas("shopping_items", db.Values{"id": item.ID, "title": "Saved title", "version": 2, "done": false, "deleted_at": nil})
}

func TestShoppingDomainValidationScopeAndUnknownOriginalMetadata(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	ctx := c.ActingAs(&m).Context()
	admin := c.ActingAs(&a).Context()
	for _, mutate := range []func(*shopping.Input){func(i *shopping.Input) { i.Title = " " }, func(i *shopping.Input) { i.Title = strings.Repeat("界", 121) }, func(i *shopping.Input) { i.Quantity = strings.Repeat("x", 81) }, func(i *shopping.Input) { i.Quantity = "two\npackages" }, func(i *shopping.Input) { i.StoreID = -1 }, func(i *shopping.Input) { i.StoreID = 999999 }, func(i *shopping.Input) { i.Key = "wrong" }} {
		in := shoppingInput()
		mutate(&in)
		_, e := shopping.Create(ctx, in, shopping.Actor{})
		shoppingAssertInput(t, e)
	}
	for _, scope := range []string{"", "0", "-1", "+1", "01", "ALL", "any", "invalid", "999999"} {
		if _, e := shopping.Read(ctx, scope); e == nil {
			t.Fatalf("invalid scope %q broadened read", scope)
		}
	}
	for _, name := range []string{"", strings.Repeat("界", 61), "Bad\tstore"} {
		_, e := shopping.StoreCreate(admin, shopping.StoreInput{Key: shopping.NewKey(), Name: name, HouseholdVersion: 1})
		shoppingAssertInput(t, e)
	}
	old := models.ShoppingItem{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Imported item"}
	if e := model.Create(ctx, &old); e != nil {
		t.Fatal(e)
	}
	edit := shoppingInput()
	edit.Version = 1
	edit.Title = "Edited import"
	saved, e := shopping.Update(ctx, old.ID, edit, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if saved.OriginalCreatedAt != nil || saved.CreatedByAccountID != nil || saved.CreatedByPersonID != nil || saved.CreatedByName != "" {
		t.Fatal("edit invented unknown original attribution")
	}
	c.AssertDatabaseCount("shopping_items", 1)
	c.AssertDatabaseCount("shopping_stores", 0)
	c.AssertDatabaseCount("entry_activities", 1)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainCapacityCannotBecomeConfirmedEmpty(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	ctx := c.ActingAs(&m).Context()
	store := shoppingMustStore(t, c.ActingAs(&a).Context(), "Smaller scope")
	for i := range 1001 {
		row := models.ShoppingItem{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Imported capacity fixture"}
		if i == 1000 {
			row.StoreID = &store.ID
		}
		if e := model.Create(ctx, &row); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := shopping.Read(ctx, "all"); !errors.Is(e, shopping.ErrCapacity) {
		t.Fatal("oversize list returned partial or empty success")
	}
	board, e := shopping.Read(ctx, strconv.FormatInt(store.ID, 10))
	if e != nil || board.PendingCount != 1 {
		t.Fatal("bounded store scope unavailable", e)
	}
	if _, e = shopping.ClearPicked(ctx, "all", 1, make([]shopping.ItemVersion, 1001), shopping.Actor{}); e == nil {
		t.Fatal("oversize clear snapshot accepted")
	}
	c.AssertDatabaseCount("entry_activities", 0)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingDomainMovedSnapshotConflictsAndAnyScopeStaysNarrow(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	ctx := c.ActingAs(&m).Context()
	store := shoppingMustStore(t, c.ActingAs(&a).Context(), "Market")
	any := shoppingMustPick(t, ctx, shoppingMustCreate(t, ctx, shoppingInput(), shopping.Actor{}), shopping.Actor{})
	in := shoppingInput()
	in.StoreID = store.ID
	assigned := shoppingMustPick(t, ctx, shoppingMustCreate(t, ctx, in, shopping.Actor{}), shopping.Actor{})
	board, e := shopping.Read(ctx, strconv.FormatInt(store.ID, 10))
	if e != nil {
		t.Fatal(e)
	}
	in.Version = assigned.Version
	in.StoreID = 0
	if _, e = shopping.Update(ctx, assigned.ID, in, shopping.Actor{}); e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.ClearPicked(ctx, strconv.FormatInt(store.ID, 10), 1, board.Captured, shopping.Actor{}); !errors.Is(e, shopping.ErrConflict) {
		t.Fatal("concurrently moved captured item did not conflict")
	}
	narrower := []shopping.ItemVersion{{ID: any.ID, Version: any.Version, Key: any.EntryKey}}
	if n, e := shopping.ClearPicked(ctx, "none", 1, narrower, shopping.Actor{}); e != nil || n != 1 {
		t.Fatal("Any store scoped clear failed", e)
	}
	if _, e = shopping.Find(ctx, assigned.ID); e != nil {
		t.Fatal("Any store clear swept uncaptured moved item", e)
	}
}
