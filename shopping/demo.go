package shopping

import (
	"fmt"
	"strconv"
	"time"

	"app/models"
)

// Demo builds only fictional transient rows, without household/provider access.
func Demo(scope, scenario string) (Board, error) {
	if scope == "" {
		scope = "all"
	}
	if scenario == "" {
		scenario = "ready"
	}
	if scenario != "ready" && scenario != "empty" && scenario != "long" {
		return Board{}, fmt.Errorf("unknown shopping preview")
	}
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	archived := now.AddDate(0, -1, 0)
	stores := []models.ShoppingStore{{ID: 1, HouseholdID: 1, Version: 1, Name: "Corner market"}, {ID: 2, HouseholdID: 1, Version: 1, Name: "Hardware shop"}, {ID: 3, HouseholdID: 1, Version: 1, Name: "Bulk store", ArchivedAt: &archived}}
	b := Board{Scope: scope, ScopeName: "All stores", Timezone: zone.String(), HouseholdVersion: 1, ReadAt: now, Stores: stores, Groups: []Group{}, Captured: []ItemVersion{}}
	selected := int64(0)
	switch scope {
	case "all":
	case "none":
		b.ScopeName = "Any store"
	default:
		id, e := strconv.ParseInt(scope, 10, 64)
		if e != nil || id < 1 || id > 3 || strconv.FormatInt(id, 10) != scope {
			return Board{}, fmt.Errorf("unknown shopping preview store")
		}
		selected = id
		b.ScopeName = stores[id-1].Name
	}
	indices := map[int64]int{}
	addGroup := func(id int64, name string, archived bool) {
		var ptr *int64
		if id != 0 {
			v := id
			ptr = &v
		}
		indices[id] = len(b.Groups)
		b.Groups = append(b.Groups, Group{Name: name, StoreID: ptr, Archived: archived, Pending: []Item{}, Picked: []Item{}})
	}
	if scope == "all" {
		for _, s := range stores {
			addGroup(s.ID, s.Name, s.ArchivedAt != nil)
		}
		addGroup(0, "Any store", false)
	} else if scope == "none" {
		addGroup(0, "Any store", false)
	} else {
		s := stores[selected-1]
		addGroup(s.ID, s.Name, s.ArchivedAt != nil)
	}
	if scenario == "empty" {
		return b, nil
	}
	type sample struct {
		title, quantity, creator, picker string
		store                            int64
		done                             bool
		hour, minute                     int
	}
	samples := []sample{{"Oats", "1 bag", "Alex", "", 1, false, 0, 0}, {"Apples", "6", "Jamie", "", 1, false, 0, 0}, {"Milk", "2 cartons", "Alex", "", 1, false, 0, 0}, {"Light bulbs", "2", "Jamie", "", 2, false, 0, 0}, {"Dish soap", "1 bottle", "Alex", "", 0, false, 0, 0}, {"Bread", "1 loaf", "Alex", "Jamie", 1, true, 8, 10}, {"Batteries AA", "4", "Jamie", "Alex", 2, true, 8, 30}}
	for i, s := range samples {
		index, ok := indices[s.store]
		if !ok {
			continue
		}
		at := time.Date(2026, 12, 1, 16, i, 0, 0, zone)
		r := models.ShoppingItem{ID: int64(i + 1), HouseholdID: 1, Version: 1, EntryKey: fmt.Sprintf("%032x", i+1), Title: s.title, Quantity: s.quantity, Done: s.done, CreatedByName: s.creator, OriginalCreatedAt: &at}
		if s.store != 0 {
			id := s.store
			r.StoreID = &id
		}
		if s.done {
			picked := time.Date(2026, 12, 2, s.hour, s.minute, 0, 0, zone)
			r.CompletedAt = &picked
			r.CompletedByName = s.picker
		}
		if scenario == "long" && i == 0 {
			r.Title = "A longer household grocery item with a specific variety and packaging preference"
			r.Quantity = "Two large resealable family-size packages, unsweetened if available"
			r.CreatedByName = ""
			r.OriginalCreatedAt = nil
		}
		if scenario == "long" && i == 5 {
			r.CompletedByName = ""
			r.CompletedAt = nil
		}
		item := Item{Record: r, StoreName: b.Groups[index].Name}
		if s.done {
			b.Groups[index].Picked = append(b.Groups[index].Picked, item)
			b.PickedCount++
			b.Captured = append(b.Captured, ItemVersion{ID: r.ID, Version: r.Version, Key: r.EntryKey})
		} else {
			b.Groups[index].Pending = append(b.Groups[index].Pending, item)
			b.PendingCount++
		}
	}
	return b, nil
}
