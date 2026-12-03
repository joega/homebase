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
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	_ "modernc.org/sqlite"
)

// Recovery tests own only fresh local files allocated by scratchDatabase.
func recoveryPath(t *testing.T, raw string) string {
	t.Helper()
	path := strings.TrimPrefix(raw, "sqlite:")
	if !strings.HasPrefix(raw, "sqlite:") || !filepath.IsAbs(path) || filepath.Base(path) != "homebase-test.sqlite" {
		t.Fatal("recovery requires an isolated scratch SQLite file")
	}
	return path
}
func recoveryCommand(ctx context.Context, tool string, args ...string) error {
	c := exec.CommandContext(ctx, tool, args...)
	c.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	c.Stdout = io.Discard
	c.Stderr = io.Discard
	return c.Run()
}
func recoveryTables(t *testing.T, ctx context.Context, raw string) map[string]string {
	t.Helper()
	path := recoveryPath(t, raw)
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	connection, e := sql.Open("sqlite", uri.String())
	checked(t, "open scratch SQLite recovery inventory", e)
	defer connection.Close()
	rows, e := connection.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' ORDER BY name`)
	checked(t, "list scratch SQLite recovery tables", e)
	names := []string{}
	for rows.Next() {
		var name string
		checked(t, "scan SQLite recovery table identity", rows.Scan(&name))
		names = append(names, name)
	}
	checked(t, "finish SQLite recovery table inventory", rows.Err())
	rows.Close()
	out := map[string]string{}
	for _, name := range names {
		q := `SELECT * FROM "` + strings.ReplaceAll(name, `"`, `""`) + `"`
		values, e := connection.QueryContext(ctx, q)
		checked(t, "read private scratch SQLite table", e)
		columns, e := values.Columns()
		checked(t, "read scratch inventory column identities", e)
		records := []string{}
		for values.Next() {
			record := make([]any, len(columns))
			args := make([]any, len(columns))
			for i := range record {
				args[i] = &record[i]
			}
			checked(t, "scan private scratch SQLite record", values.Scan(args...))
			b, e := json.Marshal(record)
			checked(t, "normalize private scratch SQLite record", e)
			records = append(records, string(b))
		}
		checked(t, "finish private scratch SQLite records", values.Err())
		values.Close()
		sort.Strings(records)
		b, e := json.Marshal(records)
		checked(t, "normalize scratch SQLite table", e)
		out[name] = string(b)
	}
	return out
}
func recoveryHash(t *testing.T, path string) string {
	t.Helper()
	f, e := os.Open(path)
	checked(t, "open protected SQLite backup", e)
	defer f.Close()
	h := sha256.New()
	_, e = io.Copy(h, f)
	checked(t, "checksum SQLite backup", e)
	return hex.EncodeToString(h.Sum(nil))
}

func TestRecoverySQLiteOnlineBackupRestoreAuthenticationAndNextIDs(t *testing.T) {
	python, e := exec.LookPath("python3")
	if e != nil {
		t.Skip("Python SQLite backup tooling unavailable; no restore evidence recorded")
	}
	tool, e := filepath.Abs(filepath.Join("..", "..", "scripts", "sqlite-recovery.py"))
	checked(t, "locate SQLite backup tool", e)
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	sourceURL, targetURL := scratchDatabase(t, ctx), scratchDatabase(t, ctx)
	sourcePath, targetPath := recoveryPath(t, sourceURL), recoveryPath(t, targetURL)
	checked(t, "protect fresh restore directory", os.Chmod(filepath.Dir(targetPath), 0700))
	vars := householdEnvironment(t, sourceURL)
	source, closeSource := application(t, vars)
	call(t, ctx, source, "migrate", "--force")
	_, e = db.Exec(source.Context(ctx), "PRAGMA journal_mode=WAL")
	checked(t, "enable WAL for online SQLite recovery fixture", e)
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
	// Keep the application pool open: backup must include committed WAL, rather
	// than relying on copying a closed/checkpointed main database file.
	private := t.TempDir()
	checked(t, "protect SQLite recovery scratch artifacts", os.Chmod(private, 0700))
	backup := filepath.Join(private, "rehearsal.sqlite")
	checked(t, "online SQLite backup API", recoveryCommand(ctx, python, tool, "backup", "--source", sourcePath, "--output", backup))
	info, e := os.Stat(backup)
	checked(t, "inspect protected SQLite backup", e)
	if info.Mode().Perm() != 0600 || info.Size() < 100 {
		t.Fatal("SQLite backup missing or unsafe")
	}
	checksum := recoveryHash(t, backup)
	closeSource()
	broken := filepath.Join(private, "broken.sqlite")
	checked(t, "create intentionally invalid SQLite backup", os.WriteFile(broken, []byte("invalid fictional SQLite backup"), 0600))
	if e = recoveryCommand(ctx, python, tool, "restore", "--source", broken, "--sha256", recoveryHash(t, broken), "--output", targetPath); e == nil {
		t.Fatal("corrupt SQLite restore falsely reported success")
	}
	if _, ok := e.(*exec.ExitError); !ok {
		t.Fatal("corrupt restore did not reach SQLite tool")
	}
	if _, e = os.Stat(targetPath); !os.IsNotExist(e) {
		t.Fatal("failed restore left a partial target file")
	}
	checked(t, "restore SQLite backup into fresh local file", recoveryCommand(ctx, python, tool, "restore", "--source", backup, "--sha256", checksum, "--output", targetPath))
	if recoveryHash(t, backup) != checksum {
		t.Fatal("restore changed protected SQLite backup")
	}
	actual := recoveryTables(t, ctx, targetURL)
	if !reflect.DeepEqual(expected, actual) {
		t.Fatal("restored SQLite table inventory or exact records differ")
	}
	targetBefore := recoveryHash(t, targetPath)
	if e = recoveryCommand(ctx, python, tool, "restore", "--source", backup, "--sha256", checksum, "--output", targetPath); e == nil {
		t.Fatal("restore over an existing SQLite file falsely succeeded")
	}
	if recoveryHash(t, targetPath) != targetBefore || !reflect.DeepEqual(expected, recoveryTables(t, ctx, targetURL)) {
		t.Fatal("refused SQLite restore changed protected target")
	}
	// No migrate is run on the restore target before verification. Restore must
	// bring its own schema, migration history, data and SQLite sequence high-water marks.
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
