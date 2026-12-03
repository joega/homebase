package home

import (
	"context"
	"errors"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/calendar"
	"app/chores"
	"app/households"
	"app/models"
	"app/services"
	"app/shopping"
	"app/today"
	"app/weather"
)

func Show(r *web.Request) *web.Response {
	var response *web.Response
	err := db.Transaction(r, func(ctx context.Context) error {
		household, e := model.Query[models.Household]().WhereEq("id", int64(1)).SharedLock().First(ctx)
		if db.IsNotFound(e) {
			response = unconfigured(r)
			return nil
		}
		if e != nil {
			return e
		}
		// Hold one household revision across passive DB summaries. Domain reads use
		// this transaction too, so a concurrent timezone update cannot mix dates.
		scoped := *r
		scoped.Request = r.Request.WithContext(ctx)
		response = show(&scoped, household)
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	return response
}
func show(r *web.Request, household models.Household) *web.Response {
	reading, err := services.From(r).Weather.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	unit := "auto"
	if c, e := r.Cookie("homebase_weather_units"); e == nil {
		unit = c.Value
	}
	summaries := today.Disconnected()
	summaries.AgendaSnapshot, summaries.Events, summaries.AgendaMore, err = calendar.TodaySummary(r)
	if errors.Is(err, calendar.ErrCapacity) {
		summaries.AgendaSnapshot = today.Snapshot{State: today.Unavailable}
	} else if err != nil {
		return web.Fail(err)
	}
	summaries.ChoresSnapshot, summaries.Chores, err = chores.TodaySummary(r)
	if errors.Is(err, chores.ErrCapacity) {
		summaries.ChoresSnapshot = today.Snapshot{State: today.Unavailable}
	} else if err != nil {
		return web.Fail(err)
	}
	summaries.ShoppingSnapshot, summaries.Shopping, err = shopping.TodaySummary(r)
	if errors.Is(err, shopping.ErrCapacity) {
		summaries.ShoppingSnapshot = today.Snapshot{State: today.Unavailable}
	} else if err != nil {
		return web.Fail(err)
	}
	summaries.Weather, summaries.Alerts = weather.TodaySummary(reading, date.Now(r), unit)
	summaries.SportsSnapshot, summaries.Games, summaries.SportsFeeds, summaries.SportsMessage, err = services.From(r).Sports.TodaySummary(r, household.Timezone)
	if err != nil {
		return web.Fail(err)
	}
	page, err := today.Compose(household.Name, household.Timezone, date.Now(r), summaries)
	if err != nil {
		return web.Fail(err)
	}
	return render(page)
}

// Preview is registered only in local/testing. It composes fictional read-only
// snapshots, without looking up household records for sample content.
func Preview(r *web.Request) *web.Response {
	household, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if household == nil {
		return unconfigured(r)
	}
	query, err := r.Query[struct {
		Scenario string `json:"scenario"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	page, err := today.Demo(query.Scenario)
	if err != nil {
		return web.Fail(web.Errorf(http.StatusNotFound, "Today preview not found."))
	}
	return render(page)
}

func unconfigured(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user != nil && user.Role == models.RoleAdmin {
		return web.Redirect("/setup")
	}
	return web.View("home.pending", nil).WithHeader("Cache-Control", "no-store")
}

func render(page today.Page) *web.Response {
	return web.View("home.show", page).WithHeader("Cache-Control", "no-store")
}
