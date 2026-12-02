package tests

import (
	"os"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	database := "sqlite::memory:"
	if configured := os.Getenv("TEST_DATABASE_URL"); configured != "" {
		database = configured
	}
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "APP_DEBUG": "false",
			"APP_URL": "http://example.com", "DATABASE_URL": database,
			"BCRYPT_ROUNDS": "4", "CACHE_STORE": "memory",
			"SESSION_DRIVER": "memory", "QUEUE_CONNECTION": "sync",
			"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
			"MAIL_MAILER": "log", "SMS_SENDER": "log",
			"BROADCAST_CONNECTION": "discard", "OTEL_SDK_DISABLED": "true",
		}),
		laraveltest.RefreshDatabase,
	}, with...)
	return laraveltest.New(t, bootstrap.Options(), with...)
}
