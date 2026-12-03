package shopping

import (
	"context"
	"strings"

	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func lockStore(ctx context.Context, id int64) (models.ShoppingStore, error) {
	return model.Query[models.ShoppingStore]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
}
func storeName(ctx context.Context, name string, previous int64) error {
	if !textValid(name, 60, true) {
		return field("name", "Use a store name between 1 and 60 characters.")
	}
	old, e := model.Query[models.ShoppingStore]().WhereEq("name_key", strings.ToLower(name)).First(ctx)
	if e == nil && old.ID != previous {
		return field("name", "A store with this name already exists, including archived stores.")
	}
	if e != nil && !db.IsNotFound(e) {
		return e
	}
	return nil
}
func StoreCreate(ctx context.Context, in StoreInput) (models.ShoppingStore, error) {
	if e := auth.Authorize(ctx, models.ManageHousehold()); e != nil {
		return models.ShoppingStore{}, e
	}
	in.Name = strings.TrimSpace(in.Name)
	if !keyValid(in.Key) {
		return models.ShoppingStore{}, field("key", "Load a new store form before saving.")
	}
	intent := in
	intent.Version = 0
	hash := fingerprint(struct {
		Input     StoreInput
		AccountID int64
	}{intent, models.CurrentUser(ctx).ID})
	var out models.ShoppingStore
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.ShoppingStore]().WhereEq("create_key", in.Key).First(ctx)
		if e == nil {
			if old.CreateFingerprint != hash {
				return ErrConflict
			}
			out = old
			return nil
		}
		if !db.IsNotFound(e) {
			return e
		}
		if h.Version != in.HouseholdVersion {
			return ErrConflict
		}
		if e = storeName(ctx, in.Name, 0); e != nil {
			return e
		}
		out = models.ShoppingStore{HouseholdID: 1, Version: 1, Name: in.Name, NameKey: strings.ToLower(in.Name), CreateKey: in.Key, CreateFingerprint: hash}
		return model.Create(ctx, &out)
	})
	return out, e
}
func StoreUpdate(ctx context.Context, id int64, in StoreInput) (models.ShoppingStore, error) {
	if e := auth.Authorize(ctx, models.ManageHousehold()); e != nil {
		return models.ShoppingStore{}, e
	}
	in.Name = strings.TrimSpace(in.Name)
	var out models.ShoppingStore
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := lockStore(ctx, id)
		if e != nil {
			return e
		}
		if old.Version != in.Version || h.Version != in.HouseholdVersion {
			return ErrConflict
		}
		if e = storeName(ctx, in.Name, id); e != nil {
			return e
		}
		n, e := model.Query[models.ShoppingStore]().WhereEq("id", id).WhereEq("version", in.Version).Update(ctx, db.Values{"name": in.Name, "name_key": strings.ToLower(in.Name), "version": db.Raw("version + 1")})
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		out, e = model.Find[models.ShoppingStore](ctx, id)
		return e
	})
	return out, e
}
func SetStoreArchived(ctx context.Context, id, version, householdVersion int64, archived bool) error {
	if e := auth.Authorize(ctx, models.ManageHousehold()); e != nil {
		return e
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := lockStore(ctx, id)
		if e != nil {
			return e
		}
		if h.Version != householdVersion || old.Version != version {
			return ErrConflict
		}
		if (old.ArchivedAt != nil) == archived {
			return nil
		}
		values := db.Values{"archived_at": nil, "version": db.Raw("version + 1")}
		if archived {
			values["archived_at"] = date.Now(ctx).UTC()
		}
		n, e := model.Query[models.ShoppingStore]().WhereEq("id", id).WhereEq("version", version).Update(ctx, values)
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		return nil
	})
}
