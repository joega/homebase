package feature_test

import (
	"app/chores"
	"app/devices"
	"app/households"
	"app/models"
	"app/people"
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func choreInput() chores.Input {
	return chores.Input{Key: chores.NewKey(), Title: "Fictional dishes", Routine: "Morning", RepeatEvery: 1, HouseholdVersion: 1}
}
func mustChore(t *testing.T, ctx context.Context, in chores.Input, who chores.Actor) models.Chore {
	t.Helper()
	c, e := chores.Create(ctx, in, who)
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func mustComplete(t *testing.T, ctx context.Context, c models.Chore, cv int64, day string, done bool, who chores.Actor) models.ChoreCompletion {
	t.Helper()
	out, e := chores.SetDone(ctx, c.ID, c.Version, 1, cv, day, done, who)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func chorePerson(t *testing.T, ctx context.Context, name string) models.Person {
	t.Helper()
	p, e := people.Create(ctx, name)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestChoresAuthorityValidationReplayAndMetadataCAS(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	anonymous := auth.WithUser(c.Context(), (*models.User)(nil))
	device := models.Device{ID: 99, HouseholdID: 1, State: "approved", ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	for _, ctx := range []context.Context{anonymous, devices.WithCurrent(anonymous, &device)} {
		if _, e := chores.Create(ctx, chores.Input{}, chores.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous create authority", e)
		}
		if _, e := chores.Update(ctx, 99, chores.Input{}, chores.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous update authority", e)
		}
		if e := chores.Remove(ctx, 99, 0, 0, chores.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous remove authority", e)
		}
		if _, e := chores.SetDone(ctx, 99, 0, 0, 0, "", true, chores.Actor{}); !errors.Is(e, auth.ErrUnauthenticated) {
			t.Fatal("anonymous completion authority", e)
		}
	}
	if _, e := chores.Read(anonymous, chores.Filter{}); e == nil {
		t.Fatal("unapproved reader accepted")
	}
	ctx := c.ActingAs(&member).Context()
	in := choreInput()
	first := mustChore(t, ctx, in, chores.Actor{})
	if first.CreatedByAccountID == nil || *first.CreatedByAccountID != member.ID || first.OriginalCreatedAt == nil {
		t.Fatal("creator snapshot omitted")
	}
	if replay := mustChore(t, ctx, in, chores.Actor{}); replay.ID != first.ID {
		t.Fatal("create replay duplicated")
	}
	changed := in
	changed.Title = "Different payload"
	if _, e := chores.Create(ctx, changed, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("reused key accepted", e)
	}
	if _, e := chores.Create(c.ActingAs(&admin).Context(), in, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("different account replay accepted", e)
	}
	for _, mutate := range []func(*chores.Input){func(i *chores.Input) { i.Routine = "morning" }, func(i *chores.Input) { i.Title = "bad\nline" }, func(i *chores.Input) { i.Repeat = "daily" }, func(i *chores.Input) { i.Date = "2026-02-30" }, func(i *chores.Input) { i.PersonID = -1 }} {
		bad := choreInput()
		mutate(&bad)
		if _, e := chores.Create(ctx, bad, chores.Actor{}); e == nil {
			t.Fatal("invalid chore accepted", bad)
		}
	}
	draft := in
	draft.Version = 1
	draft.Key = chores.NewKey()
	draft.Title = "Updated dishes"
	updated, e := chores.Update(ctx, first.ID, draft, chores.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if updated.EntryKey != in.Key || updated.Version != 2 || updated.CreatedByAccountID == nil || *updated.CreatedByAccountID != member.ID || !updated.OriginalCreatedAt.Equal(*first.OriginalCreatedAt) {
		t.Fatal("metadata edit changed identity/creator")
	}
	if _, e = chores.Update(ctx, first.ID, draft, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("stale edit accepted", e)
	}
	if e = chores.Remove(ctx, first.ID, 2, 1, chores.Actor{}); e != nil {
		t.Fatal(e)
	}
	if _, e = chores.Find(ctx, first.ID); !db.IsNotFound(e) {
		t.Fatal("removed chore remains active", e)
	}
	if replay := mustChore(t, ctx, in, chores.Actor{}); replay.DeletedAt == nil || replay.Version != 3 {
		t.Fatal("replay resurrected removal")
	}
	board, e := chores.Read(devices.WithCurrent(anonymous, &device), chores.Filter{})
	if e != nil || board.DueCount != 0 {
		t.Fatal("display read failed", e)
	}
	c.AssertDatabaseCount("chores", 1)
	c.AssertDatabaseCount("entry_activities", 3)
}

func TestChoresCompletionIdempotenceReopenCyclesAndRetainedCredit(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	assignee := chorePerson(t, ctx, "Assigned person")
	helper := chorePerson(t, ctx, "Actual helper")
	in := choreInput()
	in.PersonID = assignee.ID
	in.Date = "2026-12-01"
	in.Repeat = "daily"
	chore := mustChore(t, ctx, in, chores.Actor{})
	assignee, e := people.Update(ctx, assignee.ID, assignee.Version, "Renamed assigned person")
	if e != nil {
		t.Fatal(e)
	}
	actor := chores.Actor{PersonID: helper.ID, Version: helper.Version}
	first := mustComplete(t, ctx, chore, 0, "2026-12-02", true, actor)
	if first.Version != 1 || first.CompletedByPersonID == nil || *first.CompletedByPersonID != helper.ID {
		t.Fatal("wrong completion attribution")
	}
	replay := mustComplete(t, c.ActingAs(&member).Context(), chore, 0, "2026-12-02", true, chores.Actor{})
	if replay.ID != first.ID || replay.CompletedByName != helper.Name || !replay.CompletedAt.Equal(*first.CompletedAt) {
		t.Fatal("idempotent completion reattributed")
	}
	credit, e := model.Query[models.ChoreCredit]().First(ctx)
	if e != nil || credit.PersonID == nil || *credit.PersonID != helper.ID || credit.AssignedPersonID == nil || *credit.AssignedPersonID != assignee.ID {
		t.Fatal("completer and assignee conflated", e)
	}
	if _, e = chores.SetDone(ctx, chore.ID, 1, 1, 0, "2026-12-02", false, actor); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("stale opposite transition accepted", e)
	}
	reopened := mustComplete(t, ctx, chore, 1, "2026-12-02", false, actor)
	if reopened.Version != 2 || reopened.Done || reopened.CompletedAt != nil || reopened.CompletedByPersonID != nil {
		t.Fatal("reopen did not clear state")
	}
	c.AssertDatabaseCount("chore_credits", 0)
	second := mustComplete(t, ctx, chore, 2, "2026-12-02", true, chores.Actor{})
	c.TravelTo(time.Date(2026, 12, 3, 14, 40, 0, 0, time.UTC))
	ctx = c.ActingAs(&admin).Context()
	if _, e = chores.SetDone(ctx, chore.ID, 1, 1, second.Version, "2026-12-02", false, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("midnight stale form accepted", e)
	}
	third := mustComplete(t, ctx, chore, 0, "2026-12-03", true, actor)
	mustComplete(t, ctx, chore, third.Version, "2026-12-03", false, actor)
	c.AssertDatabaseCount("chore_credits", 1)
	in.Version = 1
	in.Title = "Renamed and reassigned"
	in.PersonID = helper.ID
	in.Repeat, in.Date = "", ""
	updated, e := chores.Update(ctx, chore.ID, in, chores.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	if e = chores.Remove(ctx, updated.ID, updated.Version, 1, chores.Actor{}); e != nil {
		t.Fatal(e)
	}
	rows, next, e := chores.Credits(ctx, "", 0)
	if e != nil || next != 0 || len(rows) != 1 || rows[0].Day != "2026-12-02" || rows[0].Title != chore.Title || rows[0].AssignedPersonName != assignee.Name {
		t.Fatal("metadata/removal rewrote retained snapshot", e)
	}
	acts := calendarActivities(t, ctx, chore.EntryKey)
	if len(acts) != 8 || acts[1].Cycle != "2026-12-02" || acts[1].PersonID == nil || *acts[1].PersonID != helper.ID {
		t.Fatal("wrong transition activities", len(acts))
	}
}

func TestChoresImportedUnknownDoneRemainsUnknownAndLegacyScheduleEditable(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	legacy := models.Chore{HouseholdID: 1, Version: 1, EntryKey: chores.NewKey(), Title: "Imported routine", Routine: "Evening", Repeat: "daily", RepeatEvery: 1}
	if e := model.Create(ctx, &legacy); e != nil {
		t.Fatal(e)
	}
	unknown := models.ChoreCompletion{ChoreID: legacy.ID, EntryKey: legacy.EntryKey, Cycle: "2026-12-02", Day: "2026-12-02", Version: 1, Done: true}
	if e := model.Create(ctx, &unknown); e != nil {
		t.Fatal(e)
	}
	saved := mustComplete(t, ctx, legacy, 0, "2026-12-02", true, chores.Actor{})
	if saved.CompletedAt != nil || saved.CompletedByPersonID != nil || saved.CompletedByName != "" {
		t.Fatal("unknown imported completion invented attribution")
	}
	c.AssertDatabaseCount("chore_credits", 0)
	c.AssertDatabaseCount("entry_activities", 0)
	board, e := chores.Read(ctx, chores.Filter{})
	if e != nil || len(board.Groups[2].Done) != 1 {
		t.Fatal("legacy unanchored schedule lost", e)
	}
	in := choreInput()
	in.Title = "Renamed import"
	in.Routine = "Evening"
	in.Repeat = "daily"
	in.Version = 1
	updated, e := chores.Update(ctx, legacy.ID, in, chores.Actor{})
	if e != nil || updated.Date != "" {
		t.Fatal("unchanged legacy schedule could not be edited", e)
	}
	in.Version = 2
	in.Repeat = "weekly"
	if _, e = chores.Update(ctx, legacy.ID, in, chores.Actor{}); e == nil {
		t.Fatal("new unanchored schedule accepted")
	}
	mustComplete(t, ctx, updated, 1, "2026-12-02", false, chores.Actor{})
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestChoresDueFiltersAssignmentEligibilityAndStaleActors(t *testing.T) {
	c, admin, member := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	p := chorePerson(t, ctx, "Eligible person")
	in := choreInput()
	in.PersonID = p.ID
	assigned := mustChore(t, ctx, in, chores.Actor{})
	future := choreInput()
	future.Date = "2026-12-03"
	future.Routine = "Afternoon"
	futureChore := mustChore(t, ctx, future, chores.Actor{})
	past := choreInput()
	past.Date = "2026-11-30"
	past.Routine = "Evening"
	mustChore(t, ctx, past, chores.Actor{})
	weekly := choreInput()
	weekly.Date = "2026-12-01"
	weekly.Repeat = "weekly"
	mustChore(t, ctx, weekly, chores.Actor{})
	board, e := chores.Read(ctx, chores.Filter{})
	if e != nil || board.DueCount != 2 {
		t.Fatal("due rules changed", board.DueCount, e)
	}
	all, e := chores.Read(ctx, chores.Filter{Scope: "all"})
	if e != nil || len(all.Groups[0].Pending) != 2 || len(all.Groups[1].Pending) != 1 {
		t.Fatal("all scope omitted scheduled chores", e)
	}
	if _, e = chores.SetDone(ctx, futureChore.ID, 1, 1, 0, "2026-12-02", true, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("not-due completion accepted", e)
	}
	for _, filter := range []chores.Filter{{Person: "999"}, {Person: "01"}, {Routine: "morning"}, {Scope: "pending"}} {
		if _, e = chores.Read(ctx, filter); e == nil {
			t.Fatal("invalid filter broadened", filter)
		}
	}
	if e = chores.SetEligibility(c.ActingAs(&member).Context(), []chores.Eligibility{{PersonID: p.ID, Version: p.Version, Eligible: false}}); e == nil {
		t.Fatal("member changed eligibility")
	}
	if e = chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: p.ID, Version: p.Version, Eligible: false}}); e != nil {
		t.Fatal(e)
	}
	if _, e = chores.SetDone(ctx, assigned.ID, 1, 1, 0, "2026-12-02", true, chores.Actor{PersonID: p.ID, Version: p.Version}); !errors.Is(e, chores.ErrActorChanged) {
		t.Fatal("stale actor accepted", e)
	}
	p, e = model.Find[models.Person](ctx, p.ID)
	if e != nil {
		t.Fatal(e)
	}
	board, e = chores.Read(ctx, chores.Filter{Person: "household", Routine: "Morning"})
	if e != nil || len(board.Groups[0].Pending) != 1 || board.Groups[0].Pending[0].AssigneeID != nil {
		t.Fatal("excluded assignment did not display Household", e)
	}
	bad := choreInput()
	bad.PersonID = p.ID
	if _, e = chores.Create(ctx, bad, chores.Actor{}); e == nil {
		t.Fatal("new assignment to excluded person accepted")
	}
	in.Version = 1
	in.Title = "Keep old assignment"
	assigned, e = chores.Update(ctx, assigned.ID, in, chores.Actor{})
	if e != nil || assigned.PersonID == nil {
		t.Fatal("existing excluded assignment could not remain", e)
	}
	mustComplete(t, ctx, assigned, 0, "2026-12-02", true, chores.Actor{PersonID: p.ID, Version: p.Version})
	credit, e := model.Query[models.ChoreCredit]().First(ctx)
	if e != nil || credit.PersonID != nil || credit.PersonName != "Household" || credit.AssignedPersonID == nil || *credit.AssignedPersonID != p.ID {
		t.Fatal("excluded actor credit or original assignment wrong", e)
	}
	acts := calendarActivities(t, ctx, assigned.EntryKey)
	if acts[len(acts)-1].PersonID != nil || acts[len(acts)-1].PersonName != "Household" {
		t.Fatal("activity claimed excluded person earned credit")
	}
	newPerson := chorePerson(t, ctx, "Added after eligibility form")
	if e = chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: p.ID, Version: p.Version, Eligible: true}}); e != nil {
		t.Fatal(e)
	}
	newPerson, e = model.Find[models.Person](ctx, newPerson.ID)
	if e != nil || !newPerson.ChoreEligible {
		t.Fatal("eligibility form reset unseen person", e)
	}
	if e = chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: p.ID, Version: p.Version, Eligible: false}}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("stale eligibility accepted", e)
	}
	_, e = households.Update(ctx, households.UpdateInput{Name: "Maple House", Timezone: "Pacific/Honolulu", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = chores.SetDone(ctx, assigned.ID, assigned.Version, 1, 1, "2026-12-02", false, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("stale household context accepted", e)
	}
}

func TestChoreChartsRetainLocalDatesUnknownCreditAndEligibility(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	active := chorePerson(t, ctx, "Active helper")
	archived := chorePerson(t, ctx, "Archived helper")
	excluded := chorePerson(t, ctx, "Excluded helper")
	if e := people.Archive(ctx, archived.ID, archived.Version); e != nil {
		t.Fatal(e)
	}
	if e := chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: excluded.ID, Version: excluded.Version, Eligible: false}}); e != nil {
		t.Fatal(e)
	}
	stamp := time.Date(2026, 3, 10, 1, 30, 0, 0, time.UTC)
	for _, row := range []struct {
		day    string
		person *int64
		name   string
	}{{"2026-03-07", &active.ID, active.Name}, {"2026-03-08", &active.ID, active.Name}, {"2026-03-09", &active.ID, active.Name}, {"2026-03-09", &archived.ID, archived.Name}, {"2026-03-09", &excluded.ID, excluded.Name}, {"2026-03-09", nil, "Household"}, {"2026-03-09", nil, "Legacy mystery"}} {
		credit := models.ChoreCredit{EntryKey: chores.NewKey(), Cycle: "once", Day: row.day, Title: "Removed fictional chore", PersonID: row.person, PersonName: row.name, CompletedAt: &stamp}
		if e := model.Create(ctx, &credit); e != nil {
			t.Fatal(e)
		}
	}
	chart, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "day", Date: "2026-03-09"})
	if e != nil {
		t.Fatal(e)
	}
	if chart.Total != 4 || chart.Helpers != 2 || chart.BestRun != 1 || len(chart.Buckets) != 7 || chart.Buckets[4].Count != 1 || chart.Buckets[5].Count != 1 || chart.Buckets[6].Count != 4 {
		t.Fatal("day totals included context/excluded or UTC conversion", chart)
	}
	unknown := false
	for _, row := range chart.People {
		if row.Name == "Legacy mystery (unknown person)" {
			unknown = row.PersonID == nil && row.Count == 1
		}
		if row.PersonID != nil && *row.PersonID == archived.ID && (!row.Archived || row.Count != 1) {
			t.Fatal("archived eligible credit lost")
		}
	}
	if !unknown {
		t.Fatal("unknown historical name reassigned")
	}
	month, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "month", Date: "2026-03-09", Person: strconv.FormatInt(active.ID, 10)})
	if e != nil || month.Total != 3 || month.BestRun != 3 || month.Helpers != 1 || len(month.Buckets) != 31 {
		t.Fatal("month local-date run failed across DST", month, e)
	}
	year, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "year", Date: "2026-03-09"})
	if e != nil || len(year.Buckets) != 12 || year.Buckets[2].Count != 6 || year.Total != 6 {
		t.Fatal("year aggregate wrong", year, e)
	}
	for _, f := range []chores.ChartFilter{{Period: "week"}, {Date: "2026-02-30"}, {Person: strconv.FormatInt(excluded.ID, 10)}, {Person: "bogus"}} {
		if _, e = chores.ChartRead(ctx, f); e == nil {
			t.Fatal("invalid chart filter broadened", f)
		}
	}
	if e = chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: excluded.ID, Version: excluded.Version + 1, Eligible: true}}); e != nil {
		t.Fatal(e)
	}
	restored, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "month", Date: "2026-03-09"})
	if e != nil || restored.Total != 7 || restored.Helpers != 3 {
		t.Fatal("re-enable did not restore retained credit", restored, e)
	}
	c.AssertDatabaseCount("chores", 0)
	c.AssertDatabaseCount("chore_credits", 7)
}

