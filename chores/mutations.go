package chores

import (
	"app/attribution"
	"app/calendar"
	"app/models"
	"app/recurrence"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

func NewKey() string { return calendar.NewKey() }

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
	r := recurrence.Normalize(recurrence.Rule{Date: in.Date, Repeat: in.Repeat, Every: in.RepeatEvery, Days: in.RepeatDays, Until: in.RepeatUntil})
	in.Date, in.Repeat, in.RepeatEvery, in.RepeatDays, in.RepeatUntil = r.Date, r.Repeat, r.Every, r.Days, r.Until
	return in
}
func inputRule(in Input) recurrence.Rule {
	return recurrence.Rule{Date: in.Date, Repeat: in.Repeat, Every: in.RepeatEvery, Days: in.RepeatDays, Until: in.RepeatUntil}
}
func validRoutine(v string) bool { return v == "Morning" || v == "Afternoon" || v == "Evening" }
func validate(in Input, old *models.Chore) error {
	if !utf8.ValidString(in.Title) || utf8.RuneCountInString(in.Title) < 1 || utf8.RuneCountInString(in.Title) > 120 {
		return field("title", "Use a title between 1 and 120 characters.")
	}
	for _, r := range in.Title {
		if r < 32 || r == 127 {
			return field("title", "Use a title without control characters.")
		}
	}
	if !validRoutine(in.Routine) {
		return field("routine", "Choose Morning, Afternoon or Evening.")
	}
	allowLegacy := old != nil && recurrence.Normalize(Rule(*old)) == inputRule(in)
	if e := recurrence.Validate(inputRule(in), allowLegacy); e != nil {
		return field("repeat", e.Error())
	}
	if in.PersonID < 0 {
		return field("person_id", "Choose a household person or Household.")
	}
	return nil
}
func keyValid(key string) bool {
	v, e := hex.DecodeString(key)
	return e == nil && len(v) == 16 && strings.ToLower(key) == key
}
func fingerprint(in Input, actor Actor, account int64) string {
	in.Version = 0
	b, _ := json.Marshal(struct {
		Input     Input
		Actor     Actor
		AccountID int64
	}{in, actor, account})
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
func lockedHouse(ctx context.Context) (models.Household, error) {
	return model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx)
}
func assignment(ctx context.Context, id int64, previous *int64) (*int64, string, error) {
	if id == 0 {
		return nil, "Household", nil
	}
	p, e := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", id).SharedLock().First(ctx)
	if db.IsNotFound(e) {
		return nil, "", field("person_id", "Choose an available household person.")
	}
	if e != nil {
		return nil, "", e
	}
	if (p.ArchivedAt != nil || !p.ChoreEligible) && (previous == nil || *previous != id) {
		return nil, "", field("person_id", "New assignments require an active, chore-eligible person.")
	}
	return &p.ID, p.Name, nil
}
func activity(ctx context.Context, chore models.Chore, action, cycle string, who attribution.ActorSnapshot) error {
	at, account := date.Now(ctx).UTC(), who.AccountID
	return model.Create(ctx, &models.EntryActivity{EntryKey: chore.EntryKey, Kind: "chore", Action: action, Title: chore.Title, EntryVersion: chore.Version, Cycle: cycle, AccountID: &account, PersonID: who.PersonID, PersonName: who.Name, OccurredAt: &at})
}

