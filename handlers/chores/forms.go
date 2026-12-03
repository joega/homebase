package chores

import (
	"app/attribution"
	domain "app/chores"
	"app/households"
	"app/models"
	"app/people"
	"errors"
	"fmt"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
	"strconv"
	"strings"
	"time"
)

type Option struct {
	Value, Label string
	Selected     bool
}
type Form struct {
	Key                                 string   `json:"key"`
	Title                               string   `json:"title"`
	Date                                string   `json:"date"`
	Routine                             string   `json:"routine"`
	Repeat                              string   `json:"repeat"`
	Every                               string   `json:"repeat_every"`
	Days                                []string `json:"days"`
	Until                               string   `json:"repeat_until"`
	Person                              string   `json:"person_id"`
	Version                             string   `json:"version"`
	HouseVersion                        string   `json:"household_version"`
	ActorPerson                         string   `json:"actor_person_id"`
	ActorVersion                        string   `json:"actor_version"`
	PersonFilter                        string   `json:"person"`
	RoutineFilter                       string   `json:"routine_filter"`
	Scope                               string   `json:"scope"`
	ID                                  int64    `json:"-"`
	IsNew, Conflict, Removing           bool     `json:"-"`
	Timezone                            string   `json:"-"`
	ActorName                           string   `json:"-"`
	Status                              string   `json:"-"`
	BackURL                             string   `json:"-"`
	ReloadURL                           string   `json:"-"`
	Action                              string   `json:"-"`
	CreatedBy                           string   `json:"-"`
	OriginalCreated                     string   `json:"-"`
	ContextTimezone                     string   `json:"context_timezone"`
	People, Repeats, Weekdays, Routines []Option `json:"-"`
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
	if response := member(r); response != nil {
		return response
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	filter := listFilter(q)
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	f := Form{IsNew: true, Key: domain.NewKey(), Routine: "Morning", PersonFilter: filter.Person, RoutineFilter: filter.Routine, Scope: filter.Scope, Every: "1", Person: strconv.FormatInt(who.PersonID, 10), Version: "0", HouseVersion: strconv.FormatInt(h.Version, 10), ActorPerson: strconv.FormatInt(who.PersonID, 10), ActorVersion: strconv.FormatInt(who.Version, 10), ActorName: name}
	return renderForm(r, f, nil, 200)
}
func Edit(r *web.Request) *web.Response          { return edit(r, false) }
func ConfirmRemove(r *web.Request) *web.Response { return edit(r, true) }
func edit(r *web.Request, removing bool) *web.Response {
	if response := member(r); response != nil {
		return response
	}
	id, e := choreID(r)
	if e != nil {
		return web.Fail(e)
	}
	item, e := domain.Find(r, id)
	if e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	filter := listFilter(q)
	who, name, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	f := choreForm(item)
	f.PersonFilter, f.RoutineFilter, f.Scope, f.HouseVersion = filter.Person, filter.Routine, filter.Scope, strconv.FormatInt(h.Version, 10)
	f.ActorPerson, f.ActorVersion, f.ActorName = strconv.FormatInt(who.PersonID, 10), strconv.FormatInt(who.Version, 10), name
	f.Removing = removing
	return renderForm(r, f, nil, 200)
}
func Store(r *web.Request) *web.Response  { return mutate(r, "create") }
func Update(r *web.Request) *web.Response { return mutate(r, "update") }
func Remove(r *web.Request) *web.Response { return mutate(r, "remove") }
func mutate(r *web.Request, action string) *web.Response {
	if response := member(r); response != nil {
		return response
	}
	f, e := r.Bind[Form]()
	if e != nil {
		return web.Fail(e)
	}
	f.IsNew, f.Removing = action == "create", action == "remove"
	if action != "create" {
		f.ID, e = choreID(r)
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
	in, e := parseForm(f)
	if e != nil {
		return renderForm(r, f, e, 422)
	}
	var item models.Chore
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
	message := "Chore saved."
	if action == "remove" || item.DeletedAt != nil {
		message = "Chore removed. Retained credit and activity remain in history."
	}
	return web.Redirect(ListURL(formFilter(f), false, "")).With("status", message)
}
func parseForm(f Form) (domain.Input, error) {
	inputErr := func(field, message string) error {
		return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
	}
	in := domain.Input{Key: f.Key, Title: f.Title, Date: f.Date, Routine: f.Routine, Repeat: f.Repeat, RepeatUntil: f.Until}
	var e error
	if f.Every == "" {
		in.RepeatEvery = 1
	} else {
		in.RepeatEvery, e = strconv.Atoi(f.Every)
		if e != nil {
			return in, inputErr("repeat_every", "Enter a whole repeat interval between 1 and 99.")
		}
	}
	for _, s := range f.Days {
		v, e := strconv.Atoi(s)
		if e != nil || v < 0 || v > 6 {
			return in, inputErr("days", "Choose valid weekdays.")
		}
		in.RepeatDays |= 1 << v
	}
	for _, v := range []struct {
		raw, field string
		target     *int64
	}{{f.Person, "person_id", &in.PersonID}, {f.Version, "version", &in.Version}, {f.HouseVersion, "household_version", &in.HouseholdVersion}} {
		if v.raw == "" && v.field == "person_id" {
			continue
		}
		n, e := strconv.ParseInt(v.raw, 10, 64)
		if e != nil || n < 0 {
			return in, inputErr(v.field, "Load the saved form and choose a valid value.")
		}
		*v.target = n
	}
	return in, nil
}
func choreForm(e models.Chore) Form {
	f := Form{ID: e.ID, Key: e.EntryKey, Title: e.Title, Date: e.Date, Routine: e.Routine, Repeat: e.Repeat, Until: e.RepeatUntil, Every: strconv.Itoa(e.RepeatEvery), Version: strconv.FormatInt(e.Version, 10), Person: "0", CreatedBy: e.CreatedByName}
	if e.PersonID != nil {
		f.Person = strconv.FormatInt(*e.PersonID, 10)
	}
	for i := 0; i < 7; i++ {
		if e.RepeatDays&(1<<i) != 0 {
			f.Days = append(f.Days, strconv.Itoa(i))
		}
	}
	if f.CreatedBy == "" {
		f.CreatedBy = "Unknown historical attribution"
	}
	if e.OriginalCreatedAt != nil {
		f.OriginalCreated = e.OriginalCreatedAt.UTC().Format(time.RFC3339)
	} else {
		f.OriginalCreated = "Unknown original creation time"
	}
	return f
}
func renderForm(r *web.Request, f Form, problem error, status int) *web.Response {
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/")
	}
	if problem != nil && !f.IsNew {
		// Retain the submitted draft, but read immutable creation metadata from
		// the saved chore. This also works after another browser removes it.
		saved, err := model.Query[models.Chore]().WhereEq("household_id", h.ID).WhereEq("id", f.ID).First(r)
		if err != nil {
			return web.Fail(err)
		}
		original := choreForm(saved)
		f.CreatedBy, f.OriginalCreated = original.CreatedBy, original.OriginalCreated
	}
	f.Timezone = h.Timezone
	if f.ContextTimezone == "" {
		f.ContextTimezone = h.Timezone
	}
	filter := formFilter(f)
	f.BackURL = ListURL(formFilter(f), false, "")
	f.Action = "/chores"
	f.ReloadURL = "/chores/create?" + filterQuery(filter).Encode()
	if !f.IsNew {
		f.Action = fmt.Sprintf("/chores/%d", f.ID)
		f.ReloadURL = f.Action + "/edit?" + filterQuery(filter).Encode()
	}
	if f.Removing {
		f.Action += "/remove"
		f.ReloadURL = strings.Replace(f.ReloadURL, "/edit?", "/remove?", 1)
	}
	members, e := people.List(r, true)
	if e != nil {
		return web.Fail(e)
	}
	f.People = []Option{{"0", "Household", f.Person == "" || f.Person == "0"}}
	found := f.Person == "" || f.Person == "0"
	for _, p := range members {
		id := strconv.FormatInt(p.ID, 10)
		if (p.ArchivedAt != nil || !p.ChoreEligible) && id != f.Person {
			continue
		}
		label := p.Name
		if p.ArchivedAt != nil {
			label += " (archived)"
		}
		if !p.ChoreEligible {
			label += " (excluded; displays as Household)"
		}
		f.People = append(f.People, Option{id, label, f.Person == id})
		found = found || f.Person == id
	}
	if !found {
		f.People = append(f.People, Option{f.Person, "Unavailable selected person", true})
	}
	for _, routine := range []string{"Morning", "Afternoon", "Evening"} {
		f.Routines = append(f.Routines, Option{routine, routine, routine == f.Routine})
	}
	for _, v := range []struct{ value, label string }{{"", "One time"}, {"daily", "Daily"}, {"weekdays", "Weekdays"}, {"weekly", "Weekly"}, {"custom", "Selected weekdays"}, {"monthly", "Monthly"}, {"yearly", "Yearly"}} {
		f.Repeats = append(f.Repeats, Option{v.value, v.label, f.Repeat == v.value})
	}
	for _, i := range []int{1, 2, 3, 4, 5, 6, 0} {
		value := strconv.Itoa(i)
		selected := false
		for _, s := range f.Days {
			selected = selected || s == value
		}
		f.Weekdays = append(f.Weekdays, Option{value, time.Weekday(i).String(), selected})
	}
	if errors.Is(problem, domain.ErrConflict) || errors.Is(problem, domain.ErrActorChanged) {
		f.Conflict = true
	}
	response := web.View("chores.form", struct{ ChoreForm Form }{f}).WithHeader("Cache-Control", "no-store").WithStatus(status)
	var input *web.InputError
	if errors.As(problem, &input) {
		response = response.WithErrors(input)
	}
	return response
}

func formFilter(f Form) domain.Filter {
	return normalizedFilter(domain.Filter{Person: f.PersonFilter, Routine: f.RoutineFilter, Scope: f.Scope})
}
