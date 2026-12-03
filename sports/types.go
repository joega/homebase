// Package sports owns household following and server-owned sports snapshots.
package sports

import (
	"context"
	"errors"
	"regexp"
	"time"
)

const (
	Catalog   = "catalog"
	Scores    = "scores"
	Standings = "standings"
	Schedule  = "schedule"
	Detail    = "detail"
)

type League struct {
	ID, Name, Sport, Slug, Source string
	Standings                     bool
}

var Leagues = []League{
	{"nhl", "NHL", "hockey", "nhl", "NHL", true},
	{"nfl", "NFL", "football", "nfl", "ESPN", true},
	{"mlb", "MLB", "baseball", "mlb", "ESPN", true},
	{"nba", "NBA", "basketball", "nba", "ESPN", true},
	{"college-football", "NCAA Football", "football", "college-football", "ESPN", false},
	{"eng.1", "Premier League", "soccer", "eng.1", "ESPN", true},
	{"usa.1", "MLS", "soccer", "usa.1", "ESPN", true},
	{"mens-college-basketball", "NCAA Men’s Basketball", "basketball", "mens-college-basketball", "ESPN", false},
}

func FindLeague(id string) (League, bool) {
	for _, l := range Leagues {
		if l.ID == id {
			return l, true
		}
	}
	return League{}, false
}

// Date is the requested household-local date. Adapters fetch bounded adjacent
// provider dates and filter actual start instants in Timezone. ID is a provider
// team/event identity, never a URL. Optional fields remain explicitly unknown.
type Request struct{ Kind, League, Date, Timezone, ID string }
type Team struct{ ID, Name, Abbreviation string }
type Game struct {
	ID, League                              string
	Home, Away                              Team
	StartAt                                 time.Time
	TimeKnown                               bool
	Date, Status, StatusText, Period, Clock string
	HomeScore, AwayScore                    *int
	Venue, Broadcast                        string
}
type Stat struct{ Label, Home, Away string }
type GameDetail struct {
	Game         Game
	Notes        []string
	Stats, Lines []Stat
}
type Column struct{ Key, Label string }
type StandingRow struct {
	Team   Team
	Rank   int
	Values []string
}
type StandingGroup struct {
	Name string
	Rows []StandingRow
}
type Table struct {
	Season  string
	Columns []Column
	Groups  []StandingGroup
}

// Data is the bounded sports-provider response envelope, not a page model.
// A successful partial/unpublished result never proves an empty schedule.
type Data struct {
	Source, Coverage string
	Complete         bool
	Teams            []Team
	Games            []Game
	Detail           *GameDetail
	Table            *Table
}
type Provider interface {
	Fetch(context.Context, Request, time.Time) (Data, error)
}
type ProviderError struct {
	Kind       string
	RetryAfter time.Duration
}

func (e *ProviderError) Error() string { return "sports provider: " + e.Kind }

var ErrConflict = errors.New("sports following changed while you were editing")
var identity = regexp.MustCompile(`^[A-Za-z0-9-]{1,32}$`)

func ValidID(id string) bool { return identity.MatchString(id) }
func (r Request) Validate() error {
	if _, ok := FindLeague(r.League); !ok {
		return errors.New("unknown league")
	}
	switch r.Kind {
	case Catalog, Standings:
		if r.ID != "" || r.Date != "" || r.Timezone != "" {
			return errors.New("unexpected identity")
		}
	case Scores:
		if r.ID != "" {
			return errors.New("unexpected identity")
		}
		d, e := time.Parse("2006-01-02", r.Date)
		if e != nil || d.Format("2006-01-02") != r.Date {
			return errors.New("invalid date")
		}
		if r.Timezone == "" || r.Timezone == "Local" {
			return errors.New("invalid zone")
		}
		if _, e = time.LoadLocation(r.Timezone); e != nil {
			return e
		}
	case Schedule, Detail:
		if !ValidID(r.ID) {
			return errors.New("invalid identity")
		}
		if r.Date != "" {
			return errors.New("unexpected date")
		}
		if r.Kind == Detail && r.Timezone != "" {
			return errors.New("unexpected zone")
		}
		if r.Kind == Schedule && r.Timezone != "" {
			if r.Timezone == "Local" {
				return errors.New("invalid zone")
			}
			if _, e := time.LoadLocation(r.Timezone); e != nil {
				return e
			}
		}
	default:
		return errors.New("unknown sports request")
	}
	return nil
}
