package weathersettings

import (
	"errors"
	"net/http"

	"app/households"
	"app/jobs"
	"app/models"
	"app/services"
	"app/weather"
	"go.laravel.com/auth"
	"go.laravel.com/queue"
	"go.laravel.com/web"
)

type Form struct {
	Query                                   string                  `json:"query"`
	LocationID                              int64                   `json:"location_id"`
	Version                                 int64                   `json:"version"`
	Label                                   string                  `json:"label"`
	Current                                 *models.WeatherLocation `json:"-"`
	Results                                 []weather.Place         `json:"-"`
	Searched, Conflict, ProviderUnavailable bool                    `json:"-"`
	Status                                  string                  `json:"-"`
}

func Show(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	query, err := r.Query[struct {
		Query string `json:"query"`
		Q     string `json:"q"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	form, err := saved(r)
	if err != nil {
		return web.Fail(err)
	}
	form.Query = query.Query
	if form.Query == "" {
		form.Query = query.Q
	}
	if form.Query != "" {
		form.Searched = true
		form.Results, err = services.From(r).Weather.Search(r, form.Query)
		if err != nil {
			return failure(form, err)
		}
	}
	form.Status, _ = r.Session().Value[string]("status")
	return render(form)
}

func Update(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	form.Current, err = weather.CurrentLocation(r)
	if err != nil {
		return web.Fail(err)
	}
	_, err = services.From(r).Weather.Configure(r, form.LocationID, form.Version)
	if err != nil {
		return failure(form, err)
	}
	if _, err = queue.Dispatch(r, jobs.RefreshWeather{}); err != nil {
		return web.Redirect("/settings/weather").With("status", "Location saved. The first weather update is pending.")
	}
	return web.Redirect("/weather").With("status", "Weather location saved. Your household uses one shared weather update.")
}

func Disconnect(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	form, err := r.Bind[Form]()
	if err != nil {
		return web.Fail(err)
	}
	form.Current, err = weather.CurrentLocation(r)
	if err != nil {
		return web.Fail(err)
	}
	if err = services.From(r).Weather.Disconnect(r, form.Version); err != nil {
		return failure(form, err)
	}
	return web.Redirect("/settings/weather").With("status", "Weather disconnected. The saved location is retained for review.")
}

func allowed(r *web.Request) *web.Response {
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
	return nil
}
func saved(r *web.Request) (Form, error) {
	current, err := weather.CurrentLocation(r)
	if err != nil {
		return Form{}, err
	}
	form := Form{Current: current}
	if current != nil {
		form.Version = current.Version
	}
	return form, nil
}
func failure(form Form, err error) *web.Response {
	if errors.Is(err, weather.ErrConflict) {
		form.Conflict = true
		return render(form).WithStatus(http.StatusConflict)
	}
	if invalid, ok := errors.AsType[*web.InputError](err); ok {
		return render(form).WithErrors(invalid).WithStatus(http.StatusUnprocessableEntity)
	}
	var provider *weather.ProviderError
	if errors.As(err, &provider) {
		form.ProviderUnavailable = true
		return render(form).WithStatus(http.StatusServiceUnavailable)
	}
	return web.Fail(err)
}
func render(form Form) *web.Response {
	return web.View("settings.weather", form).WithHeader("Cache-Control", "no-store")
}
