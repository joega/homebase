package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createChores(ctx context.Context) error {
	if e := schema.Alter(ctx, "people", func(t *schema.Blueprint) { t.Boolean("chore_eligible").Default(true) }); e != nil {
		return e
	}
	if e := schema.Create(ctx, "chores", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("household_id").Constrained().RestrictOnDelete()
		t.BigInteger("version")
		t.String("entry_key").Length(32).Unique()
		t.String("create_fingerprint").Length(64)
		t.String("title").Length(120)
		t.String("routine")
		t.String("date").Length(10)
		t.String("repeat")
		t.Integer("repeat_every")
		t.Integer("repeat_days")
		t.String("repeat_until").Length(10)
		t.ForeignID("person_id").Nullable().References("people").RestrictOnDelete()
		t.String("person_name").Length(80)
		t.ForeignID("created_by_account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("created_by_person_id").Nullable().References("people").RestrictOnDelete()
		t.String("created_by_name").Length(80)
		t.Timestamp("original_created_at").Nullable()
		t.Timestamp("deleted_at").Nullable()
		t.Timestamps()
		t.Check("chore_positive_version", "version >= 1")
		t.Check("chore_repeat_interval", "repeat_every >= 1 AND repeat_every <= 99")
		t.Check("chore_repeat_days", "repeat_days >= 0 AND repeat_days <= 127")
	}); e != nil {
		return e
	}
	if e := schema.Create(ctx, "chore_completions", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("chore_id").Constrained().RestrictOnDelete()
		t.String("entry_key").Length(32)
		t.String("cycle").Length(10)
		t.String("day").Length(10)
		t.BigInteger("version")
		t.Boolean("done")
		t.ForeignID("completed_by_account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("completed_by_person_id").Nullable().References("people").RestrictOnDelete()
		t.String("completed_by_name").Length(80)
		t.Timestamp("completed_at").Nullable()
		t.Timestamps()
		t.Unique("entry_key", "cycle")
		t.Check("chore_completion_version", "version >= 1")
	}); e != nil {
		return e
	}
	return schema.Create(ctx, "chore_credits", func(t *schema.Blueprint) {
		t.ID()
		t.String("entry_key").Length(32)
		t.String("cycle").Length(10)
		t.String("day").Length(10).Index()
		t.String("title").Length(120)
		t.ForeignID("person_id").Nullable().References("people").RestrictOnDelete()
		t.String("person_name").Length(80)
		t.ForeignID("assigned_person_id").Nullable().References("people").RestrictOnDelete()
		t.String("assigned_person_name").Length(80)
		t.Timestamp("completed_at").Nullable()
		t.Unique("entry_key", "cycle")
	})
}
