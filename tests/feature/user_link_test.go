package feature_test

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/models"
	"app/people"
	"app/tests"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func userLinkPreserved(t *testing.T, before, after models.User) {
	t.Helper()
	normalized := after
	normalized.PersonID = before.PersonID
	normalized.UpdatedAt = before.UpdatedAt
	if !reflect.DeepEqual(normalized, before) {
		t.Fatal("local person mapping changed account credentials, authority or other identity fields")
	}
}
func userLinkFind(t *testing.T, ctx context.Context, id int64) models.User {
	t.Helper()
	u, e := model.Find[models.User](ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	return u
}

func TestUserLinkLocalKnownMappingNoopAndUnlinkPreserveAccountIdentity(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	person, e := people.Create(admin.Context(), "Fictional imported profile")
	if e != nil {
		t.Fatal(e)
	}
	verified := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	remember := "FICTIONAL_PRIVATE_REMEMBER_TOKEN"
	if _, e = db.Table("users").WhereEq("id", m.ID).Update(c.Context(), db.Values{"email_verified_at": verified, "remember_token": remember}); e != nil {
		t.Fatal(e)
	}
	before := userLinkFind(t, c.Context(), m.ID)
	at := before.UpdatedAt.Add(time.Hour)
	c.TravelTo(at)
	local := auth.WithUser(c.Context(), (*models.User)(nil))
	if e = accounts.LinkPersonLocally(local, m.ID, person.ID, 0); e != nil {
		t.Fatal(e)
	}
	linked := userLinkFind(t, c.Context(), m.ID)
	userLinkPreserved(t, before, linked)
	if linked.PersonID == nil || *linked.PersonID != person.ID || !linked.UpdatedAt.After(before.UpdatedAt) {
		t.Fatal("explicit local mapping did not persist only the new mapping/update time")
	}
	c.TravelTo(at.Add(time.Hour))
	if e = accounts.LinkPersonLocally(local, m.ID, person.ID, person.ID); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(linked, userLinkFind(t, c.Context(), m.ID)) {
		t.Fatal("desired-same mapping changed account bookkeeping")
	}
	if e = accounts.LinkPersonLocally(local, m.ID, person.ID, 0); !errors.Is(e, accounts.ErrLinkConflict) {
		t.Fatal("stale expected mapping bypassed no-op CAS", e)
	}
	if e = accounts.LinkPersonLocally(local, m.ID, 0, person.ID); e != nil {
		t.Fatal(e)
	}
	unlinked := userLinkFind(t, c.Context(), m.ID)
	userLinkPreserved(t, before, unlinked)
	if unlinked.PersonID != nil {
		t.Fatal("explicit zero person did not unlink")
	}
	if e = accounts.LinkPersonLocally(local, m.ID, 0, person.ID); !errors.Is(e, accounts.ErrLinkConflict) {
		t.Fatal("stale unlink did not conflict", e)
	}
	if e = accounts.LinkPersonLocally(local, m.ID, 0, 0); e != nil {
		t.Fatal(e)
	}
	c.AssertDatabaseCount("users", 2)
	c.AssertDatabaseCount("people", 2)
	c.AssertDatabaseCount("devices", 0)
	c.AssertDatabaseCount("entry_activities", 0)
}

func TestUserLinkRequiresConfiguredHouseholdExistingAccountAndExplicitIntent(t *testing.T) {
	for _, values := range [][3]int64{{0, 0, 0}, {-1, 0, 0}, {1, -1, 0}, {1, 0, -1}} {
		if e := accounts.LinkPersonLocally(context.Background(), values[0], values[1], values[2]); !errors.Is(e, accounts.ErrLinkIntent) {
			t.Fatal("invalid local intent reached application/storage access", e)
		}
	}
	c := tests.New(t)
	a, e := accounts.CreateAdministrator(c.Context(), "Private target administrator", "target@example.invalid", "synthetic administrator password")
	if e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), a.ID, 0, 0); !errors.Is(e, accounts.ErrLinkTarget) {
		t.Fatal("unconfigured household accepted even an unchanged mapping", e)
	}
	ctx := c.ActingAs(&a).Context()
	if _, e = households.Setup(ctx, households.SetupInput{Name: "Fictional link target", Timezone: "UTC"}); e != nil {
		t.Fatal(e)
	}
	person, e := people.Create(ctx, "Fictional available profile")
	if e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(ctx, 999999, person.ID, 0); !errors.Is(e, accounts.ErrLinkTarget) {
		t.Fatal("missing account accepted", e)
	}
	if e = accounts.LinkPersonLocally(ctx, a.ID, 999999, 0); !errors.Is(e, accounts.ErrPersonUnavailable) {
		t.Fatal("missing person accepted", e)
	}
	if e = accounts.LinkPersonLocally(ctx, a.ID, person.ID, person.ID); !errors.Is(e, accounts.ErrLinkConflict) {
		t.Fatal("incorrect expected person was ignored", e)
	}
	c.AssertDatabaseHas("users", db.Values{"id": a.ID, "person_id": nil, "role": "admin"})
}

