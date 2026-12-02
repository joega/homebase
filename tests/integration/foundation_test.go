//go:build integration

package integration_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"app/accounts"
	"app/bootstrap"
	"app/operations"
)

var tokenField = regexp.MustCompile(`name="_token"[^>]*value="([^"]+)"`)

func TestFoundationPostgresHTTPAndBackgroundWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	databaseURL := scratchDatabase(t, ctx)
	key := "base64:" + base64.StdEncoding.EncodeToString(randomBytes(t, 32))
	password := base64.RawURLEncoding.EncodeToString(randomBytes(t, 24))
	vars := map[string]string{
		"APP_ENV": "local", "APP_DEBUG": "false", "APP_KEY": key,
		"APP_URL": "http://localhost", "DATABASE_URL": databaseURL,
		"BCRYPT_ROUNDS": "4", "SESSION_DRIVER": "database",
		"CACHE_STORE": "database", "QUEUE_CONNECTION": "database",
		"FEATURE_STORE": "memory", "WORKFLOW_STORE": "memory",
		"BROADCAST_CONNECTION": "discard", "OTEL_SDK_DISABLED": "true",
		"MAIL_MAILER": "log", "SMS_SENDER": "log",
	}

	web, closeWeb := application(t, vars)
	call(t, ctx, web, "migrate", "--force")
	_, err := accounts.Create(web.Context(ctx), "Integration owner", "owner@example.invalid", password)
	checked(t, "create isolated fixture account", err)

	server := httptest.NewServer(web)
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	checked(t, "create cookie jar", err)
	client := &http.Client{
		Jar: jar, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	t.Cleanup(client.CloseIdleConnections)

	guest := exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, false)
	guest.status(t, http.StatusFound)
	guest.location(t, "/login")
	login := exchange(t, ctx, client, server.URL, http.MethodGet, "/login", nil, false)
	login.status(t, http.StatusOK)
	token := login.csrf(t)

	for _, invalid := range []string{"", "invalid-token"} {
		res := exchange(t, ctx, client, server.URL, http.MethodPost, "/login", url.Values{
			"_token": {invalid}, "email": {"owner@example.invalid"}, "password": {password},
		}, false)
		res.status(t, 419)
	}
	signedIn := exchange(t, ctx, client, server.URL, http.MethodPost, "/login", url.Values{
		"_token": {token}, "email": {"owner@example.invalid"}, "password": {password},
	}, false)
	signedIn.status(t, http.StatusFound)
	signedIn.location(t, "/foundation")

	page := exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, "<!doctype html>", "Integration owner", "Waiting for the scheduler and worker")
	if page.header.Get("Cache-Control") != "no-store" {
		t.Fatal("authenticated evaluation page must prohibit caching")
	}
	script := exchange(t, ctx, client, server.URL, http.MethodGet, "/vendor/htmx.min.js", nil, false)
	script.status(t, http.StatusOK)
	if len(script.body) < 1000 || !strings.Contains(script.header.Get("Content-Type"), "javascript") {
		t.Fatal("vendored htmx was not served as a JavaScript asset")
	}

	fullSave := exchange(t, ctx, client, server.URL, http.MethodPost, "/foundation/profile", url.Values{
		"_token": {page.csrf(t)}, "name": {"Updated over HTTP"},
	}, false)
	fullSave.status(t, http.StatusFound)
	fullSave.location(t, "/foundation")
	page = exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, "Updated over HTTP")

	fragment := exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, true)
	fragment.status(t, http.StatusOK)
	fragment.fragment(t)
	if !strings.Contains(fragment.header.Get("Vary"), "HX-Request") {
		t.Fatal("fragment selection must vary on HX-Request")
	}
	saved := exchange(t, ctx, client, server.URL, http.MethodPost, "/foundation/profile", url.Values{
		"_token": {fragment.csrf(t)}, "name": {"Updated with htmx"},
	}, true)
	saved.status(t, http.StatusOK)
	saved.fragment(t)
	saved.contains(t, "Name saved.", "Updated with htmx")
	invalid := exchange(t, ctx, client, server.URL, http.MethodPost, "/foundation/profile", url.Values{
		"_token": {saved.csrf(t)}, "name": {"   "},
	}, true)
	invalid.status(t, http.StatusUnprocessableEntity)
	invalid.fragment(t)
	invalid.contains(t, "required")
	for _, badToken := range []string{"", "invalid-token"} {
		res := exchange(t, ctx, client, server.URL, http.MethodPost, "/foundation/profile", url.Values{
			"_token": {badToken}, "name": {"Rejected change"},
		}, true)
		res.status(t, 419)
	}
	page = exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, "Updated with htmx")
	missingHeartbeat(t, ctx, web)

	scheduler, closeScheduler := application(t, vars)
	call(t, ctx, scheduler, "schedule:run")
	closeScheduler()
	missingHeartbeat(t, ctx, web)
	queued, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read pending heartbeat count", err)
	if queued != 1 {
		t.Fatalf("scheduler queued %d jobs, want one heartbeat", queued)
	}

	started := time.Now().UTC()
	worker, closeWorker := application(t, vars)
	call(t, ctx, worker, "queue:work", "--stop-when-empty", "--max-time=20")
	closeWorker()
	heartbeat, found, err := operations.LastHeartbeat(web.Context(ctx))
	checked(t, "read worker heartbeat through web application", err)
	if !found || heartbeat.Before(started) || heartbeat.After(time.Now().Add(time.Second)) {
		t.Fatal("separate worker did not publish a current heartbeat visible to web")
	}
	remaining, err := db.Table("jobs").Count(web.Context(ctx))
	checked(t, "read remaining queue count", err)
	if remaining != 0 {
		t.Fatalf("worker left %d pending jobs", remaining)
	}
	failed, err := db.Table("failed_jobs").Count(web.Context(ctx))
	checked(t, "read failed job count", err)
	if failed != 0 {
		t.Fatalf("heartbeat worker produced %d failed jobs", failed)
	}
	page = exchange(t, ctx, client, server.URL, http.MethodGet, "/foundation", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, heartbeat.Format(time.RFC3339))

	server.Close()
	closeWeb()
	restarted, _ := application(t, vars)
	persisted, found, err := operations.LastHeartbeat(restarted.Context(ctx))
	checked(t, "read heartbeat after web restart", err)
	if !found || !persisted.Equal(heartbeat) {
		t.Fatal("heartbeat did not survive application restart")
	}
	restartedServer := httptest.NewServer(restarted)
	t.Cleanup(restartedServer.Close)
	page = exchange(t, ctx, client, restartedServer.URL, http.MethodGet, "/foundation", nil, false)
	page.status(t, http.StatusOK)
	page.contains(t, "Updated with htmx", heartbeat.Format(time.RFC3339))
	logout := exchange(t, ctx, client, restartedServer.URL, http.MethodPost, "/logout", url.Values{
		"_token": {page.csrf(t)},
	}, false)
	logout.status(t, http.StatusFound)
	logout.location(t, "/login")
	exchange(t, ctx, client, restartedServer.URL, http.MethodGet, "/foundation", nil, false).
		status(t, http.StatusFound)
}

