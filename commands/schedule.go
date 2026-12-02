package commands

import (
	"context"
	"time"

	"go.laravel.com/schedule"

	"app/jobs"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Job(jobs.Heartbeat{}).EveryMinute().WithoutOverlappingFor(5 * time.Minute)
}
