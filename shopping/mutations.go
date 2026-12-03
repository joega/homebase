package shopping

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"app/attribution"
	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

func NewKey() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func keyValid(key string) bool {
	b, e := hex.DecodeString(key)
	return e == nil && len(b) == 16 && key == strings.ToLower(key)
}
func requireWrite(ctx context.Context) error {
	if models.CurrentUser(ctx) == nil {
		return auth.ErrUnauthenticated
	}
	return nil
}
func field(name, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: name, Messages: []string{message}}}}
}
func textValid(s string, max int, required bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max || required && s == "" {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}
func fingerprint(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func normalized(in Input) Input {
	in.Title = strings.TrimSpace(in.Title)
	in.Quantity = strings.TrimSpace(in.Quantity)
	return in
}
func validate(in Input) error {
	if !textValid(in.Title, 120, true) {
		return field("title", "Use a title between 1 and 120 characters.")
	}
	if !textValid(in.Quantity, 80, false) {
		return field("quantity", "Use a quantity of at most 80 characters.")
	}
	if in.StoreID < 0 {
		return field("store_id", "Choose an available store or Any store.")
	}
	return nil
}
func lockHousehold(ctx context.Context) (models.Household, error) {
	return model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx)
}
func lockItem(ctx context.Context, id int64) (models.ShoppingItem, error) {
	return model.Query[models.ShoppingItem]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
}
func storeAssignment(ctx context.Context, id int64, previous *int64) (*int64, error) {
	if id == 0 {
		return nil, nil
	}
	s, e := model.Query[models.ShoppingStore]().WhereEq("household_id", int64(1)).WhereEq("id", id).SharedLock().First(ctx)
	if e != nil {
		if db.IsNotFound(e) {
			return nil, field("store_id", "Choose an available store or Any store.")
		}
		return nil, e
	}
	if s.ArchivedAt != nil && (previous == nil || *previous != id) {
		return nil, field("store_id", "Archived stores cannot receive new items.")
	}
	return &s.ID, nil
}
func activity(ctx context.Context, item models.ShoppingItem, action string, who attribution.ActorSnapshot) error {
	at := date.Now(ctx).UTC()
	accountID := who.AccountID
	return model.Create(ctx, &models.EntryActivity{EntryKey: item.EntryKey, Kind: "shopping", Action: action, Title: item.Title, EntryVersion: item.Version, AccountID: &accountID, PersonID: who.PersonID, PersonName: who.Name, OccurredAt: &at})
}
func change(ctx context.Context, old models.ShoppingItem, values db.Values) (models.ShoppingItem, error) {
	values["version"] = db.Raw("version + 1")
	n, e := model.Query[models.ShoppingItem]().WhereEq("household_id", int64(1)).WhereEq("id", old.ID).WhereEq("version", old.Version).WhereNull("deleted_at").Update(ctx, values)
	if e != nil {
		return models.ShoppingItem{}, e
	}
	if n != 1 {
		return models.ShoppingItem{}, ErrConflict
	}
	return model.Find[models.ShoppingItem](ctx, old.ID)
}
func Create(ctx context.Context, in Input, actor Actor) (models.ShoppingItem, error) {
	if e := requireWrite(ctx); e != nil {
		return models.ShoppingItem{}, e
	}
	in = normalized(in)
	if !keyValid(in.Key) {
		return models.ShoppingItem{}, field("key", "Load a new shopping form before saving.")
	}
	intent := in
	intent.Version = 0
	hash := fingerprint(struct {
		Input     Input
		Actor     Actor
		AccountID int64
	}{intent, actor, models.CurrentUser(ctx).ID})
	var out models.ShoppingItem
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.ShoppingItem]().WhereEq("entry_key", in.Key).First(ctx)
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
		if e = validate(in); e != nil {
			return e
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		store, e := storeAssignment(ctx, in.StoreID, nil)
		if e != nil {
			return e
		}
		at := date.Now(ctx).UTC()
		account := who.AccountID
		out = models.ShoppingItem{HouseholdID: 1, Version: 1, EntryKey: in.Key, CreateFingerprint: hash, Title: in.Title, Quantity: in.Quantity, StoreID: store, CreatedByAccountID: &account, CreatedByPersonID: who.PersonID, CreatedByName: who.Name, OriginalCreatedAt: &at}
		if e = model.Create(ctx, &out); e != nil {
			return e
		}
		return activity(ctx, out, "added", who)
	})
	return out, e
}
func Update(ctx context.Context, id int64, in Input, actor Actor) (models.ShoppingItem, error) {
	if e := requireWrite(ctx); e != nil {
		return models.ShoppingItem{}, e
	}
	in = normalized(in)
	var out models.ShoppingItem
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := lockItem(ctx, id)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || old.Version != in.Version || h.Version != in.HouseholdVersion {
			return ErrConflict
		}
		if e = validate(in); e != nil {
			return e
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		store, e := storeAssignment(ctx, in.StoreID, old.StoreID)
		if e != nil {
			return e
		}
		out, e = change(ctx, old, db.Values{"title": in.Title, "quantity": in.Quantity, "store_id": store})
		if e != nil {
			return e
		}
		return activity(ctx, out, "updated", who)
	})
	return out, e
}
func Remove(ctx context.Context, id, version, householdVersion int64, actor Actor) error {
	if e := requireWrite(ctx); e != nil {
		return e
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := lockItem(ctx, id)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || old.Version != version || h.Version != householdVersion {
			return ErrConflict
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		at := date.Now(ctx).UTC()
		out, e := change(ctx, old, db.Values{"deleted_at": at})
		if e != nil {
			return e
		}
		return activity(ctx, out, "removed", who)
	})
}
func SetPicked(ctx context.Context, id, version, householdVersion int64, picked bool, actor Actor) (models.ShoppingItem, error) {
	if e := requireWrite(ctx); e != nil {
		return models.ShoppingItem{}, e
	}
	var out models.ShoppingItem
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		old, e := lockItem(ctx, id)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || h.Version != householdVersion {
			return ErrConflict
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		if old.Done == picked {
			out = old
			return nil
		}
		if old.Version != version {
			return ErrConflict
		}
		values := db.Values{"done": picked, "completed_by_account_id": nil, "completed_by_person_id": nil, "completed_by_name": "", "completed_at": nil}
		action := "reopened"
		if picked {
			action = "completed"
			at := date.Now(ctx).UTC()
			values["completed_by_account_id"] = who.AccountID
			values["completed_by_person_id"] = who.PersonID
			values["completed_by_name"] = who.Name
			values["completed_at"] = at
		}
		out, e = change(ctx, old, values)
		if e != nil {
			return e
		}
		return activity(ctx, out, action, who)
	})
	return out, e
}

