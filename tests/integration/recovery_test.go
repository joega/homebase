//go:build integration

package integration_test

import (
	"app/accounts"
	"app/calendar"
	"app/chores"
	"app/households"
	"app/models"
	"app/people"
	"app/shopping"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

var recoveryScratchName = regexp.MustCompile(`^homebase_m0_[0-9a-f]{24}$`)

// Credentials are supplied only through child environment variables. Neither a
// PostgreSQL URL nor the password appears in process arguments or diagnostics.
func recoveryPGEnvironment(t *testing.T, raw string) ([]string, string) {
	t.Helper()
	cfg, e := pgx.ParseConfig(raw)
	checked(t, "parse recovery scratch connection", e)
	u, e := url.Parse(raw)
	checked(t, "parse recovery scratch transport", e)
	if !recoveryScratchName.MatchString(cfg.Database) {
		t.Fatal("recovery requires an allocated random scratch database")
	}
	env := []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.SplitN(v, "=", 2)[0], "PG") {
			env = append(env, v)
		}
	}
	mode := u.Query().Get("sslmode")
	if mode == "" {
		mode = "prefer"
	}
	env = append(env, "PGHOST="+cfg.Host, "PGPORT="+u.Port(), "PGUSER="+cfg.User, "PGPASSWORD="+cfg.Password, "PGDATABASE="+cfg.Database, "PGSSLMODE="+mode, "PGCONNECT_TIMEOUT=5", "PGAPPNAME=homebase-recovery-test")
	// libpq treats an empty PGPORT as its default, matching an omitted URL port.
	for _, key := range []string{"sslcert", "sslkey", "sslrootcert"} {
		if value := u.Query().Get(key); value != "" {
			env = append(env, "PG"+strings.ToUpper(key)+"="+value)
		}
	}
	return env, cfg.Database
}
func recoveryCommand(ctx context.Context, tool string, env []string, args ...string) error {
	c := exec.CommandContext(ctx, tool, args...)
	c.Env = env
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	return c.Run()
}
func recoveryTables(t *testing.T, ctx context.Context, raw string) map[string]string {
	t.Helper()
	cfg, e := pgx.ParseConfig(raw)
	checked(t, "parse scratch inventory connection", e)
	if !recoveryScratchName.MatchString(cfg.Database) {
		t.Fatal("inventory requires a scratch database")
	}
	connection := stdlib.OpenDB(*cfg)
	defer connection.Close()
	rows, e := connection.QueryContext(ctx, `SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename`)
	checked(t, "list scratch recovery tables", e)
	names := []string{}
	for rows.Next() {
		var name string
		checked(t, "scan recovery table identity", rows.Scan(&name))
		names = append(names, name)
	}
	checked(t, "finish recovery inventory", rows.Err())
	rows.Close()
	out := map[string]string{}
	for _, name := range names {
		var value string
		q := `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM ` + pgx.Identifier{name}.Sanitize() + ` t`
		checked(t, "inventory private scratch records", connection.QueryRowContext(ctx, q).Scan(&value))
		out[name] = value
	}
	return out
}
func recoveryHash(t *testing.T, path string) string {
	t.Helper()
	f, e := os.Open(path)
	checked(t, "open protected recovery dump", e)
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	checked(t, "checksum recovery dump", e)
	return hex.EncodeToString(h.Sum(nil))
}

