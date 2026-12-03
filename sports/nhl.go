package sports

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// NHL uses dated official NHL endpoints; no provider-returned link is followed.
// Current identity mapping and status semantics are adapted from Sportray (MIT).
type NHL struct{ requests *Requester }

func NewNHL(r *Requester) *NHL {
	if r == nil {
		r = NewRequester(nil)
	}
	return &NHL{requests: r}
}

var _ Provider = (*NHL)(nil)

var nhlIDs = map[string]string{"ANA": "24", "BOS": "6", "BUF": "7", "CAR": "12", "CBJ": "29", "CGY": "20", "CHI": "16", "COL": "21", "DAL": "25", "DET": "17", "EDM": "22", "FLA": "13", "LAK": "26", "MIN": "30", "MTL": "8", "NJD": "1", "NSH": "18", "NYI": "2", "NYR": "3", "OTT": "9", "PHI": "4", "PIT": "5", "SEA": "55", "SJS": "28", "STL": "19", "TBL": "14", "TOR": "10", "UTA": "68", "VAN": "23", "VGK": "54", "WPG": "52", "WSH": "15"}

func nhlInvalid() error { return &ProviderError{Kind: "invalid_data"} }
func nhlJSON(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if d.Decode(out) != nil {
		return nhlInvalid()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nhlInvalid()
	}
	return nil
}
func nhlSafe(s string, max int) bool {
	if s != strings.TrimSpace(s) || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func nhlText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && nhlSafe(s, 160) {
		return s
	}
	var obj struct{ Default string }
	if json.Unmarshal(raw, &obj) == nil && nhlSafe(obj.Default, 160) {
		return obj.Default
	}
	return ""
}
func nhlDate(s string) bool {
	d, e := time.Parse("2006-01-02", s)
	return e == nil && d.Format("2006-01-02") == s
}
func nhlArray(raw json.RawMessage) bool {
	v := bytes.TrimSpace(raw)
	return len(v) > 1 && v[0] == '[' && v[len(v)-1] == ']'
}
func nhlID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var n json.Number
		if json.Unmarshal(raw, &n) != nil {
			return ""
		}
		s = string(n)
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n < 1 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}
func nhlScore(v *int) bool { return v == nil || *v >= 0 && *v <= 1000 }

type nhlRawTeam struct {
	ID                          json.RawMessage
	Name, CommonName, PlaceName json.RawMessage
	Abbrev                      string
	Score                       *int
}
type nhlRawGame struct {
	ID                                                   json.RawMessage
	GameDate, StartTimeUTC, GameState, GameScheduleState string
	Venue                                                json.RawMessage
	HomeTeam, AwayTeam                                   nhlRawTeam
	PeriodDescriptor                                     struct {
		Number     int
		PeriodType string
	}
	Clock struct {
		TimeRemaining  string
		Running        *bool
		InIntermission bool
	}
	TVBroadcasts []struct{ Network string }
}

