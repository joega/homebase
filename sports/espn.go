package sports

// ESPN normalization adapts Sportray's MIT-licensed provider contracts.
// Provider links/logos/articles are intentionally outside this data boundary.
import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type ESPN struct{ requests *Requester }

func NewESPN(r *Requester) *ESPN {
	if r == nil {
		r = NewRequester(nil)
	}
	return &ESPN{requests: r}
}

func (p *ESPN) Fetch(ctx context.Context, r Request, now time.Time) (Data, error) {
	if err := r.Validate(); err != nil {
		return Data{}, espnInvalid()
	}
	league, ok := FindLeague(r.League)
	if !ok || r.League == "nhl" {
		return Data{}, &ProviderError{Kind: "unsupported"}
	}
	if err := ctx.Err(); err != nil {
		return Data{}, err
	}
	switch r.Kind {
	case Catalog:
		return p.catalog(ctx, league)
	case Scores:
		return p.scores(ctx, r, league)
	case Standings:
		if !league.Standings {
			return Data{}, &ProviderError{Kind: "unsupported"}
		}
		return p.standings(ctx, league)
	case Schedule:
		if league.ID == "mlb" {
			return p.mlbSchedule(ctx, r, now)
		}
		return p.schedule(ctx, r, league, now)
	case Detail:
		if league.ID == "mlb" && strings.HasPrefix(r.ID, "stats-") {
			return p.mlbDetail(ctx, r)
		}
		return p.detail(ctx, r, league)
	}
	return Data{}, espnInvalid()
}

func espnBase(l League) string {
	return "https://site.api.espn.com/apis/site/v2/sports/" + l.Sport + "/" + l.Slug
}
func espnInvalid() error { return &ProviderError{Kind: "invalid_data"} }

var espnNumeric = regexp.MustCompile(`^[0-9]{1,20}$`)

var espnLeagueIDs = map[string]string{"nfl": "28", "mlb": "10", "nba": "46", "college-football": "23", "eng.1": "700", "usa.1": "770", "mens-college-basketball": "41"}

func espnLeagueMatches(id espnScalar, slug string, l League) bool {
	return (id == "" || string(id) == espnLeagueIDs[l.ID]) && (slug == "" || slug == l.Slug)
}

func espnJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if d.Decode(v) != nil {
		return espnInvalid()
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return espnInvalid()
	}
	return nil
}
func espnText(v string, max int) string {
	v = strings.TrimSpace(v)
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > max {
		return ""
	}
	for _, c := range v {
		if unicode.IsControl(c) {
			return ""
		}
	}
	return v
}

type espnScalar string

func (s *espnScalar) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*s = ""
		return nil
	}
	var v string
	if len(b) > 0 && b[0] == '"' {
		if json.Unmarshal(b, &v) != nil {
			return espnInvalid()
		}
	} else {
		var n json.Number
		if json.Unmarshal(b, &n) != nil {
			return espnInvalid()
		}
		v = n.String()
	}
	*s = espnScalar(v)
	return nil
}

type espnTeam struct {
	ID           espnScalar `json:"id"`
	Name         string     `json:"name"`
	DisplayName  string     `json:"displayName"`
	Abbreviation string     `json:"abbreviation"`
}

func espnNormalizeTeam(t espnTeam) (Team, error) {
	name := espnText(t.DisplayName, 160)
	if name == "" {
		name = espnText(t.Name, 160)
	}
	abbr := espnText(t.Abbreviation, 20)
	if name == "" {
		name = abbr
	}
	if !espnNumeric.MatchString(string(t.ID)) || name == "" {
		return Team{}, espnInvalid()
	}
	if abbr == "" {
		abbr = name
	}
	return Team{ID: string(t.ID), Name: name, Abbreviation: abbr}, nil
}

type espnStatus struct {
	DisplayClock string `json:"displayClock"`
	Period       *int   `json:"period"`
	Type         struct {
		Name, State, Detail, ShortDetail, Description string
		Completed                                     bool
	} `json:"type"`
}

