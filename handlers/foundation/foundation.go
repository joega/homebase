package foundation

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/operations"
)

type Page struct {
	Name      string
	Saved     bool
	Heartbeat string
}

type Profile struct {
	Name string `json:"name"`
}

func (f *Profile) Rules() validation.Rules {
	f.Name = strings.TrimSpace(f.Name)
	return validation.For(f, rule.Field(&f.Name, rule.Required, rule.Max(80)))
}

func Show(r *web.Request) *web.Response {
	checked, ok, err := operations.LastHeartbeat(r)
	if err != nil {
		return web.Fail(err)
	}
	page := Page{Name: models.CurrentUser(r).Name, Heartbeat: "Waiting for the scheduler and worker"}
	if ok {
		page.Heartbeat = checked.UTC().Format(time.RFC3339)
	}
	res := web.View("foundation.show", page).
		WithHeader("Cache-Control", "no-store").WithHeader("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" {
		return res.Fragment("profile")
	}
	return res
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[Profile]()
	if err != nil {
		invalid, ok := errors.AsType[*web.InputError](err)
		if !ok || r.Header.Get("HX-Request") != "true" {
			return web.Fail(err)
		}
		return web.View("foundation.show", Page{Name: form.Name}).Fragment("profile").
			WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity).
			WithHeader("Cache-Control", "no-store")
	}
	user := models.CurrentUser(r)
	if err := model.Update(r, user, db.Values{"name": form.Name}); err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("HX-Request") == "true" {
		return web.View("foundation.show", Page{Name: user.Name, Saved: true}).
			Fragment("profile").WithHeader("Cache-Control", "no-store")
	}
	return web.Redirect("/foundation")
}
