//go:build integration

package integration_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/models"
	"app/people"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/model"
)

func userLinkApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, models.User, models.User, models.Person, models.Person) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	owner, e := accounts.CreateAdministrator(one.Context(ctx), "Fictional local operator account", "link-owner@example.invalid", householdPassword(t))
	checked(t, "create user-link fixture administrator", e)
	actor := auth.WithUser(one.Context(ctx), &owner)
	_, e = households.Setup(actor, households.SetupInput{Name: "Fictional local mapping home", Timezone: "UTC"})
	checked(t, "configure user-link fixture household", e)
	member, e := accounts.Create(one.Context(ctx), "Fictional member account", "link-member@example.invalid", householdPassword(t))
	checked(t, "create user-link fixture member", e)
	first, e := people.Create(actor, "Fictional imported identity one")
	checked(t, "create first user-link fixture person", e)
	second, e := people.Create(actor, "Fictional imported identity two")
	checked(t, "create second user-link fixture person", e)
	return one, two, owner, member, first, second
}
func userLinkUnchangedAccount(t *testing.T, before, after models.User) {
	t.Helper()
	after.PersonID = before.PersonID
	after.UpdatedAt = before.UpdatedAt
	if !reflect.DeepEqual(before, after) {
		t.Fatal("local mapping race changed credentials, roles or account identity")
	}
}

func TestUserLinkPostgresIndependentPoolsOnlyOneAccountCanOwnAPerson(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, two, owner, member, person, _ := userLinkApplications(t, ctx)
	results := calendarPair(t, ctx, func() error { return accounts.LinkPersonLocally(one.Context(ctx), owner.ID, person.ID, 0) }, func() error { return accounts.LinkPersonLocally(two.Context(ctx), member.ID, person.ID, 0) })
	winner := -1
	for i, e := range results {
		if e == nil {
			winner = i
		} else if !errors.Is(e, accounts.ErrPersonLinked) {
			checked(t, "concurrent exclusive user-person mapping", e)
		}
	}
	if winner < 0 || results[1-winner] == nil {
		t.Fatal("two accounts acquired the same household person")
	}
	users := []models.User{owner, member}
	for i, before := range users {
		saved, e := model.Find[models.User](two.Context(ctx), before.ID)
		checked(t, "read exclusive mapping result through independent pool", e)
		userLinkUnchangedAccount(t, before, saved)
		if i == winner {
			if saved.PersonID == nil || *saved.PersonID != person.ID {
				t.Fatal("winning local mapping did not persist")
			}
		} else if saved.PersonID != nil {
			t.Fatal("rejected local mapping partially linked losing account")
		}
	}
	householdCount(t, two.Context(ctx), "devices", 0)
	householdCount(t, two.Context(ctx), "entry_activities", 0)
}

func TestUserLinkPostgresConflictingExpectedIntentHasOneWinner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, two, _, member, first, second := userLinkApplications(t, ctx)
	results := calendarPair(t, ctx, func() error { return accounts.LinkPersonLocally(one.Context(ctx), member.ID, first.ID, 0) }, func() error { return accounts.LinkPersonLocally(two.Context(ctx), member.ID, second.ID, 0) })
	winner := -1
	for i, e := range results {
		if e == nil {
			winner = i
		} else if !errors.Is(e, accounts.ErrLinkConflict) {
			checked(t, "concurrent expected-mapping CAS", e)
		}
	}
	if winner < 0 || results[1-winner] == nil {
		t.Fatal("conflicting local intents both won")
	}
	people := []models.Person{first, second}
	saved, e := model.Find[models.User](two.Context(ctx), member.ID)
	checked(t, "read winning expected-mapping result", e)
	if saved.PersonID == nil || *saved.PersonID != people[winner].ID {
		t.Fatal("winning expected-mapping intent was overwritten")
	}
	userLinkUnchangedAccount(t, member, saved)
	if e = accounts.LinkPersonLocally(one.Context(ctx), member.ID, 0, people[1-winner].ID); !errors.Is(e, accounts.ErrLinkConflict) {
		t.Fatal("stale unlink silently discarded newer mapping")
	}
	if e = accounts.LinkPersonLocally(one.Context(ctx), member.ID, people[winner].ID, people[winner].ID); e != nil {
		checked(t, "valid desired-same mapping", e)
	}
	same, e := model.Find[models.User](two.Context(ctx), member.ID)
	checked(t, "read desired-same mapping", e)
	if !reflect.DeepEqual(saved, same) {
		t.Fatal("desired-same mapping changed identity or update time")
	}
}

func TestUserLinkPostgresArchiveRaceNeverLinksAnAlreadyArchivedPerson(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	one, two, owner, member, person, _ := userLinkApplications(t, ctx)
	operator := auth.WithUser(two.Context(ctx), &owner)
	results := calendarPair(t, ctx, func() error { return accounts.LinkPersonLocally(one.Context(ctx), member.ID, person.ID, 0) }, func() error { return people.Archive(operator, person.ID, person.Version) })
	checked(t, "archive competing with local mapping", results[1])
	if results[0] != nil && !errors.Is(results[0], accounts.ErrPersonUnavailable) {
		checked(t, "person availability mapping race", results[0])
	}
	stored, e := model.Find[models.Person](two.Context(ctx), person.ID)
	checked(t, "read archived mapping target", e)
	if stored.ArchivedAt == nil {
		t.Fatal("archive race lost archive state")
	}
	account, e := model.Find[models.User](one.Context(ctx), member.ID)
	checked(t, "read mapping after archive race", e)
	userLinkUnchangedAccount(t, member, account)
	if results[0] == nil {
		if account.PersonID == nil || *account.PersonID != person.ID {
			t.Fatal("mapping committed before archive was lost")
		}
		if e = accounts.LinkPersonLocally(one.Context(ctx), member.ID, person.ID, person.ID); !errors.Is(e, accounts.ErrPersonUnavailable) {
			t.Fatal("archived desired-same mapping bypassed active-person validation")
		}
		if e = accounts.LinkPersonLocally(one.Context(ctx), member.ID, 0, person.ID); e != nil {
			checked(t, "explicitly unlink retired mapping", e)
		}
	} else if account.PersonID != nil {
		t.Fatal("failed availability race changed account mapping")
	}
}
