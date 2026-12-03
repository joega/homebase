package sports

import (
	"app/households"
	"app/jobs"
	"app/models"
	"app/services"
	domain "app/sports"
	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/web"
	"net/http"
	"slices"
	"time"
)

func Show(r *web.Request) *web.Response    { return show(r, false) }
func Preview(r *web.Request) *web.Response { return show(r, true) }
func show(r *web.Request, demo bool) *web.Response {
	q, response := query(r, false, demo)
	if response != nil {
		return response
	}
	settings, e := domain.CurrentSettings(r)
	if e != nil {
		return web.Fail(e)
	}
	now := date.Now(r)
	if demo {
		settings, _, now, e = domain.Demo(nil, q.Scenario)
		if e != nil {
			return web.Abort(http.StatusNotFound)
		}
		q.Timezone = "America/New_York"
		if r.URL.Query().Get("date") == "" {
			q.Date = "2026-12-02"
		}
	}
	requests := resources(q, settings)
	var snapshots []domain.Snapshot
	if demo {
		settings, snapshots, now, e = domain.Demo(requests, q.Scenario)
	} else {
		snapshots, e = services.From(r).Sports.Read(r, requests)
	}
	if e != nil {
		return web.Fail(e)
	}
	page := makePage(settings, snapshots, q, now, models.CurrentUser(r) != nil && models.CurrentUser(r).Role == models.RoleAdmin, demo)
	page.Status, _ = r.Session().Value[string]("status")
	return web.View("sports.show", page).WithHeader("Cache-Control", "no-store")
}
func Load(r *web.Request) *web.Response {
	q, response := query(r, true, false)
	if response != nil {
		return response
	}
	settings, e := domain.CurrentSettings(r)
	if e != nil {
		return web.Fail(e)
	}
	requests := resources(q, settings)
	if len(requests) == 0 {
		return web.Redirect("/sports").With("status", "Choose followed leagues in sports settings first.")
	}
	if e = services.From(r).Sports.Demand(r, requests); e != nil {
		return web.Fail(e)
	}
	if _, e = queue.Dispatch(r, jobs.RefreshSports{}); e != nil {
		return web.Redirect(ViewURL(q, false)).With("status", "The request is saved. A scheduled worker will retry later.")
	}
	return web.Redirect(ViewURL(q, false)).With("status", "Shared sports update queued. Refresh the view to check for saved results.")
}
func PreviewLoad(r *web.Request) *web.Response {
	q, response := query(r, true, true)
	if response != nil {
		return response
	}
	return web.Redirect(ViewURL(q, true))
}
func query(r *web.Request, post, demo bool) (Query, *web.Response) {
	house, e := households.Current(r)
	if e != nil {
		return Query{}, web.Fail(e)
	}
	if house == nil {
		return Query{}, web.Redirect("/")
	}
	var q Query
	if post {
		q, e = r.Bind[Query]()
	} else {
		q, e = r.Query[Query]()
	}
	if e != nil {
		return q, web.Fail(e)
	}
	q.Timezone = house.Timezone
	clock := date.Now(r)
	if demo {
		_, _, clock, e = domain.Demo(nil, q.Scenario)
		if e != nil {
			return q, web.Abort(http.StatusNotFound)
		}
		q.Timezone = "America/New_York"
	}
	zone, _ := time.LoadLocation(q.Timezone)
	if q.Date == "" {
		q.Date = clock.In(zone).Format("2006-01-02")
	}
	if q.Tab == "" {
		q.Tab = "scores"
	}
	if q.Filter == "" {
		q.Filter = "all"
	}
	if q.League != "" {
		if _, ok := domain.FindLeague(q.League); !ok {
			return q, web.Abort(http.StatusNotFound)
		}
	}
	if !slices.Contains([]string{"scores", "standings", "schedule", "detail"}, q.Tab) || !slices.Contains([]string{"all", "live", "favorites"}, q.Filter) {
		return q, web.Abort(http.StatusNotFound)
	}
	if q.Tab != "scores" && q.League == "" {
		q.League = "nhl"
	}
	if q.From != "" && q.From != "following" && q.From != "schedule" {
		if _, ok := domain.FindLeague(q.From); !ok {
			return q, web.Abort(http.StatusNotFound)
		}
	}
	if q.Team != "" && !domain.ValidID(q.Team) || q.Event != "" && !domain.ValidID(q.Event) || q.Tab == "detail" && q.Event == "" {
		return q, web.Abort(http.StatusNotFound)
	}
	d, e := time.Parse("2006-01-02", q.Date)
	if e != nil || d.Format("2006-01-02") != q.Date {
		return q, web.Abort(http.StatusNotFound)
	}
	today, _ := time.Parse("2006-01-02", clock.In(zone).Format("2006-01-02"))
	if d.Before(today.AddDate(0, 0, -30)) || d.After(today.AddDate(0, 0, 30)) {
		return q, web.Abort(http.StatusNotFound)
	}
	return q, nil
}
func resources(q Query, settings domain.Settings) []domain.Request {
	league := q.League
	switch q.Tab {
	case "standings":
		return []domain.Request{{Kind: domain.Standings, League: league}}
	case "schedule":
		out := []domain.Request{{Kind: domain.Catalog, League: league}}
		if q.Team != "" {
			out = append(out, domain.Request{Kind: domain.Schedule, League: league, ID: q.Team, Timezone: q.Timezone})
		}
		return out
	case "detail":
		out := []domain.Request{{Kind: domain.Detail, League: league, ID: q.Event}, {Kind: domain.Scores, League: league, Date: q.Date, Timezone: q.Timezone}}
		if q.From == "schedule" && q.Team != "" {
			out = append(out, domain.Request{Kind: domain.Schedule, League: league, ID: q.Team, Timezone: q.Timezone})
		}
		return out
	}
	leagues := settings.Followed
	if league != "" {
		leagues = []string{league}
	}
	out := []domain.Request{}
	for _, l := range leagues {
		out = append(out, domain.Request{Kind: domain.Scores, League: l, Date: q.Date, Timezone: q.Timezone})
	}
	return out
}
