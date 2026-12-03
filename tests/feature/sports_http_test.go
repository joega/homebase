package feature_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/households"
	"app/jobs"
	"app/models"
	"app/services"
	"app/sports"
	"app/tests"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queuetest"
	"go.laravel.com/webtest"
)

func sportsHTTPFixture(t *testing.T) (*laraveltest.Client, models.User, models.User, *sports.Service, *sportsServiceProvider) {
	t.Helper()
	c, a, m, s, p := sportsServiceFixture(t)
	services.From(c.Context()).Sports = s
	return c, a, m, s, p
}

func TestSportsHTTPTeamListDemandReturnsOnlyStatusForDirtyHTMXForm(t *testing.T) {
	c, admin, _, _, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	c.NewBrowser().ActingAs(&admin).WithHeader("HX-Request", "true").Post("/settings/sports/teams", url.Values{"league": {"nhl"}}).AssertOK().AssertHeader("Cache-Control", "no-store").AssertSee("Your draft is unchanged").AssertDontSeeHTML("<form").AssertDontSeeHTML("<html")
	queued.AssertPushedTimes[jobs.RefreshSports](1)
	if p.count("catalog:nhl") != 0 {
		t.Fatal("HTTP status response called provider")
	}
}
func sportsHTTPRedirect(t *testing.T, r *webtest.Response) {
	t.Helper()
	if r.Status != 302 && r.Status != 303 {
		t.Fatalf("sports action expected redirect, got %d", r.Status)
	}
}
func sportsHTTPDenied(t *testing.T, r *webtest.Response) {
	t.Helper()
	if r.Status == 403 {
		return
	}
	if r.Status == 302 || r.Status == 303 {
		u, e := url.Parse(r.Header.Get("Location"))
		if e == nil && u.Path == "/login" {
			return
		}
	}
	t.Fatalf("sports administrative request was not denied: %d", r.Status)
}
func sportsHTTPPrime(t *testing.T, c *laraveltest.Client, actor models.User, s *sports.Service, requests []sports.Request) {
	t.Helper()
	if e := s.Demand(auth.WithUser(c.Context(), &actor), requests); e != nil {
		t.Fatal(e)
	}
	for range 4 {
		if e := s.Refresh(c.Context()); e != nil {
			t.Fatal(e)
		}
	}
}
func sportsHTTPBodyWithoutSources(body string) string {
	if i := strings.Index(body, `<footer class="sports-sources"`); i >= 0 {
		return body[:i]
	}
	return body
}

func TestSportsHTTPPermissionsSeparateSharedSettingsFromViewerDemands(t *testing.T) {
	c, admin, member, _, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	for _, path := range []string{"/sports", "/preview/sports", "/settings/sports"} {
		c.NewBrowser().WithoutRedirects().Get(path).AssertRedirect("/login")
	}
	c.NewBrowser().WithoutRedirects().Post("/sports/load", url.Values{"league": {"nhl"}}).AssertRedirect("/login")
	reader := c.NewBrowser().ActingAs(&member)
	reader.Get("/sports").AssertOK().AssertHeader("Cache-Control", "no-store").AssertDontSeeHTML(`href="/settings/sports"`).AssertDontSee("Demo sports")
	sportsHTTPDenied(t, reader.WithoutRedirects().Get("/settings/sports"))
	for _, path := range []string{"/settings/sports", "/settings/sports/teams"} {
		sportsHTTPDenied(t, reader.WithoutRedirects().Post(path, url.Values{"version": {"0"}, "followed[]": {"nhl"}, "league": {"nhl"}, "role": {"admin"}, "user_id": {"1"}}))
	}
	manager := c.NewBrowser().ActingAs(&admin)
	device, pending := requestedBrowser(t, c, "Sports HTTP display")
	device.WithoutRedirects().Get("/sports").AssertRedirect("/device")
	approveBrowser(t, manager, pending, false)
	device.Get("/sports").AssertOK().AssertDontSeeHTML(`href="/settings/sports"`)
	sportsHTTPDenied(t, device.WithoutRedirects().Get("/settings/sports"))
	sportsHTTPDenied(t, device.WithoutRedirects().Post("/settings/sports", url.Values{"version": {"0"}, "followed[]": {"nhl"}}))
	sportsHTTPRedirect(t, device.WithoutRedirects().Post("/sports/load", url.Values{"league": {"nhl"}, "tab": {"scores"}, "date": {"2026-12-02"}}))
	queued.AssertPushedTimes[jobs.RefreshSports](1)
	if len(p.calls) != 0 {
		t.Fatal("viewer GET/demand/settings denial called provider")
	}
	c.AssertDatabaseCount("sports_feeds", 1)
	c.AssertDatabaseCount("sports_settings", 0)
	c.AssertDatabaseHas("users", db.Values{"id": member.ID, "role": "member", "person_id": nil})
	manager.WithoutRedirects().Post(devicePath(pending)+"/revoke", url.Values{"version": {"2"}}).AssertRedirect(devicePath(pending))
	device.WithoutRedirects().Get("/sports").AssertRedirect("/device")
	device.WithoutRedirects().Post("/sports/load", url.Values{"league": {"nhl"}}).AssertRedirect("/device")
}

