package migrations

import (
	"context"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createLegacyImport(ctx context.Context) error {
	if e := schema.Create(ctx, "legacy_import_locks", func(t *schema.Blueprint) {
		t.BigInteger("id").Primary()
		t.Check("legacy_import_single_lock", "id = 1")
	}); e != nil {
		return e
	}
	if e := db.Table("legacy_import_locks").Insert(ctx, db.Values{"id": int64(1)}); e != nil {
		return e
	}
	if e := schema.Create(ctx, "legacy_imports", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("household_id").Constrained().RestrictOnDelete()
		t.String("namespace").Length(80).Unique()
		t.String("snapshot_sha256").Length(64)
		t.String("schema_sha256").Length(64)
		t.String("plan_sha256").Length(64)
		t.String("source_timezone")
		t.String("variant")
		t.Text("counts")
		t.Timestamp("created_at")
	}); e != nil {
		return e
	}
	if e := schema.Create(ctx, "legacy_import_records", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("legacy_import_id").Constrained().RestrictOnDelete()
		t.String("entity")
		t.BigInteger("source_id")
		t.Text("source_key")
		t.String("target_table")
		t.BigInteger("target_id")
		t.String("target_key").Length(32)
		t.String("cycle").Length(10)
		t.Text("payload")
		t.Index("legacy_import_id", "entity", "source_id")
	}); e != nil {
		return e
	}
	if e := schema.Create(ctx, "legacy_import_settings", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("legacy_import_id").Constrained().RestrictOnDelete()
		t.Text("key")
		t.Binary("value")
		t.Boolean("blob")
	}); e != nil {
		return e
	}
	if e := schema.Create(ctx, "legacy_import_preferences", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("legacy_import_id").Constrained().RestrictOnDelete()
		t.ForeignID("person_id").References("people").RestrictOnDelete()
		t.String("calendar_mode")
	}); e != nil {
		return e
	}
	return schema.Create(ctx, "person_photos", func(t *schema.Blueprint) {
		t.ForeignID("person_id").Primary().References("people").RestrictOnDelete()
		t.Binary("content")
		t.String("sha256").Length(64)
		t.Timestamp("imported_at")
	})
}
