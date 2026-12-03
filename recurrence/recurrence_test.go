package recurrence

import (
	"testing"
	"time"
)

func TestCalendarDateRecurrenceRetainsLegacyBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		rule    Rule
		yes, no []string
	}{
		{"one-time date", Rule{Date: "2026-10-13"}, []string{"2026-10-13"}, []string{"2026-10-12", "2026-10-14"}},
		{"inclusive weekday term", Rule{Date: "2026-10-13", Repeat: "weekdays", Until: "2026-10-23"}, []string{"2026-10-13", "2026-10-16", "2026-10-19", "2026-10-23"}, []string{"2026-10-12", "2026-10-17", "2026-10-18", "2026-10-26"}},
		{"every other date through DST", Rule{Date: "2026-03-06", Repeat: "daily", Every: 2}, []string{"2026-03-06", "2026-03-08", "2026-03-10"}, []string{"2026-03-07", "2026-03-09"}},
		{"weekly fortnight", Rule{Date: "2026-10-13", Repeat: "weekly", Every: 2}, []string{"2026-10-13", "2026-10-27", "2026-11-10"}, []string{"2026-10-20", "2026-10-28"}},
		{"Monday-anchored selected fortnight", Rule{Date: "2026-10-13", Repeat: "custom", Every: 2, Days: 1<<1 | 1<<3}, []string{"2026-10-14", "2026-10-26", "2026-10-28"}, []string{"2026-10-12", "2026-10-13", "2026-10-19", "2026-10-21", "2026-10-27"}},
		{"month end without anchor drift", Rule{Date: "2026-01-31", Repeat: "monthly"}, []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"}, []string{"2026-02-27", "2026-03-28", "2026-03-30"}},
		{"alternate month end", Rule{Date: "2026-01-31", Repeat: "monthly", Every: 2}, []string{"2026-03-31", "2026-05-31"}, []string{"2026-02-28", "2026-04-30"}},
		{"leap anniversary returns to leap date", Rule{Date: "2024-02-29", Repeat: "yearly"}, []string{"2025-02-28", "2026-02-28", "2028-02-29"}, []string{"2025-03-01", "2028-02-28"}},
		{"Sunday is bit zero", Rule{Date: "2026-10-13", Repeat: "custom", Days: 1}, []string{"2026-10-18", "2026-10-25"}, []string{"2026-10-12", "2026-10-13", "2026-10-19"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := tc.rule
			for _, date := range tc.yes {
				if !Matches(tc.rule, date) {
					t.Errorf("missing %s", date)
				}
			}
			for _, date := range tc.no {
				if Matches(tc.rule, date) {
					t.Errorf("unexpected %s", date)
				}
			}
			if tc.rule != original {
				t.Fatal("matching mutated the original anchor")
			}
		})
	}
}

func TestNormalizationValidationAndLegacyUnanchoredChores(t *testing.T) {
	if got := Normalize(Rule{Date: "2026-10-13", Every: 99, Days: 127, Until: "invalid"}); got != (Rule{Date: "2026-10-13", Every: 1}) {
		t.Fatal("one-time irrelevant fields were retained", got)
	}
	if got := Normalize(Rule{Date: "2026-10-13", Repeat: "weekdays", Every: 99}); got.Every != 1 {
		t.Fatal("weekdays interval was not normalized")
	}
	legacy := Rule{Repeat: "daily", Until: "2026-10-23"}
	if Validate(legacy, false) == nil || Validate(legacy, true) != nil {
		t.Fatal("legacy unanchored daily requires explicit permission")
	}
	if !Matches(legacy, "2026-10-23") || Matches(legacy, "2026-10-24") {
		t.Fatal("legacy daily ignored inclusive bound")
	}
	if Validate(Rule{}, false) != nil || Matches(Rule{}, "2026-10-13") {
		t.Fatal("unanchored one-time chore is not a calendar occurrence")
	}
	for _, rule := range []Rule{
		{Date: "2026-10-13", Repeat: "once"},
		{Date: "2026-10-13", Repeat: "daily", Every: -1},
		{Date: "2026-10-13", Repeat: "weekly", Every: 100},
		{Date: "2026-10-13", Repeat: "custom"},
		{Date: "2026-10-13", Repeat: "custom", Days: 128},
		{Date: "2026-10-13", Repeat: "custom", Days: -1},
		{Date: "2026-10-13", Repeat: "daily", Until: "2026-10-12"},
		{Date: "2026-10-13", Repeat: "daily", Until: "2026-02-30"},
		{Date: "2026-02-30", Repeat: "monthly"},
		{Repeat: "weekly"},
		{Repeat: "daily", Every: 2},
	} {
		if Validate(rule, true) == nil || Matches(rule, "2026-10-13") {
			t.Fatalf("invalid schedule admitted: %+v", rule)
		}
	}
	for _, date := range []string{"", "2026-2-03", "2026-02-30", "0000-01-01", "10000-01-01"} {
		if Matches(Rule{Date: "2026-10-13", Repeat: "daily"}, date) {
			t.Fatalf("invalid candidate date admitted: %q", date)
		}
	}
	for _, date := range []string{"0001-01-01", "9999-12-31"} {
		if Validate(Rule{Date: date}, false) != nil || !Matches(Rule{Date: date}, date) {
			t.Fatal("supported four-digit date boundary rejected", date)
		}
	}
}

