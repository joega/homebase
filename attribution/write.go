package attribution

import (
	"app/models"
	"context"
	"errors"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var ErrActorChanged = errors.New("attribution changed while editing")

type Actor struct{ PersonID, Version int64 }
type ActorSnapshot struct {
	AccountID int64
	PersonID  *int64
	Name      string
}

// ForWrite requires an authenticated account, independently of device/person
// attribution. Call within the mutation transaction to retain the checked actor.
func ForWrite(ctx context.Context, expected Actor) (ActorSnapshot, error) {
	user := models.CurrentUser(ctx)
	if user == nil {
		return ActorSnapshot{}, auth.ErrUnauthenticated
	}
	out := ActorSnapshot{AccountID: user.ID, Name: "Household"}
	if expected.PersonID == 0 {
		if expected.Version != 0 {
			return out, ErrActorChanged
		}
		return out, nil
	}
	p, e := model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", expected.PersonID).SharedLock().First(ctx)
	if e != nil {
		if db.IsNotFound(e) {
			return out, ErrActorChanged
		}
		return out, e
	}
	if p.ArchivedAt != nil || p.Version != expected.Version {
		return out, ErrActorChanged
	}
	out.PersonID = &p.ID
	out.Name = p.Name
	return out, nil
}
