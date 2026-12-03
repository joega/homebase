package feature_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"app/models"
	"app/sports"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

// Canonical subsystem fake: no network, parsing assumptions or framework mocks.
type sportsServiceProvider struct {
	mu      sync.Mutex
	calls   map[string]int
	fail    map[string]error
	empty   map[string]bool
	entered chan struct{}
	release <-chan struct{}
	once    sync.Once
}

func sportsCanonical(r sports.Request, now time.Time) sports.Data {
	home := sports.Team{ID: "6", Name: "Demo home team", Abbreviation: "HOM"}
	away := sports.Team{ID: "3", Name: "Demo away team", Abbreviation: "AWY"}
	zero := 0
	out := sports.Data{Source: "Fixture provider", Coverage: "Complete fictional fixture", Complete: true}
	game := sports.Game{ID: "100", League: r.League, Home: home, Away: away, StartAt: now, TimeKnown: true, Date: now.Format("2006-01-02"), Status: "live", StatusText: "Live", HomeScore: &zero}
	switch r.Kind {
	case sports.Catalog:
		out.Teams = []sports.Team{home, away}
	case sports.Scores:
		game.Date = r.Date
		out.Games = []sports.Game{game}
	case sports.Schedule:
		game.Home.ID = r.ID
		game.Status = "scheduled"
		game.HomeScore = nil
		game.TimeKnown = false
		game.StartAt = time.Time{}
		out.Games = []sports.Game{game}
		out.Complete = false
	case sports.Detail:
		game.ID = r.ID
		out.Detail = &sports.GameDetail{Game: game}
	case sports.Standings:
		out.Table = &sports.Table{Season: "2026", Columns: []sports.Column{{Key: "w", Label: "W"}}, Groups: []sports.StandingGroup{{Name: "Fixture", Rows: []sports.StandingRow{{Team: home, Rank: 1, Values: []string{"0"}}}}}}
	}
	return out
}
func (p *sportsServiceProvider) Fetch(ctx context.Context, r sports.Request, now time.Time) (sports.Data, error) {
	p.mu.Lock()
	if p.calls == nil {
		p.calls = map[string]int{}
	}
	key := r.Kind + ":" + r.League
	p.calls[key]++
	err := p.fail[key]
	empty := p.empty[key]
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
	if err != nil {
		return sports.Data{}, err
	}
	d := sportsCanonical(r, now)
	if empty {
		d.Games = []sports.Game{}
	}
	return d, ctx.Err()
}
func (p *sportsServiceProvider) count(key string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[key]
}
func (p *sportsServiceProvider) setFailure(key string, e error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail == nil {
		p.fail = map[string]error{}
	}
	p.fail[key] = e
}
func sportsServiceFixture(t *testing.T) (*laraveltest.Client, models.User, models.User, *sports.Service, *sportsServiceProvider) {
	t.Helper()
	c, a, m := preferencesHTTPFixture(t)
	c.TravelTo(time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC))
	p := &sportsServiceProvider{}
	return c, a, m, sports.NewService(p), p
}
func sportsServiceRequest(c *laraveltest.Client, league string) sports.Request {
	return sports.Request{Kind: sports.Scores, League: league, Date: c.Now().Format("2006-01-02"), Timezone: "UTC"}
}
func sportsSavedFeed(t *testing.T, ctx context.Context, r sports.Request) models.SportsFeed {
	t.Helper()
	f, e := model.Query[models.SportsFeed]().WhereEq("key", sports.Key(r)).First(ctx)
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func sportsInputError(t *testing.T, e error) {
	t.Helper()
	var invalid *web.InputError
	if !errors.As(e, &invalid) {
		t.Fatalf("expected validation error, got %T", e)
	}
}
func sportsDenied(t *testing.T, e error) {
	t.Helper()
	var denied *auth.Denial
	if !errors.As(e, &denied) || denied.Status != 403 {
		t.Fatalf("expected permission denial before side effects, got %T", e)
	}
}

func TestSportsServicePermissionsPrecedeProviderAndPersistence(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	for _, actor := range []*models.User{nil, &member} {
		_, e := s.Configure(auth.WithUser(c.Context(), actor), 0, []string{"forged"}, []string{"forged:1"})
		sportsDenied(t, e)
	}
	anonymous := auth.WithUser(c.Context(), (*models.User)(nil))
	if e := s.Demand(anonymous, []sports.Request{{Kind: sports.Catalog, League: "nhl"}}); !errors.Is(e, auth.ErrUnauthenticated) {
		t.Fatalf("guest demand must require authentication, got %T", e)
	}
	_, e := s.Read(anonymous, []sports.Request{{Kind: sports.Catalog, League: "nhl"}})
	if !errors.Is(e, auth.ErrUnauthenticated) {
		t.Fatalf("guest read must require authentication, got %T", e)
	}
	if len(p.calls) != 0 {
		t.Fatal("denied operation called provider")
	}
	c.AssertDatabaseCount("sports_settings", 0)
	c.AssertDatabaseCount("sports_feeds", 0)
	reader := auth.WithUser(c.Context(), &member)
	if e = s.Demand(reader, []sports.Request{{Kind: sports.Catalog, League: "nhl"}}); e != nil {
		t.Fatal(e)
	}
	if p.count("catalog:nhl") != 0 {
		t.Fatal("viewer demand fetched synchronously")
	}
	c.AssertDatabaseCount("sports_feeds", 1)
}

func TestSportsServiceFollowingCASCatalogAdmissionAndNoAutoFollow(t *testing.T) {
	c, admin, member, s, p := sportsServiceFixture(t)
	actor := auth.WithUser(c.Context(), &admin)
	reader := auth.WithUser(c.Context(), &member)
	_, e := s.Configure(actor, 0, []string{"nfl"}, []string{"nhl:6"})
	sportsInputError(t, e)
	c.AssertDatabaseCount("sports_settings", 0)
	catalog := sports.Request{Kind: sports.Catalog, League: "nhl"}
	if e = s.Demand(reader, []sports.Request{catalog}); e != nil {
		t.Fatal(e)
	}
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	saved, e := s.Configure(actor, 0, []string{"nfl", "nfl"}, []string{"nhl:6", "nhl:6"})
	if e != nil {
		t.Fatal(e)
	}
	if saved.Version != 1 || !reflect.DeepEqual(saved.Followed, []string{"nfl"}) || !reflect.DeepEqual(saved.Favorites, []string{"nhl:6"}) {
		t.Fatal("favorite silently followed a league or duplicates persisted")
	}
	if _, e = s.Configure(actor, 0, []string{"nba"}, nil); !errors.Is(e, sports.ErrConflict) {
		t.Fatalf("stale settings retry should conflict: %T", e)
	}
	after, e := sports.CurrentSettings(reader)
	if e != nil || !reflect.DeepEqual(after, saved) {
		t.Fatal("stale settings overwrote committed choice")
	}
	_, e = s.Configure(actor, 1, []string{"unknown"}, nil)
	sportsInputError(t, e)
	_, e = s.Configure(actor, 1, nil, []string{"nhl:999"})
	sportsInputError(t, e)
	if p.count("catalog:nhl") != 1 {
		t.Fatal("settings or passive reads fetched another catalog")
	}
	// Retaining a known favorite survives later provider unavailability; adding
	// another favorite still needs a currently usable server-owned catalog.
	c.Travel(8 * 24 * time.Hour)
	kept, e := s.Configure(actor, 1, nil, []string{"nhl:6"})
	if e != nil || len(kept.Followed) != 0 {
		t.Fatal("existing favorite was silently lost during catalog outage")
	}
	_, e = s.Configure(actor, 2, nil, []string{"nhl:6", "nhl:3"})
	sportsInputError(t, e)
}

func TestSportsServicePassiveSharedReadsPreserveZeroUnknownAndTBD(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	reader := auth.WithUser(c.Context(), &member)
	r := sportsServiceRequest(c, "nhl")
	schedule := sports.Request{Kind: sports.Schedule, League: "nhl", ID: "6", Timezone: "UTC"}
	before, e := s.Read(reader, []sports.Request{r, schedule})
	if e != nil || before[0].State != "pending" || len(p.calls) != 0 {
		t.Fatal("passive read created provider work")
	}
	c.AssertDatabaseCount("sports_feeds", 0)
	if e = s.Demand(reader, []sports.Request{r, schedule}); e != nil {
		t.Fatal(e)
	}
	if len(p.calls) != 0 {
		t.Fatal("demand must only persist interest")
	}
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	for range 3 {
		got, e := s.Read(reader, []sports.Request{r, schedule})
		if e != nil || got[0].State != "fresh" || got[1].State != "fresh" {
			t.Fatal("shared reads did not see saved snapshots")
		}
		g := got[0].Data.Games[0]
		if g.HomeScore == nil || *g.HomeScore != 0 || g.AwayScore != nil {
			t.Fatal("zero/unknown source scores changed")
		}
		if got[1].Data.Complete || got[1].Data.Games[0].TimeKnown || !got[1].Data.Games[0].StartAt.IsZero() {
			t.Fatal("partial/TBD schedule was invented")
		}
	}
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	if p.count("scores:nhl") != 1 || p.count("schedule:nhl") != 1 {
		t.Fatal("read or repeat worker bypassed shared due windows")
	}
}

func TestSportsServiceIndependentFailureBackoffAndHardExpiry(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	reader := auth.WithUser(c.Context(), &member)
	nhl, nba := sportsServiceRequest(c, "nhl"), sportsServiceRequest(c, "nba")
	if e := s.Demand(reader, []sports.Request{nhl, nba}); e != nil {
		t.Fatal(e)
	}
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	before := sportsSavedFeed(t, c.Context(), nhl)
	c.Travel(2 * time.Minute)
	p.setFailure("scores:nhl", &sports.ProviderError{Kind: "provider_unavailable", RetryAfter: 5 * time.Minute})
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	after := sportsSavedFeed(t, c.Context(), nhl)
	got, e := s.Read(reader, []sports.Request{nhl, nba})
	if e != nil || got[0].State != "stale" || got[1].State != "fresh" {
		t.Fatal("one league failure poisoned another league")
	}
	if after.Payload != before.Payload || after.FetchedAt == nil || !after.FetchedAt.Equal(*before.FetchedAt) || !after.ExpiresAt.Equal(*before.ExpiresAt) || after.FailureCount != 1 || after.LastError != "provider_unavailable" || !after.NextAttemptAt.Equal(c.Now().Add(5*time.Minute)) {
		t.Fatal("failed refresh advanced last-good age or lost retry window")
	}
	c.Travel(time.Minute)
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	if p.count("scores:nhl") != 2 {
		t.Fatal("worker bypassed persisted provider backoff")
	}
	c.Travel(8 * time.Minute)
	expired, e := s.Read(reader, []sports.Request{nhl})
	if e != nil || expired[0].State != "expired" || len(expired[0].Data.Games) != 0 {
		t.Fatal("expired live score escaped into view")
	}
}

func TestSportsServiceFailedEmptyStaysDatedAndPartialNeverBecomesComplete(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	p.empty = map[string]bool{"scores:nhl": true}
	reader := auth.WithUser(c.Context(), &member)
	r := sportsServiceRequest(c, "nhl")
	if e := s.Demand(reader, []sports.Request{r}); e != nil {
		t.Fatal(e)
	}
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	before := sportsSavedFeed(t, c.Context(), r)
	fresh, e := s.Read(reader, []sports.Request{r})
	if e != nil || fresh[0].State != "fresh" || !fresh[0].Data.Complete || len(fresh[0].Data.Games) != 0 {
		t.Fatal("valid complete empty slate lost its state")
	}
	c.Travel(61 * time.Minute)
	p.setFailure("scores:nhl", errors.New("internal provider diagnostic must not reach UI"))
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	stale, e := s.Read(reader, []sports.Request{r})
	after := sportsSavedFeed(t, c.Context(), r)
	if e != nil || stale[0].State != "stale" || stale[0].Error != "provider_unavailable" || !after.FetchedAt.Equal(*before.FetchedAt) {
		t.Fatal("failed empty slate became fresh all-clear or leaked error")
	}
	c.Travel(6 * time.Hour)
	expired, e := s.Read(reader, []sports.Request{r})
	if e != nil || expired[0].State != "expired" || expired[0].Data.Complete {
		t.Fatal("expired empty slate retained absence proof")
	}
}

func TestSportsServiceCancellationReleasesLeaseWithoutPublishing(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	reader := auth.WithUser(c.Context(), &member)
	r := sportsServiceRequest(c, "nhl")
	if e := s.Demand(reader, []sports.Request{r}); e != nil {
		t.Fatal(e)
	}
	p.entered = make(chan struct{})
	p.release = make(chan struct{})
	work, cancel := context.WithCancel(c.Context())
	done := make(chan error, 1)
	go func() { done <- s.Refresh(work) }()
	select {
	case <-p.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	cancel()
	select {
	case e := <-done:
		if !errors.Is(e, context.Canceled) {
			t.Fatalf("cancellation lost: %T", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled refresh did not stop")
	}
	f := sportsSavedFeed(t, c.Context(), r)
	if f.FetchedAt != nil || f.Payload != "" || f.LeaseToken != "" || f.LeaseUntil != nil || f.LastError != "cancelled" || f.FailureCount != 1 {
		t.Fatal("cancelled work published partial facts or leaked lease")
	}
}

func TestSportsServiceDemandsBoundDatesCountsAndPruneExpiredInterest(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	reader := auth.WithUser(c.Context(), &member)
	for _, r := range []sports.Request{{Kind: sports.Scores, League: "nhl", Date: c.Now().AddDate(0, 0, 31).Format("2006-01-02"), Timezone: "UTC"}, {Kind: sports.Scores, League: "nhl", Date: c.Now().Format("2006-01-02"), Timezone: "Asia/Tokyo"}, {Kind: sports.Detail, League: "nhl", ID: "../forged"}} {
		sportsInputError(t, s.Demand(reader, []sports.Request{r}))
	}
	c.AssertDatabaseCount("sports_feeds", 0)
	tooMany := make([]sports.Request, 25)
	sportsInputError(t, s.Demand(reader, tooMany))
	for batch := range 8 {
		requests := []sports.Request{}
		for i := range 16 {
			requests = append(requests, sports.Request{Kind: sports.Detail, League: "nhl", ID: fmt.Sprint(batch*16 + i + 1)})
		}
		if e := s.Demand(reader, requests); e != nil {
			t.Fatal(e)
		}
	}
	c.AssertDatabaseCount("sports_feeds", 128)
	sportsInputError(t, s.Demand(reader, []sports.Request{{Kind: sports.Detail, League: "nhl", ID: "129"}}))
	c.AssertDatabaseCount("sports_feeds", 128)
	if len(p.calls) != 0 {
		t.Fatal("request limits test unexpectedly called provider")
	}
	c.Travel(9 * 24 * time.Hour)
	if e := s.Demand(reader, []sports.Request{{Kind: sports.Detail, League: "nhl", ID: "129"}}); e != nil {
		t.Fatal(e)
	}
	c.AssertDatabaseCount("sports_feeds", 1)
}

func TestSportsServiceMidnightExpiryAndObsoleteTimezone(t *testing.T) {
	c, _, member, s, p := sportsServiceFixture(t)
	c.TravelTo(time.Date(2026, 12, 2, 23, 59, 0, 0, time.UTC))
	reader := auth.WithUser(c.Context(), &member)
	r := sportsServiceRequest(c, "nhl")
	p.empty = map[string]bool{"scores:nhl": true}
	if e := s.Demand(reader, []sports.Request{r}); e != nil {
		t.Fatal(e)
	}
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	f := sportsSavedFeed(t, c.Context(), r)
	midnight := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	if f.ExpiresAt == nil || !f.ExpiresAt.Equal(midnight) {
		t.Fatal("today absence proof outlives household date")
	}
	c.Travel(2 * time.Minute)
	got, e := s.Read(reader, []sports.Request{r})
	if e != nil || got[0].State != "expired" {
		t.Fatal("prior household day remained current")
	}
	next := sportsServiceRequest(c, "nba")
	if e = s.Demand(reader, []sports.Request{next}); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Table("households").WhereEq("id", int64(1)).Update(c.Context(), db.Values{"timezone": "Asia/Tokyo"}); e != nil {
		t.Fatal(e)
	}
	if e = s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	obsolete := sportsSavedFeed(t, c.Context(), next)
	if obsolete.LastError != "obsolete" || obsolete.FetchedAt != nil || obsolete.DesiredUntil.After(date.Now(c.Context())) || p.count("scores:nba") != 0 {
		t.Fatal("obsolete household date fetched/published under new timezone")
	}
}
