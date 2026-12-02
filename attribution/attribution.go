// Package attribution resolves a browser's chosen household person. It never
// changes the authenticated account or supplies an authorization policy.
package attribution

import (
	"errors"

	"go.laravel.com/view"
	"go.laravel.com/web"

	"app/households"
	"app/models"
	"app/people"
)

const sessionKey = "household_attribution"

var ErrInvalidPerson = errors.New("choose an active household person or Household")

type Choice struct {
	AccountID int64  `json:"account_id"`
	PersonID  int64  `json:"person_id"`
	Name      string `json:"-"`
}

// Current resolves only active people. A stale explicit selection becomes
// neutral instead of silently attributing an action to a different person.
func Current(r *web.Request, active []models.Person) Choice {
	user := models.CurrentUser(r)
	choice, explicit := r.Session().Value[Choice](sessionKey)
	if !explicit || choice.AccountID != user.ID {
		choice = Choice{AccountID: user.ID}
		if user.PersonID != nil {
			choice.PersonID = *user.PersonID
		}
	}
	for _, person := range active {
		if person.ID == choice.PersonID {
			choice.Name = person.Name
			return choice
		}
	}
	return Choice{AccountID: user.ID, Name: "Household"}
}

func Select(r *web.Request, personID int64) error {
	active, err := people.List(r, false)
	if err != nil {
		return err
	}
	if personID != 0 {
		found := false
		for _, person := range active {
			found = found || person.ID == personID
		}
		if !found {
			return ErrInvalidPerson
		}
	}
	r.Session().Put(sessionKey, Choice{AccountID: models.CurrentUser(r).ID, PersonID: personID})
	return nil
}

func Share(r *web.Request, next web.Next) *web.Response {
	if models.CurrentUser(r) == nil {
		return next(r)
	}
	home, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if home == nil {
		return next(r)
	}
	active, err := people.List(r, false)
	if err != nil {
		return web.Fail(err)
	}
	r = view.Share(r, "attribution", Current(r, active))
	return next(view.Share(r, "householdReady", true))
}
