package chores

import (
	"app/attribution"
	domain "app/chores"
	"app/models"
	"app/people"
	"errors"
	"fmt"
	"go.laravel.com/auth"
	"go.laravel.com/web"
	"net/url"
	"strconv"
	"time"
)

type Query struct {
	Person      string `json:"person"`
	Routine     string `json:"routine"`
	Scope       string `json:"scope"`
	ChartPerson string `json:"chart_person"`
	Period      string `json:"period"`
	Date        string `json:"date"`
	Before      string `json:"before"`
	Key         string `json:"key"`
	Scenario    string `json:"scenario"`
}

func normalizedFilter(f domain.Filter) domain.Filter {
	if f.Person == "" {
		f.Person = "all"
	}
	if f.Routine == "" {
		f.Routine = "all"
	}
	if f.Scope == "" {
		f.Scope = "today"
	}
	return f
}
func listFilter(q Query) domain.Filter {
	return normalizedFilter(domain.Filter{Person: q.Person, Routine: q.Routine, Scope: q.Scope})
}
func filterQuery(f domain.Filter) url.Values {
	f = normalizedFilter(f)
	return url.Values{"person": {f.Person}, "routine": {f.Routine}, "scope": {f.Scope}}
}
func ListURL(f domain.Filter, demo bool, scenario string) string {
	base := "/chores"
	q := filterQuery(f)
	if demo {
		base = "/preview/chores"
		q.Set("scenario", scenario)
	}
	return base + "?" + q.Encode()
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
		if !validDemo(q, false) {
			return web.Abort(404)
		}
		b = domain.Demo(listFilter(q), q.Scenario)
	} else {
		b, e = domain.Read(r, listFilter(q))
	}
	if e != nil {
		return readError(e)
	}
	who := attribution.Actor{}
	if models.CurrentUser(r) != nil {
		who, _, e = actor(r)
		if e != nil {
			return web.Fail(e)
		}
	}
	page := makePage(b, models.CurrentUser(r) != nil, demo, who, q.Scenario)
	page.CanManage = models.CurrentUser(r) != nil && models.CurrentUser(r).Role == models.RoleAdmin
	page.Status, _ = r.Session().Value[string]("status")
	return web.View("chores.show", struct{ Chores Page }{page}).WithHeader("Cache-Control", "no-store")
}
func Charts(r *web.Request) *web.Response        { return charts(r, false) }
func PreviewCharts(r *web.Request) *web.Response { return charts(r, true) }
func charts(r *web.Request, demo bool) *web.Response {
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	f := domain.ChartFilter{Period: q.Period, Date: q.Date, Person: q.ChartPerson}
	var c domain.Chart
	var members []models.Person
	if demo {
		if !validDemo(q, true) {
			return web.Abort(404)
		}
		c = domain.DemoChart(f)
		b := domain.Demo(domain.Filter{}, "")
		members = b.People
	} else {
		c, e = domain.ChartRead(r, f)
		if e == nil {
			members, e = people.List(r, true)
		}
	}
	if e != nil {
		return readError(e)
	}
	page := makeChartsPage(c, demo)
	page.SetFilters(listFilter(q), q.ChartPerson, members)
	return web.View("chores.charts", struct{ Charts ChartPage }{page}).WithHeader("Cache-Control", "no-store")
}
func History(r *web.Request) *web.Response        { return history(r, false) }
func PreviewHistory(r *web.Request) *web.Response { return history(r, true) }
func history(r *web.Request, demo bool) *web.Response {
	q, e := r.Query[Query]()
	if e != nil {
		return web.Fail(e)
	}
	before := int64(0)
	if q.Before != "" {
		before, e = strconv.ParseInt(q.Before, 10, 64)
		if e != nil || before < 1 {
			return web.Abort(422)
		}
	}
	var rows []models.ChoreCredit
	var next int64
	if demo {
		rows = domain.DemoCredits()
	} else {
		rows, next, e = domain.Credits(r, q.Key, before)
	}
	if e != nil {
		return readError(e)
	}
	page := makeHistoryPage(rows, next, demo)
	page.SetEntryKey(q.Key)
	return web.View("chores.history", struct{ History HistoryPage }{page}).WithHeader("Cache-Control", "no-store")
}
func readError(e error) *web.Response {
	if errors.Is(e, domain.ErrCapacity) {
		return actionError(503, "This view is too large. Choose a smaller filter or period.", "/chores")
	}
	var input *web.InputError
	if errors.As(e, &input) {
		return actionError(422, "Choose a valid person, routine, scope or date. No household records changed.", "/chores")
	}
	return web.Fail(e)
}
func choreID(r *web.Request) (int64, error) {
	id, e := r.PathInt("chore")
	if e != nil || id < 1 {
		return 0, web.Errorf(404, "Chore not found.")
	}
	return id, nil
}

type CompletionForm struct {
	Version           string `json:"version"`
	HouseVersion      string `json:"household_version"`
	CompletionVersion string `json:"completion_version"`
	Day               string `json:"day"`
	Done              string `json:"done"`
	ActorPerson       string `json:"actor_person"`
	ActorVersion      string `json:"actor_version"`
	Person            string `json:"person"`
	Routine           string `json:"routine"`
	Scope             string `json:"scope"`
}

