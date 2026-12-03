//go:build integration

package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"app/accounts"
	"app/bootstrap"
	"app/households"
	"app/models"
	"app/sports"
	"app/weather"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type integrationSportsProvider struct {
	mu      sync.Mutex
	calls   int
	score   int
	entered chan struct{}
	release <-chan struct{}
	once    sync.Once
}

func (p *integrationSportsProvider) Fetch(ctx context.Context, r sports.Request, now time.Time) (sports.Data, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	if p.entered != nil {
		p.once.Do(func() { close(p.entered) })
	}
	if p.release != nil {
		select {
		case <-p.release:
		case <-ctx.Done():
			return sports.Data{}, ctx.Err()
		}
	}
	home, away := sports.Team{ID: "6", Name: "Fixture home", Abbreviation: "HOM"}, sports.Team{ID: "3", Name: "Fixture away", Abbreviation: "AWY"}
	out := sports.Data{Source: "Integration fixture", Coverage: "Complete fictional household day", Complete: true}
	if r.Kind == sports.Catalog {
		out.Teams = []sports.Team{home, away}
		return out, ctx.Err()
	}
	score := p.score
	out.Games = []sports.Game{{ID: "100", League: r.League, Home: home, Away: away, StartAt: now, TimeKnown: true, Date: r.Date, Status: "live", StatusText: "Live", HomeScore: &score}}
	return out, ctx.Err()
}
func (p *integrationSportsProvider) count() int { p.mu.Lock(); defer p.mu.Unlock(); return p.calls }
func sportsApplications(t *testing.T, ctx context.Context) (*laravel.App, *laravel.App, context.Context, context.Context) {
	t.Helper()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	one, _ := application(t, vars)
	call(t, ctx, one, "migrate", "--force")
	two, _ := application(t, vars)
	admin, e := accounts.CreateAdministrator(one.Context(ctx), "Sports administrator", "sports-admin@example.invalid", householdPassword(t))
	checked(t, "create sports test administrator", e)
	firstActor, secondActor := auth.WithUser(one.Context(ctx), &admin), auth.WithUser(two.Context(ctx), &admin)
	_, e = households.Setup(firstActor, households.SetupInput{Name: "Sports scratch home", Timezone: "UTC"})
	checked(t, "configure sports scratch household", e)
	return one, two, firstActor, secondActor
}
func sportsIntegrationRequest() sports.Request {
	return sports.Request{Kind: sports.Scores, League: "nhl", Date: time.Now().UTC().Format("2006-01-02"), Timezone: "UTC"}
}
func integrationSportsFeed(t *testing.T, ctx context.Context, r sports.Request) models.SportsFeed {
	t.Helper()
	v, e := model.Query[models.SportsFeed]().WhereEq("key", sports.Key(r)).First(ctx)
	checked(t, "read persisted sports feed", e)
	return v
}
func waitSportsEntered(t *testing.T, ctx context.Context, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("sports provider did not enter before deadline")
	}
}
func waitSportsResult(t *testing.T, ctx context.Context, done <-chan error) error {
	t.Helper()
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		t.Fatal("sports worker did not finish before deadline")
		return ctx.Err()
	}
}

func TestSportsPostgresSettingsCompareAndSwapAcrossIndependentPools(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, a, b := sportsApplications(t, ctx)
	one, two := sports.NewService(&integrationSportsProvider{}), sports.NewService(&integrationSportsProvider{})
	choices := [][]string{{"nhl"}, {"nba"}}
	winner := conflictingEdits(t, ctx, sports.ErrConflict, func() error { _, e := one.Configure(a, 0, choices[0], nil); return e }, func() error { _, e := two.Configure(b, 0, choices[1], nil); return e })
	saved, e := sports.CurrentSettings(second.Context(ctx))
	checked(t, "read initial sports CAS winner", e)
	if saved.Version != 1 || !reflect.DeepEqual(saved.Followed, choices[winner]) {
		t.Fatal("initial following selection lost its atomic winner")
	}
	householdCount(t, first.Context(ctx), "sports_settings", 1)
	winner = conflictingEdits(t, ctx, sports.ErrConflict, func() error { _, e := one.Configure(a, 1, choices[0], nil); return e }, func() error { _, e := two.Configure(b, 1, choices[1], nil); return e })
	updated, e := sports.CurrentSettings(first.Context(ctx))
	checked(t, "read updated sports CAS winner", e)
	if updated.Version != 2 || !reflect.DeepEqual(updated.Followed, choices[winner]) {
		t.Fatal("sports settings version advanced incorrectly or combined competing drafts")
	}
	if _, e = one.Configure(a, 1, []string{"nfl"}, nil); !errors.Is(e, sports.ErrConflict) {
		t.Fatalf("stale retry must conflict, got %T", e)
	}
	after, e := sports.CurrentSettings(second.Context(ctx))
	checked(t, "read sports settings after stale retry", e)
	if !reflect.DeepEqual(after, updated) {
		t.Fatal("stale retry changed sports settings")
	}
	home, e := model.Find[models.Household](first.Context(ctx), int64(1))
	checked(t, "read household after following changes", e)
	if home.Version != 1 || home.Timezone != "UTC" {
		t.Fatal("sports settings changed household date identity")
	}
}