func nhlTeam(t nhlRawTeam) (Team, error) {
	id := nhlID(t.ID)
	name := nhlText(t.Name)
	if name == "" {
		name = strings.TrimSpace(nhlText(t.PlaceName) + " " + nhlText(t.CommonName))
	}
	if id == "" || name == "" || !nhlSafe(t.Abbrev, 8) || t.Abbrev == "" || !nhlScore(t.Score) {
		return Team{}, nhlInvalid()
	}
	return Team{ID: id, Name: name, Abbreviation: t.Abbrev}, nil
}
func nhlStatus(g nhlRawGame) string {
	state := strings.ToUpper(g.GameScheduleState)
	switch state {
	case "CNCL", "CANC", "CANCELED", "CANCELLED":
		return "canceled"
	case "PPD", "POST", "POSTPONED", "DELAYED":
		return "postponed"
	}
	switch strings.ToUpper(g.GameState) {
	case "FUT", "PRE", "PREGAME", "NOT_STARTED":
		return "scheduled"
	case "FINAL", "OFF", "COMPLETED":
		return "final"
	case "INTERMISSION", "BREAK":
		return "intermission"
	case "LIVE", "CRIT", "IN_PROGRESS", "PLAYING":
		if g.Clock.InIntermission {
			return "intermission"
		}
		return "live"
	case "PPD", "POST", "POSTPONED", "DELAYED":
		return "postponed"
	case "CNCL", "CANC", "CANCELED", "CANCELLED":
		return "canceled"
	}
	return "unknown"
}
func nhlGame(raw nhlRawGame) (Game, error) {
	id := nhlID(raw.ID)
	home, e := nhlTeam(raw.HomeTeam)
	if e != nil {
		return Game{}, e
	}
	away, e := nhlTeam(raw.AwayTeam)
	if e != nil {
		return Game{}, e
	}
	if id == "" || home.ID == away.ID || !nhlSafe(raw.GameState, 40) || !nhlSafe(raw.GameScheduleState, 40) || !nhlSafe(raw.Clock.TimeRemaining, 30) || raw.PeriodDescriptor.Number < 0 || raw.PeriodDescriptor.Number > 30 {
		return Game{}, nhlInvalid()
	}
	start, e := time.Parse(time.RFC3339, raw.StartTimeUTC)
	known := raw.GameScheduleState != "TBD" && e == nil
	day := raw.GameDate
	if day == "" && e == nil {
		zone, _ := time.LoadLocation("America/New_York")
		day = start.In(zone).Format("2006-01-02")
	}
	if !nhlDate(day) || e != nil && raw.GameScheduleState != "TBD" {
		return Game{}, nhlInvalid()
	}
	status := nhlStatus(raw)
	out := Game{ID: id, League: "nhl", Home: home, Away: away, StartAt: start, TimeKnown: known, Date: day, Status: status, Clock: raw.Clock.TimeRemaining, Venue: nhlText(raw.Venue)}
	switch status {
	case "scheduled":
		out.StatusText = "Scheduled"
	case "live":
		out.StatusText = "Live"
	case "intermission":
		out.StatusText = "Intermission"
	case "final":
		out.StatusText = "Final"
	case "postponed":
		out.StatusText = "Postponed"
	case "canceled":
		out.StatusText = "Canceled"
	default:
		out.StatusText = "Status unknown"
	}
	if status != "scheduled" {
		out.HomeScore, out.AwayScore = raw.HomeTeam.Score, raw.AwayTeam.Score
	}
	switch raw.PeriodDescriptor.PeriodType {
	case "OT":
		out.Period = "OT"
	case "SO":
		out.Period = "Shootout"
	default:
		if raw.PeriodDescriptor.Number > 0 {
			out.Period = "Period " + strconv.Itoa(raw.PeriodDescriptor.Number)
		}
	}
	if len(raw.TVBroadcasts) > 40 {
		return Game{}, nhlInvalid()
	}
	var broadcasts []string
	for _, v := range raw.TVBroadcasts {
		network := strings.TrimSpace(v.Network)
		if !nhlSafe(network, 80) {
			return Game{}, nhlInvalid()
		}
		if network != "" && !slices.Contains(broadcasts, network) {
			broadcasts = append(broadcasts, network)
		}
	}
	out.Broadcast = strings.Join(broadcasts, ", ")
	return out, nil
}