func TestChoreCreditsCursorKeepsRemovedAndOrphanHistory(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	key := chores.NewKey()
	for range 55 {
		v := models.ChoreCredit{EntryKey: key, Cycle: chores.NewKey()[:10], Day: "2026-12-02", Title: "Orphan retained credit"}
		if e := model.Create(ctx, &v); e != nil {
			t.Fatal(e)
		}
	}
	first, next, e := chores.Credits(ctx, "", 0)
	if e != nil || len(first) != 50 || next == 0 {
		t.Fatal("first page wrong", len(first), next, e)
	}
	second, end, e := chores.Credits(ctx, key, next)
	if e != nil || len(second) != 5 || end != 0 || second[0].ID >= first[49].ID {
		t.Fatal("cursor skipped or duplicated", e)
	}
	if _, _, e = chores.Credits(ctx, "", -1); e == nil {
		t.Fatal("negative cursor accepted")
	}
}

func TestChoresCompletionUsesCurrentHouseholdDateAndOneTimeCycle(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	_, e := households.Update(ctx, households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	c.TravelTo(time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC))
	ctx = c.ActingAs(&admin).Context()
	in := choreInput()
	in.HouseholdVersion = 2
	chore := mustChore(t, ctx, in, chores.Actor{})
	if _, e = chores.SetDone(ctx, chore.ID, 1, 2, 0, "2026-12-03", true, chores.Actor{}); !errors.Is(e, chores.ErrConflict) {
		t.Fatal("UTC date accepted in earlier household day", e)
	}
	first, e := chores.SetDone(ctx, chore.ID, 1, 2, 0, "2026-12-02", true, chores.Actor{})
	if e != nil || first.Cycle != "once" || first.Day != "2026-12-02" || first.CompletedAt == nil || first.CompletedAt.Format("2006-01-02") != "2026-12-03" {
		t.Fatal("credit day conflated with completion UTC time", first, e)
	}
	c.TravelTo(time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC))
	ctx = c.ActingAs(&admin).Context()
	replay, e := chores.SetDone(ctx, chore.ID, 1, 2, 0, "2026-12-03", true, chores.Actor{})
	if e != nil || replay.ID != first.ID || replay.Day != first.Day || !replay.CompletedAt.Equal(*first.CompletedAt) {
		t.Fatal("one-time completion gained a new daily cycle", replay, e)
	}
	c.AssertDatabaseCount("chore_credits", 1)
}