func TestSportsHTTPGETsNeverCreateProviderWork(t *testing.T) {
	c, admin, member, _, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	manager := c.NewBrowser().ActingAs(&admin)
	reader := c.NewBrowser().ActingAs(&member)
	manager.Get("/settings/sports").AssertOK().AssertSee("Sports at home").AssertSee("Followed leagues").AssertSee("Favorite teams")
	for _, path := range []string{"/sports", "/sports?league=nhl", "/sports?league=nba&filter=live", "/sports?league=nhl&tab=standings", "/sports?league=nhl&tab=schedule", "/sports?league=nhl&tab=schedule&team=6", "/sports?league=nhl&tab=detail&event=100&from=following"} {
		reader.Get(path).AssertOK().AssertHeader("Cache-Control", "no-store")
	}
	if len(p.calls) != 0 {
		t.Fatal("a passive sports view called provider")
	}
	c.AssertDatabaseCount("sports_feeds", 0)
	c.AssertDatabaseCount("sports_settings", 0)
	queued.AssertNothingPushed()
}

func TestSportsHTTPFollowingAndFavoritesFilterSavedUnionByCanonicalLeagueIdentity(t *testing.T) {
	c, admin, member, s, p := sportsHTTPFixture(t)
	sportsHTTPPrime(t, c, admin, s, []sports.Request{{Kind: sports.Catalog, League: "nhl"}, sportsServiceRequest(c, "nhl"), sportsServiceRequest(c, "nba")})
	if _, e := s.Configure(auth.WithUser(c.Context(), &admin), 0, []string{"nhl", "nba"}, []string{"nhl:6"}); e != nil {
		t.Fatal(e)
	}
	reader := c.NewBrowser().ActingAs(&member)
	all := reader.Get("/sports").AssertOK().AssertSee("Following")
	if strings.Count(all.Body, `class="sports-game"`) != 2 {
		t.Fatal("same numeric event ID in two leagues was incorrectly deduplicated")
	}
	favorites := reader.Get("/sports?filter=favorites").AssertOK()
	if strings.Count(favorites.Body, `class="sports-game"`) != 1 {
		t.Fatal("favorites filter did not use canonical league/team identity")
	}
	live := reader.Get("/sports?filter=live").AssertOK()
	if strings.Count(live.Body, `class="sports-game"`) != 2 {
		t.Fatal("live filter lost saved in-play games")
	}
	if p.count("scores:nhl") != 1 || p.count("scores:nba") != 1 || p.count("catalog:nhl") != 1 {
		t.Fatal("following/filter navigation fetched providers")
	}
	c.AssertDatabaseCount("sports_feeds", 3)
}

