package sports

import (
	"strings"
	"time"
)

// Demo is a deterministic, clearly fictional preview; it never reads household
// sports records, writes caches or contacts providers.
func Demo(requests []Request, scenario string) (Settings, []Snapshot, time.Time, error) {
	if scenario == "" {
		scenario = "ready"
	}
	switch scenario {
	case "ready", "stale", "unavailable", "mixed", "empty":
	default:
		return Settings{}, nil, time.Time{}, &ProviderError{Kind: "invalid_request"}
	}
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	fetched, fresh, expires := now.Add(-5*time.Minute), now.Add(5*time.Minute), now.Add(115*time.Minute)
	settings := Settings{Version: 1, Followed: []string{"nba", "nhl", "nfl", "mlb"}, Favorites: []string{"nba:2", "nhl:6", "mlb:2"}}
	out := []Snapshot{}
	score := func(n int) *int { return &n }
	all := []Game{
		{ID: "90001", League: "nba", Home: Team{"2", "Boston Celtics", "BOS"}, Away: Team{"18", "New York Knicks", "NYK"}, StartAt: now.Add(-time.Hour), TimeKnown: true, Date: "2026-12-02", Status: "live", StatusText: "Q3 · 4:21", Period: "Q3", Clock: "4:21", HomeScore: score(94), AwayScore: score(88), Venue: "Demo arena"},
		{ID: "90002", League: "nhl", Home: Team{"6", "Boston Bruins", "BOS"}, Away: Team{"10", "Toronto Maple Leafs", "TOR"}, StartAt: now.Add(-time.Hour), TimeKnown: true, Date: "2026-12-02", Status: "live", StatusText: "2nd · 08:42", Period: "2nd", Clock: "08:42", HomeScore: score(2), AwayScore: score(1)},
		{ID: "90003", League: "nfl", Home: Team{"2", "Buffalo Bills", "BUF"}, Away: Team{"17", "New England Patriots", "NE"}, StartAt: time.Date(2026, 12, 2, 20, 15, 0, 0, zone), TimeKnown: true, Date: "2026-12-02", Status: "scheduled", StatusText: "Scheduled"},
		{ID: "90004", League: "nba", Home: Team{"4", "Chicago Bulls", "CHI"}, Away: Team{"13", "Los Angeles Lakers", "LAL"}, StartAt: time.Date(2026, 12, 2, 22, 0, 0, 0, zone), TimeKnown: true, Date: "2026-12-02", Status: "scheduled", StatusText: "Scheduled"},
		{ID: "90005", League: "mlb", Home: Team{"10", "New York Yankees", "NYY"}, Away: Team{"2", "Boston Red Sox", "BOS"}, StartAt: now.Add(-2 * time.Hour), TimeKnown: true, Date: "2026-12-02", Status: "final", StatusText: "Final", HomeScore: score(3), AwayScore: score(5)},
	}
	for _, r := range requests {
		l, _ := FindLeague(r.League)
		d := Data{Source: l.Source + " (demo)", Coverage: "Fictional sample data", Complete: true, Teams: []Team{}, Games: []Game{}}
		for _, g := range all {
			if g.League == r.League {
				d.Teams = append(d.Teams, g.Home, g.Away)
				if r.Kind == Schedule && (g.Home.ID != r.ID && g.Away.ID != r.ID) {
					continue
				}
				if r.Kind == Schedule || r.Kind == Detail && strings.HasPrefix(r.ID, "s-") {
					g.ID = "s-" + g.ID
					g.StartAt = g.StartAt.AddDate(0, 0, 1)
					g.Date = g.StartAt.In(zone).Format("2006-01-02")
					g.Status, g.StatusText, g.Period, g.Clock = "scheduled", "Scheduled", "", ""
					g.HomeScore, g.AwayScore = nil, nil
				}
				d.Games = append(d.Games, g)
				if r.Kind == Detail && g.ID == r.ID {
					d.Detail = &GameDetail{Game: g, Notes: []string{"Fictional game for interface testing."}}
					if g.Status != "scheduled" {
						d.Detail.Stats = []Stat{{"Shots", "12", "9"}}
					}
				}
			}
		}
		if r.Kind == Schedule {
			d.Complete = false
			d.Coverage = "Fictional listed games · next 35 days"
		}
		if r.Kind == Standings {
			teams := d.Teams
			if len(teams) < 2 {
				teams = []Team{{"1", "Demo home team", "HOM"}, {"2", "Demo away team", "AWY"}}
			}
			columns := []Column{{"w", "W"}, {"l", "L"}, {"pct", "PCT"}}
			a, b := []string{"18", "7", ".720"}, []string{"16", "9", ".640"}
			if r.League == "nhl" {
				columns = []Column{{"w", "W"}, {"l", "L"}, {"otl", "OTL"}, {"pts", "PTS"}}
				a, b = []string{"18", "7", "2", "38"}, []string{"16", "9", "2", "34"}
			} else if l.Sport == "soccer" {
				columns = []Column{{"w", "W"}, {"d", "D"}, {"l", "L"}, {"pts", "PTS"}}
				a, b = []string{"8", "2", "1", "26"}, []string{"7", "3", "1", "24"}
			} else if r.League == "nfl" {
				columns = []Column{{"w", "W"}, {"l", "L"}, {"t", "T"}}
				a, b = []string{"8", "3", "0"}, []string{"7", "4", "0"}
			}
			d.Table = &Table{Season: "2026–27 (demo)", Columns: columns, Groups: []StandingGroup{{Name: "Fictional sample table", Rows: []StandingRow{{Team: teams[0], Rank: 1, Values: a}, {Team: teams[1], Rank: 2, Values: b}}}}}
		}
		state := "fresh"
		if scenario == "stale" {
			state = "stale"
		}
		if scenario == "unavailable" || scenario == "mixed" && r.League == "nhl" {
			state = "unavailable"
			d = Data{}
		}
		if scenario == "empty" {
			d.Games = []Game{}
		}
		if r.Kind == Scores && r.Date != "2026-12-02" {
			d.Games = []Game{}
		}
		if r.Kind == Standings && !l.Standings {
			state = "unsupported"
			d = Data{}
		}
		out = append(out, Snapshot{Request: r, Data: d, State: state, FetchedAt: &fetched, FreshUntil: &fresh, ExpiresAt: &expires})
	}
	return settings, out, now, nil
}
