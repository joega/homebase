package shopping

import (
	"app/households"
	"app/models"
	domain "app/shopping"
	"errors"
	"fmt"
	"go.laravel.com/auth"
	"go.laravel.com/web"
	"strconv"
)

type StoreRow struct {
	Record                           models.ShoppingStore
	EditURL, Action, Desired, Button string
}
type StoresPage struct {
	Rows             []StoreRow
	Status           string
	HouseholdVersion int64
}

func Stores(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	stores, e := domain.Stores(r, true)
	if e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/setup")
	}
	p := StoresPage{HouseholdVersion: h.Version}
	p.Status, _ = r.Session().Value[string]("status")
	for _, s := range stores {
		row := StoreRow{Record: s, EditURL: fmt.Sprintf("/shopping/stores/%d/edit", s.ID), Action: fmt.Sprintf("/shopping/stores/%d/archive", s.ID), Desired: "true", Button: "Archive"}
		if s.ArchivedAt != nil {
			row.Desired, row.Button = "false", "Restore"
		}
		p.Rows = append(p.Rows, row)
	}
	return web.View("shopping.stores", p).WithHeader("Cache-Control", "no-store")
}

type StoreForm struct {
	Key                       string `json:"key"`
	Name                      string `json:"name"`
	Version                   string `json:"version"`
	HouseVersion              string `json:"household_version"`
	ID                        int64  `json:"-"`
	IsNew, Conflict, Archived bool   `json:"-"`
	Action, ReloadURL         string `json:"-"`
}

func CreateStore(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/setup")
	}
	return storeFormView(StoreForm{IsNew: true, Key: domain.NewKey(), Version: "0", HouseVersion: strconv.FormatInt(h.Version, 10)}, nil, 200)
}
func EditStore(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	id, e := r.PathInt("store")
	if e != nil || id < 1 {
		return web.Abort(404)
	}
	all, e := domain.Stores(r, true)
	if e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	for _, s := range all {
		if s.ID == id {
			return storeFormView(StoreForm{ID: s.ID, Name: s.Name, Key: s.CreateKey, Version: strconv.FormatInt(s.Version, 10), HouseVersion: strconv.FormatInt(h.Version, 10), Archived: s.ArchivedAt != nil}, nil, 200)
		}
	}
	return web.Abort(404)
}
func StoreCreate(r *web.Request) *web.Response { return saveStore(r, true) }
func StoreUpdate(r *web.Request) *web.Response { return saveStore(r, false) }
func saveStore(r *web.Request, isNew bool) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	f, e := r.Bind[StoreForm]()
	if e != nil {
		return web.Fail(e)
	}
	f.IsNew = isNew
	if !isNew {
		f.ID, e = r.PathInt("store")
		if e != nil || f.ID < 1 {
			return web.Abort(404)
		}
	}
	in := domain.StoreInput{Key: f.Key, Name: f.Name}
	for _, v := range []struct {
		raw, field string
		out        *int64
	}{{f.Version, "version", &in.Version}, {f.HouseVersion, "household_version", &in.HouseholdVersion}} {
		*v.out, e = strconv.ParseInt(v.raw, 10, 64)
		if e != nil || *v.out < 0 {
			return storeFormView(f, inputError(v.field, "Load the current store form."), 422)
		}
	}
	if isNew {
		_, e = domain.StoreCreate(r, in)
	} else {
		_, e = domain.StoreUpdate(r, f.ID, in)
	}
	if e != nil {
		if errors.Is(e, domain.ErrConflict) {
			f.Conflict = true
			return storeFormView(f, nil, 409)
		}
		var input *web.InputError
		if errors.As(e, &input) {
			return storeFormView(f, e, 422)
		}
		return web.Fail(e)
	}
	return web.Redirect("/shopping/stores").With("status", "Store saved. Existing item assignments retain the same store identity.")
}
func storeFormView(f StoreForm, e error, status int) *web.Response {
	f.Action = "/shopping/stores"
	f.ReloadURL = "/shopping/stores/create"
	if !f.IsNew {
		f.Action = fmt.Sprintf("/shopping/stores/%d", f.ID)
		f.ReloadURL = f.Action + "/edit"
	}
	res := web.View("shopping.store-form", f).WithStatus(status).WithHeader("Cache-Control", "no-store")
	var input *web.InputError
	if errors.As(e, &input) {
		res = res.WithErrors(input)
	}
	return res
}

type ArchiveForm struct {
	Version      string `json:"version"`
	HouseVersion string `json:"household_version"`
	Archived     string `json:"archived"`
}

func ArchiveStore(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	f, e := r.Bind[ArchiveForm]()
	if e != nil {
		return web.Fail(e)
	}
	id, e := r.PathInt("store")
	if e != nil || id < 1 {
		return web.Abort(404)
	}
	version, e := strconv.ParseInt(f.Version, 10, 64)
	if e != nil || version < 1 {
		return actionError(422, "Load the current store list.", "/shopping/stores")
	}
	house, e := strconv.ParseInt(f.HouseVersion, 10, 64)
	if e != nil || house < 1 {
		return actionError(422, "Load the current household context.", "/shopping/stores")
	}
	if f.Archived != "true" && f.Archived != "false" {
		return actionError(422, "Choose Archive or Restore from the store list.", "/shopping/stores")
	}
	e = domain.SetStoreArchived(r, id, version, house, f.Archived == "true")
	if errors.Is(e, domain.ErrConflict) {
		return actionError(409, "Store availability was not changed. Load the current store list and review again.", "/shopping/stores")
	}
	if e != nil {
		return web.Fail(e)
	}
	return web.Redirect("/shopping/stores").With("status", "Store availability saved. Existing assignments stay saved.")
}