func TestScheduleLabelsRetainMondayFirstSelection(t *testing.T) {
	for _, tc := range []struct {
		rule Rule
		want string
	}{
		{Rule{}, "One time"},
		{Rule{Date: "2026-10-13", Repeat: "daily"}, "Daily"},
		{Rule{Date: "2026-10-13", Repeat: "daily", Every: 2}, "Every 2 days"},
		{Rule{Date: "2026-10-13", Repeat: "weekdays", Every: 99}, "Weekdays"},
		{Rule{Date: "2026-10-13", Repeat: "custom", Every: 2, Days: 1 | 1<<1 | 1<<3}, "Mon, Wed, Sun · every 2 weeks"},
		{Rule{Date: "2026-10-13", Repeat: "unknown"}, "Invalid schedule"},
	} {
		if got := Label(tc.rule); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestWallTimeRejectsGapsAndPreservesOneFoldSelection(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		date, clock string
		zone        *time.Location
	}{
		{"2026-03-08", "02:30", zone},
		{"2026-02-30", "12:00", zone},
		{"2026-10-13", "24:00", zone},
		{"2026-10-13", "7:00", zone},
		{"2026-10-13", "", zone},
		{"2026-10-13", "09:00", nil},
	} {
		if _, err := WallTime(tc.date, tc.clock, tc.zone); err == nil {
			t.Fatal("invalid wall time admitted", tc.date, tc.clock)
		}
	}
	at, err := WallTime("2026-11-01", "01:30", zone)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := time.ParseInLocation("2006-01-02T15:04", "2026-11-01T01:30", zone)
	if !at.Equal(want) || at.Format("2006-01-02T15:04") != "2026-11-01T01:30" {
		t.Fatal("fall fold changed legacy Go parser selection", at)
	}
	apia, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WallTime("2011-12-30", "12:00", apia); err == nil {
		t.Fatal("an entirely skipped local date was silently shifted")
	}
}

func TestEventTimesAllDaySameDateAndDefaultWallDuration(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start, end, allDay, err := EventTimes("2026-10-13", "", "", zone)
	if err != nil || !allDay || !start.IsZero() || !end.IsZero() {
		t.Fatal("all-day event acquired an invented instant", start, end, allDay, err)
	}
	for _, tc := range []struct{ date, start, end string }{
		{"2026-10-13", "", "10:00"},
		{"2026-10-13", "17:00", "16:00"},
		{"2026-10-13", "17:00", "17:00"},
		{"2026-10-13", "23:30", "00:30"},
		{"2026-03-08", "02:30", ""},
		{"2026-03-08", "01:30", "02:30"},
	} {
		if _, _, _, err := EventTimes(tc.date, tc.start, tc.end, zone); err == nil {
			t.Fatal("invalid explicit event times admitted", tc)
		}
	}
	start, end, allDay, err = EventTimes("2026-10-13", "09:30", "", zone)
	if err != nil || allDay || end.Format("15:04") != "10:30" || end.Sub(start) != time.Hour {
		t.Fatal("ordinary effective hour changed", start, end, err)
	}
	_, end, _, err = EventTimes("2026-10-13", "23:30", "", zone)
	if err != nil || end.Format("2006-01-02T15:04") != "2026-10-14T00:30" {
		t.Fatal("default duration lost date carry", end, err)
	}
	start, end, _, err = EventTimes("2026-03-08", "01:30", "", zone)
	if err != nil || end.Format("15:04") != "03:00" || end.Sub(start) != 30*time.Minute {
		t.Fatal("default gap target must advance to first valid minute", start, end, err)
	}
	start, end, _, err = EventTimes("2026-11-01", "01:30", "", zone)
	wantStart, _ := WallTime("2026-11-01", "01:30", zone)
	wantEnd, _ := WallTime("2026-11-01", "02:30", zone)
	if err != nil || !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatal("default fold duration lost wall-clock semantics", start, end, err)
	}
	apia, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Fatal(err)
	}
	_, end, _, err = EventTimes("2011-12-29", "23:30", "", apia)
	if err != nil || end.Format("2006-01-02T15:04") != "2011-12-31T00:00" {
		t.Fatal("default target did not cross skipped local date", end, err)
	}
}

func TestRecurringGapOccurrenceSkipsWithoutChangingSeries(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	rule := Rule{Date: "2026-03-01", Repeat: "weekly"}
	original := rule
	for _, tc := range []struct {
		date  string
		valid bool
	}{{"2026-03-01", true}, {"2026-03-08", false}, {"2026-03-15", true}} {
		if !Matches(rule, tc.date) {
			t.Fatal("calendar recurrence date was lost", tc.date)
		}
		_, _, _, err := EventTimes(tc.date, "02:30", "", zone)
		if (err == nil) != tc.valid {
			t.Fatal("gap occurrence or later recovery changed", tc.date, err)
		}
	}
	if rule != original {
		t.Fatal("occurrence resolution changed the anchor")
	}
}
