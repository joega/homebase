package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/jobs"
	"app/models"
	"app/sports"
	"app/weather"
	"go.laravel.com/date"
	"go.laravel.com/model"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Job(jobs.Heartbeat{}).EveryMinute().WithoutOverlappingFor(5 * time.Minute)
	s.Job(jobs.RefreshWeather{}).EveryMinute().WithoutOverlappingFor(2 * time.Minute).When(func(ctx context.Context) (bool, error) {
		location, err := weather.CurrentLocation(ctx)
		return err == nil && location != nil && location.Enabled, err
	})
	s.Job(jobs.RefreshSports{}).EveryMinute().WithoutOverlappingFor(5 * time.Minute).When(func(ctx context.Context) (bool, error) {
		settings, err := sports.CurrentSettings(ctx)
		if err != nil {
			return false, err
		}
		if len(settings.Followed) > 0 {
			return true, nil
		}
		count, err := model.Query[models.SportsFeed]().WhereGt("desired_until", date.Now(ctx)).WhereLe("next_attempt_at", date.Now(ctx)).Count(ctx)
		return count > 0, err
	})
}
