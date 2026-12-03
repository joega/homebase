//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	"app/models"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

// Historical migrations must create/read only the columns available at their
// baseline. Current Person gains later fields and must not build an old fixture.
type historicalPerson struct {
	ID, HouseholdID, Version int64
	Name                     string
	ArchivedAt               *time.Time
	CreatedAt, UpdatedAt     time.Time
}

func migrationProfile(t *testing.T, ctx context.Context, owner models.User) historicalPerson {
	t.Helper()
	var id int64
	err := db.Transaction(ctx, func(ctx context.Context) error {
		at := date.Now(ctx).UTC()
		var err error
		id, err = db.Table("people").InsertGetID(ctx, db.Values{"household_id": int64(1), "name": owner.Name, "version": int64(1), "archived_at": nil, "created_at": at, "updated_at": at})
		if err != nil {
			return err
		}
		n, err := db.Table("users").WhereEq("id", owner.ID).Update(ctx, db.Values{"person_id": id, "updated_at": at})
		if err != nil {
			return err
		}
		if n != 1 {
			t.Fatal("historical fixture failed to link its account")
		}
		return nil
	})
	checked(t, "create and link historical household person", err)
	return migrationPerson(t, ctx, id)
}
func migrationPerson(t *testing.T, ctx context.Context, id int64) historicalPerson {
	t.Helper()
	p, err := db.Table("people").Select("id", "household_id", "version", "name", "archived_at", "created_at", "updated_at").WhereEq("id", id).First[historicalPerson](ctx)
	checked(t, "read historical person columns", err)
	return p
}
func migrationArchivePerson(t *testing.T, ctx context.Context, p historicalPerson) historicalPerson {
	t.Helper()
	at := date.Now(ctx).UTC()
	n, err := db.Table("people").WhereEq("id", p.ID).WhereEq("version", p.Version).Update(ctx, db.Values{"archived_at": at, "updated_at": at, "version": db.Raw("version + 1")})
	checked(t, "archive historical person fixture", err)
	if n != 1 {
		t.Fatal("historical person archive lost its CAS")
	}
	return migrationPerson(t, ctx, p.ID)
}
