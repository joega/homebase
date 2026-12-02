// Package attribution resolves a browser's chosen household person. It never
// changes the authenticated account or supplies an authorization policy.
package attribution

import (
	"errors"

	"go.laravel.com/view"
	"go.laravel.com/web"

	"app/devices"
	"app/households"
	"app/models"
	"app/people"
)

const sessionKey = "household_attribution"

var ErrInvalidPerson = errors.New("choose an active household person or Household")

type Choice struct {
	AccountID     int64  `json:"account_id"`
	DeviceID      int64  `json:"device_id"`
	DeviceVersion int64  `json:"device_version"`
	PersonID      int64  `json:"person_id"`
	Name          string `json:"-"`
}

// Current resolves only active people. A stale explicit selection becomes
// neutral instead of silently attributing an action to a different person.
func Current(r *web.Request, active []models.Person) Choice {
	user := models.CurrentUser(r)
	choice, explicit := r.Session().Value[Choice](sessionKey)
	if user != nil {
		if !explicit || choice.AccountID != user.ID || choice.DeviceID != 0 {
			choice = Choice{AccountID: user.ID}
			if user.PersonID != nil {
				choice.PersonID = *user.PersonID
			}
		}
	} else {
		device := devices.Current(r)
		if !devices.CanAttribute(r) || device == nil {
			return Choice{Name: "Household"}
		}
		if !explicit || choice.DeviceID != device.ID || choice.DeviceVersion != device.Version || choice.AccountID != 0 {
			choice = Choice{DeviceID: device.ID, DeviceVersion: device.Version}
		}
	}

	for _, person := range active {
		if person.ID == choice.PersonID {
			choice.Name = person.Name
			return choice
		}
	}
	choice.PersonID, choice.Name = 0, "Household"
	return choice
}

func Select(r *web.Request, personID int64) error {
	if err := devices.RequireAttribution(r); err != nil {
		return err
	}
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
	choice := Choice{PersonID: personID}
	if user := models.CurrentUser(r); user != nil {
		choice.AccountID = user.ID
	} else {
		choice.DeviceID = devices.Current(r).ID
		choice.DeviceVersion = devices.Current(r).Version
	}
	r.Session().Put(sessionKey, choice)
	return nil
}

func Share(r *web.Request, next web.Next) *web.Response {
	// Removing a device capability discards its old selection. A later new grant
	// must start neutral rather than silently reviving an earlier person's choice.
	if models.CurrentUser(r) == nil && !devices.CanAttribute(r) {
		if choice, ok := r.Session().Value[Choice](sessionKey); ok && choice.DeviceID != 0 {
			Forget(r)
		}
	}
	if !devices.CanRead(r) {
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
	if devices.CanAttribute(r) {
		r = view.Share(r, "attribution", Current(r, active))
	}
	user := models.CurrentUser(r)
	r = view.Share(r, "canManageHousehold", user != nil && user.Role == models.RoleAdmin)
	return next(view.Share(r, "householdReady", true))
}

// Forget discards identity choices when this browser changes its device credential.
func Forget(r *web.Request) { r.Session().Forget(sessionKey) }
