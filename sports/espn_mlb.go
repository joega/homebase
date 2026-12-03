package sports

// MLB's ESPN full-season schedule exceeds the shared transport budget. Use a
// bounded official StatsAPI range, retaining ESPN team identities for favorites.
// This explicit translation is adapted from Sportray and was verified against
// both public catalogs during M3; unknown identities fail closed.
import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var mlbESPNByStats = map[string]string{
	"108": "3", "109": "29", "110": "1", "111": "2", "112": "16", "113": "17", "114": "5", "115": "27", "116": "6", "117": "18", "118": "7", "119": "19", "120": "20", "121": "21", "133": "11", "134": "23", "135": "25", "136": "12", "137": "26", "138": "24", "139": "30", "140": "13", "141": "14", "142": "9", "143": "22", "144": "15", "145": "4", "146": "28", "147": "10", "158": "8",
}

type mlbSide struct {
	Team struct {
		ID                 espnScalar
		Name, Abbreviation string
	}
	Score json.RawMessage
}
type mlbTotals struct{ Runs, Hits, Errors *int }
type mlbGame struct {
	GamePk       espnScalar `json:"gamePk"`
	GameDate     string     `json:"gameDate"`
	OfficialDate string     `json:"officialDate"`
	Status       struct {
		AbstractGameState, DetailedState string
		StartTimeTBD                     bool
	}
	Teams     struct{ Home, Away mlbSide }
	Venue     struct{ Name string }
	Linescore struct {
		CurrentInning                     int
		CurrentInningOrdinal, InningState string
		Innings                           []struct {
			Num        int
			Home, Away struct{ Runs *int }
		}
		Teams struct{ Home, Away mlbTotals }
	}
}

