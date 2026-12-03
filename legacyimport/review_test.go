package legacyimport

import (
	"app/legacysnapshot"
	"app/models"
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
)

func reviewHash(t *testing.T, value any, omitID bool) string {
	t.Helper()
	hash, e := normalizedHash(value, time.Microsecond, omitID)
	if e != nil {
		t.Fatal(e)
	}
	return hash
}

func TestReviewTaggedBookkeepingAndArchiveNormalizationRetainsDomainEdits(t *testing.T) {
	importAt := time.Date(2026, 12, 2, 17, 3, 4, 123456000, time.UTC)
	source := models.Person{ID: 3, HouseholdID: 1, Name: "Synthetic archived person", ChoreEligible: false, Version: 1}
	archiveFlag := time.Unix(0, 0).UTC()
	source.ArchivedAt = &archiveFlag
	actual := source
	actual.CreatedAt = importAt
	actual.UpdatedAt = importAt.Add(time.Minute)
	actual.ArchivedAt = &importAt
	if reviewHash(t, source, false) != reviewHash(t, actual, false) {
		t.Fatal("tagged person bookkeeping/archive timestamps broke pristine reconciliation")
	}
	actual.ChoreEligible = true
	if reviewHash(t, source, false) == reviewHash(t, actual, false) {
		t.Fatal("eligibility edit was ignored with bookkeeping")
	}
	actual = source
	actual.ArchivedAt = nil
	if reviewHash(t, source, false) == reviewHash(t, actual, false) {
		t.Fatal("archive state edit was ignored")
	}
	home := models.Household{ID: 1, Name: "Synthetic home", Timezone: "America/New_York", Version: 1}
	storedHome := home
	storedHome.CreatedAt = importAt
	storedHome.UpdatedAt = importAt
	if reviewHash(t, home, false) != reviewHash(t, storedHome, false) {
		t.Fatal("tagged household bookkeeping broke pristine reconciliation")
	}
	storedHome.Timezone = "UTC"
	if reviewHash(t, home, false) == reviewHash(t, storedHome, false) {
		t.Fatal("household timezone edit was ignored")
	}
	store := models.ShoppingStore{ID: 9, HouseholdID: 1, Name: "Synthetic archived store", Version: 1, ArchivedAt: &archiveFlag}
	actualStore := store
	actualStore.CreatedAt = importAt
	actualStore.UpdatedAt = importAt
	actualStore.ArchivedAt = &importAt
	if reviewHash(t, store, false) != reviewHash(t, actualStore, false) {
		t.Fatal("untagged store bookkeeping/archive timestamps broke reconciliation")
	}
}

func TestReviewNormalizationPreservesKnownTimesWithDatabasePrecisionAndUnknowns(t *testing.T) {
	known := time.Date(2026, 3, 8, 6, 30, 0, 123456789, time.UTC)
	actual := known.Truncate(time.Microsecond).In(time.FixedZone("synthetic-offset", -5*3600))
	event := models.CalendarEvent{ID: 10, OriginalCreatedAt: &known}
	stored := event
	stored.OriginalCreatedAt = &actual
	stored.CreatedAt = time.Now().UTC()
	if reviewHash(t, event, false) != reviewHash(t, stored, false) {
		t.Fatal("known original timestamp timezone/PG precision produced false mismatch")
	}
	later := actual.Add(time.Microsecond)
	stored.OriginalCreatedAt = &later
	if reviewHash(t, event, false) == reviewHash(t, stored, false) {
		t.Fatal("material original timestamp edit was ignored")
	}
	stored.OriginalCreatedAt = nil
	if reviewHash(t, event, false) == reviewHash(t, stored, false) {
		t.Fatal("known original time collapsed into unknown")
	}
	activity := models.EntryActivity{ID: 5, EntryVersion: 0, OccurredAt: nil}
	at := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	changedActivity := activity
	changedActivity.OccurredAt = &at
	if reviewHash(t, activity, false) == reviewHash(t, changedActivity, false) {
		t.Fatal("unknown activity time was indistinguishable from invented known time")
	}
	photo := models.PersonPhoto{PersonID: 3, Content: []byte{}, ImportedAt: at}
	missing := photo
	missing.Content = nil
	if reviewHash(t, photo, false) == reviewHash(t, missing, false) {
		t.Fatal("empty photo BLOB collapsed into NULL")
	}
}

