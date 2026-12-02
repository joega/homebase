package today_test

import (
	"reflect"
	"testing"
	"time"

	"app/today"
)

func eastern(t *testing.T) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return zone
}

func observation(now time.Time, state today.State) today.Snapshot {
	return today.Snapshot{
		State: state, Source: "Shared source", ObservedAt: now.Add(-5 * time.Minute),
		FreshUntil: now.Add(10 * time.Minute), ExpiresAt: now.Add(time.Hour),
	}
}

func TestSectionFreshnessTransitionsAtItsOwnBoundaries(t *testing.T) {
	zone := eastern(t)
	observed := time.Date(2026, time.December, 2, 9, 35, 0, 0, zone)
	snapshot := today.Snapshot{State: today.Ready, Source: "Forecast source", ObservedAt: observed,
		FreshUntil: observed.Add(15 * time.Minute), ExpiresAt: observed.Add(time.Hour)}
	for _, test := range []struct {
		name  string
		now   time.Time
		state today.State
		label string
		show  bool
	}{
		{"observation moment", observed, today.Ready, "Updated", true},
		{"before freshness boundary", snapshot.FreshUntil.Add(-time.Nanosecond), today.Ready, "Updated", true},
		{"at freshness boundary", snapshot.FreshUntil, today.Stale, "Out of date", true},
		{"before expiry", snapshot.ExpiresAt.Add(-time.Nanosecond), today.Stale, "Out of date", true},
		{"at expiry", snapshot.ExpiresAt, today.Unavailable, "Unavailable", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			status := today.Assess(snapshot, test.now, zone)
			if status.State != test.state || status.Label != test.label || status.ShowData != test.show || status.ConfirmedEmpty {
				t.Fatalf("unexpected section freshness: %#v", status)
			}
			if status.Source != "Forecast source" || status.Updated != "9:35 AM EST" {
				t.Fatalf("freshness omitted the actual source observation: %#v", status)
			}
		})
	}
}

func TestOnlyFreshAuthoritativeEmptyResultsCanClaimNothingIsScheduled(t *testing.T) {
	zone := eastern(t)
	now := time.Date(2026, time.December, 2, 9, 40, 0, 0, zone)
	snapshot := observation(now, today.Empty)
	fresh := today.Assess(snapshot, now, zone)
	if fresh.State != today.Empty || !fresh.ConfirmedEmpty || fresh.ShowData || fresh.Label != "Up to date" {
		t.Fatalf("fresh authoritative empty was not identified: %#v", fresh)
	}
	stale := today.Assess(snapshot, snapshot.FreshUntil, zone)
	if stale.State != today.Stale || stale.ConfirmedEmpty || stale.ShowData {
		t.Fatalf("stale empty still claimed a confirmed empty section: %#v", stale)
	}
	expired := today.Assess(snapshot, snapshot.ExpiresAt, zone)
	if expired.State != today.Unavailable || expired.ConfirmedEmpty || expired.ShowData {
		t.Fatalf("expired empty still claimed a confirmed empty section: %#v", expired)
	}
}

func TestUntrustedObservationMetadataCannotSupplyCurrentData(t *testing.T) {
	zone := eastern(t)
	now := time.Date(2026, time.December, 2, 9, 40, 0, 0, zone)
	for _, test := range []struct {
		name   string
		change func(*today.Snapshot)
	}{
		{"missing source", func(s *today.Snapshot) { s.Source = " \t" }},
		{"missing observation", func(s *today.Snapshot) { s.ObservedAt = time.Time{} }},
		{"future observation", func(s *today.Snapshot) { s.ObservedAt = now.Add(time.Second) }},
		{"zero fresh window", func(s *today.Snapshot) { s.FreshUntil = s.ObservedAt }},
		{"backwards fresh window", func(s *today.Snapshot) { s.FreshUntil = s.ObservedAt.Add(-time.Second) }},
		{"zero stale window", func(s *today.Snapshot) { s.ExpiresAt = s.FreshUntil }},
		{"backwards expiry", func(s *today.Snapshot) { s.ExpiresAt = s.ObservedAt }},
		{"asserted stale input", func(s *today.Snapshot) { s.State = today.Stale }},
		{"unknown state", func(s *today.Snapshot) { s.State = "unknown" }},
		{"unavailable source", func(s *today.Snapshot) { s.State = today.Unavailable }},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := observation(now, today.Ready)
			test.change(&snapshot)
			status := today.Assess(snapshot, now, zone)
			if status.State != today.Unavailable || status.ShowData || status.ConfirmedEmpty || status.Updated != "" || status.Source != "" {
				t.Fatalf("untrusted metadata exposed a trusted result: %#v", status)
			}
		})
	}
}