func TestSportsHTTPCatalogFollowingFavoritesValidationAndRetainedConflicts(t *testing.T) {
	c, admin, _, s, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	manager := c.NewBrowser().ActingAs(&admin)
	sportsHTTPRedirect(t, manager.WithoutRedirects().Post("/settings/sports/teams", url.Values{"league": {"nhl"}}))
	queued.AssertPushedTimes[jobs.RefreshSports](1)
	if p.count("catalog:nhl") != 0 {
		t.Fatal("catalog demand fetched during HTTP exchange")
	}
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	manager.Get("/settings/sports?league=nhl").AssertOK().AssertSee("Demo home team").AssertSeeHTML(`value="nhl:6"`).AssertSeeHTML(`name="favorites[]"`)
	invalid := manager.Post("/settings/sports", url.Values{"version": {"0"}, "league": {"nhl"}, "followed[]": {"nba"}, "favorites[]": {"nhl:999"}}).AssertUnprocessable().AssertSeeHTML(`value="nba" checked`).AssertSeeHTML(`value="nhl:999" checked`)
	if strings.Contains(invalid.Body, `<h1>Server Error`) {
		t.Fatal("settings validation became a server error")
	}
	c.AssertDatabaseCount("sports_settings", 0)
	sportsHTTPRedirect(t, manager.WithoutRedirects().Post("/settings/sports", url.Values{"version": {"0"}, "league": {"nhl"}, "followed[]": {"nhl"}, "favorites[]": {"nhl:6"}}))
	queued.AssertPushedTimes[jobs.RefreshSports](2)
	conflict := manager.Post("/settings/sports", url.Values{"version": {"0"}, "league": {"nhl"}, "followed[]": {"nba"}, "favorites[]": {"nhl:6"}}).AssertStatus(409).AssertSee("Your changes haven’t been saved.").AssertSee("Load the saved sports following").AssertSeeHTML(`value="nba" checked`).AssertSeeHTML(`value="nhl:6" checked`)
	if !strings.Contains(conflict.Body, `type="submit" disabled>Save sports following`) {
		t.Fatal("conflicted settings offered automatic stale save replay")
	}
	queued.AssertPushedTimes[jobs.RefreshSports](2)
	sportsHTTPRedirect(t, manager.WithoutRedirects().Post("/settings/sports", url.Values{"version": {"1"}, "league": {"nhl"}, "followed[]": {"nba"}, "favorites[]": {"nhl:6"}, "role": {"member"}, "household_id": {"999"}}))
	saved, e := sports.CurrentSettings(c.Context())
	if e != nil || saved.Version != 2 || len(saved.Followed) != 1 || saved.Followed[0] != "nba" || len(saved.Favorites) != 1 || saved.Favorites[0] != "nhl:6" {
		t.Fatal("settings save lost favorite or silently followed its league")
	}
	if p.count("catalog:nhl") != 1 || len(p.calls) != 1 {
		t.Fatal("settings/validation/conflict fetched providers")
	}
	c.AssertDatabaseHas("households", db.Values{"id": 1, "name": "Maple House", "timezone": "UTC", "version": 1})
	c.AssertDatabaseHas("users", db.Values{"id": admin.ID, "role": "admin"})
}

func TestSportsHTTPMutationsRequireCSRFAndQueueExplicitWork(t *testing.T) {
	c, admin, member, _, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	manager := c.NewBrowser().ActingAs(&admin).WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/settings/sports", "/settings/sports/teams"} {
		manager.Post(path, url.Values{"version": {"0"}, "league": {"nhl"}, "followed[]": {"nhl"}}).AssertStatus(419)
	}
	reader := c.NewBrowser().ActingAs(&member).WithHeader("Sec-Fetch-Site", "")
	for _, path := range []string{"/sports/load", "/preview/sports/load"} {
		reader.Post(path, url.Values{"league": {"nhl"}, "date": {"2026-12-02"}}).AssertStatus(419)
	}
	queued.AssertNothingPushed()
	c.AssertDatabaseCount("sports_feeds", 0)
	token := csrf(t, reader, "/sports?league=nhl")
	sportsHTTPRedirect(t, reader.WithoutRedirects().Post("/sports/load", url.Values{"_token": {token}, "league": {"nhl"}, "tab": {"scores"}, "filter": {"live"}, "date": {"2026-12-02"}}))
	queued.AssertPushedTimes[jobs.RefreshSports](1)
	if p.count("scores:nhl") != 0 {
		t.Fatal("explicit demand fetched outside worker")
	}
	c.AssertDatabaseCount("sports_feeds", 1)
}

