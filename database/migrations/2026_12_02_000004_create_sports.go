package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createSports(ctx context.Context) error {
	if e := schema.Create(ctx, "sports_settings", func(t *schema.Blueprint) {
		t.BigInteger("id").Primary()
		t.ForeignID("household_id").Unique().Constrained().RestrictOnDelete()
		t.BigInteger("version")
		t.Text("followed")
		t.Text("favorites")
		t.Timestamps()
		t.Check("sports_settings_singleton", "id = 1")
		t.Check("sports_settings_version", "version >= 1")
	}); e != nil {
		return e
	}
	return schema.Create(ctx, "sports_feeds", func(t *schema.Blueprint) {
		t.ID()
		t.String("key").Length(64).Unique()
		t.Text("request")
		t.String("kind")
		t.String("league")
		t.Text("payload")
		t.Timestamp("fetched_at").Nullable()
		t.Timestamp("fresh_until").Nullable()
		t.Timestamp("expires_at").Nullable()
		t.Timestamp("desired_until")
		t.Timestamp("next_attempt_at")
		t.BigInteger("failure_count").Default(0)
		t.String("last_error")
		t.String("lease_token")
		t.Timestamp("lease_until").Nullable()
		t.Timestamps()
		t.Index("desired_until", "next_attempt_at")
		t.Check("sports_feed_failure_count", "failure_count >= 0")
	})
}