func TestUserLinkArchivedPersonAndUniqueOwnershipNeverTransferImplicitly(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	original := userLinkFind(t, admin.Context(), a.ID)
	if original.PersonID == nil {
		t.Fatal("fixture needs explicitly linked administrator")
	}
	if e := accounts.LinkPersonLocally(c.Context(), m.ID, *original.PersonID, 0); !errors.Is(e, accounts.ErrPersonLinked) {
		t.Fatal("another account's profile was transferred implicitly", e)
	}
	person, e := people.Create(admin.Context(), "Fictional retired profile")
	if e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, person.ID, 0); e != nil {
		t.Fatal(e)
	}
	before := userLinkFind(t, c.Context(), m.ID)
	if e = people.Archive(admin.Context(), person.ID, person.Version); e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, person.ID, person.ID); !errors.Is(e, accounts.ErrPersonUnavailable) {
		t.Fatal("archived person bypassed validation through desired-same no-op", e)
	}
	if !reflect.DeepEqual(before, userLinkFind(t, c.Context(), m.ID)) {
		t.Fatal("archived no-op failure changed account")
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, 0, person.ID); e != nil {
		t.Fatal("archived existing mapping could not be explicitly unlinked", e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, person.ID, 0); !errors.Is(e, accounts.ErrPersonUnavailable) {
		t.Fatal("archived profile was assigned anew", e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), a.ID, 0, *original.PersonID); e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, *original.PersonID, 0); e != nil {
		t.Fatal("explicit unlink did not release the unique profile mapping", e)
	}
	savedAdmin := userLinkFind(t, c.Context(), a.ID)
	savedMember := userLinkFind(t, c.Context(), m.ID)
	userLinkPreserved(t, original, savedAdmin)
	if savedMember.Role != models.RoleMember || savedAdmin.Role != models.RoleAdmin {
		t.Fatal("profile ownership changed account roles")
	}
}