func TestSportsHTTPEightLeaguesStandingsDetailsAndTBDRenderSavedData(t *testing.T) {
	c, admin, member, s, p := sportsHTTPFixture(t)
	requests := []sports.Request{}
	for _, l := range sports.Leagues {
		requests = append(requests, sportsServiceRequest(c, l.ID), sports.Request{Kind: sports.Catalog, League: l.ID})
		if l.Standings {
			requests = append(requests, sports.Request{Kind: sports.Standings, League: l.ID})
		}
	}
	sportsHTTPPrime(t, c, admin, s, requests)
	sportsHTTPPrime(t, c, admin, s, []sports.Request{{Kind: sports.Detail, League: "nhl", ID: "100"}, {Kind: sports.Schedule, League: "nhl", ID: "6", Timezone: "UTC"}})
	reader := c.NewBrowser().ActingAs(&member)
	counts := map[string]int{}
	for k, v := range p.calls {
		counts[k] = v
	}
	for _, l := range sports.Leagues {
		path := "/sports?league=" + url.QueryEscape(l.ID)
		response := reader.Get(path).AssertOK().AssertSee("Demo home team").AssertSee("0 – —").AssertSeeHTML(`href="/sports" aria-current="page"`).AssertDontSee("Demo sports")
		if regexp.MustCompile(`(?:src|poster)=["']https?://`).MatchString(response.Body) {
			t.Fatal("sports rendered remote team assets")
		}
		if strings.Contains(response.Body, `http-equiv="refresh"`) || strings.Contains(response.Body, `hx-trigger="every`) {
			t.Fatal("sports page starts browser polling/whole-page refresh")
		}
		standings := reader.Get(path + "&tab=standings").AssertOK()
		if l.Standings {
			standings.AssertSeeHTML(`class="sports-standings"`).AssertSee("Demo home team").AssertSee("Season 2026")
		} else {
			standings.AssertSee("Standings are not supported").AssertDontSeeHTML(`class="sports-standings"`)
		}
		reader.Get(path + "&tab=schedule").AssertOK().AssertSeeHTML(`id="sports-team"`).AssertSee("Demo home team")
	}
	detail := reader.Get("/sports?league=nhl&tab=detail&event=100&filter=live&date=2026-12-02&from=following").AssertOK().AssertSee("Game details").AssertSee("Demo home team").AssertSee("0 – —").AssertSee("Back to scores")
	if !strings.Contains(detail.Body, `filter=live`) || !strings.Contains(detail.Body, `date=2026-12-02`) {
		t.Fatal("detail back link lost date/filter context")
	}
	reader.Get("/sports?league=nhl&tab=schedule&team=6").AssertOK().AssertSee("Time TBD").AssertSee("Unpublished fixtures may be missing").AssertDontSee("0 – 0")
	for k, v := range counts {
		if p.count(k) != v {
			t.Fatal("league navigation/standings/details/schedules fetched provider")
		}
	}
}

func TestSportsHTTPBoundsRejectUnknownOrUnsafeQueriesBeforeWork(t *testing.T) {
	c, _, member, _, p := sportsHTTPFixture(t)
	reader := c.NewBrowser().ActingAs(&member)
	for _, q := range []string{"league=forged", "league=nhl&date=2026-02-30", "league=nhl&date=2027-02-02", "league=nhl&tab=unknown", "league=nhl&filter=unknown", "league=nhl&tab=detail", "league=nhl&tab=detail&event=..%2Fother", "league=nhl&tab=schedule&team=..%2Fother", "league=nhl&from=https%3A%2F%2Funtrusted.example.invalid"} {
		reader.Get("/sports?" + q).AssertNotFound()
	}
	for _, form := range []url.Values{{"league": {"forged"}}, {"league": {"nhl"}, "date": {"2027-02-02"}}, {"league": {"nhl"}, "tab": {"detail"}, "event": {"../other"}}} {
		reader.Post("/sports/load", form).AssertNotFound()
	}
	reader.Get("/sports?league=nhl&timezone=Local").AssertOK().AssertSee("Timezone: UTC")
	if len(p.calls) != 0 {
		t.Fatal("invalid query reached provider")
	}
	c.AssertDatabaseCount("sports_feeds", 0)
}

