package feature_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/internal/legacyfixture"
	"app/legacyimport"
	"app/legacysnapshot"
	"app/models"
	"app/people"
	"app/shopping"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func legacyOptions(t *testing.T, path string) legacyimport.Options {
	t.Helper()
	r, e := legacysnapshot.Inspect(t.Context(), path, "America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	return legacyimport.Options{Namespace: "synthetic-household-source", SnapshotSHA256: r.SnapshotSHA256, SourceTimezone: r.SourceTimezone, HouseholdName: "Fictional imported household"}
}
func legacyTarget(t *testing.T) (*laraveltest.Client, models.User) {
	t.Helper()
	c := tests.New(t)
	c.TravelTo(time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC))
	// Matching a profile's display name must never link an authenticated account.
	a, e := accounts.CreateAdministrator(c.Context(), "Fictional Creator Profile", "import-admin@example.invalid", "synthetic administrator password")
	if e != nil {
		t.Fatal(e)
	}
	return c, a
}
func legacyEmpty(t *testing.T, c *laraveltest.Client) {
	t.Helper()
	for _, table := range []string{"households", "people", "person_photos", "calendar_events", "chores", "chore_completions", "chore_credits", "shopping_stores", "shopping_items", "entry_activities", "legacy_imports", "legacy_import_records", "legacy_import_settings", "legacy_import_preferences", "devices", "weather_locations", "weather_feeds", "sports_settings", "sports_feeds", "jobs"} {
		c.AssertDatabaseCount(table, 0)
	}
}
func legacyExpected(variant string) map[string]int {
	v := map[string]int{"households": 1, "legacy_imports": 1, "people": 0, "person_photos": 0, "shopping_stores": 0, "calendar_events": 2, "chores": 3, "chore_completions": 3, "chore_credits": 0, "shopping_items": 3, "entry_activities": 0, "legacy_import_records": 18, "legacy_import_settings": 7, "legacy_import_preferences": 0}
	if variant != legacysnapshot.VariantBase {
		v["people"], v["person_photos"], v["chore_credits"], v["legacy_import_settings"], v["legacy_import_records"] = 3, 2, 2, 8, 24
	}
	if variant == legacysnapshot.VariantCurrent {
		v["shopping_stores"], v["entry_activities"], v["legacy_import_preferences"], v["legacy_import_settings"], v["legacy_import_records"] = 2, 2, 3, 10, 33
	}
	return v
}
func legacyAssertSource(t *testing.T, path, hash string, before os.FileInfo) {
	t.Helper()
	after, e := os.Stat(path)
	if e != nil || legacyfixture.Digest(t, path) != hash || !os.SameFile(before, after) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("import modified source bytes, identity, mode or mtime")
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, e = os.Stat(path + suffix); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("import created source SQLite sidecar")
		}
	}
}
func legacyState(t *testing.T, ctx context.Context, key, cycle string) models.ChoreCompletion {
	t.Helper()
	s, e := model.Query[models.ChoreCompletion]().WhereEq("entry_key", key).WhereEq("cycle", cycle).First(ctx)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func TestLegacyImportCurrentPersistsReconciledIdentitiesUnknownsBytesAndPrivateProvenance(t *testing.T) {
	c, admin := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	if e := os.Chmod(path, 0440); e != nil {
		t.Fatal(e)
	}
	before, _ := os.Stat(path)
	p, e := legacyimport.Prepare(c.Context(), path, opts)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(p.Counts, legacyExpected(legacysnapshot.VariantCurrent)) {
		t.Fatal("preflight failed exact first-release reconciliation counts")
	}
	for _, table := range []string{"notes", "recipes", "recipe_cache", "recipe_drafts", "recipe_shopping_batches", "weather_cache", "sports_cache", "sports_logos", "spotify_private", "spotify_profile_epochs", "media_devices", "media_credentials"} {
		if inventory := p.Source.Tables[table]; !inventory.Present || inventory.Rows != 1 {
			t.Fatal("private deferred backup inventory is incomplete", table)
		}
	}
	preflight, e := legacyimport.CheckTarget(c.Context(), p)
	if e != nil || preflight.AlreadyImported {
		t.Fatal("empty target preflight failed", e)
	}
	legacyEmpty(t, c)
	result, e := legacyimport.Apply(c.Context(), path, opts)
	if e != nil {
		t.Fatal(e)
	}
	if result.AlreadyImported || !reflect.DeepEqual(result.Counts, legacyExpected(legacysnapshot.VariantCurrent)) || result.PlanSHA256 != p.Digest {
		t.Fatal("apply receipt differs from reviewed preflight")
	}
	c.AssertDatabaseCount("households", 1)
	c.AssertDatabaseCount("legacy_imports", 1)
	for table, count := range legacyExpected(legacysnapshot.VariantCurrent) {
		c.AssertDatabaseCount(table, count)
	}
	archived, e := model.Find[models.Person](c.Context(), legacyfixture.ArchivedID)
	if e != nil || archived.ArchivedAt == nil || !archived.ChoreEligible {
		t.Fatal("archival and eligibility flags were conflated", e)
	}
	excluded, e := model.Find[models.Person](c.Context(), legacyfixture.ExcludedID)
	if e != nil || excluded.ArchivedAt != nil || excluded.ChoreEligible {
		t.Fatal("explicit excluded person was reactivated by target defaults", e)
	}
	emptyPhoto, e := db.Table("person_photos").WhereEq("person_id", legacyfixture.ArchivedID).First[models.PersonPhoto](c.Context())
	if e != nil || len(emptyPhoto.Content) != 0 {
		t.Fatal("empty photo was omitted", e)
	}
	emptyHash := sha256.Sum256(nil)
	if emptyPhoto.SHA256 != hex.EncodeToString(emptyHash[:]) {
		t.Fatal("empty photo hash was not retained")
	}
	photo, e := db.Table("person_photos").WhereEq("person_id", legacyfixture.ExcludedID).First[models.PersonPhoto](c.Context())
	if e != nil || !bytes.Equal(photo.Content, legacyfixture.PhotoBytes) {
		t.Fatal("photo bytes changed", e)
	}
	c.AssertDatabaseMissing("person_photos", db.Values{"person_id": legacyfixture.CreatorID})
	c.AssertDatabaseCount("person_photos", 2)
	event, e := model.Find[models.CalendarEvent](c.Context(), legacyfixture.EventID)
	if e != nil || event.EntryKey != legacyfixture.Key(legacyfixture.EventID) || event.Date != "2026-01-31" || event.Repeat != "monthly" || event.EndTime != "" || event.PersonID == nil || *event.PersonID != legacyfixture.CreatorID || event.CreatedByPersonID == nil || *event.CreatedByPersonID != legacyfixture.CreatorID || event.CreatedByName != "Original creator snapshot" || event.OriginalCreatedAt == nil || event.CreatedByAccountID != nil {
		t.Fatal("event recurrence/creator/source key did not persist", e)
	}
	once := legacyState(t, c.Context(), legacyfixture.Key(legacyfixture.OnceID), "once")
	if !once.Done || once.Day != "" || once.CompletedAt != nil || once.CompletedByPersonID != nil || once.CompletedByAccountID != nil || once.CompletedByName != "" {
		t.Fatal("unknown one-time completion gained invented credit, day, actor or time")
	}
	known := legacyState(t, c.Context(), legacyfixture.Key(legacyfixture.RecurringID), "2026-03-07")
	uncredited := legacyState(t, c.Context(), legacyfixture.Key(legacyfixture.RecurringID), "2026-03-08")
	if !known.Done || known.CompletedAt == nil || known.CompletedAt.UTC().Format("2006-01-02") != "2026-03-08" || known.Day != "2026-03-07" || known.CompletedByPersonID == nil || *known.CompletedByPersonID != legacyfixture.ArchivedID || known.CompletedByName != "Historical picker snapshot" {
		t.Fatal("credited local date or actual completer was replaced with UTC/current entry attribution")
	}
	if !uncredited.Done || uncredited.CompletedAt != nil || uncredited.CompletedByPersonID != nil || uncredited.CompletedByName != "" {
		t.Fatal("uncredited done gained the entry's last completer")
	}
	credit, e := model.Find[models.ChoreCredit](c.Context(), legacyfixture.CreditID)
	if e != nil || credit.Day != "2026-03-07" || credit.AssignedPersonID == nil || *credit.AssignedPersonID != legacyfixture.ExcludedID || credit.AssignedPersonName != "Historical assignee snapshot" || credit.PersonName != "Historical picker snapshot" {
		t.Fatal("retained credit lost assignment/completer snapshots", e)
	}
	orphan, e := model.Find[models.ChoreCredit](c.Context(), legacyfixture.OrphanCreditID)
	if e != nil || orphan.EntryKey != legacyfixture.OrphanKey() || orphan.CompletedAt != nil || orphan.PersonID != nil || orphan.PersonName != "" {
		t.Fatal("orphan retained credit gained a fabricated relationship", e)
	}
	c.AssertDatabaseMissing("chore_completions", db.Values{"entry_key": legacyfixture.Key(legacyfixture.ReusedID)})
	if orphan.EntryKey == legacyfixture.Key(legacyfixture.ReusedID) {
		t.Fatal("numeric source ID reuse attached orphan credit to replacement chore")
	}
	picked, e := model.Find[models.ShoppingItem](c.Context(), legacyfixture.PickedID)
	if e != nil || !picked.Done || picked.Quantity != "2 large cartons" || picked.StoreID == nil || *picked.StoreID != legacyfixture.ArchivedStoreID || picked.CreatedByPersonID == nil || *picked.CreatedByPersonID != legacyfixture.CreatorID || picked.CompletedByPersonID == nil || *picked.CompletedByPersonID != legacyfixture.ArchivedID || picked.CreatedByName != "Original creator snapshot" || picked.CompletedByName != "Actual picker snapshot" || picked.CompletedAt == nil || picked.CreatedByAccountID != nil || picked.CompletedByAccountID != nil {
		t.Fatal("shopping picker/store/quantity replaced creator or gained account authority", e)
	}
	unknown, e := model.Find[models.ShoppingItem](c.Context(), legacyfixture.UnknownPickedID)
	if e != nil || !unknown.Done || unknown.CompletedAt != nil || unknown.OriginalCreatedAt != nil || unknown.CompletedByPersonID != nil || unknown.CreatedByPersonID != nil || unknown.CompletedByName != "" {
		t.Fatal("unknown historical pickup was fabricated", e)
	}
	store, e := model.Find[models.ShoppingStore](c.Context(), legacyfixture.ArchivedStoreID)
	if e != nil || store.ArchivedAt == nil {
		t.Fatal("archived shopping store was restored", e)
	}
	activity, e := model.Find[models.EntryActivity](c.Context(), legacyfixture.UnknownActivityID)
	if e != nil || activity.EntryKey != legacyfixture.OrphanKey() || activity.EntryVersion != 0 || activity.OccurredAt != nil || activity.AccountID != nil || activity.PersonID != nil || activity.PersonName != "" {
		t.Fatal("unknown retained activity gained current row version/time/actor", e)
	}
	settings, e := model.Query[models.LegacyImportSetting]().Get(c.Context())
	if e != nil {
		t.Fatal(e)
	}
	byKey := map[string]models.LegacyImportSetting{}
	for _, s := range settings {
		byKey[s.Key] = s
	}
	if byKey[legacyfixture.EmptyTextKey].Blob || !byKey[legacyfixture.EmptyBlobKey].Blob || len(byKey[legacyfixture.EmptyTextKey].Value) != 0 || len(byKey[legacyfixture.EmptyBlobKey].Value) != 0 {
		t.Fatal("empty TEXT/BLOB settings storage type was lost")
	}
	if byKey[legacyfixture.TextKey].Blob || string(byKey[legacyfixture.TextKey].Value) != legacyfixture.TextValue || !byKey[legacyfixture.BlobKey].Blob || !bytes.Equal(byKey[legacyfixture.BlobKey].Value, legacyfixture.SettingBytes) {
		t.Fatal("raw TEXT/BLOB settings were retyped or modified")
	}
	pref, e := model.Query[models.LegacyImportPreference]().WhereEq("person_id", legacyfixture.CreatorID).First(c.Context())
	if e != nil || pref.CalendarMode != "week" {
		t.Fatal("raw legacy calendar mode was not retained privately", e)
	}
	provenance, e := model.Query[models.LegacyImportRecord]().WhereEq("entity", "completions").Get(c.Context())
	if e != nil || len(provenance) != 2 {
		t.Fatal("completion provenance missing", e)
	}
	for _, r := range provenance {
		state, e := model.Find[models.ChoreCompletion](c.Context(), r.TargetID)
		if e != nil || r.TargetID < 1 || r.TargetKey != state.EntryKey || r.Cycle != state.Cycle {
			t.Fatal("completion provenance resolved to wrong generated ID/cycle", e)
		}
	}
	user, e := model.Find[models.User](c.Context(), admin.ID)
	if e != nil || user.PersonID != nil || user.Password != admin.Password || user.Role != models.RoleAdmin {
		t.Fatal("legacy profiles changed target credentials or linked an account", e)
	}
	c.AssertDatabaseCount("users", 1)
	for _, table := range []string{"devices", "weather_locations", "weather_feeds", "sports_settings", "sports_feeds", "jobs"} {
		c.AssertDatabaseCount(table, 0)
	}
	guest := c.NewBrowser().WithoutRedirects()
	guest.Get("/").AssertRedirect("/login")
	browser := c.NewBrowser().ActingAs(&admin)
	browser.Get("/calendar").AssertOK().AssertSee("Default view: Day").AssertDontSee("Default view: Week").AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	raw, _ := json.Marshal(result)
	for _, private := range []string{legacyfixture.PrivateMarker, legacyfixture.TextValue, legacyfixture.TextKey, "Fictional Creator Profile", "Historical picker snapshot", "Fictional milk", path, opts.HouseholdName} {
		if bytes.Contains(raw, []byte(private)) {
			t.Fatal("aggregate import summary leaked private source/target values")
		}
	}
	legacyAssertSource(t, path, opts.SnapshotSHA256, before)
	verified, e := legacyimport.Verify(c.Context(), path, opts)
	if e != nil || !verified.Matches || len(verified.TargetSHA256) != 64 {
		t.Fatal("pristine import did not reconcile with immutable source", e, verified.Differences)
	}
}

func TestLegacyImportAllSupportedVariantsPreserveAbsentEvidenceAndUnanchoredDaily(t *testing.T) {
	for _, variant := range []string{legacysnapshot.VariantBase, legacysnapshot.VariantPeople} {
		t.Run(variant, func(t *testing.T) {
			c, _ := legacyTarget(t)
			path := legacyfixture.New(t, variant)
			opts := legacyOptions(t, path)
			before, _ := os.Stat(path)
			p, e := legacyimport.Prepare(c.Context(), path, opts)
			if e != nil {
				t.Fatal(e)
			}
			result, e := legacyimport.Apply(c.Context(), path, opts)
			if e != nil || !reflect.DeepEqual(result.Counts, legacyExpected(variant)) {
				t.Fatal("supported older variant import/reconciliation failed", e)
			}
			for table, count := range legacyExpected(variant) {
				c.AssertDatabaseCount(table, count)
			}
			event, e := model.Find[models.CalendarEvent](c.Context(), legacyfixture.EventID)
			if e != nil || event.CreatedByPersonID != nil || event.OriginalCreatedAt != nil || event.CreatedByName != "" || event.Repeat != "" {
				t.Fatal("older event gained absent creator/time/recurrence", e)
			}
			chore, e := model.Find[models.Chore](c.Context(), legacyfixture.RecurringID)
			if e != nil || chore.Date != "" || chore.Repeat != "daily" || chore.RepeatEvery != 1 {
				t.Fatal("legacy unanchored daily recurrence changed", e)
			}
			if variant == legacysnapshot.VariantBase {
				if len(event.EntryKey) != 32 || event.EntryKey == "" || event.EntryKey == legacyfixture.Key(legacyfixture.EventID) {
					t.Fatal("base variant did not get a namespace-stable mapped key")
				}
				again, e := legacyimport.Prepare(c.Context(), path, opts)
				if e != nil || again.Digest != p.Digest || again.Events[0].EntryKey != event.EntryKey {
					t.Fatal("base deterministic provenance changed across prepares", e)
				}
			} else {
				if event.EntryKey != legacyfixture.Key(legacyfixture.EventID) {
					t.Fatal("people variant source key was rewritten")
				}
				excluded, e := model.Find[models.Person](c.Context(), legacyfixture.ExcludedID)
				if e != nil || !excluded.ChoreEligible {
					t.Fatal("missing older eligibility did not retain documented default", e)
				}
			}
			pristine, e := legacyimport.Verify(c.Context(), path, opts)
			if e != nil || !pristine.Matches {
				t.Fatal("older supported variant did not reconcile", e, pristine.Differences)
			}
			if _, e = db.Table("calendar_events").WhereEq("id", event.ID).Update(c.Context(), db.Values{"title": "Target older-variant edit stays"}); e != nil {
				t.Fatal(e)
			}
			replay, e := legacyimport.Apply(c.Context(), path, opts)
			if e != nil || !replay.AlreadyImported {
				t.Fatal("older variant replay attempted to reimport target edits", e)
			}
			c.AssertDatabaseHas("calendar_events", db.Values{"id": event.ID, "title": "Target older-variant edit stays"})
			legacyAssertSource(t, path, opts.SnapshotSHA256, before)
		})
	}
}

func TestLegacyImportIdenticalReplayPreservesTargetEditsAndChangedIntentRequiresReconciliation(t *testing.T) {
	c, a := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	first, e := legacyimport.Apply(c.Context(), path, opts)
	if e != nil {
		t.Fatal(e)
	}
	ctx := c.ActingAs(&a).Context()
	if _, e = people.Update(ctx, legacyfixture.CreatorID, 1, "Target renamed profile"); e != nil {
		t.Fatal(e)
	}
	if _, e = shopping.Update(ctx, legacyfixture.PendingID, shopping.Input{Title: "Target item edit stays", Quantity: "3 bags", StoreID: legacyfixture.ActiveStoreID, Version: 1, HouseholdVersion: 1}, shopping.Actor{}); e != nil {
		t.Fatal(e)
	}
	if _, e = households.Update(ctx, households.UpdateInput{Name: "Target home edit stays", Timezone: "America/Chicago", Version: 1}); e != nil {
		t.Fatal(e)
	}
	p, e := legacyimport.Prepare(ctx, path, opts)
	if e != nil {
		t.Fatal(e)
	}
	check, e := legacyimport.CheckTarget(ctx, p)
	if e != nil || !check.AlreadyImported {
		t.Fatal("identical receipt was not recognized after target edits", e)
	}
	again, e := legacyimport.Apply(ctx, path, opts)
	if e != nil || !again.AlreadyImported || again.PlanSHA256 != first.PlanSHA256 {
		t.Fatal("same snapshot replay was not a no-op", e)
	}
	c.AssertDatabaseHas("shopping_items", db.Values{"id": legacyfixture.PendingID, "title": "Target item edit stays", "version": 2})
	c.AssertDatabaseHas("people", db.Values{"id": legacyfixture.CreatorID, "name": "Target renamed profile", "version": 2})
	c.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Target home edit stays", "timezone": "America/Chicago", "version": 2})
	c.AssertDatabaseCount("legacy_imports", 1)
	c.AssertDatabaseCount("entry_activities", 3)
	changed := opts
	changed.HouseholdName = "Changed import intent"
	if _, e = legacyimport.Apply(ctx, path, changed); !errors.Is(e, legacyimport.ErrReconcile) {
		t.Fatal("same namespace changed plan silently merged", e)
	}
	changed = opts
	changed.SourceTimezone = "UTC"
	if _, e = legacyimport.Apply(ctx, path, changed); !errors.Is(e, legacyimport.ErrReconcile) {
		t.Fatal("same namespace changed source timezone silently merged", e)
	}
	changed = opts
	changed.Namespace = "another-source"
	if _, e = legacyimport.Apply(ctx, path, changed); !errors.Is(e, legacyimport.ErrTargetNotEmpty) {
		t.Fatal("new namespace merged into existing household", e)
	}
	legacyfixture.Mutate(t, path, `UPDATE settings SET value='Changed fictional source snapshot' WHERE key='fictional-private-text'`)
	if _, e = legacyimport.Apply(ctx, path, opts); !errors.Is(e, legacysnapshot.ErrExpectedHash) {
		t.Fatal("changed source passed old snapshot guard", e)
	}
	changed = opts
	changed.SnapshotSHA256 = legacyfixture.Digest(t, path)
	if _, e = legacyimport.Apply(ctx, path, changed); !errors.Is(e, legacyimport.ErrReconcile) {
		t.Fatal("changed reviewed source overwrote imported household", e)
	}
	c.AssertDatabaseHas("shopping_items", db.Values{"id": legacyfixture.PendingID, "title": "Target item edit stays", "version": 2})
}

func TestLegacyImportPreconditionsRejectNonemptyOrMalformedTargetsWithoutWrites(t *testing.T) {
	for _, kind := range []string{"household", "orphan-history"} {
		t.Run(kind, func(t *testing.T) {
			c, a := legacyTarget(t)
			path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
			opts := legacyOptions(t, path)
			if kind == "household" {
				_, e := households.Setup(c.ActingAs(&a).Context(), households.SetupInput{Name: "Existing target", Timezone: "UTC"})
				if e != nil {
					t.Fatal(e)
				}
			} else {
				e := model.Create(c.Context(), &models.EntryActivity{EntryKey: legacyfixture.Key(1), Kind: "chore", Action: "removed", Title: "Existing retained target history"})
				if e != nil {
					t.Fatal(e)
				}
			}
			if _, e := legacyimport.Apply(c.Context(), path, opts); !errors.Is(e, legacyimport.ErrTargetNotEmpty) {
				t.Fatal("nonempty target was automatically merged", e)
			}
			c.AssertDatabaseCount("legacy_imports", 0)
			c.AssertDatabaseCount("people", 0)
			c.AssertDatabaseCount("shopping_items", 0)
		})
	}
	for _, query := range []string{`UPDATE entries SET date='FICTIONAL_PRIVATE_IMPORT_MARKER' WHERE id=410`, `UPDATE entries SET created_at='FICTIONAL_PRIVATE_IMPORT_MARKER' WHERE id=410`, `UPDATE entries SET entry_key='FICTIONAL_PRIVATE_IMPORT_MARKER' WHERE id=410`, `UPDATE entries SET repeat='FICTIONAL_PRIVATE_IMPORT_MARKER' WHERE id=410`, `UPDATE entries SET person_id=999999 WHERE id=410`} {
		t.Run("malformed", func(t *testing.T) {
			c, _ := legacyTarget(t)
			path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
			legacyfixture.Mutate(t, path, query)
			opts := legacyimport.Options{Namespace: "synthetic-household-source", SnapshotSHA256: legacyfixture.Digest(t, path), SourceTimezone: "America/New_York", HouseholdName: "Fictional imported household"}
			if _, e := legacyimport.Apply(c.Context(), path, opts); e == nil || strings.Contains(e.Error(), legacyfixture.PrivateMarker) {
				t.Fatal("malformed source accepted or leaked private data")
			}
			legacyEmpty(t, c)
		})
	}
}

func TestLegacyImportTargetFailureAfterPartialInsertsRollsBackAndRedactsDriverDetails(t *testing.T) {
	c, _ := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	before, _ := os.Stat(path)
	const marker = "FICTIONAL_PRIVATE_TARGET_TRIGGER"
	if db.From(c.Context()).Dialect() == db.Postgres {
		_, e := db.Exec(c.Context(), `CREATE FUNCTION synthetic_import_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id=611 AND EXISTS(SELECT 1 FROM households WHERE id=1) AND EXISTS(SELECT 1 FROM shopping_items WHERE id=610) THEN RAISE EXCEPTION 'FICTIONAL_PRIVATE_TARGET_TRIGGER'; END IF; RETURN NEW; END $$`)
		if e != nil {
			t.Fatal("install private synthetic failure function")
		}
		_, e = db.Exec(c.Context(), `CREATE TRIGGER synthetic_import_failure BEFORE INSERT ON shopping_items FOR EACH ROW EXECUTE FUNCTION synthetic_import_failure()`)
		if e != nil {
			t.Fatal("install private synthetic failure trigger")
		}
	} else {
		_, e := db.Exec(c.Context(), `CREATE TRIGGER synthetic_import_failure BEFORE INSERT ON shopping_items WHEN NEW.id=611 AND EXISTS(SELECT 1 FROM households WHERE id=1) AND EXISTS(SELECT 1 FROM shopping_items WHERE id=610) BEGIN SELECT RAISE(ABORT,'FICTIONAL_PRIVATE_TARGET_TRIGGER'); END`)
		if e != nil {
			t.Fatal("install private synthetic failure trigger")
		}
	}
	_, e := legacyimport.Apply(c.Context(), path, opts)
	if !errors.Is(e, legacyimport.ErrTarget) || strings.Contains(e.Error(), marker) || strings.Contains(e.Error(), "INSERT") || strings.Contains(e.Error(), "shopping_items") {
		t.Fatal("partial target failure was not redacted and rolled back")
	}
	legacyEmpty(t, c)
	c.AssertDatabaseCount("users", 1)
	c.AssertDatabaseCount("legacy_import_locks", 1)
	if db.From(c.Context()).Dialect() == db.Postgres {
		if _, e = db.Exec(c.Context(), `DROP TRIGGER synthetic_import_failure ON shopping_items`); e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(c.Context(), `DROP FUNCTION synthetic_import_failure()`); e != nil {
			t.Fatal(e)
		}
	} else {
		if _, e = db.Exec(c.Context(), `DROP TRIGGER synthetic_import_failure`); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = legacyimport.Apply(c.Context(), path, opts); e != nil {
		t.Fatal("clean retry after explicit trigger removal failed", e)
	}
	c.AssertDatabaseCount("legacy_imports", 1)
	legacyAssertSource(t, path, opts.SnapshotSHA256, before)
}

func TestLegacyImportVerifyDetectsChangesWithoutRepairOrPrivateOutput(t *testing.T) {
	cases := []struct {
		name, table string
		change      func(*testing.T, context.Context)
	}{
		{"profile rename", "people", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("people").WhereEq("id", legacyfixture.CreatorID).Update(ctx, db.Values{"name": legacyfixture.PrivateMarker})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"retained credit removal", "chore_credits", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("chore_credits").WhereEq("id", legacyfixture.OrphanCreditID).Delete(ctx)
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"photo bytes", "person_photos", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("person_photos").WhereEq("person_id", legacyfixture.ExcludedID).Update(ctx, db.Values{"content": []byte(legacyfixture.PrivateMarker)})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"raw private setting", "legacy_import_settings", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("legacy_import_settings").WhereEq("key", legacyfixture.TextKey).Update(ctx, db.Values{"value": []byte(legacyfixture.PrivateMarker)})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"new target item", "shopping_items", func(t *testing.T, ctx context.Context) {
			_, e := shopping.Create(ctx, shopping.Input{Key: shopping.NewKey(), Title: legacyfixture.PrivateMarker, HouseholdVersion: 1}, shopping.Actor{})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"completion provenance identity", "legacy_import_records", func(t *testing.T, ctx context.Context) {
			row, e := model.Query[models.LegacyImportRecord]().WhereEq("target_table", "chore_completions").First(ctx)
			if e != nil {
				t.Fatal(e)
			}
			_, e = db.Table("legacy_import_records").WhereEq("id", row.ID).Update(ctx, db.Values{"target_id": int64(999999)})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"receipt source timezone", "legacy_imports", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("legacy_imports").Update(ctx, db.Values{"source_timezone": "UTC"})
			if e != nil {
				t.Fatal(e)
			}
		}},
		{"receipt schema variant", "legacy_imports", func(t *testing.T, ctx context.Context) {
			_, e := db.Table("legacy_imports").Update(ctx, db.Values{"variant": legacysnapshot.VariantBase})
			if e != nil {
				t.Fatal(e)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, a := legacyTarget(t)
			path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
			opts := legacyOptions(t, path)
			if _, e := legacyimport.Apply(c.Context(), path, opts); e != nil {
				t.Fatal(e)
			}
			before, e := legacyimport.Verify(c.Context(), path, opts)
			if e != nil || !before.Matches {
				t.Fatal("pristine fixture did not reconcile", e, before.Differences)
			}
			ctx := c.ActingAs(&a).Context()
			tc.change(t, ctx)
			changed, e := legacyimport.Verify(ctx, path, opts)
			if e != nil || changed.Matches || changed.Differences[tc.table] < 1 || changed.TargetSHA256 == before.TargetSHA256 {
				t.Fatal("verification missed changed target data/provenance", e, changed.Differences)
			}
			replay, e := legacyimport.Apply(ctx, path, opts)
			if tc.table == "legacy_imports" && !errors.Is(e, legacyimport.ErrReconcile) {
				t.Fatal("changed receipt metadata was not rejected", e)
			}
			if tc.table != "legacy_imports" && (e != nil || !replay.AlreadyImported) {
				t.Fatal("same reviewed snapshot attempted a target repair", e)
			}
			again, e := legacyimport.Verify(ctx, path, opts)
			if e != nil || again.Matches || again.TargetSHA256 != changed.TargetSHA256 {
				t.Fatal("verification or replay repaired target edits", e)
			}
			raw, _ := json.Marshal(again)
			for _, private := range []string{legacyfixture.PrivateMarker, legacyfixture.TextValue, legacyfixture.TextKey, "Fictional Creator Profile", "Historical picker snapshot", path, opts.HouseholdName} {
				if bytes.Contains(raw, []byte(private)) {
					t.Fatal("reconciliation leaked private values")
				}
			}
		})
	}
}

func TestLegacyImportConsoleDefaultsToDryRunAndReturnsOnlyAggregateJSON(t *testing.T) {
	c, _ := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	inspect := c.CommandArgs([]string{"homebase:legacy-inspect", "--source", path, "--timezone", opts.SourceTimezone}).AssertSuccessful()
	var report legacysnapshot.Report
	if e := json.Unmarshal([]byte(inspect.Stdout), &report); e != nil || report.SnapshotSHA256 != opts.SnapshotSHA256 || report.Variant != legacysnapshot.VariantCurrent {
		t.Fatal("inspection command did not emit aggregate source JSON")
	}
	args := []string{"homebase:legacy-import", "--source", path, "--timezone", opts.SourceTimezone, "--sha256", opts.SnapshotSHA256, "--namespace", opts.Namespace, "--household", opts.HouseholdName}
	dry := c.CommandArgs(args).AssertSuccessful()
	var output struct {
		Mode   string
		Result legacyimport.Summary
	}
	if e := json.Unmarshal([]byte(dry.Stdout), &output); e != nil || output.Mode != "dry_run" || output.Result.AlreadyImported {
		t.Fatal("default import command was not a reviewable JSON dry run")
	}
	legacyEmpty(t, c)
	applied := c.CommandArgs(append(append([]string{}, args...), "--apply")).AssertSuccessful()
	if e := json.Unmarshal([]byte(applied.Stdout), &output); e != nil || output.Mode != "apply" || output.Result.AlreadyImported {
		t.Fatal("explicit apply command did not persist one reviewed import")
	}
	c.AssertDatabaseCount("legacy_imports", 1)
	verifyArgs := append([]string{"homebase:legacy-verify"}, args[1:]...)
	verified := c.CommandArgs(verifyArgs).AssertSuccessful()
	var reconciliation legacyimport.Reconciliation
	if e := json.Unmarshal([]byte(verified.Stdout), &reconciliation); e != nil || !reconciliation.Matches {
		t.Fatal("verify command did not report pristine match")
	}
	if _, e := db.Table("people").WhereEq("id", legacyfixture.CreatorID).Update(c.Context(), db.Values{"name": legacyfixture.PrivateMarker}); e != nil {
		t.Fatal(e)
	}
	mismatch := c.CommandArgs(verifyArgs).AssertFailed()
	if e := json.Unmarshal([]byte(mismatch.Stdout), &reconciliation); e != nil || reconciliation.Matches || reconciliation.Differences["people"] == 0 {
		t.Fatal("verify mismatch did not emit aggregate differences before failing")
	}
	dryAgain := c.CommandArgs(args).AssertSuccessful()
	if e := json.Unmarshal([]byte(dryAgain.Stdout), &output); e != nil || output.Mode != "dry_run" || !output.Result.AlreadyImported {
		t.Fatal("later command retained earlier --apply state")
	}
	c.AssertDatabaseHas("people", db.Values{"id": legacyfixture.CreatorID, "name": legacyfixture.PrivateMarker})
	for _, result := range []*laraveltest.CommandResult{inspect, dry, applied, verified, mismatch, dryAgain} {
		for _, private := range []string{legacyfixture.PrivateMarker, legacyfixture.TextValue, legacyfixture.TextKey, "Fictional Creator Profile", "Historical picker snapshot", path, opts.HouseholdName} {
			if strings.Contains(result.Stdout+result.Stderr, private) {
				t.Fatal("console output leaked private source values/path/household identity")
			}
		}
	}
}

func TestLegacyImportExplicitOptionsAndCancellationRejectBeforeTargetWrites(t *testing.T) {
	c, _ := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	for _, mutate := range []func(*legacyimport.Options){func(o *legacyimport.Options) { o.Namespace = "" }, func(o *legacyimport.Options) { o.Namespace = "INVALID PRIVATE NAMESPACE" }, func(o *legacyimport.Options) { o.HouseholdName = "" }, func(o *legacyimport.Options) { o.SnapshotSHA256 = "" }, func(o *legacyimport.Options) { o.SnapshotSHA256 = strings.Repeat("0", 64) }, func(o *legacyimport.Options) { o.SourceTimezone = "" }} {
		bad := opts
		mutate(&bad)
		if _, e := legacyimport.Apply(c.Context(), path, bad); e == nil {
			t.Fatal("implicit/mismatched source options accepted")
		}
		legacyEmpty(t, c)
	}
	ctx, cancel := context.WithCancel(c.Context())
	cancel()
	if _, e := legacyimport.Apply(ctx, path, opts); !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled import ignored cancellation", e)
	}
	legacyEmpty(t, c)
}

func TestLegacyImportVerifyActualHashTracksBookkeepingWhileSemanticMatchIgnoresIt(t *testing.T) {
	c, _ := legacyTarget(t)
	path := legacyfixture.New(t, legacysnapshot.VariantCurrent)
	opts := legacyOptions(t, path)
	if _, e := legacyimport.Apply(c.Context(), path, opts); e != nil {
		t.Fatal(e)
	}
	before, e := legacyimport.Verify(c.Context(), path, opts)
	if e != nil || !before.Matches {
		t.Fatal("pristine import did not reconcile", e)
	}
	changedAt := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, e = db.Table("people").WhereEq("id", legacyfixture.CreatorID).Update(c.Context(), db.Values{"created_at": changedAt, "updated_at": changedAt}); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Table("people").WhereEq("id", legacyfixture.ArchivedID).Update(c.Context(), db.Values{"archived_at": changedAt}); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Table("person_photos").WhereEq("person_id", legacyfixture.ExcludedID).Update(c.Context(), db.Values{"imported_at": changedAt}); e != nil {
		t.Fatal(e)
	}
	after, e := legacyimport.Verify(c.Context(), path, opts)
	if e != nil || !after.Matches || after.TargetSHA256 == before.TargetSHA256 {
		t.Fatal("verification conflated semantic equivalence with full actual target identity", e, after.Differences)
	}
	for _, n := range after.Differences {
		if n != 0 {
			t.Fatal("bookkeeping-only change became a source-data mismatch")
		}
	}
	if _, e = db.Table("person_photos").WhereEq("person_id", legacyfixture.ArchivedID).Delete(c.Context()); e != nil {
		t.Fatal(e)
	}
	missing, e := legacyimport.Verify(c.Context(), path, opts)
	if e != nil || missing.Matches || missing.Differences["person_photos"] != 1 {
		t.Fatal("empty photo row was collapsed into absent photo evidence", e, missing.Differences)
	}
}