func espnStatusName(s espnStatus) string {
	n := strings.ToUpper(s.Type.Name)
	switch {
	case strings.Contains(n, "POSTPON") || strings.Contains(n, "DELAY"):
		return "postponed"
	case strings.Contains(n, "CANCEL"):
		return "canceled"
	case s.Type.State == "post" || s.Type.Completed:
		return "final"
	case s.Type.State == "pre":
		return "scheduled"
	case s.Type.State == "in":
		if strings.Contains(n, "HALFTIME") || strings.Contains(n, "INTERMISSION") || strings.Contains(n, "BREAK") {
			return "intermission"
		}
		return "live"
	default:
		return "unknown"
	}
}

type espnCompetitor struct {
	ID       espnScalar      `json:"id"`
	HomeAway string          `json:"homeAway"`
	Team     espnTeam        `json:"team"`
	Score    json.RawMessage `json:"score"`
	Lines    []struct {
		Period       int             `json:"period"`
		Value        json.RawMessage `json:"value"`
		DisplayValue string          `json:"displayValue"`
	} `json:"linescores"`
	Statistics   []espnStat `json:"statistics"`
	Hits, Errors json.RawMessage
}
type espnCompetition struct {
	ID          espnScalar       `json:"id"`
	Date        string           `json:"date"`
	TimeValid   *bool            `json:"timeValid"`
	Competitors []espnCompetitor `json:"competitors"`
	Status      *espnStatus      `json:"status"`
	Venue       struct {
		FullName string `json:"fullName"`
	} `json:"venue"`
	Broadcasts []struct {
		Names []string `json:"names"`
		Media struct {
			ShortName string `json:"shortName"`
		} `json:"media"`
	} `json:"broadcasts"`
	Notes []struct {
		Headline string `json:"headline"`
		Text     string `json:"text"`
	} `json:"notes"`
}
type espnEvent struct {
	ID           espnScalar        `json:"id"`
	Date         string            `json:"date"`
	StartDate    string            `json:"startDate"`
	TimeValid    *bool             `json:"timeValid"`
	Competitions []espnCompetition `json:"competitions"`
	Status       *espnStatus       `json:"status"`
	League       *struct {
		ID   espnScalar `json:"id"`
		Slug string     `json:"slug"`
	} `json:"league"`
}

