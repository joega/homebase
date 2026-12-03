package legacyimport

import (
	"app/models"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"sort"
	"strings"
	"time"
)

// Reconciliation compares normalized first-release data with the same immutable
// source. Only aggregate differences/hashes leave this package; it never repairs
// target records or erases writes made after import.
type Reconciliation struct {
	Source       Summary
	Matches      bool
	Differences  map[string]int
	TargetSHA256 string
}

func Verify(ctx context.Context, path string, opts Options) (Reconciliation, error) {
	p, e := Prepare(ctx, path, opts)
	if e != nil {
		return Reconciliation{}, e
	}
	out := Reconciliation{Source: summary(p), Differences: map[string]int{}}
	e = db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.LegacyImportLock]().WhereEq("id", int64(1)).SharedLock().First(ctx); e != nil {
			return e
		}
		receipt, e := model.Query[models.LegacyImport]().WhereEq("namespace", p.Options.Namespace).First(ctx)
		if db.IsNotFound(e) {
			return ErrReconcile
		}
		if e != nil {
			return e
		}
		if receipt.SnapshotSHA256 != p.Source.SnapshotSHA256 || receipt.SchemaSHA256 != p.Source.SchemaSHA256 || receipt.PlanSHA256 != p.Digest {
			return ErrReconcile
		}
		if _, e = model.Query[models.Household]().WhereEq("id", int64(1)).SharedLock().First(ctx); e != nil {
			return e
		}
		digests := map[string]string{}
		check := func(table string, result comparison) error {
			if result.Err != nil {
				return result.Err
			}
			out.Differences[table] = result.Difference
			digests[table] = result.Digest
			return nil
		}
		compareHouse := []models.Household{p.Household}
		if e = check("households", compareTable(ctx, "households", compareHouse, false)); e != nil {
			return e
		}
		people := make([]models.Person, 0, len(p.People))
		photos := []models.PersonPhoto{}
		for _, v := range p.People {
			row := v.Record
			if v.Archived {
				at := time.Unix(0, 0).UTC()
				row.ArchivedAt = &at
			}
			people = append(people, row)
			if v.PhotoPresent {
				content := v.Photo
				if content == nil {
					content = []byte{}
				}
				hash := sha256.Sum256(content)
				photos = append(photos, models.PersonPhoto{PersonID: row.ID, Content: content, SHA256: hex.EncodeToString(hash[:])})
			}
		}
		stores := make([]models.ShoppingStore, 0, len(p.Stores))
		for _, v := range p.Stores {
			row := v.Record
			if v.Archived {
				at := time.Unix(0, 0).UTC()
				row.ArchivedAt = &at
			}
			stores = append(stores, row)
		}
		if e = check("people", compareTable(ctx, "people", people, false)); e != nil {
			return e
		}
		if e = check("person_photos", compareTable(ctx, "person_photos", photos, false)); e != nil {
			return e
		}
		if e = check("shopping_stores", compareTable(ctx, "shopping_stores", stores, false)); e != nil {
			return e
		}
		if e = check("calendar_events", compareTable(ctx, "calendar_events", p.Events, false)); e != nil {
			return e
		}
		if e = check("chores", compareTable(ctx, "chores", p.Chores, false)); e != nil {
			return e
		}
		if e = check("chore_completions", compareTable(ctx, "chore_completions", p.Completions, true)); e != nil {
			return e
		}
		if e = check("chore_credits", compareTable(ctx, "chore_credits", p.Credits, false)); e != nil {
			return e
		}
		if e = check("shopping_items", compareTable(ctx, "shopping_items", p.Items, false)); e != nil {
			return e
		}
		if e = check("entry_activities", compareTable(ctx, "entry_activities", p.Activities, false)); e != nil {
			return e
		}
		settings := []models.LegacyImportSetting{}
		for _, s := range p.Settings {
			value := s.Value
			if value == nil {
				value = []byte{}
			}
			settings = append(settings, models.LegacyImportSetting{LegacyImportID: receipt.ID, Key: s.Key, Value: value, Blob: s.Blob})
		}
		if e = check("legacy_import_settings", compareTable(ctx, "legacy_import_settings", settings, true)); e != nil {
			return e
		}
		prefs := []models.LegacyImportPreference{}
		for _, v := range p.Preferences {
			prefs = append(prefs, models.LegacyImportPreference{LegacyImportID: receipt.ID, PersonID: v.PersonID, CalendarMode: v.CalendarMode})
		}
		if e = check("legacy_import_preferences", compareTable(ctx, "legacy_import_preferences", prefs, true)); e != nil {
			return e
		}
		records := []models.LegacyImportRecord{}
		for _, v := range p.Records {
			records = append(records, models.LegacyImportRecord{LegacyImportID: receipt.ID, Entity: v.Entity, SourceID: v.SourceID, SourceKey: v.SourceKey, TargetTable: v.TargetTable, TargetID: v.TargetID, TargetKey: v.TargetKey, Cycle: v.Cycle, Payload: v.Payload})
		}
		if e = check("legacy_import_records", compareTable(ctx, "legacy_import_records", records, true)); e != nil {
			return e
		}
		// Generated completion IDs are ignored in the normalized comparison, but
		// provenance must still point to the exact retained key and cycle.
		broken, e := db.Table("legacy_import_records").WhereEq("target_table", "chore_completions").WhereRaw("NOT EXISTS (SELECT 1 FROM chore_completions c WHERE c.id = legacy_import_records.target_id AND c.entry_key = legacy_import_records.target_key AND c.cycle = legacy_import_records.cycle)").Count(ctx)
		if e != nil {
			return e
		}
		out.Differences["legacy_import_records"] += broken
		expectedReceipt := models.LegacyImport{ID: receipt.ID, HouseholdID: 1, Namespace: p.Options.Namespace, SnapshotSHA256: p.Source.SnapshotSHA256, SchemaSHA256: p.Source.SchemaSHA256, PlanSHA256: p.Digest, SourceTimezone: p.Options.SourceTimezone, Variant: p.Source.Variant}
		counts, e := json.Marshal(p.Counts)
		if e != nil {
			return e
		}
		expectedReceipt.Counts = string(counts)
		if e = check("legacy_imports", compareTable(ctx, "legacy_imports", []models.LegacyImport{expectedReceipt}, false)); e != nil {
			return e
		}
		b, e := json.Marshal(digests)
		if e != nil {
			return e
		}
		hash := sha256.Sum256(b)
		out.TargetSHA256 = hex.EncodeToString(hash[:])
		out.Matches = true
		for _, n := range out.Differences {
			if n != 0 {
				out.Matches = false
			}
		}
		return nil
	})
	if e != nil {
		return Reconciliation{}, targetError(ctx, e)
	}
	return out, nil
}

