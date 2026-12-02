package operations

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
)

const heartbeatKey = "homebase:heartbeat"

func LastHeartbeat(ctx context.Context) (time.Time, bool, error) {
	return cache.Get[time.Time](ctx, heartbeatKey)
}

func RecordHeartbeat(ctx context.Context) error {
	return cache.Put(ctx, heartbeatKey, date.Now(ctx).UTC(), 10*time.Minute)
}
