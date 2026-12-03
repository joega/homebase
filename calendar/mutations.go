package calendar

import (
	"app/attribution"
	"app/models"
	"app/recurrence"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
	"strings"
	"time"
	"unicode/utf8"
)

func NewKey() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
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
func normalized(in Input) Input {
	in.Title = strings.TrimSpace(in.Title)
	in.Location = strings.TrimSpace(in.Location)
	r := recurrence.Normalize(recurrence.Rule{Date: in.Date, Repeat: in.Repeat, Every: in.RepeatEvery, Days: in.RepeatDays, Until: in.RepeatUntil})
	in.Repeat, in.RepeatEvery, in.RepeatDays, in.RepeatUntil = r.Repeat, r.Every, r.Days, r.Until
	return in
}
func validText(v string, limit int, required bool) bool {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > limit || required && v == "" {
		return false
	}
	for _, c := range v {
		if c < 32 || c == 127 {
			return false
		}
	}
	return true
}
func validate(in Input, zone *time.Location) error {
	if !validText(in.Title, 120, true) {
		return field("title", "Use a title between 1 and 120 characters.")
	}
	if !validText(in.Location, 160, false) {
		return field("location", "Use a location of at most 160 characters.")
	}
	d, e := time.Parse("2006-01-02", in.Date)
	if e != nil || d.Year() < 1 || d.Format("2006-01-02") != in.Date {
		return field("date", "Choose a valid event date.")
	}
	if e = recurrence.Validate(recurrence.Rule{Date: in.Date, Repeat: in.Repeat, Every: in.RepeatEvery, Days: in.RepeatDays, Until: in.RepeatUntil}, false); e != nil {
		return field("repeat", e.Error())
	}
	if _, _, _, e = recurrence.EventTimes(in.Date, in.Start, in.End, zone); e != nil {
		return field("start", e.Error())
	}
	if in.PersonID < 0 {
		return field("person_id", "Choose a household person or Household.")
	}
	return nil
}
func fingerprint(in Input, actor Actor, accountID int64) string {
	in.Version = 0
	b, _ := json.Marshal(struct {
		Input     Input
		Actor     Actor
		AccountID int64
	}{in, actor, accountID})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func keyValid(key string) bool {
	v, e := hex.DecodeString(key)
	return e == nil && len(v) == 16 && strings.ToLower(key) == key
}
func Create(ctx context.Context, in Input, actor Actor) (models.CalendarEvent, error) {
	if e := requireWrite(ctx); e != nil {
		return models.CalendarEvent{}, e
	}
	in = normalized(in)
	if !keyValid(in.Key) {
		return models.CalendarEvent{}, field("key", "Load a new event form before saving.")
	}
	hash := fingerprint(in, actor, models.CurrentUser(ctx).ID)
	var item models.CalendarEvent
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.CalendarEvent]().WhereEq("entry_key", in.Key).First(ctx)
		if e == nil {
			if old.CreateFingerprint != hash {
				return ErrConflict
			}
			item = old
			return nil
		}
		if !db.IsNotFound(e) {
			return e
		}
		if in.HouseholdVersion != house.Version {
			return ErrConflict
		}
		zone, e := time.LoadLocation(house.Timezone)
		if e != nil {
			return e
		}
		if e = validate(in, zone); e != nil {
			return e
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		person, name, e := assignment(ctx, in.PersonID, nil)
		if e != nil {
			return e
		}
		accountID := who.AccountID
		created := date.Now(ctx).UTC()
		item = models.CalendarEvent{HouseholdID: 1, Version: 1, EntryKey: in.Key, CreateFingerprint: hash, Title: in.Title, Date: in.Date, StartTime: in.Start, EndTime: in.End, Location: in.Location, Repeat: in.Repeat, RepeatEvery: in.RepeatEvery, RepeatDays: in.RepeatDays, RepeatUntil: in.RepeatUntil, PersonID: person, PersonName: name, CreatedByAccountID: &accountID, CreatedByPersonID: who.PersonID, CreatedByName: who.Name}
		item.OriginalCreatedAt = &created
		if e = model.Create(ctx, &item); e != nil {
			return e
		}
		return activity(ctx, item, "added", who)
	})
	return item, e
}
func Update(ctx context.Context, id int64, in Input, actor Actor) (models.CalendarEvent, error) {
	if e := requireWrite(ctx); e != nil {
		return models.CalendarEvent{}, e
	}
	in = normalized(in)
	var out models.CalendarEvent
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.CalendarEvent]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || old.Version != in.Version || house.Version != in.HouseholdVersion {
			return ErrConflict
		}
		zone, e := time.LoadLocation(house.Timezone)
		if e != nil {
			return e
		}
		if e = validate(in, zone); e != nil {
			return e
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		person, name, e := assignment(ctx, in.PersonID, old.PersonID)
		if e != nil {
			return e
		}
		n, e := model.Query[models.CalendarEvent]().WhereEq("id", id).WhereEq("version", in.Version).WhereNull("deleted_at").Update(ctx, db.Values{"version": db.Raw("version + 1"), "title": in.Title, "date": in.Date, "start_time": in.Start, "end_time": in.End, "location": in.Location, "repeat": in.Repeat, "repeat_every": in.RepeatEvery, "repeat_days": in.RepeatDays, "repeat_until": in.RepeatUntil, "person_id": person, "person_name": name})
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		out, e = model.Find[models.CalendarEvent](ctx, id)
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
		house, e := model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.CalendarEvent]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if house.Version != householdVersion || old.Version != version || old.DeletedAt != nil {
			return ErrConflict
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		now := date.Now(ctx).UTC()
		n, e := model.Query[models.CalendarEvent]().WhereEq("id", id).WhereEq("version", version).WhereNull("deleted_at").Update(ctx, db.Values{"version": db.Raw("version + 1"), "deleted_at": now})
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		old.Version++
		return activity(ctx, old, "removed", who)
	})
}
func assignment(ctx context.Context, id int64, previous *int64) (*int64, string, error) {
	if id == 0 {
		return nil, "Household", nil
	}
	p, e := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", id).SharedLock().First(ctx)
	if e != nil {
		if db.IsNotFound(e) {
			return nil, "", field("person_id", "Choose an available household person.")
		}
		return nil, "", e
	}
	if p.ArchivedAt != nil && (previous == nil || *previous != id) {
		return nil, "", field("person_id", "Archived people cannot receive a new assignment.")
	}
	return &p.ID, p.Name, nil
}
func activity(ctx context.Context, item models.CalendarEvent, action string, who attribution.ActorSnapshot) error {
	accountID := who.AccountID
	at := date.Now(ctx).UTC()
	return model.Create(ctx, &models.EntryActivity{EntryKey: item.EntryKey, Kind: "event", Action: action, Title: item.Title, EntryVersion: item.Version, AccountID: &accountID, PersonID: who.PersonID, PersonName: who.Name, OccurredAt: &at})
}
