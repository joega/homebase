package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createHouseholdIdentity(ctx context.Context) error {
	if err := schema.Create(ctx, "households", func(table *schema.Blueprint) {
		table.BigInteger("id").Primary()
		table.String("name").Length(80)
		table.String("timezone")
		table.BigInteger("version").Default(1)
		table.Timestamps()
		table.Check("households_singleton", "id = 1")
		table.Check("households_positive_version", "version >= 1")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "people", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("household_id").Index().Constrained().RestrictOnDelete()
		table.String("name").Length(80)
		table.Timestamp("archived_at").Nullable()
		table.Timestamps()
	}); err != nil {
		return err
	}
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Enum("role", "admin", "member").Default("member")
		table.ForeignID("person_id").Nullable().Unique().References("people").NullOnDelete()
	})
}