func TestUserLinkAffectsDefaultAttributionWithoutGrantingPermissions(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	person, e := people.Create(admin.Context(), "Fictional active excluded profile")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Table("people").WhereEq("id", person.ID).Update(c.Context(), db.Values{"chore_eligible": false}); e != nil {
		t.Fatal(e)
	}
	if e = accounts.LinkPersonLocally(c.Context(), m.ID, person.ID, 0); e != nil {
		t.Fatal("active person exclusion from chore charts must not block an identity mapping", e)
	}
	linked := userLinkFind(t, c.Context(), m.ID)
	member := c.NewBrowser().ActingAs(&linked)
	member.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Fictional active excluded profile</strong>`)
	member.Get("/settings/household").AssertOK().AssertDontSee("Save settings")
	member.Get("/people/create").AssertForbidden()
	member.Post("/people", url.Values{"name": {"No permission grant"}}).AssertForbidden()
	member.WithoutRedirects().Post("/attribution", url.Values{"person_id": {"0"}}).AssertRedirect("/")
	member.Get("/").AssertOK().AssertSeeHTML(`Attributing to: <strong>Household</strong>`)
	if saved := userLinkFind(t, c.Context(), m.ID); saved.PersonID == nil || *saved.PersonID != person.ID || saved.Role != models.RoleMember {
		t.Fatal("avatar choice changed persisted mapping or permissions")
	}
	c.NewBrowser().WithoutRedirects().Get("/").AssertRedirect("/login")
	c.AssertDatabaseCount("devices", 0)
}

func TestUserLinkCommandRequiresAllFlagsAndRedactsInputAndResults(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	person, e := people.Create(c.NewBrowser().ActingAs(&a).Context(), "FICTIONAL_PRIVATE_PROFILE_NAME")
	if e != nil {
		t.Fatal(e)
	}
	accountArg := "--account=" + strconv.FormatInt(m.ID, 10)
	personArg := "--person=" + strconv.FormatInt(person.ID, 10)
	for _, args := range [][]string{{"homebase:user-link"}, {"homebase:user-link", accountArg, personArg}, {"homebase:user-link", accountArg, "--expected-person=0"}, {"homebase:user-link", "--person=0", "--expected-person=0"}, {"homebase:user-link", "--account=FICTIONAL_PRIVATE_INPUT", personArg, "--expected-person=0"}, {"homebase:user-link", accountArg, "--person=-1", "--expected-person=0"}, {"homebase:user-link", accountArg, personArg, "--expected-person=+0"}} {
		r := c.CommandArgs(args).AssertFailed()
		if !errors.Is(r.Err, accounts.ErrLinkIntent) || strings.Contains(r.Stdout+r.Stderr, "FICTIONAL_PRIVATE") {
			t.Fatal("missing/malformed explicit command intent leaked input or did not fail safely")
		}
	}
	result := c.CommandArgs([]string{"homebase:user-link", accountArg, personArg, "--expected-person=0"}).AssertSuccessful()
	if !strings.Contains(result.Stdout+result.Stderr, "Account-person mapping saved. Account authority is unchanged.") {
		t.Fatal("local command omitted fixed confirmation")
	}
	for _, private := range []string{person.Name, m.Name, m.Email, m.Password, strconv.FormatInt(person.ID, 10), strconv.FormatInt(m.ID, 10)} {
		if strings.Contains(result.Stdout+result.Stderr, private) {
			t.Fatal("mapping command printed private identities or credentials")
		}
	}
	stale := c.CommandArgs([]string{"homebase:user-link", accountArg, personArg, "--expected-person=0"}).AssertFailed()
	if !errors.Is(stale.Err, accounts.ErrLinkConflict) {
		t.Fatal("CLI stale expectation did not conflict")
	}
	c.CommandArgs([]string{"homebase:user-link", accountArg, "--person=0", "--expected-person=" + strconv.FormatInt(person.ID, 10)}).AssertSuccessful()
	c.AssertDatabaseHas("users", db.Values{"id": m.ID, "person_id": nil, "role": "member"})
}

func TestUserLinkStorageFailureIsAtomicAndRedacted(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	person, e := people.Create(c.NewBrowser().ActingAs(&a).Context(), "Fictional available profile")
	if e != nil {
		t.Fatal(e)
	}
	before := userLinkFind(t, c.Context(), m.ID)
	if db.From(c.Context()).Dialect() == db.Postgres {
		_, e = db.Exec(c.Context(), `CREATE FUNCTION synthetic_user_link_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'FICTIONAL_PRIVATE_ACCOUNT_TRIGGER'; END $$`)
		if e != nil {
			t.Fatal("create synthetic mapping failure function")
		}
		_, e = db.Exec(c.Context(), `CREATE TRIGGER synthetic_user_link_failure BEFORE UPDATE OF person_id ON users FOR EACH ROW EXECUTE FUNCTION synthetic_user_link_failure()`)
		if e != nil {
			t.Fatal("create synthetic mapping failure trigger")
		}
	} else {
		_, e = db.Exec(c.Context(), `CREATE TRIGGER synthetic_user_link_failure BEFORE UPDATE OF person_id ON users BEGIN SELECT RAISE(ABORT,'FICTIONAL_PRIVATE_ACCOUNT_TRIGGER'); END`)
		if e != nil {
			t.Fatal("create synthetic mapping failure trigger")
		}
	}
	e = accounts.LinkPersonLocally(c.Context(), m.ID, person.ID, 0)
	if e != accounts.ErrLinkFailed || strings.Contains(e.Error(), "FICTIONAL_PRIVATE") || strings.Contains(e.Error(), "users") {
		t.Fatal("mapping driver failure escaped its redacted boundary")
	}
	if !reflect.DeepEqual(before, userLinkFind(t, c.Context(), m.ID)) {
		t.Fatal("failed local link partially changed account state")
	}
	cancelled, cancel := context.WithCancel(c.Context())
	cancel()
	if e = accounts.LinkPersonLocally(cancelled, m.ID, person.ID, 0); !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled local maintenance ignored cancellation", e)
	}
}
