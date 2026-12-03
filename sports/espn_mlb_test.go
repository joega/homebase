package sports

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMLBStatsScheduleTranslatesTeamIdentityAndBoundsWindow(t *testing.T) {
	body := espnFixture(t, "mlb-stats-live")
	calls := 0
	p := espnProvider(func(r *http.Request) []byte {
		calls++
		q := r.URL.Query()
		if r.URL.Host != "statsapi.mlb.com" || r.URL.Path != "/api/v1/schedule" || q.Get("teamId") != "116" || q.Get("sportId") != "1" || q.Get("startDate") != "2026-08-24" || q.Get("endDate") != "2026-09-29" || q.Get("hydrate") != "team,linescore" {
			t.Fatalf("wrong bounded schedule request %s", r.URL)
		}
		return body
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Schedule, League: "mlb", ID: "6", Timezone: "America/New_York"}, time.Date(2026, 8, 25, 15, 0, 0, 0, time.UTC))
	if e != nil || len(out.Games) != 1 || out.Source != "MLB StatsAPI" || out.Complete || calls != 1 {
		t.Fatalf("schedule %+v %v", out, e)
	}
	g := out.Games[0]
	if g.ID != "stats-824233" || g.Home.ID != "6" || g.Away.ID != "30" {
		t.Fatalf("ESPN identities changed across provider: %+v", g)
	}
	body = espnMutate(t, body, func(x map[string]any) {
		game := x["dates"].([]any)[0].(map[string]any)["games"].([]any)[0].(map[string]any)
		game["teams"].(map[string]any)["home"].(map[string]any)["team"].(map[string]any)["id"] = 9999
	})
	if _, _, e := mlbParse(body); e == nil {
		t.Fatal("unmapped StatsAPI team accepted")
	}
	if len(mlbESPNByStats) != 30 {
		t.Fatal("translation must cover all 30 reviewed clubs")
	}
	seen := map[string]bool{}
	for _, id := range mlbESPNByStats {
		if seen[id] {
			t.Fatal("many Stats clubs map to one ESPN favorite")
		}
		seen[id] = true
	}
}
func TestMLBStatsNullableAdministrativeAndMalformedResponses(t *testing.T) {
	for _, name := range []string{"live", "scheduled", "final"} {
		games, _, e := mlbParse(espnFixture(t, "mlb-stats-"+name))
		if e != nil || len(games) != 1 {
			t.Fatalf("valid %s: %v", name, e)
		}
		if name == "scheduled" && (games[0].HomeScore != nil || games[0].AwayScore != nil) {
			t.Fatal("scheduled runs are actual scores")
		}
	}
	for _, tc := range []struct{ abstract, detail, want string }{{"Final", "Postponed", "postponed"}, {"Final", "Cancelled", "canceled"}, {"Live", "Game Over", "final"}, {"Unknown", "New status", "unknown"}} {
		if got := mlbStatus(tc.abstract, tc.detail); got != tc.want {
			t.Errorf("%s became %s", tc.detail, got)
		}
	}
	if _, _, e := mlbParse(espnFixture(t, "mlb-stats-malformed")); e == nil {
		t.Fatal("malformed feed accepted")
	}
	base := espnFixture(t, "mlb-stats-live")
	for _, tc := range []struct {
		name string
		fn   func(map[string]any)
	}{{"count", func(x map[string]any) { x["totalGames"] = 2 }}, {"duplicate", func(x map[string]any) {
		day := x["dates"].([]any)[0].(map[string]any)
		games := day["games"].([]any)
		day["games"] = append(games, games[0])
	}}, {"unknown date", func(x map[string]any) { x["dates"].([]any)[0].(map[string]any)["date"] = "2026-02-30" }}} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, e := mlbParse(espnMutate(t, base, tc.fn)); e == nil {
				t.Fatal("incomplete or duplicate feed accepted")
			}
		})
	}
}
func TestMLBStatsDetailsRemainSourceBoundAndOptional(t *testing.T) {
	body := espnFixture(t, "mlb-stats-live")
	p := espnProvider(func(r *http.Request) []byte {
		if r.URL.Query().Get("gamePk") != "824233" || r.URL.Host != "statsapi.mlb.com" {
			t.Fatal(r.URL)
		}
		return body
	})
	out, e := p.Fetch(t.Context(), Request{Kind: Detail, League: "mlb", ID: "stats-824233"}, time.Now())
	if e != nil || out.Detail == nil || out.Detail.Game.ID != "stats-824233" || out.Source != "MLB StatsAPI" || len(out.Detail.Stats) != 0 {
		t.Fatalf("basic optional detail %+v %v", out, e)
	}
	body = espnMutate(t, body, func(x map[string]any) {
		x["dates"].([]any)[0].(map[string]any)["games"].([]any)[0].(map[string]any)["gamePk"] = 824234
	})
	if _, e = p.Fetch(t.Context(), Request{Kind: Detail, League: "mlb", ID: "stats-824233"}, time.Now()); e == nil {
		t.Fatal("wrong source detail event accepted")
	}
	if _, e = p.Fetch(t.Context(), Request{Kind: Detail, League: "mlb", ID: "stats-1-2"}, time.Now()); e == nil || strings.Contains(e.Error(), "statsapi") {
		t.Fatal("invalid identity reached provider or leaked endpoint")
	}
}
