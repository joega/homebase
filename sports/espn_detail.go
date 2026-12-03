package sports

import (
	"context"
	"net/url"
	"strconv"
)

func (p *ESPN) detail(ctx context.Context, r Request, l League) (Data, error) {
	if !espnNumeric.MatchString(r.ID) {
		return Data{}, espnInvalid()
	}
	body, err := p.requests.Get(ctx, espnBase(l)+"/summary?"+url.Values{"event": {r.ID}}.Encode())
	if err != nil {
		return Data{}, err
	}
	var raw struct {
		Header *struct {
			ID           espnScalar
			TimeValid    *bool
			Competitions []espnCompetition
			League       struct {
				ID   espnScalar
				Slug string
			}
		}
		Boxscore struct {
			Teams []struct {
				Team       espnTeam
				Statistics []espnStat
			}
		}
	}
	if espnJSON(body, &raw) != nil || raw.Header == nil || string(raw.Header.ID) != r.ID || !espnLeagueMatches(raw.Header.League.ID, raw.Header.League.Slug, l) {
		return Data{}, espnInvalid()
	}
	game, c, err := espnGame(espnEvent{ID: raw.Header.ID, TimeValid: raw.Header.TimeValid, Competitions: raw.Header.Competitions}, l.ID)
	if err != nil {
		return Data{}, err
	}
	detail := GameDetail{Game: game}
	if len(c.Notes) > 8 || len(raw.Boxscore.Teams) > 2 {
		return Data{}, espnInvalid()
	}
	for _, note := range c.Notes {
		v := espnText(note.Headline, 300)
		if v == "" {
			v = espnText(note.Text, 300)
		}
		if v != "" {
			detail.Notes = append(detail.Notes, v)
		}
	}
	bySide := map[string]map[string]string{}
	order := []string{}
	labels := map[string]string{}
	for _, side := range raw.Boxscore.Teams {
		if string(side.Team.ID) != game.Home.ID && string(side.Team.ID) != game.Away.ID || len(side.Statistics) > 128 {
			return Data{}, espnInvalid()
		}
		id := string(side.Team.ID)
		if _, ok := bySide[id]; ok {
			return Data{}, espnInvalid()
		}
		values := map[string]string{}
		for _, stat := range side.Statistics {
			key := espnText(stat.Name, 64)
			value := espnText(stat.DisplayValue, 64)
			label := espnText(stat.Label, 80)
			if label == "" {
				label = espnText(stat.DisplayName, 80)
			}
			if label == "" {
				label = key
			}
			if key == "" || value == "" {
				continue
			}
			if _, exists := labels[key]; !exists {
				order = append(order, key)
				labels[key] = label
			}
			values[key] = value
		}
		bySide[id] = values
	}
	for _, key := range order {
		home, hok := bySide[game.Home.ID][key]
		away, aok := bySide[game.Away.ID][key]
		if hok && aok {
			detail.Stats = append(detail.Stats, Stat{Label: labels[key], Home: home, Away: away})
			if len(detail.Stats) == 16 {
				break
			}
		}
	}
	var h, a *espnCompetitor
	for i := range c.Competitors {
		if c.Competitors[i].HomeAway == "home" {
			h = &c.Competitors[i]
		} else {
			a = &c.Competitors[i]
		}
	}
	if h != nil && a != nil && len(h.Lines) > 0 && len(h.Lines) == len(a.Lines) && len(h.Lines) <= 30 {
		for i, home := range h.Lines {
			away := a.Lines[i]
			hs, e := espnScore(home.Value)
			if e != nil {
				return Data{}, e
			}
			as, e := espnScore(away.Value)
			if e != nil {
				return Data{}, e
			}
			if hs == nil || as == nil {
				continue
			}
			period := home.Period
			if period == 0 {
				period = i + 1
			}
			if away.Period != 0 && away.Period != period {
				return Data{}, espnInvalid()
			}
			detail.Lines = append(detail.Lines, Stat{Label: "Period " + strconv.Itoa(period), Home: strconv.Itoa(*hs), Away: strconv.Itoa(*as)})
		}
	}
	return Data{Source: "ESPN", Coverage: "Provider game summary; optional details may be unavailable", Complete: true, Detail: &detail, Games: []Game{game}}, nil
}

// Compile-time shape proof; scheduling remains outside the adapter.
var _ Provider = (*ESPN)(nil)
