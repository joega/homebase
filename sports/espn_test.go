package sports

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Public provider fixtures adapted from Sportray (MIT, see sports/LICENSE).
func espnFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/espn/" + name + ".json")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

type espnRoundTrip func(*http.Request) (*http.Response, error)

func (f espnRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func espnProvider(fn func(*http.Request) []byte) *ESPN {
	return NewESPN(NewRequester(&http.Client{Transport: espnRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(fn(r))))}, nil
	})}))
}
func espnLeague(t *testing.T, id string) League {
	t.Helper()
	l, ok := FindLeague(id)
	if !ok {
		t.Fatal(id)
	}
	return l
}
func espnMutate(t *testing.T, b []byte, fn func(map[string]any)) []byte {
	t.Helper()
	var x map[string]any
	if json.Unmarshal(b, &x) != nil {
		t.Fatal("invalid fixture")
	}
	fn(x)
	out, e := json.Marshal(x)
	if e != nil {
		t.Fatal(e)
	}
	return out
}

func TestESPNFixturesPreserveAllSevenLeagueStatuses(t *testing.T) {
	for _, tc := range []struct{ name, league string }{{"nba-live", "nba"}, {"nba-scheduled", "nba"}, {"nba-final", "nba"}, {"nfl-live", "nfl"}, {"mlb-live", "mlb"}, {"epl-live", "eng.1"}, {"mls-live", "usa.1"}, {"ncaaf-live", "college-football"}, {"ncaab-live", "mens-college-basketball"}} {
		t.Run(tc.name, func(t *testing.T) {
			games, _, e := espnParseEvents(espnFixture(t, tc.name), espnLeague(t, tc.league), 100)
			if e != nil || len(games) == 0 {
				t.Fatalf("valid fixture: %v games=%d", e, len(games))
			}
			for _, g := range games {
				if g.Home.ID == g.Away.ID || g.StartAt.IsZero() || g.League != tc.league {
					t.Fatalf("invalid game identity: %+v", g)
				}
				if g.Status == "scheduled" && (g.HomeScore != nil || g.AwayScore != nil) {
					t.Fatal("scheduled game acquired actual scores")
				}
			}
		})
	}
}
func TestESPNAdministrativeStatusAndNullableScores(t *testing.T) {
	base := espnFixture(t, "nba-live")
	for _, tc := range []struct {
		name, state, want string
		completed         bool
	}{{"STATUS_POSTPONED", "post", "postponed", true}, {"STATUS_CANCELED", "post", "canceled", true}, {"STATUS_HALFTIME", "in", "intermission", false}, {"NEW_STATUS", "other", "unknown", false}, {"STATUS_SCHEDULED", "pre", "scheduled", false}} {
		t.Run(tc.name, func(t *testing.T) {
			b := espnMutate(t, base, func(x map[string]any) {
				c := x["events"].([]any)[0].(map[string]any)["competitions"].([]any)[0].(map[string]any)
				c["status"] = map[string]any{"type": map[string]any{"name": tc.name, "state": tc.state, "completed": tc.completed}}
				competitors := c["competitors"].([]any)
				competitors[0].(map[string]any)["score"] = "0"
				delete(competitors[1].(map[string]any), "score")
			})
			games, _, e := espnParseEvents(b, espnLeague(t, "nba"), 100)
			if e != nil || games[0].Status != tc.want {
				t.Fatalf("status %v %+v", e, games)
			}
			g := games[0]
			if tc.want == "scheduled" {
				if g.HomeScore != nil || g.AwayScore != nil {
					t.Fatal("pregame scores")
				}
			} else if g.HomeScore == nil || *g.HomeScore != 0 || g.AwayScore != nil {
				t.Fatal("zero and missing scores conflated")
			}
		})
	}
}
func TestESPNRejectsPartialMalformedAndDuplicateSlate(t *testing.T) {
	base := espnFixture(t, "nba-live")
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing events", func(x map[string]any) { delete(x, "events") }},
		{"null events", func(x map[string]any) { x["events"] = nil }},
		{"partial event", func(x map[string]any) { x["events"] = append(x["events"].([]any), map[string]any{"id": "401000001"}) }},
		{"duplicate", func(x map[string]any) { x["events"] = append(x["events"].([]any), x["events"].([]any)[0]) }},
		{"wrong league", func(x map[string]any) { x["leagues"] = []any{map[string]any{"slug": "nfl"}} }},
		{"pagination", func(x map[string]any) { x["pagination"] = map[string]any{"next": "https://untrusted.invalid/page"} }},
		{"truncated", func(x map[string]any) { x["count"] = 2 }},
		{"invalid competitor", func(x map[string]any) {
			c := x["events"].([]any)[0].(map[string]any)["competitions"].([]any)[0].(map[string]any)
			c["competitors"].([]any)[0].(map[string]any)["homeAway"] = "away"
		}},
		{"bad score", func(x map[string]any) {
			c := x["events"].([]any)[0].(map[string]any)["competitions"].([]any)[0].(map[string]any)
			c["competitors"].([]any)[0].(map[string]any)["score"] = "not a score"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, e := espnParseEvents(espnMutate(t, base, tc.mutate), espnLeague(t, "nba"), 100); e == nil {
				t.Fatal("accepted incomplete/malformed response")
			}
		})
	}
	b := espnMutate(t, base, func(x map[string]any) {
		events := x["events"].([]any)
		for len(events) < 100 {
			events = append(events, events[0])
		}
		x["events"] = events
	})
	if _, _, e := espnParseEvents(b, espnLeague(t, "nba"), 100); e == nil {
		t.Fatal("accepted potential 100-event unpaginated cap")
	}
}
func TestESPNLocalDayUsesAdjacentProviderDatesAndPreservesTBD(t *testing.T) {
	base := espnFixture(t, "nba-live")
	var calls []string
	p := espnProvider(func(r *http.Request) []byte {
		calls = append(calls, r.URL.Query().Get("dates"))
		if !strings.HasSuffix(r.URL.Path, "/basketball/nba/scoreboard") {
			t.Fatal(r.URL.Path)
		}
		return base
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Scores, League: "nba", Date: "2026-10-24", Timezone: "Asia/Tokyo"}, time.Now())
	if e != nil || len(out.Games) != 1 || !out.Complete {
		t.Fatalf("local day: %v %+v", e, out)
	}
	if strings.Join(calls, ",") != "20261023,20261024,20261025" || out.Games[0].Date != "2026-10-24" {
		t.Fatalf("wrong coverage: %+v %+v", calls, out.Games)
	}
	out, e = p.Fetch(t.Context(), Request{Kind: Scores, League: "nba", Date: "2026-10-23", Timezone: "Asia/Tokyo"}, time.Now())
	if e != nil || len(out.Games) != 0 || !out.Complete {
		t.Fatalf("Tokyo must not inherit provider-day games: %+v %v", out, e)
	}
	tbd := espnMutate(t, base, func(x map[string]any) { x["events"].([]any)[0].(map[string]any)["timeValid"] = false })
	p = espnProvider(func(*http.Request) []byte { return tbd })
	out, e = p.Fetch(t.Context(), Request{Kind: Scores, League: "nba", Date: "2026-10-23", Timezone: "Asia/Tokyo"}, time.Now())
	if e != nil || out.Complete || len(out.Games) != 1 || out.Games[0].TimeKnown {
		t.Fatalf("TBD was converted to exact time: %+v %v", out, e)
	}
}
func TestESPNCatalogAndUnknownLeaguesStayBounded(t *testing.T) {
	catalog := []byte(`{"sports":[{"leagues":[{"slug":"nba","teams":[{"team":{"id":"2","displayName":"Boston Celtics","abbreviation":"BOS"}},{"team":{"id":"13","displayName":"Los Angeles Lakers","abbreviation":"LAL"}}]}]}]}`)
	calls := 0
	p := espnProvider(func(r *http.Request) []byte {
		calls++
		if r.URL.Path != "/apis/site/v2/sports/basketball/nba/teams" || r.URL.Query().Get("limit") != "1000" {
			t.Fatal(r.URL)
		}
		return catalog
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Catalog, League: "nba"}, time.Now())
	if e != nil || len(out.Teams) != 2 || out.Teams[0].ID != "2" {
		t.Fatalf("catalog %+v %v", out, e)
	}
	for _, r := range []Request{{Kind: Catalog, League: "bad"}, {Kind: Detail, League: "nba", ID: "1/../../2"}, {Kind: Standings, League: "college-football"}, {Kind: Standings, League: "mens-college-basketball"}} {
		if _, e = p.Fetch(t.Context(), r, time.Now()); e == nil {
			t.Fatalf("accepted request %+v", r)
		}
	}
	if calls != 1 {
		t.Fatal("invalid/unsupported request reached network")
	}
	catalog = espnMutate(t, catalog, func(x map[string]any) { x["pageCount"] = 2 })
	if _, e = p.Fetch(t.Context(), Request{Kind: Catalog, League: "nba"}, time.Now()); e == nil {
		t.Fatal("accepted incomplete catalog")
	}
}
func TestESPNStandingsSeasonColumnsAndStableProviderRanks(t *testing.T) {
	for _, id := range []string{"nba", "nfl", "mlb", "eng.1", "usa.1"} {
		t.Run(id, func(t *testing.T) {
			table, e := espnParseStandings(espnFixture(t, "standings-"+id), espnLeague(t, id))
			if e != nil || len(table.Groups) == 0 || len(table.Columns) == 0 {
				t.Fatalf("standings %v %+v", e, table)
			}
			for _, group := range table.Groups {
				last := 0
				for _, row := range group.Rows {
					if row.Rank != 0 && row.Rank < last {
						t.Fatal("not provider rank ordered")
					}
					if row.Rank != 0 {
						last = row.Rank
					}
					if len(row.Values) != len(table.Columns) {
						t.Fatal("column shape")
					}
				}
			}
			if id == "eng.1" || id == "usa.1" {
				if table.Columns[len(table.Columns)-1].Key != "points" || table.Columns[2].Key != "draws" {
					t.Fatal("soccer standings lost draws/points")
				}
			} else {
				for _, c := range table.Columns {
					if c.Key == "points" {
						t.Fatal("non-soccer points stat misrepresented as table points")
					}
				}
			}
		})
	}
	base := espnFixture(t, "standings-nba")
	b := espnMutate(t, base, func(x map[string]any) {
		x["season"] = map[string]any{"displayName": "NEXT SEASON"}
		groups := x["children"].([]any)
		entries := groups[0].(map[string]any)["standings"].(map[string]any)["entries"].([]any)
		for _, v := range entries {
			v.(map[string]any)["rank"] = 1
		}
	})
	table, e := espnParseStandings(b, espnLeague(t, "nba"))
	if e != nil || strings.Contains(table.Season, "NEXT") || table.Groups[0].Rows[0].Team.ID != "15" {
		t.Fatalf("root season/equal ranks displaced actual table order %+v %v", table, e)
	}
	b = espnMutate(t, base, func(x map[string]any) {
		groups := x["children"].([]any)
		entries := groups[0].(map[string]any)["standings"].(map[string]any)["entries"].([]any)
		entries[1].(map[string]any)["team"] = entries[0].(map[string]any)["team"]
	})
	if _, e = espnParseStandings(b, espnLeague(t, "nba")); e == nil {
		t.Fatal("duplicate standing team accepted")
	}
}
func TestESPNSchedulesValidateTeamSeasonAndRemainPartial(t *testing.T) {
	fixture := espnFixture(t, "schedule-nba")
	calls := 0
	p := espnProvider(func(r *http.Request) []byte {
		calls++
		if r.URL.Path != "/apis/site/v2/sports/basketball/nba/teams/2/schedule" {
			t.Fatal(r.URL.Path)
		}
		if r.URL.Query().Get("season") != "2027" {
			t.Fatal("winter season identity")
		}
		if r.URL.Query().Get("seasontype") == "2" {
			return fixture
		}
		return []byte(`{"team":{"id":"2"},"events":[]}`)
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Schedule, League: "nba", ID: "2", Timezone: "America/New_York"}, time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC))
	if e != nil || len(out.Games) != 5 || out.Complete || calls != 3 {
		t.Fatalf("schedule %+v %v calls%d", out, e, calls)
	}
	if !strings.Contains(out.Coverage, "unpublished") {
		t.Fatal("schedule implies exhaustive future coverage")
	}
	fixture = espnMutate(t, fixture, func(x map[string]any) { x["team"].(map[string]any)["id"] = "13" })
	if _, e = p.Fetch(t.Context(), Request{Kind: Schedule, League: "nba", ID: "2"}, time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)); e == nil {
		t.Fatal("wrong schedule team accepted")
	}
	fixture = espnFixture(t, "schedule-nba")
	fixture = espnMutate(t, fixture, func(x map[string]any) { x["requestedSeason"].(map[string]any)["year"] = 2026 })
	if _, e = p.Fetch(t.Context(), Request{Kind: Schedule, League: "nba", ID: "2"}, time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)); e == nil {
		t.Fatal("wrong schedule season accepted")
	}
}
func TestESPNDetailUsesExactIdentityAndOptionalStats(t *testing.T) {
	var board struct{ Events []espnEvent }
	if json.Unmarshal(espnFixture(t, "nba-live"), &board) != nil {
		t.Fatal("fixture")
	}
	c := board.Events[0].Competitions[0]
	c.Date = board.Events[0].Date
	c.ID = board.Events[0].ID
	for i := range c.Competitors {
		c.Competitors[i].Lines = []struct {
			Period       int             `json:"period"`
			Value        json.RawMessage `json:"value"`
			DisplayValue string          `json:"displayValue"`
		}{{Period: 1, Value: json.RawMessage("20")}}
	}
	body, _ := json.Marshal(map[string]any{"header": map[string]any{"id": board.Events[0].ID, "competitions": []espnCompetition{c}, "league": map[string]any{"slug": "nba"}}, "boxscore": map[string]any{"teams": []any{map[string]any{"team": map[string]any{"id": "7"}, "statistics": []any{map[string]any{"name": "rebounds", "label": "Rebounds", "displayValue": "30"}}}, map[string]any{"team": map[string]any{"id": "25"}, "statistics": []any{map[string]any{"name": "rebounds", "label": "Rebounds", "displayValue": "32"}}}}}})
	p := espnProvider(func(r *http.Request) []byte {
		if r.URL.Path != "/apis/site/v2/sports/basketball/nba/summary" || r.URL.Query().Get("event") != "401810102" {
			t.Fatal(r.URL)
		}
		return body
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Detail, League: "nba", ID: "401810102"}, time.Now())
	if e != nil || out.Detail == nil || len(out.Detail.Stats) != 1 || len(out.Detail.Lines) != 1 || out.Detail.Stats[0].Home != "30" {
		t.Fatalf("detail %+v %v", out, e)
	}
	body = espnMutate(t, body, func(x map[string]any) { x["header"].(map[string]any)["id"] = "401810103" })
	if _, e = p.Fetch(t.Context(), Request{Kind: Detail, League: "nba", ID: "401810102"}, time.Now()); e == nil {
		t.Fatal("wrong event detail accepted")
	}
}
func TestESPNCancellationCannotPublishPartialDay(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	calls := 0
	p := espnProvider(func(*http.Request) []byte { calls++; cancel(); return espnFixture(t, "nba-live") })
	_, e := p.Fetch(ctx, Request{Kind: Scores, League: "nba", Date: "2026-10-23", Timezone: "UTC"}, time.Now())
	if !errors.Is(e, context.Canceled) || calls > 1 {
		t.Fatalf("cancellation %v calls%d", e, calls)
	}
}

