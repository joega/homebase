package sports

import (
	"testing"
	"time"
)

func TestPriorHouseholdDayLiveGameKeepsFastExpiry(t *testing.T) {
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 3, 0, 5, 0, 0, zone)
	r := Request{Kind: Scores, League: "nhl", Date: "2026-12-02", Timezone: zone.String()}
	for _, status := range []string{"live", "intermission"} {
		fresh, expires := deadlines(r, Data{Games: []Game{{Status: status}}}, now)
		if fresh.Sub(now) != time.Minute || expires.Sub(now) != 10*time.Minute {
			t.Fatalf("overnight %s cannot use historical expiry: %v %v", status, fresh.Sub(now), expires.Sub(now))
		}
	}
	r.Kind = Schedule
	f, e := deadlines(r, Data{Games: []Game{{Status: "live"}}}, now)
	if f.Sub(now) != time.Minute || e.Sub(now) != 10*time.Minute {
		t.Fatal("live team listing inherited long schedule expiry")
	}
	r.Kind = Scores
	fresh, expires := deadlines(r, Data{Games: []Game{{Status: "final"}}}, now)
	if fresh.Sub(now) != 6*time.Hour || expires.Sub(now) != 48*time.Hour {
		t.Fatal("finished historical game lost its slower policy")
	}
}
