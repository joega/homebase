package legacysnapshot

import (
	"bytes"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestReadAllSupportedVariantsPreservesUnknownOlderFields(t *testing.T) {
	for _, variant := range []string{VariantBase, VariantPeople, VariantCurrent} {
		t.Run(variant, func(t *testing.T) {
			path := fixture(t, variant)
			report, e := Inspect(t.Context(), path, "America/New_York")
			if e != nil {
				t.Fatal(e)
			}
			before := digest(t, path)
			info, _ := os.Stat(path)
			data, readReport, e := Read(t.Context(), path, "America/New_York", report.SnapshotSHA256)
			if e != nil {
				t.Fatal(e)
			}
			if !reflect.DeepEqual(readReport, report) || len(data.Entries) != 3 || len(data.Completions) != 1 || data.Completions[0].EntryID != 1 || data.Completions[0].Day != "2026-03-08" {
				t.Fatal("typed read did not match inspected source")
			}
			first := data.Entries[0]
			if first.ID != 1 || first.Daily != 1 || first.Done != 1 || first.Kind != "chore" || first.CreatedByID != nil || first.CompletedByID != nil || first.CreatedAt != "" || first.CompletedAt != "" {
				t.Fatal("raw identity, daily/done or unknown attribution changed")
			}
			if variant == VariantBase {
				if len(data.People) != 0 || len(data.Credits) != 0 || first.EntryKey != "" || first.PersonID != nil || first.Repeat != "" || first.RepeatEvery != 0 {
					t.Fatal("base source gained invented people/keys/recurrence")
				}
			} else {
				if len(data.People) != 1 || data.People[0].ChoreEligible != 1 || len(data.Credits) != 2 || data.Credits[1].EntryID != 9 || data.Credits[1].EntryKey != "00000000000000000000000000000009" {
					t.Fatal("older source lost default eligibility or retained orphan identity")
				}
				if variant == VariantPeople && (first.Repeat != "" || first.RepeatEvery != 0 || len(data.Activities) != 0 || len(data.Preferences) != 0 || data.Credits[0].AssignedPersonID != nil || data.Credits[0].AssignedPersonName != "") {
					t.Fatal("people-only source gained invented profile/recurrence fields")
				}
			}
			if variant == VariantCurrent && (first.Repeat != "daily" || first.RepeatEvery != 1 || len(data.Preferences) != 1 || data.Preferences[0].CalendarMode != "week" || len(data.Activities) != 1) {
				t.Fatal("current fields were omitted")
			}
			unchanged(t, path, before, info)
		})
	}
}

func TestReadPreservesRawActorsCreditSnapshotsIDReuseAndIntegerBooleans(t *testing.T) {
	path := fixture(t, VariantCurrent)
	mutate(t, path,
		`UPDATE people SET active=2 WHERE id=1`,
		`INSERT INTO people(id,name,photo) VALUES(2,'Synthetic missing photo',NULL),(3,'Synthetic empty photo',X'')`,
		`UPDATE people SET photo=X'00ff0102' WHERE id=1`,
		`INSERT INTO shopping_stores(id,name,active) VALUES(7,'Archived synthetic store',0),(8,'Invalid raw boolean',3)`,
		`UPDATE entries SET daily=2,done=-1,person_id=1,created_by=0,created_by_name='Unresolved creator snapshot',created_at='raw-unparsed-time',completed_by=NULL,completed_by_name='Unknown completer',completed_at='',repeat_every=3,repeat_days=65,repeat_until='2027-01-01',location='Raw fictional location',shop_id=7 WHERE id=1`,
		`UPDATE chore_history SET day='2026-03-07',completed_at='2026-03-08T06:30:00Z',assigned_person_id=1,assigned_person_name='Original assigned snapshot' WHERE id=1`,
		`UPDATE chore_history SET entry_id=1 WHERE id=2`,
		`UPDATE entry_activity SET entry_id=1,actor_id=0,actor_name='Unknown historical actor',cycle='once'`,
	)
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	text := []byte{'a', 0, 'b', 0xff}
	blob := []byte{0xff, 0, 1, 0xfe}
	for _, setting := range []struct {
		key   string
		value any
	}{{"raw-text", string(text)}, {"raw-blob", blob}, {"empty-text", ""}, {"empty-blob", []byte{}}} {
		if _, e = database.Exec("INSERT INTO settings VALUES(?,?)", setting.key, setting.value); e != nil {
			t.Fatal(e)
		}
	}
	if e = database.Close(); e != nil {
		t.Fatal(e)
	}
	report, e := Inspect(t.Context(), path, "America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	before := digest(t, path)
	info, _ := os.Stat(path)
	data, _, e := Read(t.Context(), path, "America/New_York", report.SnapshotSHA256)
	if e != nil {
		t.Fatal(e)
	}
	entry := data.Entries[0]
	if entry.Daily != 2 || entry.Done != -1 || entry.PersonID == nil || *entry.PersonID != 1 || entry.CreatedByID == nil || *entry.CreatedByID != 0 || entry.CompletedByID != nil || entry.CreatedByName != "Unresolved creator snapshot" || entry.CreatedAt != "raw-unparsed-time" || entry.CompletedByName != "Unknown completer" || entry.CompletedAt != "" || entry.RepeatEvery != 3 || entry.RepeatDays != 65 || entry.RepeatUntil != "2027-01-01" || entry.Location != "Raw fictional location" || entry.ShopID == nil || *entry.ShopID != 7 {
		t.Fatal("source fields were normalized or identities conflated")
	}
	if data.People[0].Active != 2 || !data.People[0].PhotoPresent || !bytes.Equal(data.People[0].Photo, []byte{0, 255, 1, 2}) || data.People[1].PhotoPresent || data.People[1].Photo != nil || !data.People[2].PhotoPresent || data.People[2].Photo == nil || len(data.People[2].Photo) != 0 {
		t.Fatal("raw boolean, NULL/empty photo or exact bytes changed")
	}
	credit := data.Credits[0]
	if credit.PersonID != nil || credit.PersonName != "Legacy unknown" || credit.AssignedPersonID == nil || *credit.AssignedPersonID != 1 || credit.AssignedPersonName != "Original assigned snapshot" || credit.Day != "2026-03-07" || credit.CompletedAt != "2026-03-08T06:30:00Z" {
		t.Fatal("credit attribution/snapshots/day/time were invented or recomputed")
	}
	if data.Credits[1].EntryID != entry.ID || data.Credits[1].EntryKey == entry.EntryKey {
		t.Fatal("retained history was relinked by reused numeric ID")
	}
	activity := data.Activities[0]
	if activity.SourceID != 1 || activity.EntryID != 1 || activity.EntryKey == entry.EntryKey || activity.ActorID == nil || *activity.ActorID != 0 || activity.ActorName != "Unknown historical actor" || activity.OccurredAt != "" || activity.Cycle != "once" {
		t.Fatal("activity identity/unknown metadata changed")
	}
	if len(data.Stores) != 2 || data.Stores[0].ID != 7 || data.Stores[0].Active != 0 || data.Stores[1].Active != 3 {
		t.Fatal("store archival/raw boolean changed")
	}
	settings := map[string]Setting{}
	for _, s := range data.Settings {
		settings[s.Key] = s
	}
	if settings["raw-text"].Blob || !bytes.Equal(settings["raw-text"].Value, text) || !settings["raw-blob"].Blob || !bytes.Equal(settings["raw-blob"].Value, blob) || settings["empty-text"].Blob || !settings["empty-blob"].Blob || settings["empty-blob"].Value == nil || len(settings["empty-blob"].Value) != 0 {
		t.Fatal("settings TEXT/BLOB bytes or empty value storage type changed")
	}
	unchanged(t, path, before, info)
}

func TestReadRequiresMatchingCanonicalHashAndReturnsNoPartialData(t *testing.T) {
	path := fixture(t, VariantCurrent)
	hash := digest(t, path)
	before := hash
	info, _ := os.Stat(path)
	for _, expected := range []string{"", hash[:62], strings.ToUpper(hash), strings.Repeat("0", 64), "FICTIONAL_PRIVATE_HASH"} {
		data, report, e := Read(t.Context(), path, "UTC", expected)
		if !errors.Is(e, ErrExpectedHash) || !reflect.DeepEqual(data, Data{}) || !reflect.DeepEqual(report, Report{}) || strings.Contains(e.Error(), "FICTIONAL_PRIVATE") {
			t.Fatal("invalid expected identity was accepted/leaked/returned partial data", e)
		}
	}
	unchanged(t, path, before, info)
	// Hash mismatch wins before loading a now-unsupported schema.
	mutate(t, path, `ALTER TABLE entries ADD COLUMN unsupported TEXT`)
	if _, _, e := Read(t.Context(), path, "UTC", hash); !errors.Is(e, ErrExpectedHash) {
		t.Fatal("stale snapshot hash did not stop loading", e)
	}
}

func TestReadDropsPrivateDriverConversionErrorsWithoutChangingSource(t *testing.T) {
	path := fixture(t, VariantCurrent)
	mutate(t, path, `UPDATE entries SET daily='FICTIONAL_PRIVATE_INVALID_BOOLEAN' WHERE id=1`)
	hash := digest(t, path)
	info, _ := os.Stat(path)
	data, report, e := Read(t.Context(), path, "UTC", hash)
	if !errors.Is(e, ErrRead) || strings.Contains(e.Error(), "FICTIONAL_PRIVATE") || !reflect.DeepEqual(data, Data{}) || !reflect.DeepEqual(report, Report{}) {
		t.Fatal("private driver error or partial source rows escaped", e)
	}
	unchanged(t, path, hash, info)
}

func TestReadCapacityUsesExplicitRowLimitsAndAggregateAllocationBudget(t *testing.T) {
	limits := map[string]int64{"entries": 100000, "people": 20000, "shopping_stores": 20000, "completions": 1000000, "chore_history": 1000000, "entry_activity": 1000000, "settings": 100000, "person_preferences": 100000}
	for table, limit := range limits {
		r := Report{Variant: VariantCurrent, Tables: map[string]Table{table: {Present: true, Rows: limit + 1}}}
		if e := preflight(t.Context(), nil, r, maxReadBytes); !errors.Is(e, ErrCapacity) {
			t.Fatal("row capacity was not checked before querying/allocating", table, e)
		}
	}
	// Each table is below its row limit, but their DTO arrays exceed 256 MiB.
	r := Report{Variant: VariantCurrent, Tables: map[string]Table{"chore_history": {Present: true, Rows: 1000000}, "entry_activity": {Present: true, Rows: 1000000}}}
	if e := preflight(t.Context(), nil, r, 256<<20); !errors.Is(e, ErrCapacity) {
		t.Fatal("aggregate backing-array budget was not enforced before allocation", e)
	}
	path := fixture(t, VariantCurrent)
	database, e := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if e != nil {
		t.Fatal(e)
	}
	if _, e = database.Exec("UPDATE people SET photo=? WHERE id=1", bytes.Repeat([]byte{0x42}, 32*1024)); e != nil {
		t.Fatal(e)
	}
	if e = database.Close(); e != nil {
		t.Fatal(e)
	}
	// Capacity must win before integer conversion or complete payload loading.
	mutate(t, path, `UPDATE entries SET daily='FICTIONAL_PRIVATE_INVALID_BOOLEAN' WHERE id=1`)
	hash := digest(t, path)
	info, _ := os.Stat(path)
	_, e = inspect(t.Context(), path, "UTC", hash, func(db *sql.DB, report Report) error {
		data, e := loadData(t.Context(), db, report, 4096)
		if !reflect.DeepEqual(data, Data{}) {
			t.Fatal("byte preflight returned partial allocated DTOs")
		}
		return e
	})
	if !errors.Is(e, ErrCapacity) {
		t.Fatal("payload byte lengths were not checked before allocation", e)
	}
	unchanged(t, path, hash, info)
}

func TestReadRejectsActualOversizedEntrySnapshotWithoutReturningData(t *testing.T) {
	path := fixture(t, VariantBase)
	mutate(t, path, `WITH RECURSIVE n(x) AS (VALUES(4) UNION ALL SELECT x+1 FROM n WHERE x<100001) INSERT INTO entries(id,kind,title) SELECT x,'chore','Synthetic capacity fixture' FROM n`)
	hash := digest(t, path)
	info, _ := os.Stat(path)
	data, report, e := Read(t.Context(), path, "UTC", hash)
	if !errors.Is(e, ErrCapacity) || !reflect.DeepEqual(data, Data{}) || !reflect.DeepEqual(report, Report{}) {
		t.Fatal("oversized source did not fail with empty data/report", e)
	}
	unchanged(t, path, hash, info)
}

func TestTypedReadSessionClosesBeforeReturnAndRejectsSourceChanges(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed", true: "changed"}[change], func(t *testing.T) {
			path := fixture(t, VariantCurrent)
			hash := digest(t, path)
			var handle *sql.DB
			report, e := inspect(t.Context(), path, "UTC", hash, func(db *sql.DB, r Report) error {
				handle = db
				if _, e := loadData(t.Context(), db, r, maxReadBytes); e != nil {
					return e
				}
				if change {
					mutate(t, path, `UPDATE entries SET title='Changed fictional source' WHERE id=1`)
				}
				return nil
			})
			if handle == nil || handle.Stats().OpenConnections != 0 {
				t.Fatal("typed source session remained open after return")
			}
			if change {
				if !errors.Is(e, ErrChanged) || !reflect.DeepEqual(report, Report{}) {
					t.Fatal("changed source escaped final verification", e)
				}
			} else if e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestReadKeepsDeferredDataInBackupAndOnlyReturnsItsInventory(t *testing.T) {
	path := fixture(t, VariantCurrent)
	addDeferred(t, path)
	hash := digest(t, path)
	info, _ := os.Stat(path)
	data, report, e := Read(t.Context(), path, "UTC", hash)
	if e != nil {
		t.Fatal(e)
	}
	if len(data.Entries) != 3 || len(data.People) != 1 || report.Tables["spotify_private"].Rows != 1 || report.Tables["recipe_drafts"].Rows != 1 || !report.Tables["media_credentials"].Present {
		t.Fatal("typed first-release records or deferred backup evidence missing")
	}
	if len(data.People[0].Photo) != 230000 {
		t.Fatal("photo bytes were not loaded for migration")
	}
	unchanged(t, path, hash, info)
}
