package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/operations"
)

type Heartbeat struct{}

func (Heartbeat) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Timeout: time.Minute, Backoff: []time.Duration{10 * time.Second}}
}

func (Heartbeat) Handle(ctx context.Context) error {
	return operations.RecordHeartbeat(ctx)
}