func (p *NHL) Fetch(ctx context.Context, r Request, now time.Time) (Data, error) {
	if err := ctx.Err(); err != nil {
		return Data{}, err
	}
	if r.Validate() != nil || r.League != "nhl" || now.IsZero() {
		return Data{}, nhlInvalid()
	}
	switch r.Kind {
	case Catalog, Standings:
		return p.standings(ctx, r, now)
	case Scores:
		return p.scores(ctx, r)
	case Schedule:
		return p.schedule(ctx, r, now)
	case Detail:
		return p.detail(ctx, r)
	}
	return Data{}, nhlInvalid()
}
func (p *NHL) scores(ctx context.Context, r Request) (Data, error) {
	day, _ := time.Parse("2006-01-02", r.Date)
	zone, _ := time.LoadLocation(r.Timezone)
	out := Data{Source: "NHL", Coverage: "Three adjacent NHL dates, filtered to the household date", Complete: true, Games: []Game{}}
	seen := map[string]Game{}
	for offset := -1; offset <= 1; offset++ {
		date := day.AddDate(0, 0, offset).Format("2006-01-02")
		body, e := p.requests.Get(ctx, "https://api-web.nhle.com/v1/score/"+date)
		if e != nil {
			return Data{}, e
		}
		var raw struct {
			CurrentDate string
			Games       json.RawMessage
		}
		if nhlJSON(body, &raw) != nil || !nhlArray(raw.Games) {
			return Data{}, nhlInvalid()
		}
		if raw.CurrentDate != "" && raw.CurrentDate != date {
			return Data{}, nhlInvalid()
		}
		if raw.CurrentDate == "" {
			out.Complete = false
		}
		var games []nhlRawGame
		if json.Unmarshal(raw.Games, &games) != nil || len(games) > 256 {
			return Data{}, nhlInvalid()
		}
		for _, g := range games {
			if g.GameDate != "" && g.GameDate != date {
				return Data{}, nhlInvalid()
			}
			game, e := nhlGame(g)
			if e != nil {
				return Data{}, e
			}
			if old, ok := seen[game.ID]; ok {
				if !reflect.DeepEqual(old, game) {
					return Data{}, nhlInvalid()
				}
				continue
			}
			seen[game.ID] = game
			if game.TimeKnown {
				game.Date = game.StartAt.In(zone).Format("2006-01-02")
				if game.Date != r.Date {
					continue
				}
			} else {
				out.Complete = false
				if game.Date != r.Date {
					continue
				}
			}
			out.Games = append(out.Games, game)
		}
	}
	nhlSortGames(out.Games)
	return out, nil
}
func nhlSortGames(games []Game) {
	slices.SortStableFunc(games, func(a, b Game) int {
		if a.Date != b.Date {
			return strings.Compare(a.Date, b.Date)
		}
		if !a.StartAt.Equal(b.StartAt) {
			if a.StartAt.Before(b.StartAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
}

type nhlStanding struct {
	SeasonID                                                      int64
	Date, ConferenceAbbrev, ConferenceName                        string
	ConferenceSequence, LeagueSequence                            *int
	TeamName, TeamAbbrev                                          json.RawMessage
	GamesPlayed, Wins, Losses, OTLosses, Points, GoalDifferential *int
}

func nhlStandingNumber(n *int, signed bool) (string, error) {
	if n == nil {
		return "—", nil
	}
	if !signed && *n < 0 || *n > 10000 || *n < -10000 {
		return "", nhlInvalid()
	}
	return strconv.Itoa(*n), nil
}
func (p *NHL) standings(ctx context.Context, r Request, now time.Time) (Data, error) {
	zone, _ := time.LoadLocation("America/New_York")
	day := now.In(zone).Format("2006-01-02")
	body, e := p.requests.Get(ctx, "https://api-web.nhle.com/v1/standings/"+day)
	if e != nil {
		return Data{}, e
	}
	var raw struct{ Standings json.RawMessage }
	if nhlJSON(body, &raw) != nil || !nhlArray(raw.Standings) {
		return Data{}, nhlInvalid()
	}
	var rows []nhlStanding
	if json.Unmarshal(raw.Standings, &rows) != nil || len(rows) == 0 || len(rows) > 40 {
		return Data{}, nhlInvalid()
	}
	out := Data{Source: "NHL", Coverage: "Official dated NHL standings", Complete: len(rows) == 32, Teams: []Team{}}
	if !out.Complete {
		out.Coverage = "Official dated NHL standings; only the returned rows are confirmed"
	}
	table := &Table{Columns: []Column{{"gp", "GP"}, {"w", "W"}, {"l", "L"}, {"otl", "OTL"}, {"pts", "PTS"}, {"diff", "DIFF"}}}
	groups := map[string][]StandingRow{}
	seen := map[string]bool{}
	season := int64(0)
	for _, row := range rows {
		abbrev := nhlText(row.TeamAbbrev)
		id := nhlIDs[abbrev]
		name := nhlText(row.TeamName)
		if id == "" || name == "" || seen[id] || !nhlSafe(row.ConferenceName, 80) || row.ConferenceName == "" || row.ConferenceAbbrev != "E" && row.ConferenceAbbrev != "W" || row.Date != "" && row.Date != day {
			return Data{}, nhlInvalid()
		}
		seen[id] = true
		team := Team{ID: id, Name: name, Abbreviation: abbrev}
		out.Teams = append(out.Teams, team)
		if row.SeasonID != 0 {
			if row.SeasonID < 19001901 || row.SeasonID > 22002201 || season != 0 && season != row.SeasonID {
				return Data{}, nhlInvalid()
			}
			season = row.SeasonID
		}
		rank := 0
		if row.ConferenceSequence != nil {
			rank = *row.ConferenceSequence
		}
		if rank < 0 || rank > 40 {
			return Data{}, nhlInvalid()
		}
		values := []string{}
		for i, v := range []*int{row.GamesPlayed, row.Wins, row.Losses, row.OTLosses, row.Points, row.GoalDifferential} {
			s, e := nhlStandingNumber(v, i == 5)
			if e != nil {
				return Data{}, e
			}
			values = append(values, s)
		}
		groups[row.ConferenceAbbrev] = append(groups[row.ConferenceAbbrev], StandingRow{Team: team, Rank: rank, Values: values})
	}
	if season != 0 {
		s := strconv.FormatInt(season, 10)
		table.Season = s[:4] + "–" + s[4:]
	}
	for _, key := range []string{"E", "W"} {
		rows := groups[key]
		if len(rows) == 0 {
			continue
		}
		// Missing ranks retain their provider position; sort only known ranks
		// into the remaining positions. Equal ranks preserve provider order.
		positions, ranked := []int{}, []StandingRow{}
		for i, row := range rows {
			if row.Rank > 0 {
				positions = append(positions, i)
				ranked = append(ranked, row)
			}
		}
		slices.SortStableFunc(ranked, func(a, b StandingRow) int { return a.Rank - b.Rank })
		for i, position := range positions {
			rows[position] = ranked[i]
		}
		name := "Eastern Conference"
		if key == "W" {
			name = "Western Conference"
		}
		table.Groups = append(table.Groups, StandingGroup{Name: name, Rows: rows})
	}
	out.Table = table
	slices.SortStableFunc(out.Teams, func(a, b Team) int { return strings.Compare(a.Name, b.Name) })
	if r.Kind == Catalog {
		out.Table = nil
		out.Coverage = "Current NHL teams from official dated standings"
		out.Complete = len(out.Teams) == 32
	}
	return out, nil
}

func (p *NHL) schedule(ctx context.Context, r Request, now time.Time) (Data, error) {
	abbrev := ""
	for code, id := range nhlIDs {
		if id == r.ID {
			abbrev = code
			break
		}
	}
	if abbrev == "" {
		return Data{}, nhlInvalid()
	}
	zone := time.UTC
	if r.Timezone != "" {
		var e error
		zone, e = time.LoadLocation(r.Timezone)
		if e != nil || r.Timezone == "Local" {
			return Data{}, nhlInvalid()
		}
	}
	start := now.In(zone)
	if r.Date != "" {
		var e error
		start, e = time.ParseInLocation("2006-01-02", r.Date, zone)
		if e != nil || !nhlDate(r.Date) {
			return Data{}, nhlInvalid()
		}
	}
	first := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, zone)
	end := first.AddDate(0, 0, 35)
	from, to := first.AddDate(0, 0, -1), end.AddDate(0, 0, 1)
	month := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	out := Data{Source: "NHL", Coverage: "Next 35 days of listed NHL club games; unpublished games may be absent", Complete: false, Games: []Game{}}
	seen := map[string]Game{}
	for n := 0; month.Format("2006-01") <= to.Format("2006-01"); n++ {
		if n >= 3 {
			return Data{}, nhlInvalid()
		}
		key := month.Format("2006-01")
		body, e := p.requests.Get(ctx, "https://api-web.nhle.com/v1/club-schedule/"+abbrev+"/month/"+key)
		if e != nil {
			return Data{}, e
		}
		var raw struct {
			CurrentMonth string
			Games        json.RawMessage
		}
		if nhlJSON(body, &raw) != nil || raw.CurrentMonth != key || !nhlArray(raw.Games) {
			return Data{}, nhlInvalid()
		}
		var games []nhlRawGame
		if json.Unmarshal(raw.Games, &games) != nil || len(games) > 64 {
			return Data{}, nhlInvalid()
		}
		for _, g := range games {
			if !nhlDate(g.GameDate) || !strings.HasPrefix(g.GameDate, key+"-") {
				return Data{}, nhlInvalid()
			}
			game, e := nhlGame(g)
			if e != nil || game.Home.ID != r.ID && game.Away.ID != r.ID {
				return Data{}, nhlInvalid()
			}
			if old, ok := seen[game.ID]; ok {
				if !reflect.DeepEqual(old, game) {
					return Data{}, nhlInvalid()
				}
				continue
			}
			seen[game.ID] = game
			if game.TimeKnown {
				game.Date = game.StartAt.In(zone).Format("2006-01-02")
				if game.StartAt.Before(first) || !game.StartAt.Before(end) {
					continue
				}
			} else if game.Date < first.Format("2006-01-02") || game.Date >= end.Format("2006-01-02") {
				continue
			}
			out.Games = append(out.Games, game)
		}
		month = month.AddDate(0, 1, 0)
	}
	nhlSortGames(out.Games)
	return out, nil
}

func (p *NHL) detail(ctx context.Context, r Request) (Data, error) {
	body, e := p.requests.Get(ctx, "https://api-web.nhle.com/v1/gamecenter/"+r.ID+"/landing")
	if e != nil {
		return Data{}, e
	}
	var raw struct {
		nhlRawGame
		Summary struct {
			Scoring []struct {
				PeriodDescriptor struct {
					Number     int
					PeriodType string
				}
				Goals []json.RawMessage
			}
			TeamGameStats []struct {
				Category             string
				HomeValue, AwayValue json.RawMessage
			}
		}
	}
	if nhlJSON(body, &raw) != nil || nhlID(raw.ID) != r.ID {
		return Data{}, nhlInvalid()
	}
	game, e := nhlGame(raw.nhlRawGame)
	if e != nil {
		return Data{}, e
	}
	detail := &GameDetail{Game: game}
	if len(raw.Summary.TeamGameStats) > 40 || len(raw.Summary.Scoring) > 30 {
		return Data{}, nhlInvalid()
	}
	for _, s := range raw.Summary.TeamGameStats {
		if s.Category == "" || !nhlSafe(s.Category, 80) {
			return Data{}, nhlInvalid()
		}
		home, away := nhlValue(s.HomeValue), nhlValue(s.AwayValue)
		if home == "" || away == "" {
			continue
		}
		detail.Stats = append(detail.Stats, Stat{Label: s.Category, Home: home, Away: away})
	}
	return Data{Source: "NHL", Coverage: "Official NHL game summary; optional sections may be unavailable", Complete: false, Detail: detail}, nil
}
func nhlValue(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && nhlSafe(s, 80) {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil && len(n) < 40 {
		if _, e := strconv.ParseFloat(string(n), 64); e == nil {
			return string(n)
		}
	}
	return ""
}