func TestDisconnectedSectionsNeverBecomeAuthoritativeEmpty(t *testing.T) {
	page, err := today.Compose("Home", "UTC", time.Now(), today.Disconnected())
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []today.Status{page.WeatherStatus, page.AgendaStatus, page.ChoresStatus, page.ShoppingStatus, page.SportsStatus} {
		if status.State != today.NotConnected || status.Label != "Not connected" || status.ShowData || status.ConfirmedEmpty || status.Source != "" || status.Updated != "" {
			t.Fatalf("disconnected section was mistaken for a snapshot: %#v", status)
		}
	}
}

func TestCompositionScopesFailureAndOmitsUnusablePayloads(t *testing.T) {
	now := time.Date(2026, time.December, 2, 14, 40, 0, 0, time.UTC)
	ready := observation(now, today.Ready)
	expired := ready
	expired.ObservedAt, expired.FreshUntil, expired.ExpiresAt = now.Add(-time.Hour), now.Add(-30*time.Minute), now
	summaries := today.Summaries{
		Weather:        today.Weather{Snapshot: expired, Location: "Expired city", Temperature: "99°", Hours: []today.Hour{{Time: "Old hour", Temperature: "100°"}}},
		AgendaSnapshot: ready, Events: []today.Event{{Title: "A retained event"}},
		ChoresSnapshot: today.Snapshot{State: today.Unavailable}, Chores: []today.Group{{Name: "Hidden chores", Count: 9}},
		ShoppingSnapshot: ready, Shopping: []today.Group{{Name: "Market", Count: 4}, {Name: "Warehouse", Count: 2}},
		SportsSnapshot: today.Snapshot{State: today.NotConnected}, Games: []today.Game{{Home: "Hidden", Away: "Game"}},
	}
	page, err := today.Compose("Home", "America/New_York", now, summaries)
	if err != nil {
		t.Fatal(err)
	}
	if page.WeatherStatus.State != today.Unavailable || !reflect.DeepEqual(page.Weather, today.Weather{}) || page.Chores != nil || page.Games != nil || page.DueCount != 0 {
		t.Fatalf("unavailable content reached the Today read model: %#v", page)
	}
	if page.AgendaStatus.State != today.Ready || len(page.Events) != 1 || page.Events[0].Title != "A retained event" || page.ShoppingStatus.State != today.Ready || page.NeededCount != 6 {
		t.Fatalf("one source's failure damaged independent summaries: %#v", page)
	}
	if summaries.Weather.Location != "Expired city" || len(summaries.Games) != 1 || len(summaries.Chores) != 1 {
		t.Fatal("composition modified the source snapshots")
	}
}

