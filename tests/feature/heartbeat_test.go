package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/queuetest"

	"app/jobs"
	"app/operations"
	"app/tests"
)

func TestHeartbeatCommandQueuesWorkWithoutRecordingSuccess(t *testing.T) {
	client := tests.New(t)
	queued := queuetest.New(client)

	client.Command("homebase:heartbeat").
		AssertSuccessful().
		AssertOutputContains("Heartbeat queued.")

	queued.AssertPushedTimes[jobs.Heartbeat](1)
	if _, found, err := operations.LastHeartbeat(client.Context()); err != nil || found {
		t.Fatalf("queued work must not report worker success: found=%v err=%v", found, err)
	}
}

func TestHeartbeatRecordsWorkerTimeAndExpires(t *testing.T) {
	client := tests.New(t)
	now := time.Date(2026, time.December, 2, 15, 0, 0, 0, time.UTC)
	client.TravelTo(now)

	client.Attempt(jobs.Heartbeat{}).AssertSucceeded()

	heartbeat, found, err := operations.LastHeartbeat(client.Context())
	if err != nil || !found || !heartbeat.Equal(now) {
		t.Fatalf("heartbeat=%v found=%v err=%v, want %v", heartbeat, found, err, now)
	}

	client.Travel(9 * time.Minute)
	if _, found, err := operations.LastHeartbeat(client.Context()); err != nil || !found {
		t.Fatalf("heartbeat expired too soon: found=%v err=%v", found, err)
	}

	client.Travel(2 * time.Minute)
	if _, found, err := operations.LastHeartbeat(client.Context()); err != nil || found {
		t.Fatalf("expired heartbeat remains available: found=%v err=%v", found, err)
	}
}