func Create(ctx context.Context, in Input, actor Actor) (models.Chore, error) {
	if e := requireWrite(ctx); e != nil {
		return models.Chore{}, e
	}
	in = normalized(in)
	if !keyValid(in.Key) {
		return models.Chore{}, field("key", "Load a new chore form before saving.")
	}
	hash := fingerprint(in, actor, models.CurrentUser(ctx).ID)
	var out models.Chore
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := lockedHouse(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.Chore]().WhereEq("entry_key", in.Key).First(ctx)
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
		if house.Version != in.HouseholdVersion {
			return ErrConflict
		}
		if e = validate(in, nil); e != nil {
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
		at, account := date.Now(ctx).UTC(), who.AccountID
		out = models.Chore{HouseholdID: 1, Version: 1, EntryKey: in.Key, CreateFingerprint: hash, Title: in.Title, Routine: in.Routine, Date: in.Date, Repeat: in.Repeat, RepeatEvery: in.RepeatEvery, RepeatDays: in.RepeatDays, RepeatUntil: in.RepeatUntil, PersonID: person, PersonName: name, CreatedByAccountID: &account, CreatedByPersonID: who.PersonID, CreatedByName: who.Name, OriginalCreatedAt: &at}
		if e = model.Create(ctx, &out); e != nil {
			return e
		}
		return activity(ctx, out, "added", "", who)
	})
	return out, e
}
func Update(ctx context.Context, id int64, in Input, actor Actor) (models.Chore, error) {
	if e := requireWrite(ctx); e != nil {
		return models.Chore{}, e
	}
	in = normalized(in)
	var out models.Chore
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := lockedHouse(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.Chore]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || old.Version != in.Version || house.Version != in.HouseholdVersion {
			return ErrConflict
		}
		if e = validate(in, &old); e != nil {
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
		n, e := model.Query[models.Chore]().WhereEq("id", id).WhereEq("version", in.Version).WhereNull("deleted_at").Update(ctx, db.Values{"version": db.Raw("version + 1"), "title": in.Title, "routine": in.Routine, "date": in.Date, "repeat": in.Repeat, "repeat_every": in.RepeatEvery, "repeat_days": in.RepeatDays, "repeat_until": in.RepeatUntil, "person_id": person, "person_name": name})
		if e != nil {
			return e
		}
		if n != 1 {
			return ErrConflict
		}
		out, e = model.Find[models.Chore](ctx, id)
		if e != nil {
			return e
		}
		return activity(ctx, out, "updated", "", who)
	})
	return out, e
}
func Remove(ctx context.Context, id, version, householdVersion int64, actor Actor) error {
	if e := requireWrite(ctx); e != nil {
		return e
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		house, e := lockedHouse(ctx)
		if e != nil {
			return e
		}
		old, e := model.Query[models.Chore]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if old.DeletedAt != nil || old.Version != version || house.Version != householdVersion {
			return ErrConflict
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		_, e = model.Query[models.Chore]().WhereEq("id", id).Update(ctx, db.Values{"version": db.Raw("version + 1"), "deleted_at": date.Now(ctx).UTC()})
		if e != nil {
			return e
		}
		old.Version++
		return activity(ctx, old, "removed", "", who)
	})
}

