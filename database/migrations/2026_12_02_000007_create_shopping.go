package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createShopping(ctx context.Context) error {
	if e := schema.Create(ctx, "shopping_stores", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("household_id").Constrained().RestrictOnDelete()
		t.BigInteger("version")
		t.String("name").Length(60)
		t.String("name_key").Length(240).Unique()
		t.String("create_key").Length(32).Unique()
		t.String("create_fingerprint").Length(64)
		t.Timestamp("archived_at").Nullable()
		t.Timestamps()
		t.Check("shopping_store_positive_version", "version >= 1")
	}); e != nil {
		return e
	}
	return schema.Create(ctx, "shopping_items", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("household_id").Constrained().RestrictOnDelete()
		t.BigInteger("version")
		t.String("entry_key").Length(32).Unique()
		t.String("create_fingerprint").Length(64)
		t.String("title").Length(120)
		t.String("quantity").Length(80)
		t.ForeignID("store_id").Nullable().References("shopping_stores").RestrictOnDelete()
		t.Boolean("done")
		t.ForeignID("created_by_account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("created_by_person_id").Nullable().References("people").RestrictOnDelete()
		t.ForeignID("completed_by_account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("completed_by_person_id").Nullable().References("people").RestrictOnDelete()
		t.String("created_by_name").Length(80)
		t.String("completed_by_name").Length(80)
		t.Timestamp("original_created_at").Nullable()
		t.Timestamp("completed_at").Nullable()
		t.Timestamp("deleted_at").Nullable()
		t.Timestamps()
		t.Check("shopping_item_positive_version", "version >= 1")
	})
}
