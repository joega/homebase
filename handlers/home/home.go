package home

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/households"
	"app/models"
)

type Page struct {
	Name     string
	Date     string
	Timezone string
}

func Show(r *web.Request) *web.Response {
	household, err := households.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	if household == nil {
		if user != nil && user.Role == models.RoleAdmin {
			return web.Redirect("/setup")
		}
		return web.View("home.pending", nil).WithHeader("Cache-Control", "no-store")
	}
	zone, err := time.LoadLocation(household.Timezone)
	if err != nil {
		return web.Fail(err)
	}
	return web.View("home.show", Page{
		Name: household.Name, Timezone: household.Timezone,
		Date: date.Now(r).In(zone).Format("Monday, January 2"),
	}).WithHeader("Cache-Control", "no-store")
}
