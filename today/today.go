// Package today composes the household overview from already-owned snapshots.
// It does not fetch providers, persist records or choose their freshness policy.
package today

import (
	"errors"
	"slices"
	"strings"
	"time"
)

type State string

const (
	Ready        State = "ready"
	Empty        State = "empty"
	NotConnected State = "not_connected"
	Unavailable  State = "unavailable"
	Stale        State = "stale"
)

// Snapshot describes an authoritative result and its supplied validity window.
// Stale is a derived presentation state, never an authoritative input state.
type Snapshot struct {
	State      State
	Source     string
	ObservedAt time.Time
	FreshUntil time.Time
	ExpiresAt  time.Time
}

type Status struct {
	State          State
	Label          string
	Source         string
	Updated        string
	ShowData       bool
	ConfirmedEmpty bool
}

// Assess keeps stale populated results visible until expiry, but never uses a
// stale empty result as evidence that nothing is due, needed or scheduled.
func Assess(snapshot Snapshot, now time.Time, zone *time.Location) Status {
	if snapshot.State == NotConnected {
		return Status{State: NotConnected, Label: "Not connected"}
	}
	unavailable := Status{State: Unavailable, Label: "Unavailable"}
	if snapshot.State != Ready && snapshot.State != Empty {
		return unavailable
	}
	if strings.TrimSpace(snapshot.Source) == "" || snapshot.ObservedAt.IsZero() ||
		snapshot.ObservedAt.After(now) || !snapshot.FreshUntil.After(snapshot.ObservedAt) ||
		!snapshot.ExpiresAt.After(snapshot.FreshUntil) {
		return unavailable
	}
	if zone == nil {
		zone = time.UTC
	}
	status := Status{
		Source:  snapshot.Source,
		Updated: snapshot.ObservedAt.In(zone).Format("3:04 PM MST"),
	}
	switch {
	case !now.Before(snapshot.ExpiresAt):
		status.State, status.Label = Unavailable, "Unavailable"
	case !now.Before(snapshot.FreshUntil):
		status.State, status.Label = Stale, "Out of date"
		status.ShowData = snapshot.State == Ready
	case snapshot.State == Empty:
		status.State, status.Label, status.ConfirmedEmpty = Empty, "Up to date", true
	default:
		status.State, status.Label, status.ShowData = Ready, "Updated", true
	}
	return status
}

type Hour struct {
	Icon        string
	Time        string
	Temperature string
}

type Weather struct {
	Icon, ModelTime, RetrievedAt string
	Snapshot                     Snapshot
	Location                     string
	Temperature                  string
	Conditions                   string
	FeelsLike                    string
	High                         string
	Low                          string
	Hours                        []Hour
}

type Event struct {
	Time      string
	Title     string
	Detail    string
	Person    string
	Initials  string
	Tone      string
	URL       string
	ExpiresAt int64
}

type Group struct {
	Name  string
	Count int
}

type Game struct {
	Home                                       string
	Away                                       string
	Time                                       string
	League                                     string
	HomeTone                                   string
	AwayTone                                   string
	URL, Score, Status, Source, Updated, State string
	AsOfMillis, FreshUntil, ExpiresAt          int64
}
type SportsFeed struct {
	League, State, Message, Updated, Source string
	AsOfMillis, FreshUntil, ExpiresAt       int64
	ConfirmedEmpty                          bool
}

type AlertItem struct {
	Event, Headline, Severity string
	ExpiresAtMillis           int64
}
type AlertSummary struct {
	FreshUntil, ExpiresAt   int64
	State, Message, Checked string
	Items                   []AlertItem
}

type Summaries struct {
	Alerts           AlertSummary
	Weather          Weather
	AgendaSnapshot   Snapshot
	AgendaMore       int
	Events           []Event
	ChoresSnapshot   Snapshot
	Chores           []Group
	ShoppingSnapshot Snapshot
	Shopping         []Group
	SportsSnapshot   Snapshot
	Games            []Game
	SportsFeeds      []SportsFeed
	SportsMessage    string
}

// Page is the Today read model. Unavailable source payloads are omitted here,
// rather than sent to the browser and hidden using presentation rules.
type Page struct {
	AsOfMillis       int64
	Alerts           AlertSummary
	Name             string
	Date             string
	Time             string
	Timezone         string
	Demo             bool
	Scenario         string
	Weather          Weather
	WeatherStatus    Status
	AgendaStatus     Status
	AgendaSnapshot   Snapshot
	AgendaMore       int
	ChoresSnapshot   Snapshot
	ShoppingSnapshot Snapshot
	ChoresStatus     Status
	ShoppingStatus   Status
	SportsStatus     Status
	Events           []Event
	Chores           []Group
	Shopping         []Group
	Games            []Game
	SportsFeeds      []SportsFeed
	SportsMessage    string
	DueCount         int
	NeededCount      int
}

func Compose(name, timezone string, now time.Time, summaries Summaries) (Page, error) {
	if timezone == "" || timezone == "Local" {
		return Page{}, errors.New("Today needs a named household time zone")
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return Page{}, err
	}
	local := now.In(zone)
	page := Page{
		AsOfMillis: now.UnixMilli(),
		Alerts:     summaries.Alerts,
		Name:       name, Date: local.Format("Monday, January 2"), Time: local.Format("3:04 PM"), Timezone: timezone,
		WeatherStatus:  Assess(summaries.Weather.Snapshot, now, zone),
		AgendaStatus:   Assess(summaries.AgendaSnapshot, now, zone),
		ChoresStatus:   Assess(summaries.ChoresSnapshot, now, zone),
		ShoppingStatus: Assess(summaries.ShoppingSnapshot, now, zone),
		SportsStatus:   Assess(summaries.SportsSnapshot, now, zone),
	}
	page.Alerts.Items = slices.Clone(summaries.Alerts.Items)
	page.ChoresSnapshot = summaries.ChoresSnapshot
	page.ShoppingSnapshot = summaries.ShoppingSnapshot
	page.AgendaSnapshot = summaries.AgendaSnapshot
	page.AgendaMore = summaries.AgendaMore
	page.SportsFeeds = slices.Clone(summaries.SportsFeeds)
	page.SportsMessage = summaries.SportsMessage
	if page.WeatherStatus.ShowData {
		page.Weather = summaries.Weather
		page.Weather.Hours = slices.Clone(summaries.Weather.Hours)
	}
	if page.AgendaStatus.ShowData {
		page.Events = slices.Clone(summaries.Events)
	}
	if page.ChoresStatus.ShowData {
		page.Chores = slices.Clone(summaries.Chores)
		for _, group := range page.Chores {
			page.DueCount += group.Count
		}
	}
	if page.ShoppingStatus.ShowData {
		page.Shopping = slices.Clone(summaries.Shopping)
		for _, group := range page.Shopping {
			page.NeededCount += group.Count
		}
	}
	if page.SportsStatus.ShowData || len(page.SportsFeeds) > 0 {
		page.Games = slices.Clone(summaries.Games)
	}
	return page, nil
}

func Disconnected() Summaries {
	snapshot := Snapshot{State: NotConnected}
	return Summaries{
		Weather: Weather{Snapshot: snapshot}, AgendaSnapshot: snapshot,
		ChoresSnapshot: snapshot, ShoppingSnapshot: snapshot, SportsSnapshot: snapshot,
	}
}
