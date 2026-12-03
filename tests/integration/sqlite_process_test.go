//go:build integration

package integration_test

import (
	"app/operations"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
)

// Independent pools exercise application concurrency elsewhere. This also runs
// the shipped scheduler and two competing workers as separate operating-system
// processes, sharing the same local WAL database with the web application.
func TestSQLiteSeparateProcessesShareQueueCacheAndSurviveRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	vars["APP_NAME"] = "SQLite process fixture"
	root, err := filepath.Abs("../..")
	checked(t, "resolve application root", err)
	binary := filepath.Join(t.TempDir(), "homebase")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	build.Dir = root
	checked(t, "build process fixture", build.Run())
	env := make([]string, 0, len(os.Environ())+len(vars))
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, overridden := vars[name]; !overridden {
			env = append(env, entry)
		}
	}
	for name, value := range vars {
		env = append(env, name+"="+value)
	}
	command := func(args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, binary, args...)
		// Run outside the checkout so the CLI cannot load the user's .env.
		c.Dir, c.Env = filepath.Dir(binary), env
		return c // No private command output is emitted on failure.
	}
	checked(t, "migrate with deployed command", command("migrate", "--force").Run())
	web, closeWeb := application(t, vars)
	checked(t, "schedule with separate process", command("schedule:run").Run())
	queued, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read scheduled queue through web pool", err)
	if queued != 1 {
		t.Fatalf("scheduled jobs=%d, want 1", queued)
	}
	missingHeartbeat(t, ctx, web)
	workers := []*exec.Cmd{
		command("queue:work", "--stop-when-empty", "--max-time=15"),
		command("queue:work", "--stop-when-empty", "--max-time=15"),
	}
	for _, worker := range workers {
		checked(t, "start separate worker", worker.Start())
	}
	for _, worker := range workers {
		checked(t, "finish separate worker", worker.Wait())
	}
	stamp, found, err := operations.LastHeartbeat(web.Context(ctx))
	checked(t, "read worker cache through web pool", err)
	if !found {
		t.Fatal("worker heartbeat missing from shared database cache")
	}
	for _, table := range []string{"jobs", "failed_jobs"} {
		n, err := db.Table(table).Count(web.Context(ctx))
		checked(t, "check drained queue", err)
		if n != 0 {
			t.Fatalf("%s has %d rows after competing workers", table, n)
		}
	}
	closeWeb()
	restarted, _ := application(t, vars)
	saved, found, err := operations.LastHeartbeat(restarted.Context(ctx))
	checked(t, "read cache after restarting all pools", err)
	if !found || !saved.Equal(stamp) {
		t.Fatal("separate-process cache did not persist after restart")
	}
}
