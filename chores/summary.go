package chores

import (
	"app/today"
	"context"
	"sort"
)

func TodaySummary(ctx context.Context) (today.Snapshot, []today.Group, error) {
	b, e := Read(ctx, Filter{})
	if e != nil {
		return today.Snapshot{}, nil, e
	}
	counts := map[string]int{}
	for _, g := range b.Groups {
		for _, i := range g.Pending {
			if i.Due {
				counts[i.Assignee]++
			}
		}
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	groups := []today.Group{}
	rest := 0
	for i, name := range names {
		if i < 6 {
			groups = append(groups, today.Group{Name: name, Count: counts[name]})
		} else {
			rest += counts[name]
		}
	}
	if rest > 0 {
		groups = append(groups, today.Group{Name: "Other assignments", Count: rest})
	}
	return today.HouseholdSnapshot("Household chores", b.ReadAt, b.Timezone, b.DueCount > 0), groups, nil
}