// SetDone transitions only today's due cycle. Its own version prevents an old
// completion form from undoing a newer reopen/re-complete transition.
func SetDone(ctx context.Context, id, version, houseVersion, completionVersion int64, day string, done bool, actor Actor) (models.ChoreCompletion, error) {
	if e := requireWrite(ctx); e != nil {
		return models.ChoreCompletion{}, e
	}
	var out models.ChoreCompletion
	e := db.Transaction(ctx, func(ctx context.Context) error {
		house, e := lockedHouse(ctx)
		if e != nil {
			return e
		}
		zone, e := time.LoadLocation(house.Timezone)
		if e != nil {
			return e
		}
		if house.Version != houseVersion || day != date.Now(ctx).In(zone).Format("2006-01-02") {
			return ErrConflict
		}
		chore, e := model.Query[models.Chore]().WhereEq("household_id", int64(1)).WhereEq("id", id).LockForUpdate().First(ctx)
		if e != nil {
			return e
		}
		if chore.DeletedAt != nil || chore.Version != version || !due(chore, day) {
			return ErrConflict
		}
		who, e := attribution.ForWrite(ctx, actor)
		if e != nil {
			return e
		}
		cycle := cycleFor(chore, day)
		out, e = model.Query[models.ChoreCompletion]().WhereEq("entry_key", chore.EntryKey).WhereEq("cycle", cycle).LockForUpdate().First(ctx)
		missing := db.IsNotFound(e)
		if e != nil && !missing {
			return e
		}
		if missing {
			out = models.ChoreCompletion{ChoreID: chore.ID, EntryKey: chore.EntryKey, Cycle: cycle, Day: day}
		}
		if out.Done == done {
			return nil
		}
		if out.Version != completionVersion {
			return ErrConflict
		}
		if who.PersonID != nil {
			p, e := model.Find[models.Person](ctx, *who.PersonID)
			if e != nil {
				return e
			}
			if !p.ChoreEligible {
				who.PersonID, who.Name = nil, "Household"
			}
		}
		out.Version++
		out.Done = done
		if done {
			now, account := date.Now(ctx).UTC(), who.AccountID
			out.Day, out.CompletedByAccountID, out.CompletedByPersonID, out.CompletedByName, out.CompletedAt = day, &account, who.PersonID, who.Name, &now
			assignedName := chore.PersonName
			if chore.PersonID != nil {
				assigned, e := model.Query[models.Person]().WhereEq("id", *chore.PersonID).SharedLock().First(ctx)
				if e != nil {
					return e
				}
				assignedName = assigned.Name
			}
			credit := models.ChoreCredit{EntryKey: chore.EntryKey, Cycle: cycle, Day: day, Title: chore.Title, PersonID: who.PersonID, PersonName: who.Name, AssignedPersonID: chore.PersonID, AssignedPersonName: assignedName, CompletedAt: &now}
			if e = model.Create(ctx, &credit); e != nil {
				return e
			}
		} else {
			if _, e = model.Query[models.ChoreCredit]().WhereEq("entry_key", chore.EntryKey).WhereEq("cycle", cycle).Delete(ctx); e != nil {
				return e
			}
			out.CompletedByAccountID, out.CompletedByPersonID, out.CompletedByName, out.CompletedAt = nil, nil, "", nil
		}
		if missing {
			e = model.Create(ctx, &out)
		} else {
			_, e = model.Query[models.ChoreCompletion]().WhereEq("id", out.ID).Update(ctx, db.Values{"version": out.Version, "done": out.Done, "day": out.Day, "completed_by_account_id": out.CompletedByAccountID, "completed_by_person_id": out.CompletedByPersonID, "completed_by_name": out.CompletedByName, "completed_at": out.CompletedAt})
			if e == nil {
				out, e = model.Find[models.ChoreCompletion](ctx, out.ID)
			}
		}
		if e != nil {
			return e
		}
		action := "reopened"
		if done {
			action = "completed"
		}
		return activity(ctx, chore, action, cycle, who)
	})
	return out, e
}

func SetEligibility(ctx context.Context, submitted []Eligibility) error {
	if e := auth.Authorize(ctx, models.ManageHousehold()); e != nil {
		return e
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := lockedHouse(ctx); e != nil {
			return e
		}
		seen := map[int64]bool{}
		for _, choice := range submitted {
			if choice.PersonID < 1 || choice.Version < 1 || seen[choice.PersonID] {
				return field("people", "Submit each household person once with their current version.")
			}
			seen[choice.PersonID] = true
			p, e := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", choice.PersonID).LockForUpdate().First(ctx)
			if db.IsNotFound(e) {
				return ErrConflict
			}
			if e != nil {
				return e
			}
			if p.Version != choice.Version {
				return ErrConflict
			}
			if p.ChoreEligible == choice.Eligible {
				continue
			}
			n, e := model.Query[models.Person]().WhereEq("id", p.ID).WhereEq("version", choice.Version).Update(ctx, db.Values{"chore_eligible": choice.Eligible, "version": db.Raw("version + 1")})
			if e != nil {
				return e
			}
			if n != 1 {
				return ErrConflict
			}
		}
		return nil
	})
}
