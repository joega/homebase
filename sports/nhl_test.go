package sports

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type nhlRoundTripper func(*http.Request) (*http.Response, error)

func (f nhlRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func nhlTestProvider(t *testing.T, respond func(*http.Request) string) (*NHL, *[]string) {
	t.Helper()
	calls := []string{}
	client := &http.Client{Transport: nhlRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String())
		if r.URL.Host != "api-web.nhle.com" {
			t.Fatalf("unexpected host %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(respond(r)))}, nil
	})}
	return NewNHL(NewRequester(client)), &calls
}
func nhlFixture(t *testing.T, name string) string {
	t.Helper()
	b, e := os.ReadFile("testdata/nhl/" + name + ".json")
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func nhlNow() time.Time { return time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC) }
func nhlGameMap(t *testing.T) map[string]any {
	t.Helper()
	v := map[string]any{}
	if e := json.Unmarshal([]byte(nhlFixture(t, "game")), &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func nhlEncode(t *testing.T, v any) string {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func TestNHLScoresCoverAdjacentDaysInHouseholdZone(t *testing.T) {
	p, calls := nhlTestProvider(t, func(r *http.Request) string {
		day := strings.TrimPrefix(r.URL.Path, "/v1/score/")
		games := []any{}
		if day == "2026-12-01" {
			games = append(games, nhlGameMap(t))
		}
		return nhlEncode(t, map[string]any{"currentDate": day, "games": games})
	})
	data, e := p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "Asia/Tokyo"}, nhlNow())
	if e != nil {
		t.Fatal(e)
	}
	if len(*calls) != 3 || !data.Complete || len(data.Games) != 1 {
		t.Fatalf("incomplete household day: %#v calls %v", data, *calls)
	}
	g := data.Games[0]
	if g.Date != "2026-12-02" || g.Status != "live" || g.AwayScore == nil || *g.AwayScore != 0 || g.Home.ID != "6" {
		t.Fatalf("wrong normalized game %#v", g)
	}
	// A stopped in-play clock alone does not mean a period break.
	if g.Status == "intermission" {
		t.Fatal("stopped clock was mislabeled intermission")
	}
	data, e = p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "America/New_York"}, nhlNow())
	if e != nil || len(data.Games) != 0 || !data.Complete {
		t.Fatalf("game from another household date leaked: %#v %v", data, e)
	}
}

func TestNHLStatusNullScoresAndTBD(t *testing.T) {
	for _, tc := range []struct {
		name, state, schedule string
		intermission          bool
		want                  string
	}{{"scheduled", "FUT", "OK", false, "scheduled"}, {"administrative postponement wins", "OFF", "PPD", false, "postponed"}, {"administrative cancellation wins", "FINAL", "CNCL", false, "canceled"}, {"period break", "LIVE", "OK", true, "intermission"}, {"final", "OFF", "OK", false, "final"}, {"unknown state", "NEW_PROVIDER_STATE", "OK", false, "unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			v := nhlGameMap(t)
			v["gameState"], v["gameScheduleState"] = tc.state, tc.schedule
			v["clock"].(map[string]any)["inIntermission"] = tc.intermission
			var raw nhlRawGame
			_ = json.Unmarshal([]byte(nhlEncode(t, v)), &raw)
			g, e := nhlGame(raw)
			if e != nil || g.Status != tc.want {
				t.Fatalf("%#v %v", g, e)
			}
			if tc.want == "scheduled" && (g.HomeScore != nil || g.AwayScore != nil) {
				t.Fatal("scheduled zero scores imply play")
			}
		})
	}
	v := nhlGameMap(t)
	v["gameScheduleState"] = "TBD"
	delete(v, "startTimeUTC")
	var raw nhlRawGame
	_ = json.Unmarshal([]byte(nhlEncode(t, v)), &raw)
	g, e := nhlGame(raw)
	if e != nil || g.TimeKnown || g.Date != "2026-12-01" || !g.StartAt.IsZero() {
		t.Fatalf("TBD lost provisional date %#v %v", g, e)
	}
}

