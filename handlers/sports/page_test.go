package sports

import (
	domain "app/sports"
	"net/url"
	"slices"
	"testing"
	"time"
)

func detailTestGame() domain.Game {
	home, away := 94, 88
	return domain.Game{
		ID: "90001", League: "nba", Home: domain.Team{ID: "2", Name: "Boston Celtics", Abbreviation: "BOS"}, Away: domain.Team{ID: "18", Name: "New York Knicks", Abbreviation: "NYK"},
		StartAt: time.Date(2027, 1, 2, 1, 15, 0, 0, time.UTC), Date: "2027-01-01", TimeKnown: true, Status: "live", HomeScore: &home, AwayScore: &away,
	}
}

func detailTestSnapshot(kind, state string, game domain.Game, fetched time.Time) domain.Snapshot {
	fresh, expires := fetched.Add(time.Minute), fetched.Add(time.Hour)
	s := domain.Snapshot{Request: domain.Request{Kind: kind, League: game.League, ID: game.ID}, State: state, FetchedAt: &fetched, FreshUntil: &fresh, ExpiresAt: &expires, Data: domain.Data{Source: "Fixture source", Coverage: "Fixture coverage", Games: []domain.Game{game}}}
	if kind == domain.Detail {
		s.Data.Detail = &domain.GameDetail{Game: game, Notes: []string{"Older source note"}, Stats: []domain.Stat{{Label: "Shots", Home: "12", Away: "9"}}, Lines: []domain.Stat{{Label: "Q1", Home: "20", Away: "19"}}}
	}
	return s
}

func TestDetailShowsActualEventDateAndProvisionalTBDDate(t *testing.T) {
	now := time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC)
	q := Query{League: "nba", Tab: domain.Detail, Event: "90001", Date: "2026-12-02", Timezone: "America/New_York", From: "schedule", Team: "2", Filter: "favorites"}
	g := detailTestGame()
	page := makePage(domain.Settings{}, []domain.Snapshot{detailTestSnapshot(domain.Detail, "fresh", g, now)}, q, now, true, false)
	if page.Detail == nil || page.Detail.Game.When != "Fri, Jan 1, 2027 · 8:15 PM EST" {
		t.Fatalf("detail must show the actual household-local event date across the year boundary, got %+v", page.Detail)
	}
	if page.Detail.Game.When == page.DateLabel || page.Detail.Game.Score != "94 – 88" {
		t.Fatal("page as-of date or score replaced the actual event context")
	}
	back, err := url.Parse(page.ReturnURL)
	if err != nil || back.Query().Get("tab") != domain.Schedule || back.Query().Get("team") != "2" || back.Query().Get("filter") != "favorites" || back.Query().Get("date") != "2026-12-02" || back.Query().Get("event") != "" {
		t.Fatalf("detail return lost the schedule context: %s", page.ReturnURL)
	}
	g.TimeKnown, g.StartAt, g.Date, g.Status, g.HomeScore, g.AwayScore = false, time.Time{}, "2027-01-03", "scheduled", nil, nil
	page = makePage(domain.Settings{}, []domain.Snapshot{detailTestSnapshot(domain.Detail, "fresh", g, now)}, q, now, true, false)
	if page.Detail == nil || page.Detail.Game.When != "2027-01-03 · Time TBD" {
		t.Fatalf("detail must preserve the provisional event date without inventing a time: %+v", page.Detail)
	}
}

func TestDetailUsesNewestMatchingScoreOrScheduleWithoutOlderOptionalFacts(t *testing.T) {
	now := time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC)
	q := Query{League: "nba", Tab: domain.Detail, Event: "90001", Date: "2026-12-02", Timezone: "America/New_York"}
	old := detailTestGame()
	newer := old
	finalHome, finalAway := 104, 99
	newer.HomeScore, newer.AwayScore, newer.Status, newer.StatusText = &finalHome, &finalAway, "final", "Final"
	newest := newer
	correctedHome, correctedAway := 106, 100
	newest.HomeScore, newest.AwayScore = &correctedHome, &correctedAway
	for _, reverse := range []bool{false, true} {
		snapshots := []domain.Snapshot{
			detailTestSnapshot(domain.Detail, "stale", old, now.Add(-10*time.Minute)),
			detailTestSnapshot(domain.Scores, "fresh", newer, now.Add(-time.Minute)),
			detailTestSnapshot(domain.Schedule, "fresh", newest, now.Add(-30*time.Second)),
		}
		if reverse {
			slices.Reverse(snapshots)
		}
		page := makePage(domain.Settings{}, snapshots, q, now, false, false)
		if page.Detail == nil || page.Detail.Game.Score != "106 – 100" || page.Detail.Game.Status != "Final" || page.Detail.Feed.Kind != domain.Schedule || !page.Detail.Feed.FetchedAt.Equal(now.Add(-30*time.Second)) {
			t.Fatalf("newest matching basic game must win independent of snapshot order: %+v", page.Detail)
		}
		if len(page.Detail.Stats) != 0 || len(page.Detail.Lines) != 0 || len(page.Detail.Notes) != 0 {
			t.Fatal("older detail facts inherited the newer basic snapshot's clocks")
		}
	}
}

func TestNewerDetailsRetainOwnOptionalFactsAndUnrelatedDetailsNeverReplaceGame(t *testing.T) {
	now := time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC)
	q := Query{League: "nba", Tab: domain.Detail, Event: "90001", Date: "2026-12-02", Timezone: "America/New_York"}
	g := detailTestGame()
	newDetail := detailTestSnapshot(domain.Detail, "fresh", g, now)
	oldBasic := detailTestSnapshot(domain.Scores, "stale", g, now.Add(-time.Minute))
	page := makePage(domain.Settings{}, []domain.Snapshot{oldBasic, newDetail}, q, now, false, false)
	if page.Detail == nil || page.Detail.Feed.Kind != domain.Detail || len(page.Detail.Stats) != 1 || len(page.Detail.Lines) != 1 || len(page.Detail.Notes) != 1 {
		t.Fatal("newer matching detail should retain its own optional facts and provenance")
	}
	unrelated := newDetail
	other := *newDetail.Data.Detail
	other.Game.ID = "different-game"
	unrelated.Data.Detail = &other
	page = makePage(domain.Settings{}, []domain.Snapshot{unrelated, oldBasic}, q, now, false, false)
	if page.Detail == nil || page.Detail.Game.ID != q.Event || page.Detail.Feed.Kind != domain.Scores || len(page.Detail.Stats) != 0 {
		t.Fatal("unrelated details replaced the requested cached game")
	}
}
