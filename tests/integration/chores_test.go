//go:build integration

package integration_test

import (
	"app/accounts"
	"app/bootstrap"
	"app/calendar"
	"app/chores"
	"app/households"
	"app/models"
	"app/people"
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func integrationChoreInput() chores.Input {
	return chores.Input{Key: chores.NewKey(), Title: "Fictional scratch dishes", Routine: "Morning", RepeatEvery: 1, HouseholdVersion: 1}
}

func TestChoresPostgresReplayMetadataAndCompletionAcrossPools(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	one, two, a, b := calendarApplications(t, ctx)
	p, e := people.Create(a, "Fictional scratch helper")
	checked(t, "create scratch helper", e)
	in := integrationChoreInput()
	in.PersonID = p.ID
	var created [2]models.Chore
	outcomes := calendarPair(t, ctx, func() error { var e error; created[0], e = chores.Create(a, in, chores.Actor{}); return e }, func() error { var e error; created[1], e = chores.Create(b, in, chores.Actor{}); return e })
	for _, e := range outcomes {
		checked(t, "concurrent chore create replay", e)
	}
	if !reflect.DeepEqual(created[0], created[1]) {
		t.Fatal("concurrent create returned different persisted identity")
	}
	drafts := [2]chores.Input{in, in}
	for i := range drafts {
		drafts[i].Version = 1
	}
	drafts[0].Title = "First chore draft"
	drafts[1].Title = "Second chore draft"
	winner := conflictingEdits(t, ctx, chores.ErrConflict, func() error { _, e := chores.Update(a, created[0].ID, drafts[0], chores.Actor{}); return e }, func() error { _, e := chores.Update(b, created[0].ID, drafts[1], chores.Actor{}); return e })
	saved, e := chores.Find(b, created[0].ID)
	checked(t, "read chore edit winner", e)
	if saved.Version != 2 || saved.Title != drafts[winner].Title {
		t.Fatal("competing chore metadata combined")
	}
	day := date.Now(a).UTC().Format("2006-01-02")
	var completed [2]models.ChoreCompletion
	outcomes = calendarPair(t, ctx, func() error {
		var e error
		completed[0], e = chores.SetDone(a, saved.ID, 2, 1, 0, day, true, chores.Actor{PersonID: p.ID, Version: p.Version})
		return e
	}, func() error {
		var e error
		completed[1], e = chores.SetDone(b, saved.ID, 2, 1, 0, day, true, chores.Actor{})
		return e
	})
	for _, e := range outcomes {
		checked(t, "concurrent same-state completion", e)
	}
	if !reflect.DeepEqual(completed[0], completed[1]) || completed[0].Version != 1 {
		t.Fatal("completion replay reattributed or duplicated")
	}
	householdCount(t, one.Context(ctx), "chore_credits", 1)
	householdCount(t, two.Context(ctx), "entry_activities", 3)
	var reopened [2]models.ChoreCompletion
	outcomes = calendarPair(t, ctx, func() error {
		var e error
		reopened[0], e = chores.SetDone(a, saved.ID, 2, 1, 1, day, false, chores.Actor{})
		return e
	}, func() error {
		var e error
		reopened[1], e = chores.SetDone(b, saved.ID, 2, 1, 1, day, false, chores.Actor{})
		return e
	})
	for _, e := range outcomes {
		checked(t, "concurrent reopen replay", e)
	}
	if !reflect.DeepEqual(reopened[0], reopened[1]) || reopened[0].Done || reopened[0].Version != 2 {
		t.Fatal("reopen replay changed original result")
	}
	householdCount(t, one.Context(ctx), "chore_credits", 0)
	householdCount(t, two.Context(ctx), "entry_activities", 4)
	_, e = chores.SetDone(a, saved.ID, 2, 1, 2, day, true, chores.Actor{})
	checked(t, "complete after reopen", e)
	_, e = chores.SetDone(b, saved.ID, 2, 1, 1, day, false, chores.Actor{})
	if !errors.Is(e, chores.ErrConflict) {
		t.Fatal("old completion version undid a later transition", e)
	}
	checked(t, "remove completed chore", chores.Remove(b, saved.ID, 2, 1, chores.Actor{}))
	credits, _, e := chores.Credits(a, "", 0)
	checked(t, "retained history after removal", e)
	if len(credits) != 1 || credits[0].EntryKey != in.Key {
		t.Fatal("removed chore lost retained credit")
	}
}

func TestChoresPostgresEligibilitySerializesCompletionAndRollsBackBatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, _, a, b := calendarApplications(t, ctx)
	p, e := people.Create(a, "Eligibility race helper")
	checked(t, "create eligibility helper", e)
	other, e := people.Create(a, "Unseen later helper")
	checked(t, "create unseen helper", e)
	in := integrationChoreInput()
	in.PersonID = p.ID
	chore, e := chores.Create(a, in, chores.Actor{})
	checked(t, "create eligibility chore", e)
	day := date.Now(a).UTC().Format("2006-01-02")
	results := calendarPair(t, ctx, func() error {
		_, e := chores.SetDone(a, chore.ID, 1, 1, 0, day, true, chores.Actor{PersonID: p.ID, Version: p.Version})
		return e
	}, func() error {
		return chores.SetEligibility(b, []chores.Eligibility{{PersonID: p.ID, Version: p.Version, Eligible: false}})
	})
	checked(t, "eligibility race update", results[1])
	if results[0] != nil && !errors.Is(results[0], chores.ErrActorChanged) {
		t.Fatal("eligibility/completion race wrong error", results[0])
	}
	current, e := model.Find[models.Person](one.Context(ctx), p.ID)
	checked(t, "read disabled helper", e)
	if current.ChoreEligible || current.Version != 2 {
		t.Fatal("eligibility race lost setting")
	}
	chart, e := chores.ChartRead(b, chores.ChartFilter{Period: "day", Date: day})
	checked(t, "read excluded credit chart", e)
	if chart.Total != 0 || chart.Helpers != 0 {
		t.Fatal("disabled helper still counted")
	}
	if results[0] == nil {
		householdCount(t, a, "chore_credits", 1)
	} else {
		householdCount(t, a, "chore_credits", 0)
	}
	_, e = chores.SetDone(b, chore.ID, 1, 1, 0, day, true, chores.Actor{PersonID: p.ID, Version: 2})
	checked(t, "current excluded actor completion/replay", e)
	checked(t, "re-enable existing eligibility", chores.SetEligibility(b, []chores.Eligibility{{PersonID: p.ID, Version: 2, Eligible: true}}))
	e = chores.SetEligibility(a, []chores.Eligibility{{PersonID: p.ID, Version: 3, Eligible: false}, {PersonID: other.ID, Version: 99, Eligible: false}})
	if !errors.Is(e, chores.ErrConflict) {
		t.Fatal("stale batch accepted", e)
	}
	current, e = model.Find[models.Person](a, p.ID)
	checked(t, "read rolled-back eligibility", e)
	untouched, e := model.Find[models.Person](a, other.ID)
	checked(t, "read unseen eligibility", e)
	if !current.ChoreEligible || current.Version != 3 || !untouched.ChoreEligible || untouched.Version != 1 {
		t.Fatal("eligibility batch partially changed roster")
	}
}