func mlbStatus(abstract, detail string) string {
	d := strings.ToLower(detail)
	switch {
	case strings.Contains(d, "postpon") || strings.Contains(d, "suspend") || strings.Contains(d, "delay"):
		return "postponed"
	case strings.Contains(d, "cancel"):
		return "canceled"
	}
	switch strings.ToLower(abstract) {
	case "final":
		return "final"
	case "preview":
		return "scheduled"
	case "live":
		if d == "game over" {
			return "final"
		}
		return "live"
	}
	return "unknown"
}
func mlbTeam(side mlbSide) (Team, error) {
	id, ok := mlbESPNByStats[string(side.Team.ID)]
	if !ok {
		return Team{}, espnInvalid()
	}
	return espnNormalizeTeam(espnTeam{ID: espnScalar(id), DisplayName: side.Team.Name, Abbreviation: side.Team.Abbreviation})
}
func mlbNormalize(raw mlbGame, day string) (Game, error) {
	if !espnNumeric.MatchString(string(raw.GamePk)) {
		return Game{}, espnInvalid()
	}
	home, err := mlbTeam(raw.Teams.Home)
	if err != nil {
		return Game{}, err
	}
	away, err := mlbTeam(raw.Teams.Away)
	if err != nil || home.ID == away.ID {
		return Game{}, espnInvalid()
	}
	start, err := espnInstant(raw.GameDate)
	if err != nil {
		return Game{}, err
	}
	status := mlbStatus(raw.Status.AbstractGameState, raw.Status.DetailedState)
	g := Game{ID: "stats-" + string(raw.GamePk), League: "mlb", Home: home, Away: away, StartAt: start, TimeKnown: !raw.Status.StartTimeTBD, Date: day, Status: status, StatusText: espnText(raw.Status.DetailedState, 160), Venue: espnText(raw.Venue.Name, 160)}
	if raw.OfficialDate != "" && raw.OfficialDate != day {
		return Game{}, espnInvalid()
	}
	if status != "scheduled" {
		g.HomeScore, err = espnScore(raw.Teams.Home.Score)
		if err != nil {
			return Game{}, err
		}
		g.AwayScore, err = espnScore(raw.Teams.Away.Score)
		if err != nil {
			return Game{}, err
		}
		if raw.Linescore.CurrentInning > 0 && raw.Linescore.CurrentInning <= 30 {
			g.Period = strconv.Itoa(raw.Linescore.CurrentInning)
		}
		if status == "live" {
			label := espnText(strings.TrimSpace(raw.Linescore.InningState+" "+raw.Linescore.CurrentInningOrdinal), 48)
			if label != "" {
				g.StatusText = label
			}
		}
	}
	return g, nil
}
func mlbParse(body []byte) ([]Game, map[string]mlbGame, error) {
	var raw struct {
		Dates      json.RawMessage
		TotalGames *int
	}
	if espnJSON(body, &raw) != nil || len(raw.Dates) == 0 || string(raw.Dates) == "null" {
		return nil, nil, espnInvalid()
	}
	var days []struct {
		Date  string
		Games []mlbGame
	}
	if json.Unmarshal(raw.Dates, &days) != nil || days == nil || len(days) > 38 {
		return nil, nil, espnInvalid()
	}
	games := []Game{}
	rawByID := map[string]mlbGame{}
	seenDays := map[string]bool{}
	for _, day := range days {
		d, e := time.Parse("2006-01-02", day.Date)
		if e != nil || d.Format("2006-01-02") != day.Date || seenDays[day.Date] || day.Games == nil {
			return nil, nil, espnInvalid()
		}
		seenDays[day.Date] = true
		for _, item := range day.Games {
			if len(games) >= 256 {
				return nil, nil, espnInvalid()
			}
			game, e := mlbNormalize(item, day.Date)
			if e != nil {
				return nil, nil, e
			}
			if _, exists := rawByID[game.ID]; exists {
				return nil, nil, espnInvalid()
			}
			rawByID[game.ID] = item
			games = append(games, game)
		}
	}
	if raw.TotalGames != nil && *raw.TotalGames != len(games) {
		return nil, nil, espnInvalid()
	}
	return games, rawByID, nil
}
func (p *ESPN) mlbSchedule(ctx context.Context, r Request, now time.Time) (Data, error) {
	statsID := ""
	for id, espn := range mlbESPNByStats {
		if espn == r.ID {
			statsID = id
			break
		}
	}
	if statsID == "" || now.IsZero() {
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
	q := url.Values{"sportId": {"1"}, "teamId": {statsID}, "startDate": {start.AddDate(0, 0, -1).Format("2006-01-02")}, "endDate": {end.Format("2006-01-02")}, "hydrate": {"team,linescore"}}
	body, err := p.requests.Get(ctx, "https://statsapi.mlb.com/api/v1/schedule?"+q.Encode())
	if err != nil {
		return Data{}, err
	}
	games, _, err := mlbParse(body)
	if err != nil {
		return Data{}, err
	}
	out := Data{Source: "MLB StatsAPI", Coverage: "Next 35 days · " + start.Format("2006-01-02") + " through " + end.AddDate(0, 0, -1).Format("2006-01-02") + " · " + zone.String() + ". Listed provider schedule; unpublished games may be missing.", Complete: false, Games: []Game{}}
	for _, g := range games {
		if g.Home.ID != r.ID && g.Away.ID != r.ID {
			return Data{}, espnInvalid()
		}
		date := g.StartAt.In(zone).Format("2006-01-02")
		if !g.TimeKnown {
			date = g.Date
		}
		if date < start.Format("2006-01-02") || date >= end.Format("2006-01-02") {
			continue
		}
		g.Date = date
		out.Games = append(out.Games, g)
	}
	espnSortGames(out.Games)
	return out, nil
}
func (p *ESPN) mlbDetail(ctx context.Context, r Request) (Data, error) {
	id := strings.TrimPrefix(r.ID, "stats-")
	if !espnNumeric.MatchString(id) {
		return Data{}, espnInvalid()
	}
	body, err := p.requests.Get(ctx, "https://statsapi.mlb.com/api/v1/schedule?"+url.Values{"gamePk": {id}, "hydrate": {"team,linescore"}}.Encode())
	if err != nil {
		return Data{}, err
	}
	games, raw, err := mlbParse(body)
	if err != nil || len(games) != 1 || games[0].ID != r.ID {
		return Data{}, espnInvalid()
	}
	game := games[0]
	source := raw[game.ID]
	detail := GameDetail{Game: game}
	for _, v := range []struct {
		Label      string
		Home, Away *int
	}{{"Runs", source.Linescore.Teams.Home.Runs, source.Linescore.Teams.Away.Runs}, {"Hits", source.Linescore.Teams.Home.Hits, source.Linescore.Teams.Away.Hits}, {"Errors", source.Linescore.Teams.Home.Errors, source.Linescore.Teams.Away.Errors}} {
		if v.Home != nil && v.Away != nil && *v.Home >= 0 && *v.Home <= 10000 && *v.Away >= 0 && *v.Away <= 10000 {
			detail.Stats = append(detail.Stats, Stat{Label: v.Label, Home: strconv.Itoa(*v.Home), Away: strconv.Itoa(*v.Away)})
		}
	}
	if len(source.Linescore.Innings) > 30 {
		return Data{}, espnInvalid()
	}
	for _, inning := range source.Linescore.Innings {
		if inning.Num < 1 || inning.Num > 30 {
			return Data{}, espnInvalid()
		}
		if inning.Home.Runs == nil || inning.Away.Runs == nil {
			continue
		}
		if *inning.Home.Runs < 0 || *inning.Away.Runs < 0 || *inning.Home.Runs > 10000 || *inning.Away.Runs > 10000 {
			return Data{}, espnInvalid()
		}
		detail.Lines = append(detail.Lines, Stat{Label: "Inning " + strconv.Itoa(inning.Num), Home: strconv.Itoa(*inning.Home.Runs), Away: strconv.Itoa(*inning.Away.Runs)})
	}
	return Data{Source: "MLB StatsAPI", Coverage: "Official game summary; optional inning statistics may be unavailable", Complete: true, Detail: &detail, Games: games}, nil
}
