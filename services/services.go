package services

import (
	"app/weather"
	"context"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct{ Weather *weather.Service }

func New(env *config.Env, app *laravel.App) Services {
	requests := weather.NewRequester(nil)
	return Services{Weather: weather.NewService(weather.NewOpenMeteo(requests), weather.NewSafety(requests), weather.NewRadar(requests))}
}

func From(ctx context.Context) *Services { return laravel.ServicesOf[*Services](ctx) }
