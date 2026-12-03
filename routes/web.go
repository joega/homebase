package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/attribution"
	calendarhttp "app/handlers/calendar"
	choreshttp "app/handlers/chores"
	"app/handlers/devices"
	"app/handlers/foundation"
	"app/handlers/home"
	"app/handlers/householdsettings"
	"app/handlers/people"
	"app/handlers/sessions"
	"app/handlers/setup"
	shoppinghttp "app/handlers/shopping"
	sportshttp "app/handlers/sports"
	"app/handlers/sportssettings"
	weatherhttp "app/handlers/weather"
	"app/handlers/weathersettings"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/login", sessions.Create).Name("login")
	route.Post("/login", sessions.Store).
		Middleware(middleware.ThrottlePerMinute(5).WithBucket("login"))
	route.Post("/logout", sessions.Destroy).Middleware(auth.Authenticate{})
	route.Get("/device", devices.Show)
	route.Post("/device", devices.Register).Middleware(middleware.ThrottlePerHour(5).WithBucket("device-registration"))
	route.Post("/device/forget", devices.Forget)
	route.Patch("/device/preferences", devices.Preferences)
	route.Middleware(web.MiddlewareFunc(devices.HouseholdAccess)).Group(func(route *routing.Router) {
		route.Get("/", home.Show).Name("dashboard")
		route.Get("/weather", weatherhttp.Show)
		route.Post("/weather/units", weatherhttp.Units)
		route.Post("/weather/radar", weatherhttp.Radar).Middleware(middleware.ThrottlePerMinute(6).WithBucket("weather-radar"))
		route.Get("/weather/radar/image", weatherhttp.RadarImage)
		route.Get("/sports", sportshttp.Show)
		route.Get("/shopping", shoppinghttp.Show)
		route.Get("/calendar", calendarhttp.Show)
		route.Get("/chores", choreshttp.Show)
		route.Get("/chores/charts", choreshttp.Charts)
		route.Get("/chores/history", choreshttp.History)
		route.Get("/calendar/events/{event}", calendarhttp.Detail).Where("event", routing.Number)
		route.Post("/calendar/preferences", calendarhttp.Preferences)
		route.Post("/sports/load", sportshttp.Load).Middleware(middleware.ThrottlePerMinute(6).WithBucket("sports-demand"))
		route.Get("/people", people.Index)
		route.Get("/people/{person}", people.Show)
	})
	route.Middleware(web.MiddlewareFunc(devices.AttributionAccess)).Group(func(route *routing.Router) {
		route.Get("/attribution", attribution.Show)
		route.Post("/attribution", attribution.Store)
	})
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/devices", devices.Index)
		route.Get("/devices/{device}", devices.Inspect)
		route.Post("/devices/{device}/approve", devices.Approve)
		route.Post("/devices/{device}/revoke", devices.Revoke)
		route.Post("/devices/{device}/attribution", devices.SetAttribution)
		route.Get("/setup", setup.Create).Name("setup")
		route.Post("/setup", setup.Store)
		route.Get("/settings/household", householdsettings.Show)
		route.Get("/settings/weather", weathersettings.Show).Middleware(middleware.ThrottlePerMinute(10).WithBucket("weather-search"))
		route.Post("/settings/weather", weathersettings.Update).Middleware(middleware.ThrottlePerMinute(6).WithBucket("weather-configure"))
		route.Post("/settings/weather/disconnect", weathersettings.Disconnect)
		route.Post("/weather/refresh", weatherhttp.Refresh).Middleware(middleware.ThrottlePerMinute(3).WithBucket("weather-refresh"))
		route.Get("/settings/sports", sportssettings.Show)
		route.Get("/shopping/create", shoppinghttp.Create)
		route.Post("/shopping", shoppinghttp.Store).Middleware(middleware.ThrottlePerMinute(20).WithBucket("shopping-create"))
		route.Get("/shopping/clear", shoppinghttp.ReviewClear)
		route.Post("/shopping/clear", shoppinghttp.Clear)
		route.Get("/shopping/stores", shoppinghttp.Stores)
		route.Get("/shopping/stores/create", shoppinghttp.CreateStore)
		route.Post("/shopping/stores", shoppinghttp.StoreCreate)
		route.Get("/shopping/stores/{store}/edit", shoppinghttp.EditStore)
		route.Patch("/shopping/stores/{store}", shoppinghttp.StoreUpdate)
		route.Post("/shopping/stores/{store}/archive", shoppinghttp.ArchiveStore)
		route.Get("/shopping/{item}/edit", shoppinghttp.Edit)
		route.Patch("/shopping/{item}", shoppinghttp.Update)
		route.Get("/shopping/{item}/remove", shoppinghttp.ConfirmRemove)
		route.Post("/shopping/{item}/remove", shoppinghttp.Remove)
		route.Post("/shopping/{item}/pickup", shoppinghttp.Pickup)
		route.Get("/chores/create", choreshttp.Create)
		route.Post("/chores", choreshttp.Store).Middleware(middleware.ThrottlePerMinute(20).WithBucket("chores-create"))
		route.Get("/chores/settings", choreshttp.Settings)
		route.Post("/chores/settings", choreshttp.SaveSettings)
		route.Get("/chores/{chore}/edit", choreshttp.Edit)
		route.Patch("/chores/{chore}", choreshttp.Update)
		route.Get("/chores/{chore}/remove", choreshttp.ConfirmRemove)
		route.Post("/chores/{chore}/remove", choreshttp.Remove)
		route.Post("/chores/{chore}/complete", choreshttp.Complete)
		route.Get("/calendar/events/create", calendarhttp.Create)
		route.Post("/calendar/events", calendarhttp.Store).Middleware(middleware.ThrottlePerMinute(20).WithBucket("calendar-create"))
		route.Get("/calendar/events/{event}/edit", calendarhttp.Edit)
		route.Patch("/calendar/events/{event}", calendarhttp.Update)
		route.Get("/calendar/events/{event}/remove", calendarhttp.ConfirmRemove)
		route.Post("/calendar/events/{event}/remove", calendarhttp.Remove)
		route.Post("/settings/sports", sportssettings.Update).Middleware(middleware.ThrottlePerMinute(6).WithBucket("sports-settings"))
		route.Post("/settings/sports/teams", sportssettings.LoadTeams).Middleware(middleware.ThrottlePerMinute(6).WithBucket("sports-teams"))
		route.Patch("/settings/household", householdsettings.Update)
		route.Get("/people/create", people.Create)
		route.Post("/people", people.Store)
		route.Patch("/people/{person}", people.Update)
		route.Post("/people/{person}/archive", people.Archive)
	})

	if cfg.App.Env != config.Local && cfg.App.Env != config.Testing {
		return
	}

	route.Get("/preview/today", home.Preview).Middleware(web.MiddlewareFunc(devices.HouseholdAccess))
	route.Middleware(web.MiddlewareFunc(devices.HouseholdAccess)).Group(func(route *routing.Router) {
		route.Get("/preview/weather", weatherhttp.Preview)
		route.Post("/preview/weather/units", weatherhttp.PreviewUnits)
		route.Post("/preview/weather/radar", weatherhttp.PreviewRadar)
		route.Get("/preview/weather/radar/image", weatherhttp.PreviewRadarImage)
		route.Get("/preview/shopping", shoppinghttp.Preview)
		route.Get("/preview/sports", sportshttp.Preview)
		route.Get("/preview/chores", choreshttp.Preview)
		route.Get("/preview/chores/charts", choreshttp.PreviewCharts)
		route.Get("/preview/chores/history", choreshttp.PreviewHistory)
		route.Get("/preview/calendar", calendarhttp.Preview)
		route.Get("/preview/calendar/events/{event}", calendarhttp.PreviewDetail)
		route.Post("/preview/calendar/preferences", calendarhttp.PreviewPreferences)
		route.Post("/preview/sports/load", sportshttp.PreviewLoad)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/foundation", foundation.Show).Name("foundation")
		route.Post("/foundation/profile", foundation.Update)
	})
}
