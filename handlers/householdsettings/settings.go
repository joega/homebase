package householdsettings

import (
	"errors"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/households"
	"app/models"
)

type Form struct {
	Name      string `json:"name"`
	Timezone  string `json:"timezone"`
	Version   int64  `json:"version"`
	CanManage bool   `json:"-"`
	Conflict  bool   `json:"-"`
	Status    string `json:"-"`
}

func Show(r *web.Request) *web.Response {
	home, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if home == nil {
		return web.Redirect("/")
	}
	status, _ := r.Session().Value[string]("status")
	return render(Form{Name: home.Name, Timezone: home.Timezone, Version: home.Version,
		CanManage: models.CurrentUser(r).Role == models.RoleAdmin, Status: status})
}

func Update(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	form.CanManage = true
	_, err = households.Update(r, households.UpdateInput{Name: form.Name, Timezone: form.Timezone, Version: form.Version})
	if errors.Is(err, households.ErrConflict) {
		form.Conflict = true
		return render(form).WithStatus(http.StatusConflict)
	}
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		return render(form).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/settings/household").With("status", "Household settings saved.")
}

func render(form Form) *web.Response {
	return web.View("settings.household", form).WithHeader("Cache-Control", "no-store")
}