func TestCompositionHidesStaleEmptyPayloadsAndCounts(t *testing.T) {
	now := time.Date(2026, time.December, 2, 14, 40, 0, 0, time.UTC)
	empty := observation(now, today.Empty)
	empty.ObservedAt, empty.FreshUntil = now.Add(-time.Hour), now.Add(-time.Minute)
	summaries := today.Summaries{
		AgendaSnapshot: empty, Events: []today.Event{{Title: "Must not escape"}},
		ChoresSnapshot: empty, Chores: []today.Group{{Name: "Must not escape", Count: 12}},
		ShoppingSnapshot: empty, Shopping: []today.Group{{Name: "Must not escape", Count: 6}},
		SportsSnapshot: empty, Games: []today.Game{{Home: "Must not escape"}},
	}
	page, err := today.Compose("Home", "UTC", now, summaries)
	if err != nil {
		t.Fatal(err)
	}
	if page.Events != nil || page.Chores != nil || page.Shopping != nil || page.Games != nil || page.DueCount != 0 || page.NeededCount != 0 {
		t.Fatal("stale empty result retained payloads or authoritative counts")
	}
	for _, status := range []today.Status{page.AgendaStatus, page.ChoresStatus, page.ShoppingStatus, page.SportsStatus} {
		if status.State != today.Stale || status.ConfirmedEmpty || status.ShowData {
			t.Fatalf("stale empty result was presented as confirmed: %#v", status)
		}
	}
}

func TestComposedPayloadsDoNotShareMutableSlicesWithTheirSources(t *testing.T) {
	now := time.Date(2026, time.December, 2, 14, 40, 0, 0, time.UTC)
	snapshot := observation(now, today.Ready)
	summaries := today.Summaries{
		Weather:        today.Weather{Snapshot: snapshot, Hours: []today.Hour{{Time: "10 AM", Temperature: "42°"}}},
		AgendaSnapshot: snapshot, Events: []today.Event{{Title: "Original"}},
		ChoresSnapshot: snapshot, Chores: []today.Group{{Name: "Original", Count: 2}},
		ShoppingSnapshot: snapshot, Shopping: []today.Group{{Name: "Original", Count: 3}},
		SportsSnapshot: snapshot, Games: []today.Game{{Home: "Original"}},
	}
	page, err := today.Compose("Home", "UTC", now, summaries)
	if err != nil {
		t.Fatal(err)
	}
	page.Weather.Hours[0].Temperature = "Changed"
	page.Events[0].Title = "Changed"
	page.Chores[0].Name = "Changed"
	page.Shopping[0].Name = "Changed"
	page.Games[0].Home = "Changed"
	if summaries.Weather.Hours[0].Temperature != "42°" || summaries.Events[0].Title != "Original" || summaries.Chores[0].Name != "Original" || summaries.Shopping[0].Name != "Original" || summaries.Games[0].Home != "Original" {
		t.Fatal("one composed page mutated shared source payloads")
	}
	if page.DueCount != 2 || page.NeededCount != 3 {
		t.Fatal("composition did not derive visible grouped totals")
	}
}

func TestHouseholdLocalDateAndDSTObservationLabels(t *testing.T) {
	now := time.Date(2026, time.December, 6, 15, 15, 0, 0, time.UTC)
	page, err := today.Compose("Home", "Asia/Tokyo", now, today.Disconnected())
	if err != nil {
		t.Fatal(err)
	}
	if page.Date != "Monday, December 7" || page.Time != "12:15 AM" || page.Timezone != "Asia/Tokyo" {
		t.Fatalf("Today used a server date instead of the household date: %#v", page)
	}
	zone := eastern(t)
	for _, test := range []struct {
		observed time.Time
		label    string
	}{
		{time.Date(2026, time.November, 1, 5, 30, 0, 0, time.UTC), "1:30 AM EDT"},
		{time.Date(2026, time.November, 1, 6, 30, 0, 0, time.UTC), "1:30 AM EST"},
	} {
		snapshot := today.Snapshot{State: today.Ready, Source: "Source", ObservedAt: test.observed, FreshUntil: test.observed.Add(time.Hour), ExpiresAt: test.observed.Add(2 * time.Hour)}
		if status := today.Assess(snapshot, test.observed, zone); status.Updated != test.label {
			t.Fatalf("repeated wall-clock hour lost its DST offset: %q", status.Updated)
		}
	}
	for _, timezone := range []string{"", "Local", "Invalid/Zone"} {
		if _, err := today.Compose("Home", timezone, now, today.Disconnected()); err == nil {
			t.Fatalf("accepted host-dependent/invalid household time zone %q", timezone)
		}
	}
	if _, err := today.Compose("Home", "UTC", now, today.Disconnected()); err != nil {
		t.Fatalf("UTC must remain a valid explicit household zone: %v", err)
	}
}

