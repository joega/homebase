package jobs

import (
	"app/services"
	"context"
	"go.laravel.com/queue"
	"time"
)

type RefreshWeather struct{}

func (RefreshWeather) JobOptions() queue.Options {
	return queue.Options{Tries: 1, Timeout: 45 * time.Second}
}
func (RefreshWeather) Handle(ctx context.Context) error {
	return services.From(ctx).Weather.Refresh(ctx)
}