// ClearPicked removes only the submitted snapshot. Every live row is checked
// before any write, so a changed item cannot turn a scoped clear into a sweep.
func ClearPicked(ctx context.Context, scope string, householdVersion int64, rows []ItemVersion, actor Actor) (int, error) {
	if e := requireWrite(ctx); e != nil {
		return 0, e
	}
	if len(rows) > 1000 {
		return 0, field("items", "Clear at most 1000 captured items at once.")
	}
	seenIDs := map[int64]bool{}
	seenKeys := map[string]bool{}
	for _, r := range rows {
		if r.ID < 1 || r.Version < 1 || !keyValid(r.Key) || seenIDs[r.ID] || seenKeys[r.Key] {
			return 0, field("items", "Load the shopping list before clearing captured items.")
		}
		seenIDs[r.ID] = true
		seenKeys[r.Key] = true
	}
	count := 0
	e := db.Transaction(ctx, func(ctx context.Context) error {
		h, e := lockHousehold(ctx)
		if e != nil {
			return e
		}
		if h.Version != householdVersion {
			return ErrConflict
		}
		s, e := parseScope(ctx, scope)
		if e != nil {
			return e
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		captured := []models.ShoppingItem{}
		for _, r := range rows {
			old, e := lockItem(ctx, r.ID)
			if e != nil {
				if db.IsNotFound(e) {
					return ErrConflict
				}
				return e
			}
			if old.EntryKey != r.Key {
				return field("items", "A captured item does not belong to this store scope.")
			}
			if !s.matches(old) {
				if old.DeletedAt == nil && old.Version != r.Version {
					return ErrConflict
				}
				return field("items", "A captured item does not belong to this store scope.")
			}
			if old.DeletedAt != nil {
				continue
			}
			if !old.Done || old.Version != r.Version {
				return ErrConflict
			}
			captured = append(captured, old)
		}
		at := date.Now(ctx).UTC()
		for _, old := range captured {
			out, e := change(ctx, old, db.Values{"deleted_at": at})
			if e != nil {
				return e
			}
			if e = activity(ctx, out, "cleared", who); e != nil {
				return e
			}
			count++
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return count, nil
}