func TestChoresPostgresForwardMigrationPreservesCalendarAndDefaultsEligibility(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	prior := []db.Migration{}
	for _, m := range options.Migrations {
		if m.Name != "2026_12_02_000006_create_chores" {
			prior = append(prior, m)
		}
	}
	options.Migrations = prior
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, e := laravel.New(options)
	checked(t, "build pre-chores fixture", e)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close pre-chores fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	admin, e := accounts.CreateAdministrator(old.Context(ctx), "Retained chores administrator", "chores-migration@example.invalid", householdPassword(t))
	checked(t, "create retained chores admin", e)
	a := auth.WithUser(old.Context(ctx), &admin)
	_, e = households.Setup(a, households.SetupInput{Name: "Retained calendar home", Timezone: "America/New_York"})
	checked(t, "set up retained calendar home", e)
	e = db.Table("people").Insert(a, db.Values{"household_id": 1, "name": "Pre-chores person", "version": 1, "created_at": date.Now(a).UTC(), "updated_at": date.Now(a).UTC()})
	checked(t, "create pre-chores person without future eligibility column", e)
	in := integrationCalendarInput()
	before, e := calendar.Create(a, in, calendar.Actor{})
	checked(t, "create retained calendar series", e)
	beforeActivity, e := model.Query[models.EntryActivity]().Get(a)
	checked(t, "read retained calendar activity", e)
	closed := old
	old = nil
	checked(t, "close pre-chores application", closed.Close())
	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	actor := auth.WithUser(upgraded.Context(ctx), &admin)
	after, e := calendar.Find(actor, before.ID)
	checked(t, "read forward migrated calendar", e)
	afterActivity, e := model.Query[models.EntryActivity]().Get(actor)
	checked(t, "read migrated calendar activity", e)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeActivity, afterActivity) {
		t.Fatal("chores migration changed calendar state")
	}
	p, e := model.Query[models.Person]().WhereEq("name", "Pre-chores person").First(actor)
	checked(t, "read newly eligible existing person", e)
	if !p.ChoreEligible {
		t.Fatal("existing person defaulted out of chore eligibility")
	}
	householdCount(t, actor, "chores", 0)
	householdCount(t, actor, "chore_completions", 0)
	householdCount(t, actor, "chore_credits", 0)
	_, e = chores.Create(actor, integrationChoreInput(), chores.Actor{})
	checked(t, "write first chore after forward migration", e)
}
