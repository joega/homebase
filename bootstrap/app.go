package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/web"

	"app/accounts"
	"app/attribution"
	"app/commands"
	"app/database/migrations"
	devicehttp "app/handlers/devices"
	"app/jobs"
	"app/models"
	"app/navigation"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Database.URL = env.String("DATABASE_URL", "sqlite:storage/homebase.sqlite")
		},
		Routes: laravel.Routes{Web: routes.Web, Health: "/up"},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(web.MiddlewareFunc(devicehttp.Identify))
			m.Web.Append(web.MiddlewareFunc(attribution.Share))
			m.Web.Append(web.MiddlewareFunc(navigation.Share))
		},
		Services:   laravel.BuildServices(services.New),
		Views:      resources.Views,
		Users:      []laravel.UserProvider{laravel.Users[models.User](accounts.AuthUsers{})},
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Commands:   append(commands.All, &commands.CreateUser{}, &commands.ResetUserPassword{}, &commands.LegacyInspect{}, &commands.LegacyImport{}, &commands.LegacyVerify{}, &commands.CreateUserLink{}),
		Schedule:   commands.Schedule,
		Jobs:       jobs.All,
	}
}