func TestSportsPostgresDemandAndWorkersCoalesceAcrossIndependentPools(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, a, b := sportsApplications(t, ctx)
	release := make(chan struct{})
	p := &integrationSportsProvider{entered: make(chan struct{}), release: release}
	one, two := sports.NewService(p), sports.NewService(p)
	r := sportsIntegrationRequest()
	done := make(chan error, 2)
	start := make(chan struct{})
	for _, pair := range []struct {
		s *sports.Service
		c context.Context
	}{{one, a}, {two, b}} {
		go func() { <-start; done <- pair.s.Demand(pair.c, []sports.Request{r}) }()
	}
	close(start)
	checked(t, "first simultaneous demand", waitSportsResult(t, ctx, done))
	checked(t, "second simultaneous demand", waitSportsResult(t, ctx, done))
	householdCount(t, first.Context(ctx), "sports_feeds", 1)
	if p.count() != 0 {
		t.Fatal("demand called provider")
	}
	go func() { done <- one.Refresh(first.Context(ctx)) }()
	waitSportsEntered(t, ctx, p.entered)
	checked(t, "second worker while shared lease held", two.Refresh(second.Context(ctx)))
	if p.count() != 1 {
		t.Fatal("independent workers fetched one feed twice")
	}
	close(release)
	checked(t, "finish shared sports worker", waitSportsResult(t, ctx, done))
	reading, e := two.Read(b, []sports.Request{r})
	checked(t, "read snapshot across independent pool", e)
	if reading[0].State != "fresh" || len(reading[0].Data.Games) != 1 || reading[0].Data.Games[0].HomeScore == nil || *reading[0].Data.Games[0].HomeScore != 0 || reading[0].Data.Games[0].AwayScore != nil {
		t.Fatal("persisted sports snapshot lost zero/null source values")
	}
	checked(t, "repeat due-aware worker", two.Refresh(second.Context(ctx)))
	if p.count() != 1 {
		t.Fatal("another application ignored persisted due time")
	}
	f := integrationSportsFeed(t, second.Context(ctx), r)
	if f.LeaseToken != "" || f.LeaseUntil != nil {
		t.Fatal("successful shared worker left lease")
	}
}

func TestSportsPostgresExpiredOwnerCannotPublishOrClearNewLease(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first, second, a, b := sportsApplications(t, ctx)
	oldRelease, newRelease := make(chan struct{}), make(chan struct{})
	oldProvider := &integrationSportsProvider{score: 1, entered: make(chan struct{}), release: oldRelease}
	newProvider := &integrationSportsProvider{score: 9, entered: make(chan struct{}), release: newRelease}
	one, two := sports.NewService(oldProvider), sports.NewService(newProvider)
	r := sportsIntegrationRequest()
	checked(t, "demand sports lease replacement fixture", one.Demand(a, []sports.Request{r}))
	oldDone, newDone := make(chan error, 1), make(chan error, 1)
	go func() { oldDone <- one.Refresh(first.Context(ctx)) }()
	waitSportsEntered(t, ctx, oldProvider.entered)
	// Advance only the persisted lease deadline to represent a crashed/slow
	// owner's elapsed claim. No wall-clock sleep or implementation hook is used.
	_, e := db.Table("sports_feeds").WhereEq("key", sports.Key(r)).Update(second.Context(ctx), db.Values{"lease_until": time.Now().UTC().Add(-time.Second)})
	checked(t, "expire original durable lease", e)
	go func() { newDone <- two.Refresh(second.Context(ctx)) }()
	waitSportsEntered(t, ctx, newProvider.entered)
	replacement := integrationSportsFeed(t, second.Context(ctx), r)
	close(oldRelease)
	checked(t, "finish superseded owner", waitSportsResult(t, ctx, oldDone))
	stillHeld := integrationSportsFeed(t, first.Context(ctx), r)
	if stillHeld.LeaseToken != replacement.LeaseToken || stillHeld.LeaseUntil == nil || stillHeld.FetchedAt != nil || stillHeld.Payload != "" {
		t.Fatal("late old owner published data or cleared replacement owner's lease")
	}
	close(newRelease)
	checked(t, "finish replacement owner", waitSportsResult(t, ctx, newDone))
	reading, e := two.Read(b, []sports.Request{r})
	checked(t, "read replacement snapshot", e)
	if reading[0].State != "fresh" || reading[0].Data.Games[0].HomeScore == nil || *reading[0].Data.Games[0].HomeScore != 9 {
		t.Fatal("late owner won over replacement snapshot")
	}
}

