package sports

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

type espnStat struct {
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	DisplayName  string   `json:"displayName"`
	DisplayValue string   `json:"displayValue"`
	Value        *float64 `json:"value"`
}
type espnStandingEntry struct {
	Team  espnTeam   `json:"team"`
	Rank  *int       `json:"rank"`
	Stats []espnStat `json:"stats"`
}
type espnStanding struct {
	Season            json.RawMessage     `json:"season"`
	SeasonDisplayName string              `json:"seasonDisplayName"`
	Entries           []espnStandingEntry `json:"entries"`
}
type espnStandingParent struct {
	ID                espnScalar `json:"id"`
	Name, DisplayName string
	Standings         *espnStanding       `json:"standings"`
	Entries           []espnStandingEntry `json:"entries"`
	Season            json.RawMessage     `json:"season"`
	SeasonDisplayName string              `json:"seasonDisplayName"`
}

func espnStandColumns(l League) []Column {
	if l.Sport == "soccer" {
		return []Column{{"gamesPlayed", "GP"}, {"wins", "W"}, {"draws", "D"}, {"losses", "L"}, {"pointDifferential", "GD"}, {"points", "PTS"}}
	}
	if l.ID == "nfl" {
		return []Column{{"wins", "W"}, {"losses", "L"}, {"ties", "T"}, {"winPercent", "PCT"}}
	}
	return []Column{{"wins", "W"}, {"losses", "L"}, {"winPercent", "PCT"}, {"gamesBehind", "GB"}}
}
func espnStatKeys(key string) []string {
	switch key {
	case "gamesPlayed":
		return []string{"gamesPlayed", "eventsPlayed", "played"}
	case "draws":
		return []string{"draws", "ties"}
	case "points":
		return []string{"points", "leaguePoints"}
	case "pointDifferential":
		return []string{"pointDifferential", "goalDifference", "differential"}
	case "winPercent":
		return []string{"winPercent", "winningPercentage", "winPercentage", "percent"}
	default:
		return []string{key}
	}
}
func espnFindStat(stats []espnStat, keys []string) *espnStat {
	for _, key := range keys {
		for i := range stats {
			if stats[i].Name == key {
				return &stats[i]
			}
		}
	}
	return nil
}
func espnStatValue(stats []espnStat, key string) string {
	v := espnFindStat(stats, espnStatKeys(key))
	if v == nil {
		return "—"
	}
	if s := espnText(v.DisplayValue, 48); s != "" {
		return s
	}
	if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) || math.Abs(*v.Value) > 1000000 {
		return "—"
	}
	return strconv.FormatFloat(*v.Value, 'f', -1, 64)
}
func espnStandingRank(e espnStandingEntry, l League) int {
	if e.Rank != nil && *e.Rank > 0 && *e.Rank < 1000 {
		return *e.Rank
	}
	keys := []string{"rank", "order"}
	if l.ID == "nba" || l.ID == "mlb" || l.ID == "nfl" {
		keys = append(keys, "playoffSeed")
	}
	for _, key := range keys {
		v := espnFindStat(e.Stats, []string{key})
		if v != nil && v.Value != nil && *v.Value > 0 && *v.Value < 1000 && float64(int(*v.Value)) == *v.Value {
			return int(*v.Value)
		}
	}
	return 0
}
func (p *ESPN) standings(ctx context.Context, l League) (Data, error) {
	body, err := p.requests.Get(ctx, "https://site.api.espn.com/apis/v2/sports/"+l.Sport+"/"+l.Slug+"/standings")
	if err != nil {
		return Data{}, err
	}
	table, err := espnParseStandings(body, l)
	if err != nil {
		return Data{}, err
	}
	return Data{Source: "ESPN", Coverage: "Current provider standings; season labels belong to each actual table", Complete: true, Table: &table}, nil
}
func espnParseStandings(body []byte, l League) (Table, error) {
	var raw struct {
		Children  []espnStandingParent `json:"children"`
		Standings []espnStandingParent `json:"standings"`
	}
	if espnJSON(body, &raw) != nil {
		return Table{}, espnInvalid()
	}
	parents := raw.Children
	if parents == nil {
		parents = raw.Standings
	}
	if len(parents) == 0 || len(parents) > 32 {
		return Table{}, espnInvalid()
	}
	table := Table{Columns: espnStandColumns(l)}
	seen := map[string]bool{}
	groupNames := map[string]bool{}
	seasons := []string{}
	total := 0
	for _, parent := range parents {
		standing := parent.Standings
		if standing == nil && parent.Entries != nil {
			standing = &espnStanding{Entries: parent.Entries, Season: parent.Season, SeasonDisplayName: parent.SeasonDisplayName}
		}
		if standing == nil || standing.Entries == nil || len(standing.Entries) > 256 {
			return Table{}, espnInvalid()
		}
		name := espnText(parent.DisplayName, 160)
		if name == "" {
			name = espnText(parent.Name, 160)
		}
		if name == "" {
			name = "Standings"
		}
		if groupNames[name] {
			return Table{}, espnInvalid()
		}
		groupNames[name] = true
		season := espnText(standing.SeasonDisplayName, 64)
		if season == "" && len(standing.Season) > 0 {
			var scalar espnScalar
			if json.Unmarshal(standing.Season, &scalar) == nil {
				season = espnText(string(scalar), 64)
			}
		}
		if season != "" {
			name += " · " + season
			if !containsESPN(seasons, season) {
				seasons = append(seasons, season)
			}
		}
		group := StandingGroup{Name: name, Rows: []StandingRow{}}
		seed := false
		for _, entry := range standing.Entries {
			total++
			if total > 256 || len(entry.Stats) > 128 {
				return Table{}, espnInvalid()
			}
			team, err := espnNormalizeTeam(entry.Team)
			if err != nil || seen[team.ID] {
				return Table{}, espnInvalid()
			}
			seen[team.ID] = true
			row := StandingRow{Team: team, Rank: espnStandingRank(entry, l)}
			if entry.Rank == nil && espnFindStat(entry.Stats, []string{"playoffSeed"}) != nil && l.Sport != "soccer" {
				seed = true
			}
			for _, column := range table.Columns {
				row.Values = append(row.Values, espnStatValue(entry.Stats, column.Key))
			}
			group.Rows = append(group.Rows, row)
		}
		if seed {
			group.Name += " · Playoff seeds"
		}
		sort.SliceStable(group.Rows, func(i, j int) bool {
			a, b := group.Rows[i].Rank, group.Rows[j].Rank
			if a == b {
				return false
			}
			if a == 0 {
				return false
			}
			if b == 0 {
				return true
			}
			return a < b
		})
		table.Groups = append(table.Groups, group)
	}
	if total == 0 {
		return Table{}, espnInvalid()
	}
	table.Season = strings.Join(seasons, " / ")
	return table, nil
}
func containsESPN(values []string, v string) bool {
	for _, s := range values {
		if s == v {
			return true
		}
	}
	return false
}