func espnScore(raw json.RawMessage) (*int, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	if raw[0] == '{' {
		var x struct {
			Value json.RawMessage `json:"value"`
		}
		if json.Unmarshal(raw, &x) != nil {
			return nil, espnInvalid()
		}
		return espnScore(x.Value)
	}
	var s espnScalar
	if json.Unmarshal(raw, &s) != nil {
		return nil, espnInvalid()
	}
	f, e := strconv.ParseFloat(string(s), 64)
	if e != nil || f < 0 || f > 10000 || float64(int(f)) != f {
		return nil, espnInvalid()
	}
	v := int(f)
	return &v, nil
}
func espnInstant(s string) (time.Time, error) {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00"} {
		if t, e := time.Parse(f, s); e == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, espnInvalid()
}
func espnGame(e espnEvent, league string) (Game, espnCompetition, error) {
	if !espnNumeric.MatchString(string(e.ID)) || len(e.Competitions) != 1 {
		return Game{}, espnCompetition{}, espnInvalid()
	}
	c := e.Competitions[0]
	if c.ID != "" && c.ID != e.ID {
		return Game{}, c, espnInvalid()
	}
	if len(c.Competitors) != 2 {
		return Game{}, c, espnInvalid()
	}
	var h, a *espnCompetitor
	for i := range c.Competitors {
		v := &c.Competitors[i]
		switch v.HomeAway {
		case "home":
			if h != nil {
				return Game{}, c, espnInvalid()
			}
			h = v
		case "away":
			if a != nil {
				return Game{}, c, espnInvalid()
			}
			a = v
		default:
			return Game{}, c, espnInvalid()
		}
	}
	if h == nil || a == nil {
		return Game{}, c, espnInvalid()
	}
	home, err := espnNormalizeTeam(h.Team)
	if err != nil {
		return Game{}, c, err
	}
	away, err := espnNormalizeTeam(a.Team)
	if err != nil || home.ID == away.ID {
		return Game{}, c, espnInvalid()
	}
	if h.ID != "" && string(h.ID) != home.ID || a.ID != "" && string(a.ID) != away.ID {
		return Game{}, c, espnInvalid()
	}
	stamp := e.Date
	if stamp == "" {
		stamp = e.StartDate
	}
	if stamp == "" {
		stamp = c.Date
	}
	instant, err := espnInstant(stamp)
	if err != nil {
		return Game{}, c, err
	}
	st := espnStatus{}
	if c.Status != nil {
		st = *c.Status
	} else if e.Status != nil {
		st = *e.Status
	}
	status := espnStatusName(st)
	known := true
	if e.TimeValid != nil {
		known = *e.TimeValid
	}
	if c.TimeValid != nil && !*c.TimeValid {
		known = false
	}
	description := espnText(st.Type.Detail, 160)
	if description == "" {
		description = espnText(st.Type.ShortDetail, 160)
	}
	if description == "" {
		description = espnText(st.Type.Description, 160)
	}
	g := Game{ID: string(e.ID), League: league, Home: home, Away: away, StartAt: instant, TimeKnown: known, Date: instant.Format("2006-01-02"), Status: status, StatusText: description, Venue: espnText(c.Venue.FullName, 160)}
	if st.Period != nil && *st.Period >= 0 && *st.Period <= 100 {
		g.Period = strconv.Itoa(*st.Period)
	}
	if status != "scheduled" {
		g.Clock = espnText(st.DisplayClock, 32)
		g.HomeScore, err = espnScore(h.Score)
		if err != nil {
			return Game{}, c, err
		}
		g.AwayScore, err = espnScore(a.Score)
		if err != nil {
			return Game{}, c, err
		}
	}
	var broadcasts []string
	if len(c.Broadcasts) > 16 {
		return Game{}, c, espnInvalid()
	}
	for _, b := range c.Broadcasts {
		if len(b.Names) > 8 {
			return Game{}, c, espnInvalid()
		}
		for _, n := range b.Names {
			if v := espnText(n, 48); v != "" && !slices.Contains(broadcasts, v) {
				broadcasts = append(broadcasts, v)
			}
		}
		if v := espnText(b.Media.ShortName, 48); v != "" && !slices.Contains(broadcasts, v) {
			broadcasts = append(broadcasts, v)
		}
	}
	g.Broadcast = espnText(strings.Join(broadcasts, ", "), 240)
	return g, c, nil
}

type espnBoard struct {
	Events  json.RawMessage `json:"events"`
	Leagues []struct {
		ID   espnScalar
		Slug string
	} `json:"leagues"`
	Count, PageCount int
	Pagination       json.RawMessage `json:"pagination"`
}

func espnParseEvents(b []byte, l League, maxEvents int) ([]Game, []espnEvent, error) {
	var board espnBoard
	if espnJSON(b, &board) != nil || len(board.Events) == 0 || bytes.Equal(board.Events, []byte("null")) {
		return nil, nil, espnInvalid()
	}
	if len(board.Leagues) > 8 {
		return nil, nil, espnInvalid()
	}
	for _, meta := range board.Leagues {
		if !espnLeagueMatches(meta.ID, meta.Slug, l) {
			return nil, nil, espnInvalid()
		}
	}
	var raw []espnEvent
	if json.Unmarshal(board.Events, &raw) != nil || raw == nil || len(raw) >= maxEvents || board.Count > len(raw) || board.PageCount > 1 || espnHasPagination(board.Pagination) {
		return nil, nil, espnInvalid()
	}
	games := make([]Game, 0, len(raw))
	seen := map[string]bool{}
	for _, event := range raw {
		if event.League != nil && !espnLeagueMatches(event.League.ID, event.League.Slug, l) {
			return nil, nil, espnInvalid()
		}
		g, _, err := espnGame(event, l.ID)
		if err != nil || seen[g.ID] {
			return nil, nil, espnInvalid()
		}
		seen[g.ID] = true
		games = append(games, g)
	}
	return games, raw, nil
}
func espnHasPagination(raw json.RawMessage) bool {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(raw, &p) != nil {
		return true
	}
	for _, key := range []string{"next", "nextPage", "nextPageUrl"} {
		if v, ok := p[key]; ok && string(v) != "null" && string(v) != "\"\"" {
			return true
		}
	}
	return false
}