// A caller must opt into a test URL. Only a new random scratch database is
// migrated or dropped; the named base database is never opened or changed.
func scratchDatabase(t *testing.T, ctx context.Context) string {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Host == "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "_test") ||
		strings.Count(u.Path, "/") != 1 {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL naming a dedicated database ending _test")
	}
	for _, name := range []string{"dbname", "database", "service", "servicefile"} {
		if u.Query().Has(name) {
			t.Fatal("TEST_DATABASE_URL must not contain database or service overrides")
		}
	}
	parsed, err := pgx.ParseConfig(raw)
	checked(t, "parse dedicated test connection", err)
	if parsed.Database != strings.TrimPrefix(u.Path, "/") {
		t.Fatal("TEST_DATABASE_URL database identity is ambiguous")
	}
	adminConfig := parsed.Copy()
	adminConfig.Database = "postgres"
	admin := stdlib.OpenDB(*adminConfig)
	name := "homebase_m0_" + hex.EncodeToString(randomBytes(t, 12))
	quoted := pgx.Identifier{name}.Sanitize()
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, dropErr := admin.ExecContext(cleanup, "DROP DATABASE IF EXISTS "+quoted+" WITH (FORCE)")
		if dropErr != nil {
			t.Errorf("drop isolated scratch database failed (%T)", dropErr)
		}
		if closeErr := admin.Close(); closeErr != nil {
			t.Errorf("close PostgreSQL administration connection failed (%T)", closeErr)
		}
	})
	checked(t, "connect to PostgreSQL administration database", admin.PingContext(ctx))
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+quoted)
	checked(t, "create isolated scratch database (test role needs CREATEDB)", err)
	u.Path, u.RawPath = "/"+name, ""
	return u.String()
}

