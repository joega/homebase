//go:build integration

package integration_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/calendar"
	"app/chores"
	"app/internal/legacyfixture"
	"app/legacyimport"
	"app/legacysnapshot"
	"app/models"
	"app/people"
	"app/shopping"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func legacyImportApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, models.User, string, legacyimport.Options) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	owner, e := accounts.CreateAdministrator(one.Context(ctx), "Import acceptance administrator", "import-acceptance@example.invalid", householdPassword(t))
	checked(t, "create unlinked import target administrator", e)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	report, e := legacysnapshot.Inspect(ctx, path, "America/New_York")
	checked(t, "inspect synthetic import source", e)
	return one, two, owner, path, legacyimport.Options{Namespace: "synthetic-pg-source", SnapshotSHA256: report.SnapshotSHA256, SourceTimezone: report.SourceTimezone, HouseholdName: "Fictional imported PostgreSQL household"}
}
func legacyImportCounts(t *testing.T, ctx context.Context, empty bool) {
	t.Helper()
	for _, table := range []string{"households", "people", "person_photos", "calendar_events", "chores", "chore_completions", "chore_credits", "shopping_stores", "shopping_items", "entry_activities", "legacy_imports", "legacy_import_records", "legacy_import_settings", "legacy_import_preferences", "devices", "weather_locations", "weather_feeds", "sports_settings", "sports_feeds", "jobs"} {
		if empty {
			householdCount(t, ctx, table, 0)
		}
	}
}

func TestLegacyImportPostgresIndependentPoolsReplayOneSnapshotAtomically(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	one, two, owner, path, opts := legacyImportApplications(t, ctx)
	summaries := make([]legacyimport.Summary, 2)
	results := calendarPair(t, ctx, func() error {
		var e error
		summaries[0], e = legacyimport.Apply(one.Context(ctx), path, opts)
		return e
	}, func() error {
		var e error
		summaries[1], e = legacyimport.Apply(two.Context(ctx), path, opts)
		return e
	})
	for _, e := range results {
		checked(t, "concurrent same-snapshot import", e)
	}
	if summaries[0].AlreadyImported == summaries[1].AlreadyImported || summaries[0].PlanSHA256 != summaries[1].PlanSHA256 {
		t.Fatal("concurrent import did not produce one apply and one identical replay")
	}
	householdCount(t, two.Context(ctx), "legacy_imports", 1)
	householdCount(t, two.Context(ctx), "people", 3)
	householdCount(t, two.Context(ctx), "calendar_events", 2)
	householdCount(t, two.Context(ctx), "chores", 3)
	householdCount(t, two.Context(ctx), "shopping_items", 3)
	householdCount(t, two.Context(ctx), "chore_credits", 2)
	householdCount(t, two.Context(ctx), "entry_activities", 2)
	verified, e := legacyimport.Verify(two.Context(ctx), path, opts)
	checked(t, "reconcile committed import through independent pool", e)
	if !verified.Matches || len(verified.TargetSHA256) != 64 {
		t.Fatal("pristine PostgreSQL import did not reconcile", verified.Differences)
	}
	user, e := model.Find[models.User](two.Context(ctx), owner.ID)
	checked(t, "read preserved unlinked target administrator", e)
	if user.PersonID != nil || user.Password != owner.Password || user.Role != models.RoleAdmin {
		t.Fatal("legacy profile import linked/elevated/changed target account")
	}
	for _, table := range []string{"devices", "weather_locations", "weather_feeds", "sports_settings", "sports_feeds", "jobs"} {
		householdCount(t, two.Context(ctx), table, 0)
	}
	if legacyfixture.Digest(t, path) != opts.SnapshotSHA256 {
		t.Fatal("concurrent import modified its source")
	}
}

func TestLegacyImportPostgresDifferentNamespacesRaceEmptyTargetWithoutMerging(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	one, two, _, path, opts := legacyImportApplications(t, ctx)
	other := opts
	other.Namespace = "another-synthetic-source"
	results := calendarPair(t, ctx, func() error { _, e := legacyimport.Apply(one.Context(ctx), path, opts); return e }, func() error { _, e := legacyimport.Apply(two.Context(ctx), path, other); return e })
	success, rejected := 0, 0
	for _, e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, legacyimport.ErrTargetNotEmpty) {
			rejected++
		} else {
			checked(t, "different-namespace import race", e)
		}
	}
	if success != 1 || rejected != 1 {
		t.Fatal("two source namespaces merged into the initially empty household")
	}
	householdCount(t, two.Context(ctx), "households", 1)
	householdCount(t, two.Context(ctx), "legacy_imports", 1)
	householdCount(t, two.Context(ctx), "calendar_events", 2)
	householdCount(t, two.Context(ctx), "chore_credits", 2)
}

