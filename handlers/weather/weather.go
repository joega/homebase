package weather

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"app/households"
	"app/jobs"
	"app/models"
	"app/services"
	domain "app/weather"
	"go.laravel.com/auth"
	"go.laravel.com/cookie"
	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/web"
)

const unitCookie = "homebase_weather_units"

type viewQuery struct {
	Version  int64  `json:"version"`
	Hour     int64  `json:"hour"`
	Expanded string `json:"expanded"`
	Scenario string `json:"scenario"`
	Radar    string `json:"radar"`
}

func Show(r *web.Request) *web.Response    { return show(r, false) }
func Preview(r *web.Request) *web.Response { return show(r, true) }

func show(r *web.Request, demo bool) *web.Response {
	if response := configured(r); response != nil {
		return response
	}
	query, err := r.Query[viewQuery]()
	if err != nil {
		return web.Fail(err)
	}
	if query.Hour < 0 {
		return web.Fail(web.Errorf(http.StatusNotFound, "That forecast hour is unavailable."))
	}
	reading, now, err := read(r, demo, query.Scenario, query.Radar == "1")
	if err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		version := int64(0)
		if reading.Location != nil {
			version = reading.Location.Version
		}
		if query.Version != version {
			return locationConflict()
		}
	}
	page, err := makePage(reading, now, preference(r), query.Hour, query.Expanded == "1", demo, query.Scenario, canManage(models.CurrentUser(r)))
	if err != nil {
		return web.Fail(web.Errorf(http.StatusNotFound, "That forecast hour is no longer available. Load the current weather."))
	}
	page.Status, _ = r.Session().Value[string]("status")
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		return web.View("weather.content", page).WithHeader("Vary", "HX-Request, HX-History-Restore-Request").WithHeader("Cache-Control", "no-store")
	}
	return web.View("weather.show", page).WithHeader("Vary", "HX-Request, HX-History-Restore-Request").WithHeader("Cache-Control", "no-store")
}

func read(r *web.Request, demo bool, scenario string, radar bool) (domain.Reading, time.Time, error) {
	if demo {
		reading, now, err := domain.Demo(scenario, radar)
		if err != nil {
			return domain.Reading{}, time.Time{}, web.Errorf(http.StatusNotFound, "Weather preview not found.")
		}
		return reading, now, nil
	}
	data, err := services.From(r).Weather.Read(r)
	return data, date.Now(r), err
}

func configured(r *web.Request) *web.Response {
	household, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if household == nil {
		return web.Redirect("/")
	}
	return nil
}

func preference(r *web.Request) string {
	if c, err := r.Cookie(unitCookie); err == nil && (c.Value == "c" || c.Value == "f") {
		return c.Value
	}
	return "auto"
}
func Units(r *web.Request) *web.Response        { return saveUnits(r, false) }
func PreviewUnits(r *web.Request) *web.Response { return saveUnits(r, true) }
func saveUnits(r *web.Request, demo bool) *web.Response {
	form, err := r.Bind[struct {
		Unit     string `json:"unit"`
		Hour     int64  `json:"hour"`
		Expanded string `json:"expanded"`
		Scenario string `json:"scenario"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Unit != "auto" && form.Unit != "c" && form.Unit != "f" {
		return web.Fail(web.Errorf(http.StatusUnprocessableEntity, "Choose automatic, Celsius or Fahrenheit."))
	}
	q := url.Values{}
	if form.Hour > 0 {
		q.Set("hour", strconv.FormatInt(form.Hour, 10))
	}
	if form.Expanded == "1" {
		q.Set("expanded", "1")
	}
	target := "/weather"
	if demo {
		target = "/preview/weather"
		q.Set("scenario", form.Scenario)
	}
	response := web.Redirect(target).WithQuery(q).With("status", "Temperature units saved for this browser.")
	c := cookie.New(unitCookie, form.Unit, 180*24*time.Hour)
	c.SameSite = http.SameSiteLaxMode
	return response.WithCookie(c)
}

func Refresh(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageHousehold()); err != nil {
		return web.Fail(err)
	}
	if response := configured(r); response != nil {
		return response
	}
	if _, err := queue.Dispatch(r, jobs.RefreshWeather{}); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/weather").With("status", "Weather update requested. Refresh timing is shared across household screens.")
}

func Radar(r *web.Request) *web.Response        { return radar(r, false) }
func PreviewRadar(r *web.Request) *web.Response { return radar(r, true) }
func radar(r *web.Request, demo bool) *web.Response {
	if response := configured(r); response != nil {
		return response
	}
	query, err := r.Query[viewQuery]()
	if err != nil {
		return web.Fail(err)
	}
	form, bindErr := r.Bind[struct {
		Scenario string `json:"scenario"`
		Version  int64  `json:"version"`
	}]()
	if bindErr != nil {
		return web.Fail(bindErr)
	}
	if query.Scenario == "" {
		query.Scenario = form.Scenario
	}
	expected := query.Version
	if expected == 0 {
		expected = form.Version
	}
	if expected < 1 {
		return locationConflict()
	}
	if demo {
		if expected != 1 {
			return locationConflict()
		}
	} else {
		if err := services.From(r).Weather.LoadRadarVersion(r, expected); err != nil {
			if err == domain.ErrConflict {
				return locationConflict()
			}
			return web.Fail(err)
		}
	}

	reading, now, err := read(r, demo, query.Scenario, true)
	if err != nil {
		return web.Fail(err)
	}
	if reading.Location == nil || reading.Location.Version != expected {
		return locationConflict()
	}
	page, err := makePage(reading, now, preference(r), 0, false, demo, query.Scenario, canManage(models.CurrentUser(r)))
	if err != nil {
		return web.Fail(err)
	}
	if r.Header.Get("HX-Request") == "true" {
		return web.View("weather.radar", page).WithHeader("Cache-Control", "no-store")
	}
	target := "/weather"
	values := url.Values{}
	if demo {
		target = "/preview/weather"
		values.Set("scenario", query.Scenario)
		values.Set("radar", "1")
	}
	return web.Redirect(target).WithQuery(values).WithFragment("radar-panel")
}

func RadarImage(r *web.Request) *web.Response        { return radarImage(r, false) }
func PreviewRadarImage(r *web.Request) *web.Response { return radarImage(r, true) }
func radarImage(r *web.Request, demo bool) *web.Response {
	if response := configured(r); response != nil {
		return response
	}
	query, err := r.Query[struct {
		Version int64 `json:"version"`
		Time    int64 `json:"time"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	reading, _, err := read(r, demo, "ready", true)
	if err != nil {
		return web.Fail(err)
	}
	if reading.Location == nil || reading.Radar == nil {
		return web.Fail(web.Errorf(http.StatusNotFound, "No current radar image is available."))
	}
	if reading.Location.Version != query.Version || reading.Radar.ObservedAt.Unix() != query.Time {
		return web.Fail(web.Errorf(http.StatusGone, "That radar observation is no longer available. Reload the radar view."))
	}
	data := reading.Radar.PNG
	return web.Stream(func(w io.Writer) error { _, err := w.Write(data); return err }).WithHeader("Content-Type", "image/png").WithHeader("Cache-Control", "no-store").WithHeader("X-Content-Type-Options", "nosniff")
}

func locationConflict() *web.Response {
	return web.HTML(`<p role="alert">Weather location changed. Your current view and unsaved controls are retained. <a href="/weather">Load the saved weather</a>.</p>`).WithStatus(http.StatusConflict).WithHeader("X-Weather-Location-Changed", "true").WithHeader("Cache-Control", "no-store")
}