func application(t *testing.T, vars map[string]string) (*laravel.App, func()) {
	t.Helper()
	options := bootstrap.Options()
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	app, err := laravel.New(options)
	checked(t, "build isolated Laravel application", err)
	var once sync.Once
	closeApp := func() {
		once.Do(func() {
			if err := app.Close(); err != nil {
				t.Errorf("close isolated Laravel application failed (%T)", err)
			}
		})
	}
	t.Cleanup(closeApp)
	return app, closeApp
}

func call(t *testing.T, ctx context.Context, app *laravel.App, args ...string) {
	t.Helper()
	output := console.New(strings.NewReader(""), io.Discard, io.Discard)
	checked(t, "application command "+args[0], app.Call(ctx, output, args...))
}

func missingHeartbeat(t *testing.T, ctx context.Context, app *laravel.App) {
	t.Helper()
	_, found, err := operations.LastHeartbeat(app.Context(ctx))
	checked(t, "read heartbeat before worker runs", err)
	if found {
		t.Fatal("a queued heartbeat must not report worker success before execution")
	}
}

func randomBytes(t *testing.T, count int) []byte {
	t.Helper()
	value := make([]byte, count)
	_, err := rand.Read(value)
	checked(t, "generate isolated test identity", err)
	return value
}

// Error strings from drivers may contain connection details. Report only the
// operation and type; never emit the test password, application key, or URL.
func checked(t *testing.T, operation string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s failed (%T); sensitive error details withheld", operation, err)
	}
}

type response struct {
	code   int
	header http.Header
	body   string
}

func exchange(t *testing.T, ctx context.Context, client *http.Client, origin, method, path string, form url.Values, hx bool) response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(form.Encode()))
	checked(t, "build HTTP request", err)
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if hx {
		request.Header.Set("HX-Request", "true")
	}
	// Deliberately omit Sec-Fetch-Site, so POSTs exercise actual token checks.
	result, err := client.Do(request)
	checked(t, "HTTP "+method+" "+path, err)
	defer result.Body.Close()
	body, err := io.ReadAll(io.LimitReader(result.Body, (1<<20)+1))
	checked(t, "read HTTP response", err)
	if len(body) > 1<<20 {
		t.Fatal("HTTP response exceeded the integration-test size limit")
	}
	return response{result.StatusCode, result.Header, string(body)}
}

func (r response) status(t *testing.T, want int) {
	t.Helper()
	if r.code != want {
		t.Fatalf("HTTP status=%d, want %d", r.code, want)
	}
}

func (r response) location(t *testing.T, want string) {
	t.Helper()
	u, err := url.Parse(r.header.Get("Location"))
	if err != nil || u.Path != want {
		t.Fatalf("redirect did not point to expected path %s", want)
	}
}

func (r response) contains(t *testing.T, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(r.body, part) {
			t.Fatal("response omitted expected integration-test content")
		}
	}
}

func (r response) fragment(t *testing.T) {
	t.Helper()
	r.contains(t, `id="profile"`)
	if strings.Contains(strings.ToLower(r.body), "<!doctype") || strings.Contains(strings.ToLower(r.body), "<html") {
		t.Fatal("htmx request returned a document instead of the profile fragment")
	}
}

func (r response) csrf(t *testing.T) string {
	t.Helper()
	match := tokenField.FindStringSubmatch(r.body)
	if len(match) != 2 || match[1] == "" {
		t.Fatal("response omitted its CSRF field")
	}
	return html.UnescapeString(match[1])
}