func TestRecoveryPostgresCustomDumpRestoreAuthenticationAndNextIDs(t *testing.T) {
	dumpTool, e := exec.LookPath("pg_dump")
	if e != nil {
		t.Skip("PostgreSQL client pg_dump is unavailable; no restore evidence recorded")
	}
	restoreTool, e := exec.LookPath("pg_restore")
	if e != nil {
		t.Skip("PostgreSQL client pg_restore is unavailable; no restore evidence recorded")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	sourceURL, targetURL := scratchDatabase(t, ctx), scratchDatabase(t, ctx)
	sourceEnv, _ := recoveryPGEnvironment(t, sourceURL)
	targetEnv, targetName := recoveryPGEnvironment(t, targetURL)
	vars := householdEnvironment(t, sourceURL)
	source, closeSource := application(t, vars)
	call(t, ctx, source, "migrate", "--force")
	password := householdPassword(t)
	owner, e := accounts.CreateAdministrator(source.Context(ctx), "Recovery Alex", "recovery@example.invalid", password)
	checked(t, "seed recovery account", e)
	_, e = households.Setup(auth.WithUser(source.Context(ctx), &owner), households.SetupInput{Name: "Fictional recovery house", Timezone: "America/New_York", CreateProfile: true})
	checked(t, "seed recovery household and linked profile", e)
	owner, e = model.Find[models.User](source.Context(ctx), owner.ID)
	checked(t, "reload linked recovery account", e)
	if owner.PersonID == nil {
		t.Fatal("recovery fixture account was not linked")
	}
	actor, e := model.Find[models.Person](source.Context(ctx), *owner.PersonID)
	checked(t, "read recovery actor", e)
	write := auth.WithUser(source.Context(ctx), &owner)
	assignee, e := people.Create(write, "Recovery Jamie")
	checked(t, "seed distinct recovery assignee", e)
	who := chores.Actor{PersonID: actor.ID, Version: actor.Version}
	event, e := calendar.Create(write, calendar.Input{Key: calendar.NewKey(), Title: "Recovery month-end appointment", Date: "2026-01-31", Start: "10:00", Repeat: "monthly", RepeatEvery: 1, PersonID: assignee.ID, HouseholdVersion: 1}, calendar.Actor(who))
	checked(t, "seed recovery recurrence", e)
	unknown := models.CalendarEvent{HouseholdID: 1, Version: 1, EntryKey: calendar.NewKey(), Title: "Unknown retained recovery event", Date: "2026-12-02", RepeatEvery: 1}
	checked(t, "seed unknown original metadata", model.Create(write, &unknown))
	chore, e := chores.Create(write, chores.Input{Key: chores.NewKey(), Title: "Recovery retained chore", Routine: "Morning", Date: "2020-01-01", Repeat: "daily", RepeatEvery: 1, PersonID: assignee.ID, HouseholdVersion: 1}, who)
	checked(t, "seed recovery chore", e)
	zone, _ := time.LoadLocation("America/New_York")
	day := date.Now(write).In(zone).Format("2006-01-02")
	_, e = chores.SetDone(write, chore.ID, 1, 1, 0, day, true, who)
	checked(t, "seed actual recovery completion credit", e)
	legacy := models.ChoreCredit{EntryKey: chores.NewKey(), Cycle: "once", Day: "2026-12-02", Title: "Unknown historical recovery credit"}
	checked(t, "seed unknown orphan recovery credit", model.Create(write, &legacy))
	wallStamp := time.Date(2026, 12, 3, 1, 30, 0, 0, time.UTC)
	localCredit := models.ChoreCredit{EntryKey: chores.NewKey(), Cycle: "once", Day: "2026-12-02", Title: "Local-day recovery credit", PersonID: &actor.ID, PersonName: actor.Name, CompletedAt: &wallStamp}
	checked(t, "seed local-date/UTC distinction", model.Create(write, &localCredit))
	store, e := shopping.StoreCreate(write, shopping.StoreInput{Key: shopping.NewKey(), Name: "Recovery corner shop", HouseholdVersion: 1})
	checked(t, "seed recovery store", e)
	item, e := shopping.Create(write, shopping.Input{Key: shopping.NewKey(), Title: "Recovery shopping item", Quantity: "two large cartons", StoreID: store.ID, HouseholdVersion: 1}, shopping.Actor(who))
	checked(t, "seed recovery shopping item", e)
	_, e = shopping.SetPicked(write, item.ID, 1, 1, true, shopping.Actor(who))
	checked(t, "seed recovery pickup", e)
	photo := []byte{0, 1, 2, 255, 'p', 'h', 'o', 't', 'o'}
	photoSHA := sha256.Sum256(photo)
	checked(t, "seed exact recovery photo bytes", db.Table("person_photos").Insert(write, db.Values{"person_id": actor.ID, "content": photo, "sha256": hex.EncodeToString(photoSHA[:]), "imported_at": wallStamp}))
	expected := recoveryTables(t, ctx, sourceURL)
	if expected["jobs"] != "[]" {
		t.Fatal("recovery fixture unexpectedly queued provider work")
	}
	closeSource() // pg_dump sees only committed state, without app writers.
	private := t.TempDir()
	checked(t, "protect recovery scratch artifacts", os.Chmod(private, 0700))
	dump := filepath.Join(private, "rehearsal.dump")
	file, e := os.OpenFile(dump, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	checked(t, "create private recovery archive", e)
	checked(t, "close private recovery archive", file.Close())
	checked(t, "pg_dump custom-format scratch database", recoveryCommand(ctx, dumpTool, sourceEnv, "--format=custom", "--no-owner", "--no-privileges", "--no-password", "--file", dump))
	info, e := os.Stat(dump)
	checked(t, "inspect protected recovery archive", e)
	if info.Mode().Perm() != 0600 || info.Size() < 100 {
		t.Fatal("recovery archive missing or unsafe")
	}
	checksum := recoveryHash(t, dump)
	// A corrupt archive must produce a real failed process and leave the fresh
	// target empty. Restore runs transactionally; success is never inferred from
	// a partially populated schema or a suppressed diagnostic.
	broken := filepath.Join(private, "broken.dump")
	checked(t, "create intentionally invalid archive", os.WriteFile(broken, []byte("PGDMP invalid recovery test archive"), 0600))
	if e = recoveryCommand(ctx, restoreTool, targetEnv, "--dbname", targetName, "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges", "--no-password", broken); e == nil {
		t.Fatal("corrupt restore falsely reported success")
	}
	if _, ok := e.(*exec.ExitError); !ok {
		t.Fatal("corrupt restore did not reach the PostgreSQL restore tool")
	}
	if len(recoveryTables(t, ctx, targetURL)) != 0 {
		t.Fatal("failed restore left a partial target schema")
	}
	checked(t, "pg_restore into untouched fresh scratch database", recoveryCommand(ctx, restoreTool, targetEnv, "--dbname", targetName, "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges", "--no-password", dump))
	if recoveryHash(t, dump) != checksum {
		t.Fatal("restore changed the protected dump")
	}
	actual := recoveryTables(t, ctx, targetURL)
	if !reflect.DeepEqual(expected, actual) {
		t.Fatal("restored table inventory or exact records differ")
	}
	// A valid archive aimed at an already populated target must fail on the
	// server too, and the single transaction must leave existing data unchanged.
	if e = recoveryCommand(ctx, restoreTool, targetEnv, "--dbname", targetName, "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges", "--no-password", dump); e == nil {
		t.Fatal("restore over an existing schema falsely reported success")
	}
	if _, ok := e.(*exec.ExitError); !ok {
		t.Fatal("existing-schema restore did not reach the PostgreSQL restore tool")
	}
	if !reflect.DeepEqual(expected, recoveryTables(t, ctx, targetURL)) {
		t.Fatal("failed existing-schema restore changed protected records")
	}
	// No migrate is run on the restore target before verification. Restore must
	// bring its own schema, migration history, data and sequence high-water marks.
	vars["DATABASE_URL"] = targetURL
	restored, _ := application(t, vars)
	server := httptest.NewServer(restored)
	defer server.Close()
	browser := calendarHTTPBrowser(t)
	login := exchange(t, ctx, browser, server.URL, http.MethodGet, "/login", nil, false)
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/login", url.Values{"_token": {login.csrf(t)}, "email": {owner.Email}, "password": {password}}, false).status(t, 302)
	exchange(t, ctx, browser, server.URL, http.MethodGet, "/calendar?date=2026-02-28", nil, false).contains(t, event.Title)
	exchange(t, ctx, browser, server.URL, http.MethodGet, "/calendar/events/"+strconv.FormatInt(unknown.ID, 10), nil, false).contains(t, "Unknown historical attribution", "Unknown original creation time")
	exchange(t, ctx, browser, server.URL, http.MethodGet, "/chores/history", nil, false).contains(t, legacy.Title, "Time unknown", localCredit.Title, "2026-12-02")
	exchange(t, ctx, browser, server.URL, http.MethodGet, "/shopping", nil, false).contains(t, item.Title, item.Quantity, "Recovery Alex")
	form := calendarHTTPControls(t, exchange(t, ctx, browser, server.URL, http.MethodGet, "/calendar/events/create?date=2026-12-02", nil, false))
	form.Set("title", "New event after recovery")
	form.Set("date", "2026-12-02")
	form.Set("repeat_every", "1")
	exchange(t, ctx, browser, server.URL, http.MethodPost, "/calendar/events", form, false).status(t, 302)
	last, e := model.Query[models.CalendarEvent]().OrderByDesc("id").First(restored.Context(ctx))
	checked(t, "read event written after recovery", e)
	if last.ID <= max(event.ID, unknown.ID) || last.Title != "New event after recovery" {
		t.Fatal("restored event sequence collided or HTTP write was lost")
	}
	recoveredOwner, e := model.Find[models.User](restored.Context(ctx), owner.ID)
	checked(t, "read restored account linkage", e)
	if recoveredOwner.PersonID == nil || *recoveredOwner.PersonID != actor.ID {
		t.Fatal("restore lost account/person linkage")
	}
	rw := auth.WithUser(restored.Context(ctx), &recoveredOwner)
	nextPerson, e := people.Create(rw, "New person after recovery")
	checked(t, "write person after restore", e)
	if nextPerson.ID <= assignee.ID {
		t.Fatal("restored person sequence did not advance")
	}
	jobs, e := db.Table("jobs").Count(rw)
	checked(t, "check recovery provider isolation", e)
	if jobs != 0 {
		t.Fatal("recovery HTTP reads queued external provider jobs")
	}
}