func TestChoreChartCapacityRequiresSmallerPeriodWithoutTruncation(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	// Synthetic retained credits have no surviving chore or known actor.
	for offset := 0; offset < 100001; offset += 500 {
		rows := []db.Values{}
		for i := offset; i < min(offset+500, 100001); i++ {
			day := "2026-01-01"
			if i == 100000 {
				day = "2026-12-02"
			}
			rows = append(rows, db.Values{"entry_key": fmt.Sprintf("%032x", i+1), "cycle": "once", "day": day, "title": "Synthetic retained history", "person_id": nil, "person_name": "", "assigned_person_id": nil, "assigned_person_name": "", "completed_at": nil})
		}
		if e := db.Table("chore_credits").Insert(ctx, rows...); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "year", Date: "2026-12-02"}); !errors.Is(e, chores.ErrCapacity) {
		t.Fatal("oversized year silently truncated", e)
	}
	month, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "month", Date: "2026-12-02"})
	if e != nil || month.Total != 1 || month.Helpers != 0 {
		t.Fatal("smaller period did not recover exact retained count", month, e)
	}
}

func TestChoreChartsDoNotAssignBlankHistoricalAttributionToHousehold(t *testing.T) {
	c, admin, _ := calendarDomainFixture(t)
	ctx := c.ActingAs(&admin).Context()
	for _, name := range []string{"", "Household", "Legacy mystery"} {
		credit := models.ChoreCredit{EntryKey: chores.NewKey(), Cycle: "once", Day: "2026-12-02", Title: "Retained task", PersonName: name}
		if e := model.Create(ctx, &credit); e != nil {
			t.Fatal(e)
		}
	}
	chart, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "day", Date: "2026-12-02"})
	if e != nil {
		t.Fatal(e)
	}
	counts := map[string]int{}
	for _, p := range chart.People {
		counts[p.Name] = p.Count
	}
	if chart.Total != 3 || chart.Helpers != 0 || counts["Unknown historical attribution"] != 1 || counts["Household"] != 1 || counts["Legacy mystery (unknown person)"] != 1 {
		t.Fatal("historical unknown credit gained household identity", chart)
	}
	shared, e := chores.ChartRead(ctx, chores.ChartFilter{Period: "day", Date: "2026-12-02", Person: "household"})
	if e != nil || shared.Total != 1 {
		t.Fatal("Household filter included unknown credit", shared, e)
	}
}
