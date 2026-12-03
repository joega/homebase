package shopping

import (
	"context"
	"strconv"

	"app/devices"
	"app/models"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type storeScope struct {
	kind  string
	store models.ShoppingStore
}

func (s storeScope) matches(i models.ShoppingItem) bool {
	return s.kind == "all" || s.kind == "none" && i.StoreID == nil || s.kind == "store" && i.StoreID != nil && *i.StoreID == s.store.ID
}
func parseScope(ctx context.Context, scope string) (storeScope, error) {
	if scope == "all" || scope == "none" {
		return storeScope{kind: scope}, nil
	}
	id, e := strconv.ParseInt(scope, 10, 64)
	if e != nil || id < 1 || strconv.FormatInt(id, 10) != scope {
		return storeScope{}, field("store", "Choose All stores, Any store, or an available store.")
	}
	s, e := model.Query[models.ShoppingStore]().WhereEq("household_id", int64(1)).WhereEq("id", id).First(ctx)
	if e != nil {
		if db.IsNotFound(e) {
			return storeScope{}, field("store", "This store is no longer available.")
		}
		return storeScope{}, e
	}
	return storeScope{kind: "store", store: s}, nil
}
func Stores(ctx context.Context, includeArchived bool) ([]models.ShoppingStore, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return nil, e
	}
	return stores(ctx, includeArchived)
}
func stores(ctx context.Context, includeArchived bool) ([]models.ShoppingStore, error) {
	q := model.Query[models.ShoppingStore]().WhereEq("household_id", int64(1)).OrderBy("name_key").OrderBy("id")
	if !includeArchived {
		q = q.WhereNull("archived_at")
	}
	return q.Get(ctx)
}
func Find(ctx context.Context, id int64) (models.ShoppingItem, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return models.ShoppingItem{}, e
	}
	return model.Query[models.ShoppingItem]().WhereEq("household_id", int64(1)).WhereNull("deleted_at").Find(ctx, id)
}
func Read(ctx context.Context, scope string) (Board, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return Board{}, e
	}
	var out Board
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := model.Query[models.Household]().WhereEq("id", int64(1)).SharedLock().First(ctx)
		if e != nil {
			return e
		}
		s, e := parseScope(ctx, scope)
		if e != nil {
			return e
		}
		all, e := stores(ctx, true)
		if e != nil {
			return e
		}
		out = Board{Timezone: h.Timezone, Scope: scope, ScopeName: "All stores", HouseholdVersion: h.Version, ReadAt: date.Now(ctx), Stores: all, Groups: []Group{}, Captured: []ItemVersion{}}
		if s.kind == "none" {
			out.ScopeName = "Any store"
		}
		if s.kind == "store" {
			out.ScopeName = s.store.Name
		}
		q := model.Query[models.ShoppingItem]().WhereEq("household_id", int64(1)).WhereNull("deleted_at")
		if s.kind == "none" {
			q = q.WhereNull("store_id")
		}
		if s.kind == "store" {
			q = q.WhereEq("store_id", s.store.ID)
		}
		rows, e := q.OrderBy("id").Limit(1001).Get(ctx)
		if e != nil {
			return e
		}
		if len(rows) > 1000 {
			return ErrCapacity
		}
		indices := map[int64]int{}
		addGroup := func(id int64, name string, archived bool) {
			var ptr *int64
			if id != 0 {
				v := id
				ptr = &v
			}
			indices[id] = len(out.Groups)
			out.Groups = append(out.Groups, Group{Name: name, StoreID: ptr, Archived: archived, Pending: []Item{}, Picked: []Item{}})
		}
		if s.kind != "store" {
			addGroup(0, "Any store", false)
		}
		for _, store := range all {
			if s.kind == "all" || s.kind == "store" && store.ID == s.store.ID {
				addGroup(store.ID, store.Name, store.ArchivedAt != nil)
			}
		}
		for _, r := range rows {
			id := int64(0)
			if r.StoreID != nil {
				id = *r.StoreID
			}
			index, ok := indices[id]
			if !ok {
				return field("store", "An item refers to an unavailable store.")
			}
			group := &out.Groups[index]
			item := Item{Record: r, StoreName: group.Name}
			if r.Done {
				group.Picked = append(group.Picked, item)
				out.PickedCount++
				out.Captured = append(out.Captured, ItemVersion{ID: r.ID, Version: r.Version, Key: r.EntryKey})
			} else {
				group.Pending = append(group.Pending, item)
				out.PendingCount++
			}
		}
		return nil
	})
	return out, e
}
