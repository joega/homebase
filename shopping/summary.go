package shopping

import (
	"app/today"
	"context"
)

func TodaySummary(ctx context.Context) (today.Snapshot, []today.Group, error) {
	b, e := Read(ctx, "all")
	if e != nil {
		return today.Snapshot{}, nil, e
	}
	groups := []today.Group{}
	rest := 0
	for _, g := range b.Groups {
		if len(g.Pending) == 0 {
			continue
		}
		if len(groups) < 6 {
			groups = append(groups, today.Group{Name: g.Name, Count: len(g.Pending)})
		} else {
			rest += len(g.Pending)
		}
	}
	if rest > 0 {
		groups = append(groups, today.Group{Name: "Other stores", Count: rest})
	}
	return today.HouseholdSnapshot("Household shopping", b.ReadAt, b.Timezone, b.PendingCount > 0), groups, nil
}