func TestESPNSoccerUnpublishedPhaseUsesOnlyValidatedPartialHint(t *testing.T) {
	var board map[string]any
	if json.Unmarshal(espnFixture(t, "epl-live"), &board) != nil {
		t.Fatal("fixture")
	}
	fixture := espnMutate(t, espnFixture(t, "epl-live"), func(x map[string]any) {
		x["team"] = map[string]any{"id": "359"}
		x["requestedSeason"] = map[string]any{"year": 2027}
	})
	hintEvent := board["events"].([]any)[0].(map[string]any)
	hintEvent["id"] = "401879303"
	hintEvent["competitions"].([]any)[0].(map[string]any)["id"] = "401879303"
	hintEvent["league"] = map[string]any{"slug": "eng.1"}
	hint, _ := json.Marshal(map[string]any{"team": map[string]any{"id": "359", "nextEvent": []any{hintEvent}}})
	calls := 0
	p := espnProvider(func(r *http.Request) []byte {
		calls++
		if strings.HasSuffix(r.URL.Path, "/schedule") {
			return fixture
		}
		return hint
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Schedule, League: "eng.1", ID: "359", Timezone: "UTC"}, time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC))
	if e != nil || out.Complete || len(out.Games) != 1 || out.Games[0].ID != "401879303" || calls != 2 || !strings.Contains(out.Coverage, "not published") {
		t.Fatalf("unrequested phase admitted or hint lost: %+v %v calls%d", out, e, calls)
	}
	hint = espnMutate(t, hint, func(x map[string]any) {
		x["team"].(map[string]any)["nextEvent"].([]any)[0].(map[string]any)["league"] = map[string]any{"slug": "usa.1"}
	})
	if _, e = p.Fetch(t.Context(), Request{Kind: Schedule, League: "eng.1", ID: "359", Timezone: "UTC"}, time.Date(2026, 8, 22, 0, 0, 0, 0, time.UTC)); e == nil {
		t.Fatal("cross-league soccer hint admitted")
	}
}

func TestESPNCollegeScopeCannotProveEmptyAllDivisionSchedule(t *testing.T) {
	for _, id := range []string{"college-football", "mens-college-basketball"} {
		p := espnProvider(func(r *http.Request) []byte {
			if r.URL.Query().Get("groups") == "" {
				t.Fatal("missing explicit college scope")
			}
			return []byte(`{"events":[]}`)
		})
		out, e := p.Fetch(t.Context(), Request{Kind: Scores, League: id, Date: "2026-12-02", Timezone: "UTC"}, time.Now())
		if e != nil || out.Complete || !strings.Contains(out.Coverage, "divisions") {
			t.Fatalf("college empty became exhaustive: %+v %v", out, e)
		}
	}
}
