package services

import (
	"app/sports"
	"app/weather"
	"context"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	Weather *weather.Service
	Sports  *sports.Service
}

func New(env *config.Env, app *laravel.App) Services {
	requests := weather.NewRequester(nil)
	sportsRequests := sports.NewRequester(nil)
	return Services{Weather: weather.NewService(weather.NewOpenMeteo(requests), weather.NewSafety(requests), weather.NewRadar(requests)), Sports: sports.NewService(sports.Providers{ESPN: sports.NewESPN(sportsRequests), NHL: sports.NewNHL(sportsRequests)})}
}

func From(ctx context.Context) *Services { return laravel.ServicesOf[*Services](ctx) }
