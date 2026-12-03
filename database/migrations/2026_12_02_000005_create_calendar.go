package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createCalendar(ctx context.Context) error {
	if e := schema.Create(ctx, "calendar_events", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("household_id").Constrained().RestrictOnDelete()
		t.BigInteger("version")
		t.String("entry_key").Length(32).Unique()
		t.String("create_fingerprint").Length(64)
		t.String("title").Length(120)
		t.String("date").Length(10).Index()
		t.String("start_time").Length(5)
		t.String("end_time").Length(5)
		t.String("location").Length(160)
		t.String("repeat")
		t.String("repeat_until").Length(10)
		t.Integer("repeat_every")
		t.Integer("repeat_days")
		t.ForeignID("person_id").Nullable().References("people").RestrictOnDelete()
		t.String("person_name").Length(80)
		t.ForeignID("created_by_account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("created_by_person_id").Nullable().References("people").RestrictOnDelete()
		t.String("created_by_name").Length(80)
		t.Timestamp("original_created_at").Nullable()
		t.Timestamp("deleted_at").Nullable().Index()
		t.Timestamps()
		t.Check("calendar_positive_version", "version >= 1")
		t.Check("calendar_repeat_interval", "repeat_every >= 1 AND repeat_every <= 99")
		t.Check("calendar_repeat_mask", "repeat_days >= 0 AND repeat_days <= 127")
	}); e != nil {
		return e
	}
	return schema.Create(ctx, "entry_activities", func(t *schema.Blueprint) {
		t.ID()
		t.String("entry_key").Length(32).Index()
		t.String("kind")
		t.String("action")
		t.String("cycle").Default("")
		t.String("title").Length(120)
		t.BigInteger("entry_version")
		t.ForeignID("account_id").Nullable().References("users").RestrictOnDelete()
		t.ForeignID("person_id").Nullable().References("people").RestrictOnDelete()
		t.String("person_name").Length(80)
		t.Timestamp("occurred_at").Nullable().Index()
	})
}