func normalizedHash(value any, precision time.Duration, omitID bool) (string, error) {
	b, e := json.Marshal(value)
	if e != nil {
		return "", ErrTarget
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	var fields map[string]any
	if e = decoder.Decode(&fields); e != nil {
		return "", ErrTarget
	}
	delete(fields, "CreatedAt")
	delete(fields, "UpdatedAt")
	delete(fields, "ImportedAt")
	delete(fields, "created_at")
	delete(fields, "updated_at")
	delete(fields, "imported_at")
	if omitID {
		delete(fields, "ID")
		delete(fields, "id")
	}
	if fields["TargetTable"] == "chore_completions" {
		delete(fields, "TargetID")
	}
	for key, value := range fields {
		if key == "ArchivedAt" || key == "DeletedAt" || key == "archived_at" || key == "deleted_at" {
			fields[key] = value != nil
			continue
		}
		if strings.HasSuffix(key, "At") || strings.HasSuffix(key, "_at") {
			if s, ok := value.(string); ok {
				if at, e := time.Parse(time.RFC3339Nano, s); e == nil {
					fields[key] = at.UTC().Truncate(precision).Format(time.RFC3339Nano)
				}
			}
		}
	}
	b, e = json.Marshal(fields)
	if e != nil {
		return "", ErrTarget
	}
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:]), nil
}

type comparison struct {
	Difference int
	Digest     string
	Err        error
}

func compareTable[T any](ctx context.Context, table string, expected []T, omitID bool) comparison {
	want, actual := map[string]int{}, map[string]int{}
	identities := map[string]int{}
	precision := db.From(ctx).TimePrecision()
	for _, row := range expected {
		hash, e := normalizedHash(comparableRow(row), precision, omitID)
		if e != nil {
			return comparison{Err: e}
		}
		want[hash]++
	}
	// Stream actual private records; no nested query is made inside this cursor.
	for row, e := range db.Table(table).Cursor[T](ctx) {
		if e != nil {
			return comparison{Err: e}
		}
		hash, e := normalizedHash(comparableRow(row), precision, omitID)
		if e != nil {
			return comparison{Err: e}
		}
		actual[hash]++
		raw, e := json.Marshal(comparableRow(row))
		if e != nil {
			return comparison{Err: ErrTarget}
		}
		identity := sha256.Sum256(raw)
		identities[hex.EncodeToString(identity[:])]++
	}
	missing, extra := 0, 0
	for hash, n := range want {
		missing += max(n-actual[hash], 0)
	}
	for hash, n := range actual {
		extra += max(n-want[hash], 0)
	}
	keys := make([]string, 0, len(identities))
	for hash := range identities {
		keys = append(keys, hash)
	}
	sort.Strings(keys)
	inventory := make([]struct {
		Hash  string
		Count int
	}, 0, len(keys))
	for _, hash := range keys {
		inventory = append(inventory, struct {
			Hash  string
			Count int
		}{hash, identities[hash]})
	}
	b, e := json.Marshal(inventory)
	if e != nil {
		return comparison{Err: e}
	}
	digest := sha256.Sum256(b)
	return comparison{Difference: max(missing, extra), Digest: hex.EncodeToString(digest[:])}
}

// SQLite's driver may scan a NOT NULL zero-byte BLOB as nil. Normalize that
// representation only for existing binary rows; absent photo rows remain absent.
func comparableRow(value any) any {
	switch row := value.(type) {
	case models.PersonPhoto:
		if row.Content == nil {
			row.Content = []byte{}
		}
		return row
	case models.LegacyImportSetting:
		if row.Value == nil {
			row.Value = []byte{}
		}
		return row
	default:
		return value
	}
}