func TestSportsHTTPFailureStaleEmptyAndExpiryRemainTruthful(t *testing.T) {
	c, admin, member, s, p := sportsHTTPFixture(t)
	reader := c.NewBrowser().ActingAs(&member)
	nhl, nba := sportsServiceRequest(c, "nhl"), sportsServiceRequest(c, "nba")
	sportsHTTPPrime(t, c, admin, s, []sports.Request{nhl, nba})
	p.setFailure("scores:nhl", &sports.ProviderError{Kind: "provider_unavailable"})
	c.Travel(2 * time.Minute)
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	reader.Get("/sports?league=nhl").AssertOK().AssertSee("Out of date").AssertSee("Saved · Live").AssertSee("Demo home team")
	reader.Get("/sports?league=nba").AssertOK().AssertSee("Demo home team").AssertDontSee("Out of date")
	c.Travel(9 * time.Minute)
	reader.Get("/sports?league=nhl").AssertOK().AssertSee("expired").AssertDontSee("Demo home team")
	// A confirmed empty source loses its absence claim after a failed refresh.
	p.empty = map[string]bool{"scores:mlb": true}
	mlb := sportsServiceRequest(c, "mlb")
	sportsHTTPPrime(t, c, admin, s, []sports.Request{mlb})
	reader.Get("/sports?league=mlb").AssertOK().AssertSee("No games returned for this date.")
	p.setFailure("scores:mlb", &sports.ProviderError{Kind: "provider_unavailable"})
	c.Travel(61 * time.Minute)
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	reader.Get("/sports?league=mlb").AssertOK().AssertSee("Coverage may be incomplete").AssertDontSee("No games returned for this date.")
}

func TestSportsHTTPPreviewIsFictionalReadOnlyAndCoversStates(t *testing.T) {
	c, _, member, _, p := sportsHTTPFixture(t)
	queued := queuetest.New(c)
	reader := c.NewBrowser().ActingAs(&member)
	for _, scenario := range []string{"ready", "stale", "unavailable", "mixed", "empty"} {
		r := reader.Get("/preview/sports?scenario="+scenario).AssertOK().AssertHeader("Cache-Control", "no-store").AssertSee("Demo sports").AssertSee("Fictional demo data")
		switch scenario {
		case "ready":
			r.AssertSee("Boston Celtics").AssertSee("94 – 88")
		case "stale":
			r.AssertSee("Out of date").AssertSee("Saved · Q3")
		case "unavailable":
			r.AssertDontSee("Boston Celtics").AssertSee("Unavailable")
		case "mixed":
			r.AssertSee("Boston Celtics").AssertDontSee("Boston Bruins").AssertSee("Unavailable")
		case "empty":
			r.AssertDontSee("Boston Celtics").AssertSee("No games returned for this date.")
		}
	}
	reader.Get("/preview/sports?scenario=forged").AssertNotFound()
	reader.Get("/preview/sports?league=college-football&tab=standings").AssertOK().AssertSee("Standings are not supported").AssertDontSeeHTML(`class="sports-standings"`)
	reader.Get("/preview/sports?league=nhl&tab=detail&event=90002").AssertOK().AssertSee("Game details").AssertSee("Boston Bruins")
	sportsHTTPRedirect(t, reader.WithoutRedirects().Post("/preview/sports/load", url.Values{"league": {"nhl"}, "date": {"2026-12-02"}}))
	queued.AssertNothingPushed()
	reader.Get("/sports?demo=1&scenario=ready").AssertOK().AssertDontSee("Demo sports").AssertDontSee("Boston Celtics")
	if len(p.calls) != 0 {
		t.Fatal("preview or demo query called provider")
	}
	c.AssertDatabaseCount("sports_feeds", 0)
	c.AssertDatabaseCount("sports_settings", 0)
}

func TestSportsHTTPPreviewRoutesAbsentOutsideLocalTesting(t *testing.T) {
	for _, environment := range []string{"production", "staging"} {
		t.Run(environment, func(t *testing.T) {
			c := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": environment}))
			p := &sportsServiceProvider{}
			services.From(c.Context()).Sports = sports.NewService(p)
			admin, e := accounts.CreateAdministrator(c.Context(), "Sports preview administrator", "sports-preview@example.invalid", "sports administrator password")
			if e != nil {
				t.Fatal(e)
			}
			if _, e = households.Setup(auth.WithUser(c.Context(), &admin), households.SetupInput{Name: "Real home", Timezone: "UTC"}); e != nil {
				t.Fatal(e)
			}
			browser := c.NewBrowser().ActingAs(&admin)
			for _, path := range []string{"/preview/sports", "/preview/sports?scenario=ready"} {
				browser.Get(path).AssertNotFound()
				c.NewBrowser().Get(path).AssertNotFound()
			}
			browser.Post("/preview/sports/load", url.Values{"league": {"nhl"}}).AssertNotFound()
			response := browser.Get("/sports?demo=1&scenario=ready").AssertOK().AssertDontSee("Demo sports").AssertDontSee("Boston Celtics")
			if strings.Contains(sportsHTTPBodyWithoutSources(response.Body), "(demo)") {
				t.Fatal("production query enabled sample data")
			}
			if len(p.calls) != 0 {
				t.Fatal("production/staging route check called provider")
			}
			c.AssertDatabaseCount("sports_feeds", 0)
		})
	}
}

