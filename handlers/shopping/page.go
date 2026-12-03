package shopping

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"

	"app/attribution"
	domain "app/shopping"
)

type Option struct {
	Value, Label string
	Selected     bool
}
type ItemView struct {
	ID, Version, HouseholdVersion                                  int64
	Title, Quantity, StoreName, Creator, Created, Picker, PickedAt string
	EditURL, PickupURL, Scope                                      string
	Done, CanWrite, Demo                                           bool
	Actor                                                          attribution.Actor
}
type GroupView struct {
	Name     string
	Archived bool
	AnyStore bool
	Count    int
	Items    []ItemView
}
type Page struct {
	Scope, ScopeName, BaseURL, AddURL, ClearURL, StoresURL, ReadAt, Timezone, Scenario, Status string
	CanWrite, CanManage, Demo, Empty                                                           bool
	PendingCount, PickedCount                                                                  int
	Stores                                                                                     []Option
	Groups                                                                                     []GroupView
	Picked                                                                                     []ItemView
}

func ListURL(scope string, demo bool, scenario string) string {
	base := "/shopping"
	if demo {
		base = "/preview/shopping"
	}
	q := url.Values{"store": {scope}}
	if demo && scenario != "" {
		q.Set("scenario", scenario)
	}
	return base + "?" + q.Encode()
}
func makePage(board domain.Board, canWrite, demo bool, actor attribution.Actor, scenario string) Page {
	zone, e := time.LoadLocation(board.Timezone)
	if e != nil {
		zone = time.UTC
	}
	p := Page{Scope: board.Scope, ScopeName: board.ScopeName, CanWrite: canWrite, Demo: demo, Timezone: zone.String(), ReadAt: board.ReadAt.In(zone).Format("3:04 PM MST"), Scenario: scenario, PendingCount: board.PendingCount, PickedCount: board.PickedCount, Empty: board.PendingCount+board.PickedCount == 0, BaseURL: "/shopping", StoresURL: "/shopping/stores", Groups: []GroupView{}, Picked: []ItemView{}}
	if demo {
		p.BaseURL = "/preview/shopping"
	}
	q := url.Values{"store": {board.Scope}}.Encode()
	p.AddURL = "/shopping/create?" + q
	p.ClearURL = "/shopping/clear?" + q
	p.Stores = []Option{{Value: "all", Label: "All stores", Selected: board.Scope == "all"}, {Value: "none", Label: "Any store", Selected: board.Scope == "none"}}
	for _, s := range board.Stores {
		label := s.Name
		if s.ArchivedAt != nil {
			label += " (archived)"
		}
		id := strconv.FormatInt(s.ID, 10)
		p.Stores = append(p.Stores, Option{Value: id, Label: label, Selected: board.Scope == id})
	}
	view := func(item domain.Item, archived bool) ItemView {
		r := item.Record
		v := ItemView{ID: r.ID, Version: r.Version, HouseholdVersion: board.HouseholdVersion, Title: r.Title, Quantity: r.Quantity, StoreName: item.StoreName, Creator: r.CreatedByName, Picker: r.CompletedByName, Done: r.Done, CanWrite: canWrite, Demo: demo, Actor: actor, Scope: board.Scope, Created: "Unknown original creation time", PickedAt: "Unknown pickup time"}
		if v.Creator == "" {
			v.Creator = "Unknown historical attribution"
		}
		if archived {
			v.StoreName += " (archived)"
		}
		if v.Picker == "" {
			v.Picker = "Unknown historical attribution"
		}
		if r.OriginalCreatedAt != nil {
			v.Created = r.OriginalCreatedAt.In(zone).Format("Jan 2, 2006 · 3:04 PM MST")
		}
		if r.CompletedAt != nil {
			v.PickedAt = r.CompletedAt.In(zone).Format("Jan 2, 2006 · 3:04 PM MST")
		}
		if !demo {
			v.EditURL = fmt.Sprintf("/shopping/%d/edit?%s", r.ID, q)
			v.PickupURL = fmt.Sprintf("/shopping/%d/pickup", r.ID)
		}
		return v
	}
	for _, group := range board.Groups {
		g := GroupView{Name: group.Name, Archived: group.Archived, AnyStore: group.StoreID == nil, Count: len(group.Pending), Items: []ItemView{}}
		for _, item := range group.Pending {
			g.Items = append(g.Items, view(item, group.Archived))
		}
		if len(g.Items) > 0 {
			p.Groups = append(p.Groups, g)
		}
		for _, item := range group.Picked {
			p.Picked = append(p.Picked, view(item, group.Archived))
		}
	}
	sort.SliceStable(p.Groups, func(i, j int) bool { return !p.Groups[i].AnyStore && p.Groups[j].AnyStore })
	return p
}