func TestReviewGeneratedIDsAndCompletionProvenanceRemainCycleSpecific(t *testing.T) {
	state := models.ChoreCompletion{EntryKey: fixtureKey(20), ChoreID: 20, Cycle: "2026-03-08", Day: "2026-03-08", Done: true, Version: 1}
	actual := state
	actual.ID = 87
	actual.CreatedAt = time.Now().UTC()
	if reviewHash(t, state, true) != reviewHash(t, actual, true) {
		t.Fatal("generated completion ID broke normalized comparison")
	}
	actual.Cycle = "2026-03-09"
	if reviewHash(t, state, true) == reviewHash(t, actual, true) {
		t.Fatal("distinct completion cycles were collapsed")
	}
	record := models.LegacyImportRecord{TargetTable: "chore_completions", TargetKey: fixtureKey(20), Cycle: "2026-03-08"}
	stored := record
	stored.ID = 11
	stored.TargetID = 87
	if reviewHash(t, record, true) != reviewHash(t, stored, true) {
		t.Fatal("generated provenance/completion IDs produced false mismatch")
	}
	stored.Cycle = "once"
	if reviewHash(t, record, true) == reviewHash(t, stored, true) {
		t.Fatal("provenance cycle edit was ignored")
	}
	record.TargetTable = "chores"
	stored = record
	stored.TargetID = 99
	if reviewHash(t, record, true) == reviewHash(t, stored, true) {
		t.Fatal("explicit source ID mapping edit was ignored")
	}
}

func TestReviewReceiptCountsAndSourceIdentityRemainInReconciliation(t *testing.T) {
	expected := models.LegacyImport{ID: 1, HouseholdID: 1, Namespace: "synthetic-source", SnapshotSHA256: strings.Repeat("a", 64), SchemaSHA256: strings.Repeat("b", 64), PlanSHA256: strings.Repeat("c", 64), SourceTimezone: "America/New_York", Variant: legacysnapshot.VariantCurrent, Counts: `{"people":3,"chore_credits":7}`}
	actual := expected
	actual.CreatedAt = time.Now().UTC()
	if reviewHash(t, expected, false) != reviewHash(t, actual, false) {
		t.Fatal("receipt import bookkeeping caused a false mismatch")
	}
	for _, change := range []func(*models.LegacyImport){func(v *models.LegacyImport) { v.Counts = `{"people":3,"chore_credits":6}` }, func(v *models.LegacyImport) { v.SourceTimezone = "UTC" }, func(v *models.LegacyImport) { v.Variant = legacysnapshot.VariantPeople }, func(v *models.LegacyImport) { v.HouseholdID = 99 }} {
		actual = expected
		change(&actual)
		if reviewHash(t, expected, false) == reviewHash(t, actual, false) {
			t.Fatal("receipt count or source identity edit was hidden by normalization")
		}
	}
}

func TestReviewApplyRejectsModifiedPlanBeforeAccessingTarget(t *testing.T) {
	d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
	for _, change := range []func(*Plan){func(p *Plan) { p.Events[0].Title = "Synthetic modified event" }, func(p *Plan) { p.Counts["people"]++ }, func(p *Plan) { p.People[0].Record.ChoreEligible = !p.People[0].Record.ChoreEligible }} {
		p := mustPlan(t, d, r, o)
		change(&p)
		// Background has no target connection. A missing tamper check would
		// reach the database, rather than return this validation sentinel.
		if _, e := applyPlan(context.Background(), p); !errors.Is(e, ErrValidation) {
			t.Fatal("modified plan reached target application", e)
		}
	}
}

func TestReviewTargetErrorsExcludePrivateDriverDetails(t *testing.T) {
	private := errors.New("SYNTHETIC_PRIVATE_TOKEN and postgres://private.invalid/hidden")
	raw := &db.QueryError{SQL: "INSERT INTO settings VALUES('SYNTHETIC_PRIVATE_KEY',?)", Err: private}
	if e := targetError(context.Background(), raw); e != ErrTarget || strings.Contains(e.Error(), "PRIVATE") {
		t.Fatal("private driver error escaped target boundary")
	}
	for _, known := range []error{ErrTargetNotEmpty, ErrReconcile, ErrValidation} {
		wrapped := fmt.Errorf("SYNTHETIC_PRIVATE_WRAPPER: %w", known)
		if e := targetError(context.Background(), wrapped); e != known || strings.Contains(e.Error(), "PRIVATE") {
			t.Fatal("known target failure preserved a private wrapper")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := targetError(ctx, raw); !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation was replaced with driver details")
	}
}

func TestReviewExhaustedSourceIDsFailBeforePostgresSequenceReset(t *testing.T) {
	for _, test := range []struct {
		table  string
		change func(*legacysnapshot.Data)
	}{
		{"people", func(d *legacysnapshot.Data) { d.People[0].ID = math.MaxInt64 }},
		{"shopping_stores", func(d *legacysnapshot.Data) { d.Stores[0].ID = math.MaxInt64 }},
		{"entries", func(d *legacysnapshot.Data) { d.Entries[0].ID = math.MaxInt64 }},
		{"chore_history", func(d *legacysnapshot.Data) { d.Credits[0].ID = math.MaxInt64 }},
		{"entry_activity", func(d *legacysnapshot.Data) { d.Activities[0].SourceID = math.MaxInt64 }},
	} {
		t.Run(test.table, func(t *testing.T) {
			d, r, o := plannerFixture(legacysnapshot.VariantCurrent)
			test.change(&d)
			if _, e := Build(d, r, o); !errors.Is(e, ErrValidation) || !strings.Contains(e.Error(), "table "+test.table+" column id") {
				t.Fatal("exhausted explicit source ID escaped ID preflight", e)
			}
		})
	}
}
