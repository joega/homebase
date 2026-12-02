package today

import (
	"fmt"
	"time"
)

// Demo returns fictional content for the environment-gated design preview.
// Its freshness windows exercise UI states and are not provider age policies.
func Demo(scenario string) (Page, error) {
	if scenario == "" {
		scenario = "ready"
	}
	switch scenario {
	case "ready", "stale", "unavailable", "empty", "mixed":
	default:
		return Page{}, fmt.Errorf("unknown Today preview scenario %q", scenario)
	}
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		return Page{}, err
	}
	now := time.Date(2026, time.December, 2, 9, 40, 0, 0, zone)
	household := Snapshot{
		State: Ready, Source: "Demo household", ObservedAt: now.Add(-5 * time.Minute),
		FreshUntil: now.Add(10 * time.Minute), ExpiresAt: now.Add(55 * time.Minute),
	}
	weather := household
	weather.Source = "Open-Meteo (demo)"
	summaries := Summaries{
		Weather: Weather{
			Snapshot: weather, Location: "Boston", Temperature: "42°", Conditions: "Partly cloudy",
			FeelsLike: "38°", High: "46°", Low: "34°",
			Hours: []Hour{{Time: "10 AM", Temperature: "42°"}, {Time: "11 AM", Temperature: "44°"}, {Time: "12 PM", Temperature: "46°"}, {Time: "1 PM", Temperature: "45°"}},
		},
		AgendaSnapshot: household,
		Events: []Event{
			{Time: "10:00 AM", Title: "Morning walk", Detail: "Community park", Person: "Alex", Initials: "AL", Tone: "peach"},
			{Time: "3:00 PM", Title: "School pickup", Detail: "School entrance", Person: "Jamie", Initials: "JA", Tone: "sage"},
			{Time: "6:30 PM", Title: "Family dinner", Person: "Household", Tone: "neutral"},
		},
		ChoresSnapshot: household, Chores: []Group{{"Alex", 2}, {"Jamie", 1}, {"Household", 1}},
		ShoppingSnapshot: household, Shopping: []Group{{"Market", 4}, {"Warehouse", 2}},
		SportsSnapshot: household,
		Games: []Game{
			{Home: "BOS", Away: "NYK", Time: "7:30 PM", League: "NBA", HomeTone: "sage", AwayTone: "sky"},
			{Home: "BOS", Away: "TOR", Time: "8:00 PM", League: "NHL", HomeTone: "sage", AwayTone: "peach"},
		},
	}
	stale := func(snapshot Snapshot) Snapshot {
		snapshot.ObservedAt = now.Add(-35 * time.Minute)
		snapshot.FreshUntil = now.Add(-20 * time.Minute)
		snapshot.ExpiresAt = now.Add(25 * time.Minute)
		return snapshot
	}
	switch scenario {
	case "stale":
		summaries.Weather.Snapshot = stale(weather)
		summaries.AgendaSnapshot = stale(household)
		summaries.ChoresSnapshot = stale(household)
		summaries.ShoppingSnapshot = stale(household)
		summaries.SportsSnapshot = stale(household)
	case "unavailable":
		summaries.Weather.Snapshot.State = Unavailable
		summaries.AgendaSnapshot.State = Unavailable
		summaries.ChoresSnapshot.State = Unavailable
		summaries.ShoppingSnapshot.State = Unavailable
		summaries.SportsSnapshot.State = Unavailable
	case "empty":
		summaries.Weather.Snapshot.State = Unavailable
		summaries.AgendaSnapshot.State = Empty
		summaries.ChoresSnapshot.State = Empty
		summaries.ShoppingSnapshot.State = Empty
		summaries.SportsSnapshot.State = Empty
	case "mixed":
		summaries.Weather.Snapshot = stale(weather)
		summaries.SportsSnapshot.State = Unavailable
	}
	page, err := Compose("Demo household", "America/New_York", now, summaries)
	if err != nil {
		return Page{}, err
	}
	page.Demo, page.Scenario = true, scenario
	return page, nil
}
