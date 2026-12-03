package sports

import (
	domain "app/sports"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Query struct {
	League   string `json:"league"`
	Tab      string `json:"tab"`
	Date     string `json:"date"`
	Filter   string `json:"filter"`
	Team     string `json:"team"`
	Event    string `json:"event"`
	Timezone string `json:"timezone"`
	Scenario string `json:"scenario"`
	From     string `json:"from"`
}
type Link struct {
	Label, URL string
	Selected   bool
}
type TeamOption struct {
	ID, Name string
	Selected bool
}
type FeedView struct {
	League, Kind, State, Label, Source, Updated, Coverage, Message string
	AsOfMillis, FreshUntil, ExpiresAt                              int64
	FetchedAt                                                      time.Time
	Usable, Empty                                                  bool
}
type GameView struct {
	ID, League, Home, Away, HomeAbbreviation, AwayAbbreviation, HomeURL, AwayURL, Score, When, Status, URL, Venue, Broadcast string
	HomeFavorite, AwayFavorite                                                                                               bool
	Feed                                                                                                                     FeedView
}
type GameGroup struct {
	Label string
	Games []GameView
}
type StandingView struct {
	Feed  FeedView
	Table domain.Table
}
type DetailView struct {
	Feed         FeedView
	Game         GameView
	Notes        []string
	Stats, Lines []domain.Stat
}
type Page struct {
	Query                                                                                                                                                                            Query
	Demo, CanManage, Following, CanLoad, HasGames, ShowSourceDetails                                                                                                                 bool
	Date, DateLabel, AsOfLabel, TodayURL, PreviousURL, NextURL, RefreshURL, BaseURL, LoadURL, ReturnURL, ReturnLabel, Heading, Description, Status, LoadLabel, EmptyMessage, Updated string
	Leagues, Tabs, Filters                                                                                                                                                           []Link
	ExploreLeagues                                                                                                                                                                   []Link
	Teams                                                                                                                                                                            []TeamOption
	Groups                                                                                                                                                                           []GameGroup
	Feeds                                                                                                                                                                            []FeedView
	Standings                                                                                                                                                                        *StandingView
	Detail                                                                                                                                                                           *DetailView
}

func ViewURL(q Query, demo bool) string {
	base := "/sports"
	if demo {
		base = "/preview/sports"
	}
	values := url.Values{}
	for k, v := range map[string]string{"league": q.League, "tab": q.Tab, "date": q.Date, "filter": q.Filter, "team": q.Team, "event": q.Event, "scenario": q.Scenario, "from": q.From} {
		if v != "" {
			values.Set(k, v)
		}
	}
	if encoded := values.Encode(); encoded != "" {
		return base + "?" + encoded
	}
	return base
}
func millis(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.UnixMilli()
}
func leagueName(id string) string {
	if l, ok := domain.FindLeague(id); ok {
		return l.Name
	}
	return id
}
func feedView(s domain.Snapshot, now time.Time, zone *time.Location) FeedView {
	if l, ok := domain.FindLeague(s.Request.League); ok && s.Request.Kind == domain.Standings && !l.Standings {
		s.State = "unsupported"
	}
	out := FeedView{League: leagueName(s.Request.League), Kind: s.Request.Kind, State: s.State, Source: s.Data.Source, Coverage: s.Data.Coverage, AsOfMillis: now.UnixMilli(), FreshUntil: millis(s.FreshUntil), ExpiresAt: millis(s.ExpiresAt), Usable: s.State == "fresh" || s.State == "stale"}
	if out.Source == "" {
		if l, ok := domain.FindLeague(s.Request.League); ok {
			out.Source = l.Source
		}
	}
	if s.FetchedAt != nil {
		out.FetchedAt = *s.FetchedAt
		out.Updated = s.FetchedAt.In(zone).Format("Jan 2, 3:04 PM MST")
	}
	switch s.State {
	case "fresh":
		out.Label = "Updated"
	case "stale":
		out.Label = "Out of date"
		out.Message = "Saved data is out of date. Refresh the view to check for an update."
	case "unsupported":
		out.Label = "Not supported"
		out.Message = "Standings are not supported for this league."
	case "expired":
		out.Label = "Expired"
		out.Message = "The saved data has expired. Load an update to check again."
	case "unavailable":
		out.Label = "Unavailable"
		out.Message = "This source could not be updated. Other leagues remain available."
	default:
		out.Label = "Not loaded"
		out.Message = "No saved update is available for this view. Load data to request a shared update."
	}
	if out.Usable && len(s.Data.Games) == 0 && s.Request.Kind == domain.Scores {
		out.Empty = s.State == "fresh" && s.Data.Complete
		if out.Empty {
			out.Message = "No games returned for this date."
		} else {
			out.Message = "No games are listed in this saved response. Coverage may be incomplete."
		}
	}
	if out.Usable && len(s.Data.Games) == 0 && s.Request.Kind == domain.Schedule {
		out.Message = "No games are listed in this schedule. Unpublished games may be missing."
	}
	return out
}
func gameView(g domain.Game, f FeedView, q Query, settings domain.Settings, demo bool, zone *time.Location) GameView {
	out := GameView{ID: g.ID, League: leagueName(g.League), Home: g.Home.Name, Away: g.Away.Name, HomeAbbreviation: g.Home.Abbreviation, AwayAbbreviation: g.Away.Abbreviation, HomeFavorite: slices.Contains(settings.Favorites, g.League+":"+g.Home.ID), AwayFavorite: slices.Contains(settings.Favorites, g.League+":"+g.Away.ID), Feed: f, Venue: g.Venue, Broadcast: g.Broadcast}
	detail := q
	detail.From = q.League
	if q.Tab == domain.Schedule {
		detail.From = "schedule"
	}
	if detail.From == "" {
		detail.From = "following"
	}
	detail.League, detail.Tab, detail.Event = g.League, domain.Detail, g.ID
	out.URL = ViewURL(detail, demo)
	team := q
	team.League, team.Tab, team.Event, team.From = g.League, domain.Schedule, "", ""
	team.Team = g.Home.ID
	out.HomeURL = ViewURL(team, demo)
	team.Team = g.Away.ID
	out.AwayURL = ViewURL(team, demo)
	if g.TimeKnown && !g.StartAt.IsZero() {
		out.When = g.StartAt.In(zone).Format("3:04 PM MST")
		if q.Tab == domain.Schedule || q.Tab == domain.Detail {
			out.When = g.StartAt.In(zone).Format("Mon, Jan 2, 2006 · 3:04 PM MST")
		}
	} else {
		out.When = "Time TBD"
		if g.Date != "" && (q.Tab == domain.Schedule || q.Tab == domain.Detail) {
			out.When = g.Date + " · Time TBD"
		}
	}
	if g.Status == "scheduled" {
		out.Score = out.When
		if q.Tab == domain.Detail && g.TimeKnown && !g.StartAt.IsZero() {
			out.Score = g.StartAt.In(zone).Format("3:04 PM MST")
		}
	} else {
		home, away := "—", "—"
		if g.HomeScore != nil {
			home = strconv.Itoa(*g.HomeScore)
		}
		if g.AwayScore != nil {
			away = strconv.Itoa(*g.AwayScore)
		}
		out.Score = home + " – " + away
	}
	labels := map[string]string{"scheduled": "Scheduled", "live": "Live", "intermission": "Intermission", "final": "Final", "postponed": "Postponed", "canceled": "Canceled", "unknown": "Status unknown"}
	out.Status = labels[g.Status]
	if g.Status == "live" || g.Status == "intermission" {
		parts := []string{}
		if g.Period != "" {
			parts = append(parts, g.Period)
		}
		if g.Clock != "" {
			parts = append(parts, g.Clock)
		}
		if len(parts) > 0 {
			out.Status = strings.Join(parts, " · ")
			if g.Status == "intermission" {
				out.Status = "Intermission · " + out.Status
			}
		}
	} else if g.StatusText != "" {
		out.Status = g.StatusText
	}
	if f.State == "stale" {
		out.Status = "Saved · " + out.Status
	}
	return out
}

// Prefer the most recently retrieved matching game. On a tied retrieval, a
// successful fresh feed is safer than one retained after a provider failure.
func newerFeed(candidate, current FeedView) bool {
	return candidate.FetchedAt.After(current.FetchedAt) || candidate.FetchedAt.Equal(current.FetchedAt) && candidate.State == "fresh" && current.State != "fresh"
}

func makePage(settings domain.Settings, snapshots []domain.Snapshot, q Query, now time.Time, canManage, demo bool) Page {
	if q.Tab == "" {
		q.Tab = domain.Scores
	}
	if q.Filter == "" {
		q.Filter = "all"
	}
	zone, e := time.LoadLocation(q.Timezone)
	if e != nil {
		zone = time.UTC
		q.Timezone = "UTC"
	}
	if q.Date == "" {
		q.Date = now.In(zone).Format("2006-01-02")
	}
	p := Page{Query: q, Demo: demo, CanManage: canManage, Following: q.League == "", Date: q.Date, DateLabel: now.In(zone).Format("Monday, January 2"), AsOfLabel: now.In(zone).Format("Monday, January 2 · 3:04 PM MST"), BaseURL: "/sports", LoadLabel: "Load data", Heading: leagueName(q.League), Description: "Saved scores from NHL and ESPN.", EmptyMessage: "No saved games match this view."}
	if demo {
		p.BaseURL = "/preview/sports"
	}
	p.LoadURL = p.BaseURL + "/load"
	p.RefreshURL = ViewURL(q, demo)
	p.CanLoad = q.League != "" || len(settings.Followed) > 0
	if p.Following {
		p.Heading = "Following"
		p.Description = "Your teams, together. Saved scores from NHL and ESPN."
		if len(settings.Followed) == 0 {
			p.EmptyMessage = "No leagues are followed yet. Choose leagues in Manage following to build your household view."
			if !canManage {
				p.EmptyMessage = "No leagues are followed yet. Ask a household administrator to choose followed leagues."
			}
		}
	}
	if date, e := time.Parse("2006-01-02", q.Date); e == nil {
		if q.Tab == domain.Scores {
			p.DateLabel = date.Format("Monday, January 2")
		}
		selected := q
		selected.Date = date.AddDate(0, 0, -1).Format("2006-01-02")
		p.PreviousURL = ViewURL(selected, demo)
		selected.Date = date.AddDate(0, 0, 1).Format("2006-01-02")
		p.NextURL = ViewURL(selected, demo)
	}
	today := q
	today.Date = now.In(zone).Format("2006-01-02")
	p.TodayURL = ViewURL(today, demo)
	following := q
	following.League, following.Tab, following.Team, following.Event, following.From = "", domain.Scores, "", "", ""
	p.Leagues = append(p.Leagues, Link{"Following", ViewURL(following, demo), p.Following})
	for _, l := range domain.Leagues {
		item := q
		item.League, item.Tab, item.Team, item.Event, item.From = l.ID, domain.Scores, "", "", ""
		label := l.Name
		if l.ID == "mens-college-basketball" {
			label = "NCAA Basketball"
		}
		p.Leagues = append(p.Leagues, Link{label, ViewURL(item, demo), q.League == l.ID})
		p.ExploreLeagues = append(p.ExploreLeagues, Link{l.Name, l.ID, q.League == l.ID || q.League == "" && l.ID == "nhl"})
	}
	if q.League != "" {
		for _, t := range []struct{ id, label string }{{domain.Scores, "Scores"}, {domain.Standings, "Standings"}, {domain.Schedule, "Team schedule"}} {
			item := q
			item.Tab, item.Event, item.From = t.id, "", ""
			p.Tabs = append(p.Tabs, Link{t.label, ViewURL(item, demo), q.Tab == t.id})
		}
	}
	for _, filter := range []struct{ id, label string }{{"all", "All games"}, {"live", "Live"}, {"favorites", "Favorites"}} {
		item := q
		item.Filter = filter.id
		p.Filters = append(p.Filters, Link{filter.label, ViewURL(item, demo), q.Filter == filter.id})
	}
	if q.Tab == domain.Detail {
		back := q
		back.Tab, back.Event, back.From = domain.Scores, "", ""
		if q.From == "schedule" {
			back.Tab = domain.Schedule
			p.ReturnLabel = "Back to team schedule"
		} else if q.From == "following" {
			back.League = ""
		} else if _, ok := domain.FindLeague(q.From); ok {
			back.League = q.From
		}
		p.ReturnURL = ViewURL(back, demo)
		if p.ReturnLabel == "" {
			p.ReturnLabel = "Back to scores"
		}
		p.Heading = "Game details"
		p.Description = "Saved game data. Optional details appear only when supplied by the source."
	}
	if q.Tab == domain.Standings {
		p.Heading = leagueName(q.League) + " standings"
		p.Description = "Provider standings order and season. Missing values remain unknown."
		p.EmptyMessage = "No saved standings are available for this league. Load data to request an update."
		if l, ok := domain.FindLeague(q.League); ok && !l.Standings {
			p.CanLoad = false
			p.EmptyMessage = "Standings are not supported for this league."
		}
	}
	if q.Tab == domain.Schedule {
		p.Heading = leagueName(q.League) + " team schedule"
		p.Description = "Listed games in the next 35 days. Unpublished fixtures may be missing."
		p.EmptyMessage = "No saved games are listed for this team. Unpublished fixtures may be missing."
		if q.Team == "" {
			p.LoadLabel = "Load team list"
		}
	}
	type candidate struct {
		game domain.Game
		feed FeedView
	}
	games := []candidate{}
	seen := map[string]int{}
	var oldest time.Time
	for _, s := range snapshots {
		f := feedView(s, now, zone)
		if s.Request.Kind == domain.Catalog {
			if !f.Usable {
				continue
			}
			for _, t := range s.Data.Teams {
				p.Teams = append(p.Teams, TeamOption{t.ID, t.Name, t.ID == q.Team})
			}
			continue
		}
		p.Feeds = append(p.Feeds, f)
		if f.State != "fresh" {
			p.ShowSourceDetails = true
		}
		if s.FetchedAt != nil && (oldest.IsZero() || s.FetchedAt.Before(oldest)) {
			oldest = *s.FetchedAt
			p.Updated = f.Updated
		}
		if !f.Usable {
			continue
		}
		switch s.Request.Kind {
		case domain.Standings:
			if s.Data.Table != nil {
				p.Standings = &StandingView{f, *s.Data.Table}
			}
		case domain.Detail:
			if s.Data.Detail != nil && s.Data.Detail.Game.ID == q.Event && s.Data.Detail.Game.League == q.League && (p.Detail == nil || newerFeed(f, p.Detail.Feed)) {
				p.Detail = &DetailView{Feed: f, Game: gameView(s.Data.Detail.Game, f, q, settings, demo, zone), Notes: s.Data.Detail.Notes, Stats: s.Data.Detail.Stats, Lines: s.Data.Detail.Lines}
			}
		case domain.Scores, domain.Schedule:
			for _, g := range s.Data.Games {
				key := g.League + ":" + g.ID
				if index, exists := seen[key]; exists {
					if newerFeed(f, games[index].feed) {
						games[index] = candidate{g, f}
					}
					continue
				}
				seen[key] = len(games)
				games = append(games, candidate{g, f})
			}
		}
	}
	sort.SliceStable(p.Teams, func(i, j int) bool { return p.Teams[i].Name < p.Teams[j].Name })
	sort.SliceStable(games, func(i, j int) bool {
		a, b := games[i].game, games[j].game
		if a.StartAt.Equal(b.StartAt) {
			return a.League+":"+a.ID < b.League+":"+b.ID
		}
		return a.StartAt.Before(b.StartAt)
	})
	groups := []GameGroup{{Label: "Live"}, {Label: "Upcoming"}, {Label: "Completed"}, {Label: "Other updates"}}
	for _, item := range games {
		g, f := item.game, item.feed
		v := gameView(g, f, q, settings, demo, zone)
		if q.Tab == domain.Detail {
			if g.ID == q.Event && g.League == q.League && (p.Detail == nil || newerFeed(f, p.Detail.Feed)) {
				// Statistics/notes from an older detail response do not inherit
				// this newer basic game's retrieval or expiry window.
				p.Detail = &DetailView{Feed: f, Game: v}
			}
			continue
		}
		if q.Tab == domain.Scores && q.Filter == "favorites" && !v.HomeFavorite && !v.AwayFavorite {
			continue
		}
		isLive := g.Status == "live" || g.Status == "intermission"
		if q.Tab == domain.Scores && q.Filter == "live" && !isLive {
			continue
		}
		index := 3
		switch {
		case isLive:
			index = 0
		case g.Status == "scheduled":
			index = 1
		case g.Status == "final":
			index = 2
		}
		groups[index].Games = append(groups[index].Games, v)
	}
	for _, g := range groups {
		if len(g.Games) > 0 {
			p.Groups = append(p.Groups, g)
			p.HasGames = true
		}
	}
	if q.Tab == domain.Schedule && q.Team == "" {
		p.EmptyMessage = "Choose a team from the saved team list to view its listed schedule."
	}
	if q.Tab == domain.Detail && p.Detail == nil {
		p.EmptyMessage = "No saved details are available for this game. Load data to request an update."
	}
	return p
}
