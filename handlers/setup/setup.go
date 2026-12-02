package setup

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/households"
	"app/models"
)

type Form struct {
	Name          string `json:"name"`
	Timezone      string `json:"timezone"`
	CreateProfile bool   `json:"create_profile"`
	SuggestZone   bool   `json:"-"`
}

func Create(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	current, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if current != nil {
		return web.Redirect("/")
	}
	return web.View("setup.create", Form{Timezone: "UTC", CreateProfile: true, SuggestZone: true}).
		WithHeader("Cache-Control", "no-store")
}

func Store(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	_, err = households.Setup(r, households.SetupInput{
		Name: form.Name, Timezone: form.Timezone, CreateProfile: form.CreateProfile,
	})
	if err != nil {
		if errors.Is(err, households.ErrAlreadyConfigured) {
			return web.View("setup.conflict", nil).WithStatus(http.StatusConflict).
				WithHeader("Cache-Control", "no-store")
		}
		if invalid, ok := errors.AsType[*web.InputError](err); ok {
			return web.View("setup.create", form).WithErrors(invalid).
				WithStatus(http.StatusUnprocessableEntity).WithHeader("Cache-Control", "no-store")
		}
		return web.Fail(err)
	}
	return web.Redirect("/")
}
