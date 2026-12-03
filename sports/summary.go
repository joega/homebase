package sports

import (
	"app/today"
	"context"
	"go.laravel.com/date"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// TodaySummary reads the same independent household-day snapshots. A partial
// or failed league never prevents another league's saved game from appearing.
func (s *Service) TodaySummary(ctx context.Context, timezone string) (today.Snapshot, []today.Game, []today.SportsFeed, string, error) {
	settings, e := CurrentSettings(ctx)
	if e != nil {
		return today.Snapshot{}, nil, nil, "", e
	}
	none := today.Snapshot{State: today.NotConnected}
	if len(settings.Followed) == 0 {
		return none, nil, nil, "Choose followed leagues and favorite teams in Sports to build this summary.", nil
	}
	now := date.Now(ctx)
	zone, e := time.LoadLocation(timezone)
	if e != nil {
		return today.Snapshot{}, nil, nil, "", e
	}
	requests := []Request{}
	for _, l := range settings.Followed {
		requests = append(requests, Request{Kind: Scores, League: l, Date: now.In(zone).Format("2006-01-02"), Timezone: timezone})
	}
	snapshots, e := s.Read(ctx, requests)
	if e != nil {
		return today.Snapshot{}, nil, nil, "", e
	}
	games := []today.Game{}
	feeds := []today.SportsFeed{}
	envelope := today.Snapshot{State: today.Unavailable}
	message := "Favorite-team games from followed leagues."
	if len(settings.Favorites) == 0 {
		message = "Choose favorite teams in Sports settings to include their games here."
	}
	for _, v := range snapshots {
		l, _ := FindLeague(v.Request.League)
		f := today.SportsFeed{League: l.Name, State: v.State, Source: v.Data.Source, AsOfMillis: now.UnixMilli(), Message: "Saved games are not available; open Sports to request an update."}
		if f.Source == "" {
			f.Source = l.Source
		}
		if v.FetchedAt != nil {
			f.Updated = v.FetchedAt.In(zone).Format("Jan 2, 3:04 PM MST")
		}
		if v.FreshUntil != nil {
			f.FreshUntil = v.FreshUntil.UnixMilli()
		}
		if v.ExpiresAt != nil {
			f.ExpiresAt = v.ExpiresAt.UnixMilli()
		}
		found := false
		if v.State == "fresh" || v.State == "stale" {
			f.Message = "Saved provider listings may be incomplete."
			for _, g := range v.Data.Games {
				if !slices.Contains(settings.Favorites, g.League+":"+g.Home.ID) && !slices.Contains(settings.Favorites, g.League+":"+g.Away.ID) {
					continue
				}
				found = true
				when := "Time TBD"
				if g.TimeKnown {
					when = g.StartAt.In(zone).Format("3:04 PM MST")
				}
				status := g.StatusText
				if status == "" {
					status = g.Status
				}
				if v.State == "stale" {
					status = "Saved · " + status
				}
				score := ""
				if g.Status != "scheduled" {
					home, away := "—", "—"
					if g.HomeScore != nil {
						home = strconv.Itoa(*g.HomeScore)
					}
					if g.AwayScore != nil {
						away = strconv.Itoa(*g.AwayScore)
					}
					score = home + " – " + away
				}
				values := url.Values{"league": {g.League}, "tab": {Detail}, "event": {g.ID}, "date": {v.Request.Date}, "from": {"following"}}
				games = append(games, today.Game{Home: g.Home.Abbreviation, Away: g.Away.Abbreviation, Time: when, League: l.Name, URL: "/sports?" + values.Encode(), Score: score, Status: status, Source: f.Source, Updated: f.Updated, State: v.State, AsOfMillis: now.UnixMilli(), FreshUntil: f.FreshUntil, ExpiresAt: f.ExpiresAt})
			}
			if found {
				f.Message = "Saved favorite-team games."
			} else if len(settings.Favorites) == 0 {
				f.Message = "No favorite teams selected."
			} else if v.State == "fresh" && v.Data.Complete {
				f.Message = "No favorite-team games listed for this household date."
				f.ConfirmedEmpty = true
			} else if v.State == "stale" {
				f.Message = "Out of date. Favorite-team schedules cannot be confirmed."
			}
			if v.FetchedAt != nil && v.FreshUntil != nil && v.ExpiresAt != nil {
				if envelope.State != today.Ready || v.ExpiresAt.After(envelope.ExpiresAt) {
					fresh := *v.FreshUntil
					if !fresh.After(*v.FetchedAt) {
						fresh = v.FetchedAt.Add(time.Millisecond)
					}
					envelope = today.Snapshot{State: today.Ready, Source: "Saved sports sources", ObservedAt: *v.FetchedAt, FreshUntil: fresh, ExpiresAt: *v.ExpiresAt}
				}
			}
		}
		feeds = append(feeds, f)
	}
	if len(games) > 4 {
		games = games[:4]
		message += " More listed games in Sports."
	}
	return envelope, games, feeds, message, nil
}
