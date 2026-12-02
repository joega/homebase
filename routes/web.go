package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/foundation"
	"app/handlers/sessions"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/login", sessions.Create).Name("login")
	route.Post("/login", sessions.Store).
		Middleware(middleware.ThrottlePerMinute(5).WithBucket("login"))
	route.Post("/logout", sessions.Destroy).Middleware(auth.Authenticate{})

	if cfg.App.Env != config.Local && cfg.App.Env != config.Testing {
		return
	}

	route.Redirect("/", "/foundation")
	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/foundation", foundation.Show).Name("dashboard")
		route.Post("/foundation/profile", foundation.Update)
	})
}
