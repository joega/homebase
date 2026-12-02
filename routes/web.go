package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/foundation"
	"app/handlers/home"
	"app/handlers/sessions"
	"app/handlers/setup"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/login", sessions.Create).Name("login")
	route.Post("/login", sessions.Store).
		Middleware(middleware.ThrottlePerMinute(5).WithBucket("login"))
	route.Post("/logout", sessions.Destroy).Middleware(auth.Authenticate{})
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", home.Show).Name("dashboard")
		route.Get("/setup", setup.Create).Name("setup")
		route.Post("/setup", setup.Store)
	})

	if cfg.App.Env != config.Local && cfg.App.Env != config.Testing {
		return
	}

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/foundation", foundation.Show).Name("foundation")
		route.Post("/foundation/profile", foundation.Update)
	})
}
