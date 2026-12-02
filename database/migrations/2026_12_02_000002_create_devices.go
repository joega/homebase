package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDevices(ctx context.Context) error {
	return schema.Create(ctx, "devices", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("household_id").Index().Constrained().RestrictOnDelete()
		table.String("name").Length(80)
		table.String("token_hash").Length(64).Unique()
		table.String("pairing_code").Length(8)
		table.Enum("state", "pending", "approved", "revoked")
		table.Boolean("allow_attribution").Default(false)
		table.BigInteger("version").Default(1)
		table.Enum("layout", "auto", "personal", "display").Default("auto")
		table.BigInteger("preferences_version").Default(1)
		table.Timestamp("requested_at")
		table.Timestamp("pending_until")
		table.Timestamp("expires_at")
		table.ForeignID("approved_by").Nullable().References("users").NullOnDelete()
		table.Timestamp("approved_at").Nullable()
		table.Timestamp("revoked_at").Nullable()
		table.Timestamps()
		table.Check("devices_positive_version", "version >= 1")
		table.Check("devices_positive_preferences_version", "preferences_version >= 1")
	})
}
