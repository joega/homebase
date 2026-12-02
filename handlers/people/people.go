package people

import (
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/households"
	"app/models"
	domain "app/people"
)

type IndexPage struct {
	People    []models.Person
	CanManage bool
	Status    string
}

type Form struct {
	Name      string `json:"name"`
	Version   int64  `json:"version"`
	ID        int64  `json:"-"`
	Archived  bool   `json:"-"`
	CanManage bool   `json:"-"`
	Conflict  bool   `json:"-"`
}

func Index(r *web.Request) *web.Response {
	home, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if home == nil {
		return web.Redirect("/")
	}
	people, err := domain.List(r, true)
	if err != nil {
		return web.Fail(err)
	}
	status, _ := r.Session().Value[string]("status")
	return web.View("people.index", IndexPage{People: people, CanManage: canManage(r), Status: status}).WithHeader("Cache-Control", "no-store")
}

func Create(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	home, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if home == nil {
		return web.Redirect("/")
	}
	return render(Form{CanManage: true})
}

func Store(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	form.CanManage = true
	_, err = domain.Create(r, form.Name)
	if err != nil {
		return failure(form, err)
	}
	return web.Redirect("/people").With("status", "Person added.")
}

func Show(r *web.Request) *web.Response {
	id, err := personID(r)
	if err != nil {
		return web.Fail(err)
	}
	person, err := domain.Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	return render(Form{ID: person.ID, Name: person.Name, Version: person.Version, Archived: person.ArchivedAt != nil, CanManage: canManage(r)})
}

func Update(r *web.Request) *web.Response  { return mutate(r, false) }
func Archive(r *web.Request) *web.Response { return mutate(r, true) }

func mutate(r *web.Request, archive bool) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	id, err := personID(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	form.ID, form.CanManage = id, true
	if archive {
		err = domain.Archive(r, id, form.Version)
	} else {
		_, err = domain.Update(r, id, form.Version, form.Name)
	}
	if err != nil {
		return failure(form, err)
	}
	message := "Person saved."
	if archive {
		message = "Person archived. Their identity and history are retained."
	}
	return web.Redirect("/people").With("status", message)
}

func failure(form Form, err error) *web.Response {
	if errors.Is(err, domain.ErrConflict) {
		form.Conflict = true
		return render(form).WithStatus(http.StatusConflict)
	}
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		return render(form).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	return web.Fail(err)
}

func render(form Form) *web.Response {
	return web.View("people.form", form).WithHeader("Cache-Control", "no-store")
}

func personID(r *web.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("person"), 10, 64)
	if err != nil || id < 1 {
		return 0, web.Errorf(http.StatusNotFound, "Person not found.")
	}
	return id, nil
}

func canManage(r *web.Request) bool {
	user := models.CurrentUser(r)
	return user != nil && user.Role == models.RoleAdmin
}
