package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/jobs"
	"app/weather"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Job(jobs.Heartbeat{}).EveryMinute().WithoutOverlappingFor(5 * time.Minute)
	s.Job(jobs.RefreshWeather{}).EveryMinute().WithoutOverlappingFor(2 * time.Minute).When(func(ctx context.Context) (bool, error) {
		location, err := weather.CurrentLocation(ctx)
		return err == nil && location != nil && location.Enabled, err
	})
}