func TestDemoScenariosAreFixedFictionalAndDoNotLeakFailures(t *testing.T) {
	ready, err := today.Demo("")
	if err != nil {
		t.Fatal(err)
	}
	if !ready.Demo || ready.Scenario != "ready" || ready.Name != "Demo household" || ready.Date != "Wednesday, December 2" || ready.Time != "9:40 AM" || ready.Timezone != "America/New_York" {
		t.Fatalf("fixture identity/date is not fixed and fictional: %#v", ready)
	}
	if ready.Weather.Location != "Boston" || ready.Weather.Temperature != "42°" || ready.WeatherStatus.Source != "Open-Meteo (demo)" || ready.WeatherStatus.Updated != "9:35 AM EST" || len(ready.Weather.Hours) != 4 || len(ready.Events) != 3 || ready.DueCount != 4 || ready.NeededCount != 6 || len(ready.Games) != 2 {
		t.Fatal("ready fixture does not provide the agreed design content")
	}
	stale, err := today.Demo("stale")
	if err != nil {
		t.Fatal(err)
	}
	if stale.WeatherStatus.State != today.Stale || !stale.WeatherStatus.ShowData || stale.AgendaStatus.State != today.Stale || stale.ChoresStatus.State != today.Stale || stale.ShoppingStatus.State != today.Stale || stale.SportsStatus.State != today.Stale || len(stale.Events) != 3 || len(stale.Games) != 2 {
		t.Fatal("stale fixture did not retain dated populated results")
	}
	unavailable, err := today.Demo("unavailable")
	if err != nil {
		t.Fatal(err)
	}
	if unavailable.WeatherStatus.State != today.Unavailable || unavailable.AgendaStatus.State != today.Unavailable || unavailable.ChoresStatus.State != today.Unavailable || unavailable.ShoppingStatus.State != today.Unavailable || unavailable.SportsStatus.State != today.Unavailable || len(unavailable.Events) != 0 || len(unavailable.Games) != 0 || unavailable.DueCount != 0 || unavailable.NeededCount != 0 || unavailable.Weather.Location != "" {
		t.Fatal("unavailable fixture retained sample payloads")
	}
	empty, err := today.Demo("empty")
	if err != nil {
		t.Fatal(err)
	}
	if empty.WeatherStatus.State != today.Unavailable || !empty.AgendaStatus.ConfirmedEmpty || !empty.ChoresStatus.ConfirmedEmpty || !empty.ShoppingStatus.ConfirmedEmpty || !empty.SportsStatus.ConfirmedEmpty || len(empty.Events) != 0 || len(empty.Games) != 0 {
		t.Fatal("empty fixture mixed weather absence or populated payloads with authoritative empty results")
	}
	mixed, err := today.Demo("mixed")
	if err != nil {
		t.Fatal(err)
	}
	if mixed.WeatherStatus.State != today.Stale || mixed.SportsStatus.State != today.Unavailable || mixed.AgendaStatus.State != today.Ready || mixed.ChoresStatus.State != today.Ready || mixed.ShoppingStatus.State != today.Ready || len(mixed.Events) != 3 || len(mixed.Games) != 0 {
		t.Fatal("mixed fixture did not keep failures independent")
	}
	ready.Events[0].Title = "Changed"
	ready.Weather.Hours[0].Temperature = "Changed"
	another, err := today.Demo("ready")
	if err != nil {
		t.Fatal(err)
	}
	if another.Events[0].Title != "Morning walk" || another.Weather.Hours[0].Temperature != "42°" {
		t.Fatal("one preview request modified another request's sample content")
	}
	if _, err := today.Demo("invalid"); err == nil {
		t.Fatal("unknown preview scenario must be rejected")
	}
}