func (p *ESPN) scores(ctx context.Context, r Request, l League) (Data, error) {
	day, _ := time.Parse("2006-01-02", r.Date)
	zone, _ := time.LoadLocation(r.Timezone)
	seen := map[string]Game{}
	complete := true
	for offset := -1; offset <= 1; offset++ {
		if err := ctx.Err(); err != nil {
			return Data{}, err
		}
		q := url.Values{"dates": {day.AddDate(0, 0, offset).Format("20060102")}, "limit": {"1000"}}
		if l.ID == "college-football" {
			q.Set("groups", "80")
		}
		if l.ID == "mens-college-basketball" {
			q.Set("groups", "50")
		}
		b, err := p.requests.Get(ctx, espnBase(l)+"/scoreboard?"+q.Encode())
		if err != nil {
			return Data{}, err
		}
		if err := ctx.Err(); err != nil {
			return Data{}, err
		}
		games, _, err := espnParseEvents(b, l, 100)
		if err != nil {
			return Data{}, err
		}
		for _, g := range games {
			date := g.StartAt.In(zone).Format("2006-01-02")
			if !g.TimeKnown {
				date = g.Date
				complete = false
			}
			if date != r.Date {
				continue
			}
			g.Date = date
			seen[g.ID] = g
		}
	}
	out := Data{Source: "ESPN", Coverage: "Adjacent provider days, filtered to " + r.Date + " · " + r.Timezone, Complete: complete, Games: make([]Game, 0, len(seen))}
	if l.ID == "college-football" {
		out.Complete = false
		out.Coverage += "; FBS scoreboard scope. Other divisions and unpublished games may be missing"
	}
	if l.ID == "mens-college-basketball" {
		out.Complete = false
		out.Coverage += "; Division I scoreboard scope. Other divisions and unpublished games may be missing"
	}
	if !complete {
		out.Coverage += "; provisional Time TBD dates make coverage incomplete"
	}
	for _, g := range seen {
		out.Games = append(out.Games, g)
	}
	espnSortGames(out.Games)
	return out, nil
}
func espnSortGames(g []Game) {
	sort.SliceStable(g, func(i, j int) bool {
		if !g[i].StartAt.Equal(g[j].StartAt) {
			return g[i].StartAt.Before(g[j].StartAt)
		}
		return g[i].ID < g[j].ID
	})
}

func (p *ESPN) catalog(ctx context.Context, l League) (Data, error) {
	b, err := p.requests.Get(ctx, espnBase(l)+"/teams?limit=1000")
	if err != nil {
		return Data{}, err
	}
	var raw struct {
		Sports []struct {
			Leagues []struct {
				ID               espnScalar
				Slug             string
				Teams            []struct{ Team espnTeam }
				Count, PageCount int
				Pagination       json.RawMessage
			}
		}
		Count, PageCount int
		Pagination       json.RawMessage
	}
	if espnJSON(b, &raw) != nil || len(raw.Sports) != 1 || len(raw.Sports[0].Leagues) != 1 {
		return Data{}, espnInvalid()
	}
	league := raw.Sports[0].Leagues[0]
	if !espnLeagueMatches(league.ID, league.Slug, l) || len(league.Teams) == 0 || len(league.Teams) >= 1000 || raw.Count > len(league.Teams) || league.Count > len(league.Teams) || raw.PageCount > 1 || league.PageCount > 1 || espnHasPagination(raw.Pagination) || espnHasPagination(league.Pagination) {
		return Data{}, espnInvalid()
	}
	out := Data{Source: "ESPN", Coverage: "Provider team catalog", Complete: true, Teams: make([]Team, 0, len(league.Teams))}
	seen := map[string]bool{}
	for _, v := range league.Teams {
		t, e := espnNormalizeTeam(v.Team)
		if e != nil || seen[t.ID] {
			return Data{}, espnInvalid()
		}
		seen[t.ID] = true
		out.Teams = append(out.Teams, t)
	}
	sort.SliceStable(out.Teams, func(i, j int) bool { return out.Teams[i].Name < out.Teams[j].Name })
	return out, nil
}
