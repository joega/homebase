package accounts

import (
	"context"
	"errors"

	"app/models"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var (
	ErrLinkIntent        = errors.New("explicit account, person and expected-current mapping are required")
	ErrLinkTarget        = errors.New("a configured household and existing account are required")
	ErrLinkConflict      = errors.New("account-person mapping changed; review the current mapping")
	ErrPersonUnavailable = errors.New("the selected household person is unavailable")
	ErrPersonLinked      = errors.New("the selected person is already linked to an account")
	ErrLinkFailed        = errors.New("account-person mapping could not be updated")
)

// LinkPersonLocally is privileged local maintenance, like CreateAdministrator.
// Its caller must already hold the process/database access required to operate
// the local CLI. Never expose it through an HTTP handler or avatar selector.
// Person zero explicitly unlinks; expectedPersonID zero means currently unlinked.
func LinkPersonLocally(ctx context.Context, accountID, personID, expectedPersonID int64) error {
	if accountID <= 0 || personID < 0 || expectedPersonID < 0 {
		return ErrLinkIntent
	}
	e := db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx); e != nil {
			if db.IsNotFound(e) {
				return ErrLinkTarget
			}
			return e
		}
		account, e := model.Query[models.User]().WhereEq("id", accountID).LockForUpdate().First(ctx)
		if e != nil {
			if db.IsNotFound(e) {
				return ErrLinkTarget
			}
			return e
		}
		current := int64(0)
		if account.PersonID != nil {
			current = *account.PersonID
		}
		if current != expectedPersonID {
			return ErrLinkConflict
		}
		if personID > 0 {
			if _, e = model.Query[models.Person]().WhereEq("household_id", int64(1)).WhereEq("id", personID).WhereNull("archived_at").SharedLock().First(ctx); e != nil {
				if db.IsNotFound(e) {
					return ErrPersonUnavailable
				}
				return e
			}
			_, e = model.Query[models.User]().WhereEq("person_id", personID).WhereNe("id", accountID).SharedLock().First(ctx)
			if e == nil {
				return ErrPersonLinked
			}
			if !db.IsNotFound(e) {
				return e
			}
		}
		if current == personID {
			return nil
		}
		query := model.Query[models.User]().WhereEq("id", accountID)
		if expectedPersonID == 0 {
			query = query.WhereNull("person_id")
		} else {
			query = query.WhereEq("person_id", expectedPersonID)
		}
		var next any
		if personID > 0 {
			next = personID
		}
		n, e := query.Update(ctx, db.Values{"person_id": next})
		if e != nil {
			if db.IsUniqueViolation(e) {
				return ErrPersonLinked
			}
			return e
		}
		if n != 1 {
			return ErrLinkConflict
		}
		return nil
	})
	if e == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, known := range []error{ErrLinkIntent, ErrLinkTarget, ErrLinkConflict, ErrPersonUnavailable, ErrPersonLinked} {
		if errors.Is(e, known) {
			return known
		}
	}
	return ErrLinkFailed
}