func TestNHLMalformedOrIncompleteCannotPublishEmptyScores(t *testing.T) {
	for _, tc := range []struct{ name, body string }{{"missing array", `{}`}, {"null array", `{"games":null}`}, {"malformed event", `{"games":[{}]}`}, {"bad envelope", `[]`}, {"trailing object", `{"games":[]} {}`}, {"wrong date", `{"currentDate":"2026-01-01","games":[]}`}} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := nhlTestProvider(t, func(*http.Request) string { return tc.body })
			if _, e := p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "UTC"}, nhlNow()); e == nil {
				t.Fatal("accepted malformed/identity-mismatched slate")
			}
		})
	}
	p, _ := nhlTestProvider(t, func(*http.Request) string { return `{"games":[]}` })
	d, e := p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "UTC"}, nhlNow())
	if e != nil || d.Complete {
		t.Fatal("undated response proved date completeness")
	}
	v := nhlGameMap(t)
	v["gameScheduleState"] = "TBD"
	delete(v, "startTimeUTC")
	v["gameDate"] = "2026-12-02"
	p, _ = nhlTestProvider(t, func(r *http.Request) string {
		day := strings.TrimPrefix(r.URL.Path, "/v1/score/")
		a := []any{}
		if day == "2026-12-02" {
			a = append(a, v)
		}
		return nhlEncode(t, map[string]any{"currentDate": day, "games": a})
	})
	d, e = p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "UTC"}, nhlNow())
	if e != nil || d.Complete || len(d.Games) != 1 || d.Games[0].TimeKnown {
		t.Fatalf("TBD incorrectly asserted complete date %#v %v", d, e)
	}
}

func TestNHLStandingsConferenceRanksOvertimeAndNullableMetrics(t *testing.T) {
	p, calls := nhlTestProvider(t, func(*http.Request) string { return nhlFixture(t, "standings") })
	d, e := p.Fetch(t.Context(), Request{Kind: Standings, League: "nhl"}, nhlNow())
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains((*calls)[0], "/now") || d.Table == nil || d.Table.Season != "2026–2027" || len(d.Table.Groups) != 2 {
		t.Fatalf("bad standings %#v %v", d, *calls)
	}
	if d.Table.Columns[3].Label != "OTL" || d.Table.Groups[0].Name != "Eastern Conference" || d.Table.Groups[1].Rows[0].Team.ID != "21" {
		t.Fatal("conference/rank/overtime semantics lost")
	}
	if d.Table.Groups[0].Rows[1].Values[0] != "—" {
		t.Fatal("missing record invented zero")
	}
	if d.Table.Groups[1].Rows[1].Values[3] != "3" {
		t.Fatal("OTL not retained")
	}
	catalog, e := p.Fetch(t.Context(), Request{Kind: Catalog, League: "nhl"}, nhlNow())
	if e != nil || catalog.Table != nil || len(catalog.Teams) != 4 || catalog.Complete {
		t.Fatalf("partial catalog claimed full roster %#v %v", catalog, e)
	}
}

func TestNHLStandingsRejectsUnknownIdentityAndWrongDate(t *testing.T) {
	for _, change := range []func(map[string]any){func(v map[string]any) {
		v["standings"].([]any)[0].(map[string]any)["teamAbbrev"] = map[string]any{"default": "XYZ"}
	}, func(v map[string]any) { v["standings"].([]any)[0].(map[string]any)["date"] = "2026-12-01" }, func(v map[string]any) {
		v["standings"].([]any)[0].(map[string]any)["seasonId"] = 20252026
		v["standings"].([]any)[1].(map[string]any)["seasonId"] = 20262027
	}} {
		v := map[string]any{}
		_ = json.Unmarshal([]byte(nhlFixture(t, "standings")), &v)
		change(v)
		p, _ := nhlTestProvider(t, func(*http.Request) string { return nhlEncode(t, v) })
		if _, e := p.Fetch(t.Context(), Request{Kind: Standings, League: "nhl"}, nhlNow()); e == nil {
			t.Fatal("accepted mismatched standing identity/date/season")
		}
	}
}

func TestNHLStandingsEqualOrMissingRanksRetainProviderOrder(t *testing.T) {
	for _, missing := range []bool{false, true} {
		v := map[string]any{}
		_ = json.Unmarshal([]byte(nhlFixture(t, "standings")), &v)
		first := v["standings"].([]any)[0].(map[string]any)
		first["conferenceSequence"] = 1
		if missing {
			delete(first, "conferenceSequence")
		}
		p, _ := nhlTestProvider(t, func(*http.Request) string { return nhlEncode(t, v) })
		d, e := p.Fetch(t.Context(), Request{Kind: Standings, League: "nhl"}, nhlNow())
		if e != nil || d.Table.Groups[1].Rows[0].Team.ID != "25" {
			t.Fatalf("provider tiebreak/missing-rank order changed: %#v %v", d, e)
		}
	}
}

