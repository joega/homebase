package chores

import "testing"

func TestBadgeThresholdsAndCalendarRuns(t *testing.T) {
	for _, v := range []struct {
		n    int
		want string
	}{{0, "Your first star awaits"}, {1, "First star"}, {4, "First star"}, {5, "Helping hand"}, {9, "Helping hand"}, {10, "Super helper"}, {24, "Super helper"}, {25, "Team star"}, {49, "Team star"}, {50, "Household hero"}, {99, "Household hero"}, {100, "Chore champion"}, {200, "Chore champion"}} {
		if got := badge(v.n); got != v.want {
			t.Errorf("badge(%d)=%q want %q", v.n, got, v.want)
		}
	}
	for _, days := range []map[string]bool{{"2026-03-07": true, "2026-03-08": true, "2026-03-09": true}, {"2026-10-31": true, "2026-11-01": true, "2026-11-02": true}, {"2026-12-31": true, "2027-01-01": true, "2027-01-02": true}} {
		if bestRun(days) != 3 {
			t.Fatal("calendar run used elapsed hours or lost year boundary")
		}
	}
}
