package calendar

import (
	domain "app/calendar"
	"app/households"
	"app/models"
	"errors"
	"go.laravel.com/cookie"
	"go.laravel.com/date"
	"go.laravel.com/web"
	"net/http"
	"time"
)

type Context struct {
	Mode     string `json:"mode"`
	Date     string `json:"date"`
	Agenda   string `json:"agenda"`
	Scenario string `json:"scenario"`
	On       string `json:"on"`
}

func Show(r *web.Request) *web.Response    { return show(r, false) }
func Preview(r *web.Request) *web.Response { return show(r, true) }
func preference(r *web.Request) string {
	if c, e := r.Cookie("homebase_calendar_mode"); e == nil && domain.ValidMode(c.Value) {
		return c.Value
	}
	return "day"
}
func show(r *web.Request, demo bool) *web.Response {
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/")
	}
	q, e := r.Query[Context]()
	if e != nil {
		return web.Fail(e)
	}
	mode := q.Mode
	if mode == "" {
		mode = preference(r)
		if demo {
			mode = "3day"
		}
	}
	if !domain.ValidMode(mode) {
		return web.Abort(404)
	}
	clock := date.Now(r)
	zone, e := time.LoadLocation(h.Timezone)
	if e != nil {
		return web.Fail(e)
	}
	if demo {
		zone, _ = time.LoadLocation("America/New_York")
		clock = time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	}
	selected := q.Date
	if selected == "" {
		selected = clock.In(zone).Format("2006-01-02")
	}
	d, e := time.Parse("2006-01-02", selected)
	if e != nil || d.Year() < 1 || d.Year() > 9999 || d.Format("2006-01-02") != selected {
		return web.Abort(404)
	}
	var board domain.Board
	if demo {
		board, e = domain.Demo(mode, selected, q.Scenario)
	} else {
		board, e = domain.Read(r, mode, selected)
	}
	if e != nil {
		if errors.Is(e, domain.ErrCapacity) {
			return web.View("calendar.capacity", struct{ URL string }{ViewURL("day", selected, demo, q.Scenario)}).WithStatus(503).WithHeader("Cache-Control", "no-store")
		}
		if demo {
			return web.Abort(404)
		}
		return web.Fail(e)
	}
	page := makePage(board, models.CurrentUser(r) != nil, demo, preference(r), q.Agenda == "1", q.Scenario)
	page.Status, _ = r.Session().Value[string]("status")
	return web.View("calendar.show", page).WithHeader("Cache-Control", "no-store")
}
func Preferences(r *web.Request) *web.Response        { return savePreference(r, false) }
func PreviewPreferences(r *web.Request) *web.Response { return savePreference(r, true) }
func savePreference(r *web.Request, demo bool) *web.Response {
	q, e := r.Bind[Context]()
	if e != nil {
		return web.Fail(e)
	}
	if !domain.ValidMode(q.Mode) {
		return web.Abortf(422, "Choose a valid calendar view.")
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/")
	}
	mode, day := contextValues(q.Mode, q.Date, h.Timezone, date.Now(r))
	if demo {
		mode, day = contextValues(q.Mode, q.Date, "America/New_York", time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC))
	}
	c := cookie.New("homebase_calendar_mode", mode, 180*24*time.Hour)
	c.SameSite = http.SameSiteLaxMode
	return web.Redirect(ViewURL(mode, day, demo, q.Scenario)).WithCookie(c).With("status", "Default calendar view saved for this browser.")
}
func contextValues(mode, selected, timezone string, now time.Time) (string, string) {
	if !domain.ValidMode(mode) {
		mode = "day"
	}
	zone, e := time.LoadLocation(timezone)
	if e != nil {
		zone = time.UTC
	}
	d, e := time.Parse("2006-01-02", selected)
	if e != nil || d.Year() < 1 || d.Format("2006-01-02") != selected {
		selected = now.In(zone).Format("2006-01-02")
	}
	return mode, selected
}
