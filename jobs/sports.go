package jobs

import (
	"app/services"
	"context"
	"go.laravel.com/queue"
	"time"
)

type RefreshSports struct{}

func (RefreshSports) JobOptions() queue.Options {
	return queue.Options{Tries: 1, Timeout: 270 * time.Second}
}
func (RefreshSports) Handle(ctx context.Context) error { return services.From(ctx).Sports.Refresh(ctx) }