func TestSportsPostgresCancellationAndTimezoneRaceDoNotPublish(t *testing.T) {
	for _, changeZone := range []bool{false, true} {
		name := "cancel"
		if changeZone {
			name = "timezone change"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			first, second, a, _ := sportsApplications(t, ctx)
			release := make(chan struct{})
			p := &integrationSportsProvider{entered: make(chan struct{}), release: release}
			s := sports.NewService(p)
			r := sportsIntegrationRequest()
			checked(t, "demand race fixture", s.Demand(a, []sports.Request{r}))
			work, stop := context.WithCancel(first.Context(ctx))
			defer stop()
			done := make(chan error, 1)
			go func() { done <- s.Refresh(work) }()
			waitSportsEntered(t, ctx, p.entered)
			if changeZone {
				_, e := db.Table("households").WhereEq("id", int64(1)).Update(second.Context(ctx), db.Values{"timezone": "Asia/Tokyo"})
				checked(t, "change household zone during provider work", e)
				close(release)
				checked(t, "finish obsolete-zone request", waitSportsResult(t, ctx, done))
			} else {
				stop()
				if e := waitSportsResult(t, ctx, done); !errors.Is(e, context.Canceled) {
					t.Fatalf("cancelled sports refresh lost cancellation: %T", e)
				}
			}
			f := integrationSportsFeed(t, second.Context(ctx), r)
			if f.FetchedAt != nil || f.Payload != "" || f.LeaseToken != "" || f.LeaseUntil != nil {
				t.Fatal("cancelled/obsolete work published partial facts or leaked a lease")
			}
			want := "cancelled"
			if changeZone {
				want = "obsolete"
			}
			if f.LastError != want {
				t.Fatalf("wanted %s status, got %s", want, f.LastError)
			}
		})
	}
}

func TestSportsPostgresForwardMigrationPreservesM2IdentityAndWeather(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	vars := householdEnvironment(t, scratchDatabase(t, ctx))
	options := bootstrap.Options()
	prior := []db.Migration{}
	for _, m := range options.Migrations {
		if m.Name < "2026_12_02_000004_create_sports" {
			prior = append(prior, m)
		}
	}
	options.Migrations = prior
	options.Env = config.NewEnv(vars)
	options.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	old, e := laravel.New(options)
	checked(t, "build M2 migration fixture", e)
	t.Cleanup(func() {
		if old != nil {
			checked(t, "close M2 fixture", old.Close())
		}
	})
	call(t, ctx, old, "migrate", "--force")
	admin, e := accounts.CreateAdministrator(old.Context(ctx), "Retained sports admin", "sports-migration@example.invalid", householdPassword(t))
	checked(t, "create retained M2 account", e)
	actor := auth.WithUser(old.Context(ctx), &admin)
	_, e = households.Setup(actor, households.SetupInput{Name: "Retained M2 home", Timezone: "America/New_York"})
	checked(t, "create retained M2 household", e)
	beforePerson := migrationProfile(t, actor, admin)
	w := weather.NewService(&integrationWeatherProvider{}, &integrationWeatherProvider{}, &integrationWeatherProvider{})
	_, e = w.Configure(actor, 4930956, 0)
	checked(t, "configure retained M2 weather", e)
	checked(t, "save retained M2 weather snapshots", w.Refresh(old.Context(ctx)))
	beforeUser, e := model.Find[models.User](old.Context(ctx), admin.ID)
	checked(t, "read retained M2 account", e)
	beforeFeed := integrationWeatherFeed(t, old.Context(ctx), weather.ForecastFeed)
	closed := old
	old = nil
	checked(t, "close M2 before forward migration", closed.Close())
	upgraded, _ := application(t, vars)
	call(t, ctx, upgraded, "migrate", "--force")
	user, e := model.Find[models.User](upgraded.Context(ctx), admin.ID)
	checked(t, "read account after sports migration", e)
	afterFeed := integrationWeatherFeed(t, upgraded.Context(ctx), weather.ForecastFeed)
	afterPerson := migrationPerson(t, upgraded.Context(ctx), beforePerson.ID)
	if !reflect.DeepEqual(beforePerson, afterPerson) || !reflect.DeepEqual(user, beforeUser) || !reflect.DeepEqual(beforeFeed, afterFeed) {
		t.Fatal("sports migration changed existing authority, identity or weather snapshot")
	}
	loc, e := weather.CurrentLocation(upgraded.Context(ctx))
	checked(t, "read retained weather location", e)
	if loc == nil || loc.GeoID != 4930956 || loc.Version != 1 {
		t.Fatal("sports migration changed weather configuration")
	}
	householdCount(t, upgraded.Context(ctx), "sports_settings", 0)
	householdCount(t, upgraded.Context(ctx), "sports_feeds", 0)
	s := sports.NewService(&integrationSportsProvider{})
	configured, e := s.Configure(auth.WithUser(upgraded.Context(ctx), &user), 0, []string{"nhl"}, nil)
	checked(t, "save first following after sports migration", e)
	if configured.Version != 1 {
		t.Fatal("new sports following has wrong initial version")
	}
	saved, e := sports.CurrentSettings(upgraded.Context(ctx))
	checked(t, "read first following after sports migration", e)
	if !reflect.DeepEqual(saved, configured) {
		t.Fatal("first sports following did not persist after migration")
	}
}
