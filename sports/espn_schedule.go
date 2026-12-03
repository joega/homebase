package sports

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

func espnSeason(l League, day time.Time) int {
	y, m, _ := day.Date()
	switch l.ID {
	case "nba", "mens-college-basketball":
		if m >= 7 {
			return y + 1
		}
	case "nfl", "college-football":
		if m <= 2 {
			return y - 1
		}
	case "eng.1":
		if m < 7 {
			return y - 1
		}
	}
	return y
}

func (p *ESPN) schedule(ctx context.Context, r Request, l League, now time.Time) (Data, error) {
	if !espnNumeric.MatchString(r.ID) || now.IsZero() {
		return Data{}, espnInvalid()
	}
	zone := time.UTC
	var err error
	if r.Timezone != "" {
		zone, err = time.LoadLocation(r.Timezone)
		if err != nil || r.Timezone == "Local" {
			return Data{}, espnInvalid()
		}
	}
	local := now.In(zone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 35)
	years := []int{espnSeason(l, start)}
	if y := espnSeason(l, end.AddDate(0, 0, -1)); y != years[0] {
		years = append(years, y)
	}
	out := Data{Source: "ESPN", Complete: false, Coverage: "Next 35 days · " + start.Format("2006-01-02") + " through " + end.AddDate(0, 0, -1).Format("2006-01-02") + " · " + zone.String() + ". Listed provider schedule; unpublished phases or fixtures may be missing.", Games: []Game{}}
	seen := map[string]Game{}
	admit := func(games []Game) error {
		for _, g := range games {
			if g.Home.ID != r.ID && g.Away.ID != r.ID {
				return espnInvalid()
			}
			date := g.StartAt.In(zone).Format("2006-01-02")
			if !g.TimeKnown {
				date = g.Date
			}
			if date < start.Format("2006-01-02") || date >= end.Format("2006-01-02") {
				continue
			}
			g.Date = date
			seen[g.ID] = g
			if len(seen) > 256 {
				return espnInvalid()
			}
		}
		return nil
	}
	for _, year := range years {
		phases := []int{2, 3, 1}
		if l.Sport == "soccer" {
			phases = []int{0}
		}
		for _, phase := range phases {
			q := url.Values{"season": {strconv.Itoa(year)}}
			if phase == 0 {
				q.Set("fixture", "true")
			} else {
				q.Set("seasontype", strconv.Itoa(phase))
			}
			body, e := p.requests.Get(ctx, espnBase(l)+"/teams/"+r.ID+"/schedule?"+q.Encode())
			if e != nil {
				return Data{}, e
			}
			var raw struct {
				Team            *espnTeam                 `json:"team"`
				RequestedSeason *struct{ Year, Type int } `json:"requestedSeason"`
				Events          json.RawMessage           `json:"events"`
			}
			if espnJSON(body, &raw) != nil {
				return Data{}, espnInvalid()
			}
			games, _, e := espnParseEvents(body, l, 257)
			if e != nil {
				return Data{}, e
			}
			if raw.Team == nil {
				if len(games) > 0 {
					return Data{}, espnInvalid()
				}
			} else if string(raw.Team.ID) != r.ID {
				return Data{}, espnInvalid()
			}
			if raw.RequestedSeason == nil {
				if len(games) > 0 {
					return Data{}, espnInvalid()
				}
			} else if raw.RequestedSeason.Year != year || phase != 0 && raw.RequestedSeason.Type != phase {
				// Soccer fixture=true may return next season despite an explicit
				// historical season query. Do not admit that unrequested phase;
				// the separately validated next-event hint below is only partial.
				if l.Sport == "soccer" {
					out.Coverage += " Requested fixture season was not published."
					continue
				}
				return Data{}, espnInvalid()
			}
			if err := admit(games); err != nil {
				return Data{}, err
			}
		}
	}
	if l.Sport == "soccer" {
		games, err := p.soccerHint(ctx, r, l)
		if err != nil {
			return Data{}, err
		}
		if err = admit(games); err != nil {
			return Data{}, err
		}
		out.Coverage += " Includes an explicitly partial next-event hint."
	}
	for _, g := range seen {
		out.Games = append(out.Games, g)
	}
	espnSortGames(out.Games)
	return out, nil
}

func (p *ESPN) soccerHint(ctx context.Context, r Request, l League) ([]Game, error) {
	body, err := p.requests.Get(ctx, espnBase(l)+"/teams/"+r.ID)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Team *struct {
			ID        espnScalar
			NextEvent json.RawMessage
		}
	}
	if espnJSON(body, &raw) != nil || raw.Team == nil || string(raw.Team.ID) != r.ID || len(raw.Team.NextEvent) == 0 {
		return nil, espnInvalid()
	}
	board, err := json.Marshal(struct {
		Events json.RawMessage `json:"events"`
	}{raw.Team.NextEvent})
	if err != nil {
		return nil, espnInvalid()
	}
	games, _, err := espnParseEvents(board, l, 9)
	if err != nil {
		return nil, err
	}
	out := []Game{}
	for _, game := range games {
		if game.Home.ID != r.ID && game.Away.ID != r.ID {
			return nil, espnInvalid()
		}
		if game.Status == "scheduled" || game.Status == "live" || game.Status == "intermission" {
			out = append(out, game)
		}
	}
	return out, nil
}
