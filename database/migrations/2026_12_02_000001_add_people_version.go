package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPeopleVersion(ctx context.Context) error {
	return schema.Alter(ctx, "people", func(table *schema.Blueprint) {
		table.BigInteger("version").Default(1)
	})
}