func TestNHLScheduleHasBoundedMonthsMembershipAndPartialWindow(t *testing.T) {
	p, calls := nhlTestProvider(t, func(r *http.Request) string {
		month := r.URL.Path[len(r.URL.Path)-7:]
		games := []any{}
		if month == "2026-12" {
			v := nhlGameMap(t)
			v["gameDate"] = "2026-12-03"
			v["startTimeUTC"] = "2026-12-04T01:00:00Z"
			games = append(games, v)
		}
		return nhlEncode(t, map[string]any{"currentMonth": month, "games": games})
	})
	d, e := p.Fetch(t.Context(), Request{Kind: Schedule, League: "nhl", ID: "6", Timezone: "America/New_York"}, nhlNow())
	if e != nil || d.Complete || len(d.Games) != 1 || len(*calls) > 3 {
		t.Fatalf("bad bounded schedule %#v %v %v", d, *calls, e)
	}
	for _, u := range *calls {
		if !strings.Contains(u, "/BOS/month/") {
			t.Fatal("team identity not resolved locally")
		}
	}
	p, _ = nhlTestProvider(t, func(r *http.Request) string { return `{"currentMonth":"2026-01","games":[]}` })
	if _, e = p.Fetch(t.Context(), Request{Kind: Schedule, League: "nhl", ID: "6"}, nhlNow()); e == nil {
		t.Fatal("accepted wrong month")
	}
	p, _ = nhlTestProvider(t, func(r *http.Request) string {
		month := r.URL.Path[len(r.URL.Path)-7:]
		v := nhlGameMap(t)
		v["homeTeam"].(map[string]any)["id"] = 4
		v["gameDate"] = month + "-03"
		return nhlEncode(t, map[string]any{"currentMonth": month, "games": []any{v}})
	})
	if _, e = p.Fetch(t.Context(), Request{Kind: Schedule, League: "nhl", ID: "6"}, nhlNow()); e == nil {
		t.Fatal("accepted other team's schedule")
	}
}

func TestNHLDetailExactIdentityAndOptionalStats(t *testing.T) {
	v := nhlGameMap(t)
	v["summary"] = map[string]any{"teamGameStats": []any{map[string]any{"category": "shots", "homeValue": 12, "awayValue": 0}, map[string]any{"category": "faceoffWinningPctg", "homeValue": "55%", "awayValue": "45%"}}}
	p, calls := nhlTestProvider(t, func(*http.Request) string { return nhlEncode(t, v) })
	d, e := p.Fetch(t.Context(), Request{Kind: Detail, League: "nhl", ID: "2026020440"}, nhlNow())
	if e != nil || d.Detail == nil || len(d.Detail.Stats) != 2 || d.Detail.Stats[0].Away != "0" {
		t.Fatalf("bad detail %#v %v", d, e)
	}
	if !strings.HasSuffix((*calls)[0], "/gamecenter/2026020440/landing") {
		t.Fatal("wrong detail endpoint")
	}
	if _, e = p.Fetch(t.Context(), Request{Kind: Detail, League: "nhl", ID: "2026020441"}, nhlNow()); e == nil {
		t.Fatal("accepted another game's summary")
	}
}

func TestNHLCancelAndInvalidRequestNeverFetch(t *testing.T) {
	p, calls := nhlTestProvider(t, func(*http.Request) string { t.Fatal("unexpected request"); return "" })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := p.Fetch(ctx, Request{Kind: Catalog, League: "nhl"}, nhlNow()); e != context.Canceled {
		t.Fatal("cancellation lost")
	}
	for _, r := range []Request{{Kind: Detail, League: "nhl", ID: "../other"}, {Kind: Scores, League: "nhl", Date: "2026-02-30", Timezone: "UTC"}, {Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "Local"}, {Kind: Catalog, League: "nba"}} {
		if _, e := p.Fetch(t.Context(), r, nhlNow()); e == nil {
			t.Fatal("accepted invalid request")
		}
	}
	if len(*calls) != 0 {
		t.Fatal("invalid request reached provider")
	}
}

func TestNHLScoresRejectOversizeConflictingAndCrossDateEvents(t *testing.T) {
	for _, mode := range []string{"oversize", "conflicting duplicate", "wrong event date"} {
		t.Run(mode, func(t *testing.T) {
			p, _ := nhlTestProvider(t, func(r *http.Request) string {
				day := strings.TrimPrefix(r.URL.Path, "/v1/score/")
				first := nhlGameMap(t)
				first["gameDate"] = day
				games := []any{first}
				switch mode {
				case "oversize":
					for range 256 {
						games = append(games, first)
					}
				case "conflicting duplicate":
					second := nhlGameMap(t)
					second["gameDate"] = day
					second["homeTeam"].(map[string]any)["score"] = 9
					games = append(games, second)
				case "wrong event date":
					first["gameDate"] = "2026-01-01"
				}
				return nhlEncode(t, map[string]any{"currentDate": day, "games": games})
			})
			if _, e := p.Fetch(t.Context(), Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: "UTC"}, nhlNow()); e == nil {
				t.Fatal("accepted unsafe or mismatched slate")
			}
		})
	}
}
