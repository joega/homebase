package shopping

import (
	"app/attribution"
	"app/households"
	"app/models"
	"app/people"
	domain "app/shopping"
	"errors"
	"fmt"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
	"strconv"
	"time"
)

type Form struct {
	Key                                                                           string   `json:"key"`
	Title                                                                         string   `json:"title"`
	Quantity                                                                      string   `json:"quantity"`
	Store                                                                         string   `json:"store_id"`
	Version                                                                       string   `json:"version"`
	HouseVersion                                                                  string   `json:"household_version"`
	ActorPerson                                                                   string   `json:"actor_person_id"`
	ActorVersion                                                                  string   `json:"actor_version"`
	Scope                                                                         string   `json:"store"`
	ID                                                                            int64    `json:"-"`
	IsNew, Removing, Conflict                                                     bool     `json:"-"`
	ActorName, Action, BackURL, ReloadURL, CreatedBy, Created, PickedBy, PickedAt string   `json:"-"`
	Stores                                                                        []Option `json:"-"`
}

func member(r *web.Request) *web.Response {
	if models.CurrentUser(r) == nil {
		return web.Fail(auth.ErrUnauthenticated)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/")
	}
	return nil
}
func actor(r *web.Request) (domain.Actor, string, error) {
	active, e := people.List(r, false)
	if e != nil {
		return domain.Actor{}, "", e
	}
	choice := attribution.Current(r, active)
	who := domain.Actor{PersonID: choice.PersonID}
	for _, p := range active {
		if p.ID == choice.PersonID {
			who.Version = p.Version
		}
	}
	return who, choice.Name, nil
}
func Create(r *web.Request) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	selected := "0"
	if n, e := strconv.ParseInt(q.Store, 10, 64); e == nil && n > 0 {
		selected = q.Store
	}
	f := Form{Key: domain.NewKey(), IsNew: true, Store: selected, Scope: scopeValue(q.Store), Version: "0", HouseVersion: strconv.FormatInt(h.Version, 10), ActorPerson: strconv.FormatInt(who.PersonID, 10), ActorVersion: strconv.FormatInt(who.Version, 10), ActorName: name}
	return renderForm(r, f, nil, 200)
}
func Edit(r *web.Request) *web.Response          { return edit(r, false) }
func ConfirmRemove(r *web.Request) *web.Response { return edit(r, true) }
func edit(r *web.Request, removing bool) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	id, e := itemID(r)
	if e != nil {
		return web.Fail(e)
	}
	item, e := domain.Find(r, id)
	if e != nil {
		return web.Fail(e)
	}
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	f := itemForm(item)
	f.Removing = removing
	f.Scope = scopeValue(q.Store)
	f.HouseVersion = strconv.FormatInt(h.Version, 10)
	f.ActorPerson = strconv.FormatInt(who.PersonID, 10)
	f.ActorVersion = strconv.FormatInt(who.Version, 10)
	f.ActorName = name
	return renderForm(r, f, nil, 200)
}
func Store(r *web.Request) *web.Response  { return mutate(r, "create") }
func Update(r *web.Request) *web.Response { return mutate(r, "update") }
func Remove(r *web.Request) *web.Response { return mutate(r, "remove") }
func mutate(r *web.Request, action string) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	f, e := r.Bind[Form]()
	if e != nil {
		return web.Fail(e)
	}
	f.IsNew, f.Removing = action == "create", action == "remove"
	if !f.IsNew {
		f.ID, e = itemID(r)
		if e != nil {
			return web.Fail(e)
		}
	}
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	f.ActorName = name
	if f.ActorPerson != strconv.FormatInt(who.PersonID, 10) || f.ActorVersion != strconv.FormatInt(who.Version, 10) {
		return renderForm(r, f, domain.ErrActorChanged, 409)
	}
	in := domain.Input{Key: f.Key, Title: f.Title, Quantity: f.Quantity}
	for _, v := range []struct {
		raw, field string
		out        *int64
	}{{f.Version, "version", &in.Version}, {f.HouseVersion, "household_version", &in.HouseholdVersion}, {f.Store, "store_id", &in.StoreID}} {
		if v.raw == "" && v.field == "store_id" {
			continue
		}
		*v.out, e = strconv.ParseInt(v.raw, 10, 64)
		if e != nil || *v.out < 0 {
			return renderForm(r, f, inputError(v.field, "Load the saved form and choose a valid value."), 422)
		}
	}
	var item models.ShoppingItem
	switch action {
	case "create":
		item, e = domain.Create(r, in, who)
	case "update":
		item, e = domain.Update(r, f.ID, in, who)
	case "remove":
		e = domain.Remove(r, f.ID, in.Version, in.HouseholdVersion, who)
	}
	if e != nil {
		status := 422
		if errors.Is(e, domain.ErrConflict) || errors.Is(e, domain.ErrActorChanged) {
			status = 409
		}
		var input *web.InputError
		if status != 409 && !errors.As(e, &input) {
			return web.Fail(e)
		}
		return renderForm(r, f, e, status)
	}
	message := "Item saved."
	if action == "remove" || item.DeletedAt != nil {
		message = "Item removed. Its identity and activity are retained."
	}
	return web.Redirect(ListURL(scopeValue(f.Scope), false, "")).With("status", message)
}
func inputError(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
func originalName(value string) string {
	if value == "" {
		return "Unknown historical attribution"
	}
	return value
}
func originalTime(at *time.Time) string {
	if at == nil {
		return "Unknown original time"
	}
	return at.UTC().Format(time.RFC3339)
}
func itemForm(i models.ShoppingItem) Form {
	f := Form{ID: i.ID, Key: i.EntryKey, Title: i.Title, Quantity: i.Quantity, Store: "0", Version: strconv.FormatInt(i.Version, 10), CreatedBy: originalName(i.CreatedByName), Created: originalTime(i.OriginalCreatedAt)}
	if i.StoreID != nil {
		f.Store = strconv.FormatInt(*i.StoreID, 10)
	}
	if i.Done {
		f.PickedBy, f.PickedAt = originalName(i.CompletedByName), originalTime(i.CompletedAt)
	}
	return f
}
func renderForm(r *web.Request, f Form, problem error, status int) *web.Response {
	if problem != nil && !f.IsNew {
		saved, e := model.Query[models.ShoppingItem]().WhereEq("household_id", int64(1)).WhereEq("id", f.ID).First(r)
		if e != nil {
			return web.Fail(e)
		}
		meta := itemForm(saved)
		f.CreatedBy, f.Created, f.PickedBy, f.PickedAt = meta.CreatedBy, meta.Created, meta.PickedBy, meta.PickedAt
	}
	f.Scope = scopeValue(f.Scope)
	f.BackURL = ListURL(f.Scope, false, "")
	f.Action = "/shopping"
	f.ReloadURL = "/shopping/create?store=" + urlScope(f.Scope)
	if !f.IsNew {
		f.Action = fmt.Sprintf("/shopping/%d", f.ID)
		f.ReloadURL = f.Action + "/edit?store=" + urlScope(f.Scope)
	}
	if f.Removing {
		f.Action += "/remove"
		f.ReloadURL = fmt.Sprintf("/shopping/%d/remove?store=%s", f.ID, urlScope(f.Scope))
	}
	stores, e := domain.Stores(r, true)
	if e != nil {
		return web.Fail(e)
	}
	f.Stores = []Option{{"0", "Any store", f.Store == "" || f.Store == "0"}}
	found := f.Store == "" || f.Store == "0"
	for _, s := range stores {
		id := strconv.FormatInt(s.ID, 10)
		if s.ArchivedAt != nil && id != f.Store {
			continue
		}
		label := s.Name
		if s.ArchivedAt != nil {
			label += " (archived)"
		}
		f.Stores = append(f.Stores, Option{id, label, id == f.Store})
		found = found || id == f.Store
	}
	if !found {
		f.Stores = append(f.Stores, Option{f.Store, "Unavailable selected store", true})
	}
	f.Conflict = errors.Is(problem, domain.ErrConflict) || errors.Is(problem, domain.ErrActorChanged)
	res := web.View("shopping.form", struct{ ItemForm Form }{f}).WithStatus(status).WithHeader("Cache-Control", "no-store")
	var input *web.InputError
	if errors.As(problem, &input) {
		res = res.WithErrors(input)
	}
	return res
}
