package attribution

import (
	"errors"
	"net/http"

	"go.laravel.com/web"

	domain "app/attribution"
	"app/households"
	"app/models"
	"app/people"
)

type Page struct {
	People   []models.Person
	Selected int64
	Invalid  bool
}

func Show(r *web.Request) *web.Response { return render(r, false) }

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		PersonID int64 `json:"person_id"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if err := domain.Select(r, form.PersonID); err != nil {
		if errors.Is(err, domain.ErrInvalidPerson) {
			return render(r, true).WithStatus(http.StatusUnprocessableEntity)
		}
		return web.Fail(err)
	}
	return web.Redirect("/").With("status", "Attribution updated.")
}

func render(r *web.Request, invalid bool) *web.Response {
	home, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if home == nil {
		return web.Redirect("/")
	}
	active, err := people.List(r, false)
	if err != nil {
		return web.Fail(err)
	}
	return web.View("attribution.show", Page{People: active, Selected: domain.Current(r, active).PersonID, Invalid: invalid}).WithHeader("Cache-Control", "no-store")
}