func Complete(r *web.Request) *web.Response {
	if res := member(r); res != nil {
		return res
	}
	f, e := r.Bind[CompletionForm]()
	if e != nil {
		return web.Fail(e)
	}
	id, e := choreID(r)
	if e != nil {
		return web.Fail(e)
	}
	back := ListURL(domain.Filter{Person: f.Person, Routine: f.Routine, Scope: f.Scope}, false, "")
	who, _, e := actor(r)
	if e != nil {
		return web.Fail(e)
	}
	if f.ActorPerson != strconv.FormatInt(who.PersonID, 10) || f.ActorVersion != strconv.FormatInt(who.Version, 10) {
		return actionError(409, "Attribution changed. This action was not saved. Load the current list and review before trying again.", back)
	}
	values := []string{f.Version, f.HouseVersion, f.CompletionVersion}
	nums := make([]int64, 3)
	for i, s := range values {
		nums[i], e = strconv.ParseInt(s, 10, 64)
		if e != nil || nums[i] < 0 {
			return actionError(422, "Load the current list before completing or reopening a chore.", back)
		}
	}
	if f.Done != "true" && f.Done != "false" {
		return actionError(422, "Choose Complete or Reopen from the current list.", back)
	}
	_, e = domain.SetDone(r, id, nums[0], nums[1], nums[2], f.Day, f.Done == "true", who)
	if errors.Is(e, domain.ErrConflict) || errors.Is(e, domain.ErrActorChanged) {
		return actionError(409, fmt.Sprintf("Your %s action for %s was not saved. The chore, completion, attribution or household date changed. Load the current list and review before trying again.", map[bool]string{true: "complete", false: "reopen"}[f.Done == "true"], f.Day), back)
	}
	if e != nil {
		return web.Fail(e)
	}
	return web.Redirect(back).With("status", "Chore updated. Credit belongs to the actual completer; reopening retracts only this cycle.")
}
func actionError(status int, message, back string) *web.Response {
	return web.View("chores.action", struct{ Message, BackURL string }{message, back}).WithStatus(status).WithHeader("Cache-Control", "no-store")
}

// Eligibility changes never delete assignment or retained credit.
type EligibilityRow struct {
	ID, Version, Name  string
	Eligible, Archived bool
}
type SettingsPage struct {
	Rows     []EligibilityRow
	Conflict bool
}
type SettingsForm struct {
	People   []string `json:"people"`
	Eligible []string `json:"eligible"`
}

func Settings(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	members, e := people.List(r, true)
	if e != nil {
		return web.Fail(e)
	}
	p := SettingsPage{}
	for _, m := range members {
		p.Rows = append(p.Rows, EligibilityRow{strconv.FormatInt(m.ID, 10), strconv.FormatInt(m.Version, 10), m.Name, m.ChoreEligible, m.ArchivedAt != nil})
	}
	return settingsView(p, nil, 200)
}
func SaveSettings(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	f, e := r.Bind[SettingsForm]()
	if e != nil {
		return web.Fail(e)
	}
	if len(f.People) > 1000 {
		return actionError(422, "Too many people in this settings form.", "/chores/settings")
	}
	eligible := map[string]bool{}
	for _, id := range f.Eligible {
		if eligible[id] {
			return actionError(422, "Choose each person once.", "/chores/settings")
		}
		eligible[id] = true
	}
	members, e := people.List(r, true)
	if e != nil {
		return web.Fail(e)
	}
	names := map[int64]models.Person{}
	for _, m := range members {
		names[m.ID] = m
	}
	choices := []domain.Eligibility{}
	p := SettingsPage{}
	for _, raw := range f.People {
		var id, version int64
		if _, e = fmt.Sscanf(raw, "%d:%d", &id, &version); e != nil || fmt.Sprintf("%d:%d", id, version) != raw {
			return actionError(422, "Load the current chore settings form.", "/chores/settings")
		}
		v := strconv.FormatInt(id, 10)
		m := names[id]
		choices = append(choices, domain.Eligibility{PersonID: id, Version: version, Eligible: eligible[v]})
		p.Rows = append(p.Rows, EligibilityRow{v, strconv.FormatInt(version, 10), m.Name, eligible[v], m.ArchivedAt != nil})
		delete(eligible, v)
	}
	if len(eligible) > 0 {
		return actionError(422, "An eligibility choice was outside the submitted roster.", "/chores/settings")
	}
	e = domain.SetEligibility(r, choices)
	if errors.Is(e, domain.ErrConflict) {
		p.Conflict = true
		return settingsView(p, nil, 409)
	}
	if e != nil {
		var input *web.InputError
		if errors.As(e, &input) {
			return settingsView(p, input, 422)
		}
		return web.Fail(e)
	}
	return web.Redirect("/chores").With("status", "Chore eligibility saved. Retained history is preserved.")
}
func settingsView(p SettingsPage, e *web.InputError, status int) *web.Response {
	res := web.View("chores.settings", p).WithStatus(status).WithHeader("Cache-Control", "no-store")
	if e != nil {
		res = res.WithErrors(e)
	}
	return res
}

func validDemo(q Query, chart bool) bool {
	if q.Scenario != "" && q.Scenario != "ready" && q.Scenario != "empty" && q.Scenario != "long" {
		return false
	}
	for _, s := range []string{q.Person, q.ChartPerson} {
		if s != "" && s != "all" && s != "household" && s != "1" && s != "2" {
			return false
		}
	}
	if q.Routine != "" && q.Routine != "all" && q.Routine != "Morning" && q.Routine != "Afternoon" && q.Routine != "Evening" {
		return false
	}
	if q.Scope != "" && q.Scope != "today" && q.Scope != "all" {
		return false
	}
	if chart {
		if q.Period != "" && q.Period != "day" && q.Period != "month" && q.Period != "year" {
			return false
		}
		if q.Date != "" {
			d, e := time.Parse("2006-01-02", q.Date)
			if e != nil || d.Year() < 1 || d.Year() > 9998 || d.Format("2006-01-02") != q.Date {
				return false
			}
		}
	}
	return true
}