func TestSportsHTTPCannotBypassHouseholdSetup(t *testing.T) {
	c := tests.New(t)
	p := &sportsServiceProvider{}
	services.From(c.Context()).Sports = sports.NewService(p)
	queued := queuetest.New(c)
	admin, e := accounts.CreateAdministrator(c.Context(), "Sports setup administrator", "sports-setup@example.invalid", "sports administrator password")
	if e != nil {
		t.Fatal(e)
	}
	browser := c.NewBrowser().ActingAs(&admin).WithoutRedirects()
	for _, path := range []string{"/sports", "/sports?league=nhl", "/preview/sports", "/settings/sports"} {
		browser.Get(path).AssertRedirect("/")
	}
	for _, path := range []string{"/sports/load", "/preview/sports/load", "/settings/sports", "/settings/sports/teams"} {
		browser.Post(path, url.Values{"league": {"nhl"}, "followed[]": {"nhl"}, "version": {"0"}}).AssertRedirect("/")
	}
	queued.AssertNothingPushed()
	c.AssertDatabaseCount("sports_feeds", 0)
	c.AssertDatabaseCount("sports_settings", 0)
	if len(p.calls) != 0 {
		t.Fatal("sports work bypassed initial household setup")
	}
}

func TestSportsHTTPTodayUsesIndependentSavedFavoriteGamesWithoutPolling(t *testing.T) {
	c, admin, member, s, p := sportsHTTPFixture(t)
	nhl, nba := sportsServiceRequest(c, "nhl"), sportsServiceRequest(c, "nba")
	sportsHTTPPrime(t, c, admin, s, []sports.Request{{Kind: sports.Catalog, League: "nhl"}, {Kind: sports.Catalog, League: "nba"}, nhl, nba})
	if _, e := s.Configure(auth.WithUser(c.Context(), &admin), 0, []string{"nhl", "nba"}, []string{"nhl:6", "nba:6"}); e != nil {
		t.Fatal(e)
	}
	reader := c.NewBrowser().ActingAs(&member)
	before := sportsSavedFeed(t, c.Context(), nhl)
	response := reader.Get("/").AssertOK().AssertSee("Sports today").AssertSee("0 – —")
	section := regexp.MustCompile(`(?s)<section[^>]*id="sports".*?</section>`).FindString(response.Body)
	if strings.Count(section, "0 – —") != 2 || !strings.Contains(section, "tab=detail") || !strings.Contains(section, "Fixture provider") {
		t.Fatal("Today did not expose saved favorite-game scores, source and detail links")
	}
	reader.Get("/").AssertOK()
	after := sportsSavedFeed(t, c.Context(), nhl)
	if p.count("scores:nhl") != 1 || p.count("scores:nba") != 1 || before.Payload != after.Payload || !before.FetchedAt.Equal(*after.FetchedAt) {
		t.Fatal("Today read fetched providers or rewrote shared snapshots")
	}
	p.setFailure("scores:nhl", &sports.ProviderError{Kind: "provider_unavailable"})
	c.Travel(2 * time.Minute)
	if e := s.Refresh(c.Context()); e != nil {
		t.Fatal(e)
	}
	response = reader.Get("/").AssertOK().AssertSee("Saved · Live")
	section = regexp.MustCompile(`(?s)<section[^>]*id="sports".*?</section>`).FindString(response.Body)
	if strings.Count(section, "0 – —") != 2 {
		t.Fatal("failed league prevented another saved favorite game from rendering")
	}
	c.Travel(9 * time.Minute)
	response = reader.Get("/").AssertOK()
	section = regexp.MustCompile(`(?s)<section[^>]*id="sports".*?</section>`).FindString(response.Body)
	if strings.Count(section, "0 – —") != 1 {
		t.Fatal("Today retained an expired score or hid the other league's usable snapshot")
	}
}
