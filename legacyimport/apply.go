package legacyimport

import (
	"app/models"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// CheckTarget is a passive preflight. Apply repeats this check under its write
// lock; a dry run is never authorization to merge later target changes.
func CheckTarget(ctx context.Context, p Plan) (Summary, error) {
	out := summary(p)
	e := db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.LegacyImportLock]().WhereEq("id", int64(1)).SharedLock().First(ctx); e != nil {
			return e
		}
		replay, e := targetState(ctx, p)
		out.AlreadyImported = replay
		return e
	})
	if e != nil {
		return Summary{}, targetError(ctx, e)
	}
	return out, nil
}

// Apply finalizes the guarded source read and validates every source record
// before acquiring the target lock or writing household state.
func Apply(ctx context.Context, path string, opts Options) (Summary, error) {
	p, e := Prepare(ctx, path, opts)
	if e != nil {
		return Summary{}, e
	}
	return applyPlan(ctx, p)
}
func applyPlan(ctx context.Context, p Plan) (Summary, error) {
	want, e := planDigest(p)
	if e != nil || want != p.Digest {
		return Summary{}, ErrValidation
	}
	out := summary(p)
	e = db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.LegacyImportLock]().WhereEq("id", int64(1)).LockForUpdate().First(ctx); e != nil {
			return e
		}
		replay, e := targetState(ctx, p)
		if e != nil {
			return e
		}
		if replay {
			out.AlreadyImported = true
			return nil
		}
		now := date.Now(ctx).UTC()
		household := p.Household
		if e = model.Create(ctx, &household); e != nil {
			return e
		}
		for _, row := range p.People {
			person := row.Record
			if row.Archived {
				person.ArchivedAt = &now
			}
			if e = model.Create(ctx, &person); e != nil {
				return e
			}
			// Person's default=true applies to new app profiles, while imported false
			// is explicit. Do not let a zero Go bool reactivate excluded people.
			if !row.Record.ChoreEligible {
				if _, e = model.Query[models.Person]().WhereEq("id", person.ID).Update(ctx, db.Values{"chore_eligible": false}); e != nil {
					return e
				}
			}
			if row.PhotoPresent {
				content := row.Photo
				if content == nil {
					content = []byte{}
				}
				hash := sha256.Sum256(content)
				photo := models.PersonPhoto{PersonID: person.ID, Content: content, SHA256: hex.EncodeToString(hash[:]), ImportedAt: now}
				if e = db.Table("person_photos").Insert(ctx, db.Values{"person_id": photo.PersonID, "content": photo.Content, "sha256": photo.SHA256, "imported_at": photo.ImportedAt}); e != nil {
					return e
				}
			}
		}
		for _, row := range p.Stores {
			store := row.Record
			if row.Archived {
				store.ArchivedAt = &now
			}
			if e = model.Create(ctx, &store); e != nil {
				return e
			}
		}
		for _, v := range p.Events {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, v := range p.Chores {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, v := range p.Completions {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, v := range p.Credits {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, v := range p.Items {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, v := range p.Activities {
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		counts, e := json.Marshal(p.Counts)
		if e != nil {
			return e
		}
		receipt := models.LegacyImport{HouseholdID: 1, Namespace: p.Options.Namespace, SnapshotSHA256: p.Source.SnapshotSHA256, SchemaSHA256: p.Source.SchemaSHA256, PlanSHA256: p.Digest, SourceTimezone: p.Options.SourceTimezone, Variant: p.Source.Variant, Counts: string(counts), CreatedAt: now}
		if e = model.Create(ctx, &receipt); e != nil {
			return e
		}
		for _, row := range p.Settings {
			value := row.Value
			if value == nil {
				value = []byte{}
			}
			v := models.LegacyImportSetting{LegacyImportID: receipt.ID, Key: row.Key, Value: value, Blob: row.Blob}
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, row := range p.Preferences {
			v := models.LegacyImportPreference{LegacyImportID: receipt.ID, PersonID: row.PersonID, CalendarMode: row.CalendarMode}
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		for _, row := range p.Records {
			if row.TargetTable == "chore_completions" && row.TargetID == 0 {
				state, e := model.Query[models.ChoreCompletion]().WhereEq("entry_key", row.TargetKey).WhereEq("cycle", row.Cycle).First(ctx)
				if e != nil {
					return e
				}
				row.TargetID = state.ID
			}
			v := models.LegacyImportRecord{LegacyImportID: receipt.ID, Entity: row.Entity, SourceID: row.SourceID, SourceKey: row.SourceKey, TargetTable: row.TargetTable, TargetID: row.TargetID, TargetKey: row.TargetKey, Cycle: row.Cycle, Payload: row.Payload}
			if e = model.Create(ctx, &v); e != nil {
				return e
			}
		}
		if e = verifyCounts(ctx, p); e != nil {
			return e
		}
		return resetSequences(ctx)
	})
	if e != nil {
		return Summary{}, targetError(ctx, e)
	}
	return out, nil
}
func targetState(ctx context.Context, p Plan) (bool, error) {
	old, e := model.Query[models.LegacyImport]().WhereEq("namespace", p.Options.Namespace).First(ctx)
	if e == nil {
		counts, e := json.Marshal(p.Counts)
		if e != nil {
			return false, e
		}
		if old.SnapshotSHA256 != p.Source.SnapshotSHA256 || old.SchemaSHA256 != p.Source.SchemaSHA256 || old.PlanSHA256 != p.Digest || old.SourceTimezone != p.Options.SourceTimezone || old.Variant != p.Source.Variant || old.HouseholdID != 1 || old.Counts != string(counts) {
			return false, ErrReconcile
		}
		return true, nil
	}
	if !db.IsNotFound(e) {
		return false, e
	}
	for _, table := range []string{"households", "people", "person_photos", "devices", "calendar_events", "chores", "chore_completions", "chore_credits", "entry_activities", "shopping_stores", "shopping_items", "weather_locations", "weather_feeds", "sports_settings", "sports_feeds", "legacy_imports", "legacy_import_records", "legacy_import_settings", "legacy_import_preferences"} {
		n, e := db.Table(table).Count(ctx)
		if e != nil {
			return false, e
		}
		if n != 0 {
			return false, ErrTargetNotEmpty
		}
	}
	linked, e := db.Table("users").WhereNotNull("person_id").Count(ctx)
	if e != nil {
		return false, e
	}
	if linked != 0 {
		return false, ErrTargetNotEmpty
	}
	return false, nil
}
func verifyCounts(ctx context.Context, p Plan) error {
	counts := map[string]int{"households": 1, "people": len(p.People), "calendar_events": len(p.Events), "chores": len(p.Chores), "chore_completions": len(p.Completions), "chore_credits": len(p.Credits), "shopping_stores": len(p.Stores), "shopping_items": len(p.Items), "entry_activities": len(p.Activities), "legacy_imports": 1, "legacy_import_records": len(p.Records), "legacy_import_settings": len(p.Settings), "legacy_import_preferences": len(p.Preferences)}
	photos := 0
	for _, p := range p.People {
		if p.PhotoPresent {
			photos++
		}
	}
	counts["person_photos"] = photos
	for table, want := range counts {
		n, e := db.Table(table).Count(ctx)
		if e != nil {
			return e
		}
		if n != want {
			return ErrTarget
		}
	}
	return nil
}
func resetSequences(ctx context.Context) error {
	if db.From(ctx).Dialect() != db.Postgres {
		return nil
	}
	// Explicit source IDs do not advance PostgreSQL identity sequences. Only
	// static application table names are interpolated; all data stays bound.
	for _, table := range []string{"people", "calendar_events", "chores", "chore_completions", "chore_credits", "shopping_stores", "shopping_items", "entry_activities", "legacy_imports", "legacy_import_records", "legacy_import_settings", "legacy_import_preferences"} {
		if _, e := db.Exec(ctx, "SELECT setval(pg_get_serial_sequence(?, 'id'), COALESCE((SELECT MAX(id) FROM "+table+"), 1), EXISTS(SELECT 1 FROM "+table+"))", table); e != nil {
			return e
		}
	}
	return nil
}
func targetError(ctx context.Context, e error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, known := range []error{ErrTargetNotEmpty, ErrReconcile, ErrValidation} {
		if errors.Is(e, known) {
			return known
		}
	}
	return ErrTarget
}
