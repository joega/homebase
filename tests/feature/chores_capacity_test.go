package feature_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"app/chores"
	"app/models"
	"app/people"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestChoresCapacityFiltersRecoverActualSubsetAndExcludedHousehold(t *testing.T) {
	c, a, _ := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&a)
	ctx := b.Context()
	original, e := model.Query[models.Person]().First(ctx)
	if e != nil {
		t.Fatal(e)
	}
	eligible, e := people.Create(ctx, "Eligible fixture person")
	if e != nil {
		t.Fatal(e)
	}
	excluded, e := people.Create(ctx, "Excluded fixture person")
	if e != nil {
		t.Fatal(e)
	}
	if e = chores.SetEligibility(ctx, []chores.Eligibility{{PersonID: excluded.ID, Version: excluded.Version, Eligible: false}}); e != nil {
		t.Fatal(e)
	}
	at := date.Now(ctx).UTC()
	batch := []db.Values{}
	row := func(i int, title, routine string, personID any) db.Values {
		return db.Values{"household_id": int64(1), "version": int64(1), "entry_key": fmt.Sprintf("%032x", i+1), "create_fingerprint": "", "title": title, "routine": routine, "date": "2026-12-02", "repeat": "", "repeat_every": 1, "repeat_days": 0, "repeat_until": "", "person_id": personID, "person_name": "", "created_by_account_id": nil, "created_by_person_id": nil, "created_by_name": "", "original_created_at": nil, "deleted_at": nil, "created_at": at, "updated_at": at}
	}
	for i := range 10001 {
		batch = append(batch, row(i, "Bulk active fixture", "Morning", original.ID))
		if len(batch) == 200 {
			if e = db.Table("chores").Insert(ctx, batch...); e != nil {
				t.Fatal(e)
			}
			batch = nil
		}
	}
	batch = append(batch, row(10001, "Eligible narrow fixture", "Evening", eligible.ID), row(10002, "Excluded identity retained", "Evening", excluded.ID), row(10003, "Unassigned narrow fixture", "Evening", nil))
	if e = db.Table("chores").Insert(ctx, batch...); e != nil {
		t.Fatal(e)
	}
	if _, e = chores.Read(ctx, chores.Filter{Person: "all", Routine: "all", Scope: "all"}); !errors.Is(e, chores.ErrCapacity) {
		t.Fatal("oversized all-chores view returned partial/empty success")
	}
	routine, e := chores.Read(ctx, chores.Filter{Person: "all", Routine: "Evening", Scope: "all"})
	if e != nil {
		t.Fatal("valid narrow routine could not recover from all-list capacity", e)
	}
	if routine.DueCount != 3 || len(routine.Groups[2].Pending) != 3 {
		t.Fatal("narrow routine lost actual selected chores")
	}
	person, e := chores.Read(ctx, chores.Filter{Person: strconv.FormatInt(eligible.ID, 10), Routine: "all", Scope: "all"})
	if e != nil || person.DueCount != 1 || len(person.Groups[2].Pending) != 1 || person.Groups[2].Pending[0].Chore.Title != "Eligible narrow fixture" {
		t.Fatal("eligible person pre-filter failed to recover actual subset", e)
	}
	household, e := chores.Read(ctx, chores.Filter{Person: "household", Routine: "all", Scope: "all"})
	if e != nil || household.DueCount != 2 || len(household.Groups[2].Pending) != 2 {
		t.Fatal("Household pre-filter dropped excluded assignees or hit unrelated capacity", e)
	}
	for _, item := range household.Groups[2].Pending {
		if item.Assignee != "Household" || item.AssigneeID != nil {
			t.Fatal("excluded/unassigned chore did not display Household")
		}
		if item.Chore.Title == "Excluded identity retained" && (item.Chore.PersonID == nil || *item.Chore.PersonID != excluded.ID) {
			t.Fatal("display fallback rewrote retained excluded assignment")
		}
	}
	if _, e = chores.Read(ctx, chores.Filter{Person: strconv.FormatInt(excluded.ID, 10), Scope: "all"}); e == nil {
		t.Fatal("ineligible person filter silently broadened")
	}
	b.Get("/chores?person=all&routine=Evening&scope=all").AssertOK().AssertSee("Eligible narrow fixture").AssertSee("Excluded identity retained").AssertSee("Unassigned narrow fixture").AssertDontSee("Bulk active fixture")
	b.Get("/chores?person=all&routine=all&scope=all").AssertStatus(503).AssertDontSee("No chores in this view")
	c.AssertDatabaseCount("chores", 10004)
	c.AssertDatabaseCount("chore_completions", 0)
	c.AssertDatabaseCount("chore_credits", 0)
	c.AssertDatabaseCount("entry_activities", 0)
}
