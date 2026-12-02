package commands

import (
	"context"

	"go.laravel.com/console"
	"go.laravel.com/queue"

	"app/jobs"
)

type Heartbeat struct{}

func (*Heartbeat) Name() string        { return "homebase:heartbeat" }
func (*Heartbeat) Description() string { return "Queue a Homebase worker heartbeat" }

func (*Heartbeat) Run(ctx context.Context, c *console.Console) error {
	if _, err := queue.Dispatch(ctx, jobs.Heartbeat{}); err != nil {
		return err
	}
	c.Line("Heartbeat queued.")
	return nil
}
