package shopping

import (
	"app/attribution"
	"app/models"
	domain "app/shopping"
	"errors"
	"fmt"
	"go.laravel.com/web"
	"net/url"
	"strconv"
)

type Query struct {
	Store    string `json:"store"`
	Scenario string `json:"scenario"`
}

func scopeValue(s string) string {
	if s == "" {
		return "all"
	}
	return s
}
func urlScope(s string) string { return url.QueryEscape(s) }
func itemID(r *web.Request) (int64, error) {
	id, e := r.PathInt("item")
	if e != nil || id < 1 {
		return 0, web.Errorf(404, "Shopping item not found.")
	}
	return id, nil
}
func Show(r *web.Request) *web.Response    { return show(r, false) }
func Preview(r *web.Request) *web.Response { return show(r, true) }
func show(r *web.Request, demo bool) *web.Response {
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	var b domain.Board
	if demo {
		b, e = domain.Demo(scopeValue(q.Store), q.Scenario)
	} else {
		b, e = domain.Read(r, scopeValue(q.Store))
	}
	if e != nil {
		if demo {
			return web.Abort(404)
		}
		return readError(e)
	}
	who := attribution.Actor{}
	if models.CurrentUser(r) != nil {
		who, _, e = actor(r)
		if e != nil {
			return web.Fail(e)
		}
	}
	p := makePage(b, models.CurrentUser(r) != nil, demo, who, q.Scenario)
	p.CanManage = models.CurrentUser(r) != nil && models.CurrentUser(r).Role == models.RoleAdmin
	p.Status, _ = r.Session().Value[string]("status")
	return web.View("shopping.show", struct{ Shopping Page }{p}).WithHeader("Cache-Control", "no-store")
}
func readError(e error) *web.Response {
	if errors.Is(e, domain.ErrCapacity) {
		return actionError(503, "This list is too large. Choose a smaller store scope.", "/shopping")
	}
	var input *web.InputError
	if errors.As(e, &input) {
		return actionError(422, "Choose a valid store scope. No household records changed.", "/shopping")
	}
	return web.Fail(e)
}
func actionError(status int, message, back string) *web.Response {
	return web.View("shopping.action", struct{ Message, BackURL string }{message, back}).WithStatus(status).WithHeader("Cache-Control", "no-store")
}

type PickupForm struct {
	Version      string `json:"version"`
	HouseVersion string `json:"household_version"`
	Picked       string `json:"picked"`
	ActorPerson  string `json:"actor_person"`
	ActorVersion string `json:"actor_version"`
	Store        string `json:"store"`
}

func Pickup(r *web.Request) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	f, e := r.Bind[PickupForm]()
	if e != nil {
		return web.Fail(e)
	}
	id, e := itemID(r)
	if e != nil {
		return web.Fail(e)
	}
	back := ListURL(scopeValue(f.Store), false, "")
	who, _, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	if f.ActorPerson != strconv.FormatInt(who.PersonID, 10) || f.ActorVersion != strconv.FormatInt(who.Version, 10) {
		return actionError(409, "Attribution changed. Pickup was not changed. Load the current list and review before trying again.", back)
	}
	version, e := strconv.ParseInt(f.Version, 10, 64)
	if e != nil || version < 1 {
		return actionError(422, "Load the current item before changing its pickup state.", back)
	}
	house, e := strconv.ParseInt(f.HouseVersion, 10, 64)
	if e != nil || house < 1 {
		return actionError(422, "Load the current household context.", back)
	}
	if f.Picked != "true" && f.Picked != "false" {
		return actionError(422, "Choose Pick up or Reopen from the list.", back)
	}
	_, e = domain.SetPicked(r, id, version, house, f.Picked == "true", who)
	if errors.Is(e, domain.ErrConflict) || errors.Is(e, domain.ErrActorChanged) {
		return actionError(409, "Pickup was not changed. The item, household context or attribution changed. Load the current list and review before trying again.", back)
	}
	if e != nil {
		return web.Fail(e)
	}
	return web.Redirect(back).With("status", "Pickup state saved. Shopping actions do not earn chore credit.")
}

type ClearPage struct {
	Board              domain.Board
	Actor              attribution.Actor
	ActorName, BackURL string
	Captured           []string
}

func ReviewClear(r *web.Request) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	b, e := domain.Read(r, scopeValue(q.Store))
	if e != nil {
		return readError(e)
	}
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	p := ClearPage{Board: b, Actor: who, ActorName: name, BackURL: ListURL(b.Scope, false, "")}
	for _, item := range b.Captured {
		p.Captured = append(p.Captured, fmt.Sprintf("%d:%d:%s", item.ID, item.Version, item.Key))
	}
	return web.View("shopping.clear", p).WithHeader("Cache-Control", "no-store")
}

type ClearForm struct {
	Store        string   `json:"store"`
	HouseVersion string   `json:"household_version"`
	ActorPerson  string   `json:"actor_person"`
	ActorVersion string   `json:"actor_version"`
	Items        []string `json:"items"`
}

func Clear(r *web.Request) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	f, e := r.Bind[ClearForm]()
	if e != nil {
		return web.Fail(e)
	}
	back := ListURL(scopeValue(f.Store), false, "")
	who, _, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	if f.ActorPerson != strconv.FormatInt(who.PersonID, 10) || f.ActorVersion != strconv.FormatInt(who.Version, 10) {
		return actionError(409, "Attribution changed. Nothing was cleared. Load the current list and review again.", back)
	}
	house, e := strconv.ParseInt(f.HouseVersion, 10, 64)
	if e != nil || house < 1 || len(f.Items) > 1000 {
		return actionError(422, "Load the current list and review clearing again.", back)
	}
	captured := []domain.ItemVersion{}
	for _, raw := range f.Items {
		var id, version int64
		var key string
		if _, e = fmt.Sscanf(raw, "%d:%d:%s", &id, &version, &key); e != nil || fmt.Sprintf("%d:%d:%s", id, version, key) != raw {
			return actionError(422, "A captured item is invalid. Nothing was cleared.", back)
		}
		captured = append(captured, domain.ItemVersion{ID: id, Version: version, Key: key})
	}
	n, e := domain.ClearPicked(r, scopeValue(f.Store), house, captured, who)
	if errors.Is(e, domain.ErrConflict) || errors.Is(e, domain.ErrActorChanged) {
		return actionError(409, "Nothing was cleared. A reviewed item, attribution or household context changed. Load the current list and review again; new items stay saved.", back)
	}
	if e != nil {
		var input *web.InputError
		if errors.As(e, &input) {
			return actionError(422, "The reviewed scope or items were invalid. Nothing was cleared.", back)
		}
		return web.Fail(e)
	}
	return web.Redirect(back).With("status", fmt.Sprintf("Cleared %d reviewed picked-up items. New and unreviewed items stay saved.", n))
}