func TestLegacyImportPostgresLateDatabaseFailureRollsBackEveryTableAndRedacts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	one, two, _, path, opts := legacyImportApplications(t, ctx)
	_, e := db.Exec(one.Context(ctx), `CREATE FUNCTION synthetic_import_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id=611 AND EXISTS(SELECT 1 FROM households WHERE id=1) AND EXISTS(SELECT 1 FROM shopping_items WHERE id=610) THEN RAISE EXCEPTION 'FICTIONAL_PRIVATE_TARGET_TRIGGER'; END IF; RETURN NEW; END $$`)
	checked(t, "create late synthetic trigger function", e)
	_, e = db.Exec(one.Context(ctx), `CREATE TRIGGER synthetic_import_failure BEFORE INSERT ON shopping_items FOR EACH ROW EXECUTE FUNCTION synthetic_import_failure()`)
	checked(t, "install late synthetic trigger", e)
	_, e = legacyimport.Apply(one.Context(ctx), path, opts)
	if !errors.Is(e, legacyimport.ErrTarget) || strings.Contains(e.Error(), "FICTIONAL_PRIVATE") || strings.Contains(e.Error(), "shopping_items") {
		t.Fatal("driver failure leaked SQL/source values or was not reported as a rolled-back import")
	}
	legacyImportCounts(t, two.Context(ctx), true)
	householdCount(t, two.Context(ctx), "users", 1)
	householdCount(t, two.Context(ctx), "legacy_import_locks", 1)
	_, e = db.Exec(two.Context(ctx), `DROP TRIGGER synthetic_import_failure ON shopping_items`)
	checked(t, "remove explicitly reviewed synthetic failure trigger", e)
	_, e = db.Exec(two.Context(ctx), `DROP FUNCTION synthetic_import_failure()`)
	checked(t, "remove synthetic failure function", e)
	_, e = legacyimport.Apply(two.Context(ctx), path, opts)
	checked(t, "apply after explicit failure removal", e)
	verified, e := legacyimport.Verify(one.Context(ctx), path, opts)
	checked(t, "verify recovered atomic import", e)
	if !verified.Matches {
		t.Fatal("retry after full rollback did not reconcile", verified.Differences)
	}
}

func TestLegacyImportPostgresExplicitIDsAdvanceEveryNativeIdentitySequence(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	one, two, owner, path, opts := legacyImportApplications(t, ctx)
	_, e := legacyimport.Apply(one.Context(ctx), path, opts)
	checked(t, "apply explicit high source IDs", e)
	actor := auth.WithUser(two.Context(ctx), &owner)
	person, e := people.Create(actor, "Native profile after import")
	checked(t, "create next native person", e)
	if person.ID <= legacyfixture.ExcludedID {
		t.Fatal("person sequence did not advance past imported explicit IDs")
	}
	eventInput := calendar.Input{Key: calendar.NewKey(), Title: "Native event after import", Date: "2026-12-03", RepeatEvery: 1, HouseholdVersion: 1}
	event, e := calendar.Create(actor, eventInput, calendar.Actor{})
	checked(t, "create next native event", e)
	if event.ID <= legacyfixture.AllDayID {
		t.Fatal("calendar sequence did not advance")
	}
	chore, e := chores.Create(actor, chores.Input{Key: chores.NewKey(), Title: "Native chore after import", Routine: "Morning", RepeatEvery: 1, HouseholdVersion: 1}, chores.Actor{})
	checked(t, "create next native chore", e)
	if chore.ID <= legacyfixture.ReusedID {
		t.Fatal("chore sequence did not advance")
	}
	store, e := shopping.StoreCreate(actor, shopping.StoreInput{Key: shopping.NewKey(), Name: "Native store after import", HouseholdVersion: 1})
	checked(t, "create next native store", e)
	if store.ID <= legacyfixture.ActiveStoreID {
		t.Fatal("shopping store sequence did not advance")
	}
	item, e := shopping.Create(actor, shopping.Input{Key: shopping.NewKey(), Title: "Native item after import", StoreID: store.ID, HouseholdVersion: 1}, shopping.Actor{})
	checked(t, "create next native shopping item", e)
	if item.ID <= legacyfixture.UnknownPickedID {
		t.Fatal("shopping item sequence did not advance")
	}
	zone, _ := time.LoadLocation(opts.SourceTimezone)
	day := date.Now(actor).In(zone).Format("2006-01-02")
	completion, e := chores.SetDone(actor, chore.ID, chore.Version, 1, 0, day, true, chores.Actor{PersonID: person.ID, Version: person.Version})
	checked(t, "complete native chore after import", e)
	if completion.ID <= 3 {
		t.Fatal("generated completion sequence did not advance")
	}
	credit, e := model.Query[models.ChoreCredit]().WhereEq("entry_key", chore.EntryKey).First(actor)
	checked(t, "read next native retained credit", e)
	if credit.ID <= legacyfixture.OrphanCreditID {
		t.Fatal("retained credit sequence did not advance")
	}
	activity, e := model.Query[models.EntryActivity]().WhereEq("entry_key", item.EntryKey).First(actor)
	checked(t, "read next native shopping activity", e)
	if activity.ID <= legacyfixture.KnownActivityID {
		t.Fatal("activity sequence did not advance")
	}
	replay, e := legacyimport.Apply(one.Context(ctx), path, opts)
	checked(t, "replay after native records", e)
	if !replay.AlreadyImported {
		t.Fatal("same snapshot overwrote native target additions")
	}
	changed, e := legacyimport.Verify(one.Context(ctx), path, opts)
	checked(t, "reconcile without erasing native additions", e)
	if changed.Matches || changed.Differences["people"] == 0 || changed.Differences["shopping_items"] == 0 || changed.Differences["chore_credits"] == 0 {
		t.Fatal("new native records were not reported as target divergence")
	}
	eventInput.Key = calendar.NewKey()
	eventInput.Title = "Native event after replay"
	next, e := calendar.Create(actor, eventInput, calendar.Actor{})
	checked(t, "create native event after no-op replay", e)
	if next.ID <= event.ID {
		t.Fatal("replay rewound an active target sequence")
	}
	householdCount(t, two.Context(ctx), "legacy_imports", 1)
}
