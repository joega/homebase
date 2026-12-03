package shopping

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"app/attribution"
	"app/models"
	domain "app/shopping"
)

func TestShoppingPageKeepsScopedActionsAndCapturedActor(t *testing.T) {
	board, e := domain.Demo("1", "ready")
	if e != nil {
		t.Fatal(e)
	}
	actor := attribution.Actor{PersonID: 23, Version: 4}
	page := makePage(board, true, false, actor, "")
	if page.PendingCount != 3 || page.PickedCount != 1 || len(page.Groups) != 1 || page.Groups[0].Count != 3 || len(page.Picked) != 1 {
		t.Fatal("scoped page lost pending/picked separation")
	}
	for _, raw := range []string{page.AddURL, page.ClearURL, page.Groups[0].Items[0].EditURL} {
		u, e := url.Parse(raw)
		if e != nil || u.Query().Get("store") != "1" {
			t.Fatal("list action lost exact selected scope")
		}
	}
	if !strings.HasPrefix(page.ClearURL, "/shopping/clear?") {
		t.Fatal("clear bypassed the review route")
	}
	item := page.Groups[0].Items[0]
	if item.Actor != actor || item.Version != 1 || item.HouseholdVersion != 1 || item.Scope != "1" || item.PickupURL != "/shopping/1/pickup" {
		t.Fatal("pickup form lost captured actor/CAS context")
	}
	if item.Creator != "Alex" || item.Created == "Unknown original creation time" {
		t.Fatal("known creation metadata not rendered")
	}
	picked := page.Picked[0]
	if picked.Creator != "Alex" || picked.Picker != "Jamie" || !strings.Contains(picked.PickedAt, "8:10 AM EST") {
		t.Fatal("pickup replaced creator attribution or local time")
	}
	selected := 0
	for _, option := range page.Stores {
		if option.Selected {
			selected++
			if option.Value != "1" {
				t.Fatal("wrong scope selected")
			}
		}
	}
	if selected != 1 {
		t.Fatal("store filter must have exactly one selected scope")
	}
}

func TestShoppingPageRetainsUnknownOriginalAndPickupMetadata(t *testing.T) {
	zone, _ := time.LoadLocation("America/New_York")
	internal := time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
	picked := time.Date(2026, 12, 2, 13, 10, 0, 0, time.UTC)
	board := domain.Board{Scope: "all", ScopeName: "All stores", Timezone: zone.String(), ReadAt: internal, HouseholdVersion: 7, PendingCount: 1, PickedCount: 2, Groups: []domain.Group{{Name: "Any store", Pending: []domain.Item{{Record: models.ShoppingItem{ID: 1, Version: 3, Title: "Unknown creator", CreatedAt: internal, CreatedByName: ""}, StoreName: "Any store"}}, Picked: []domain.Item{{Record: models.ShoppingItem{ID: 2, Version: 2, Title: "Unknown historical pickup", Done: true, CreatedByName: "Alex", CreatedAt: internal}, StoreName: "Any store"}, {Record: models.ShoppingItem{ID: 3, Version: 2, Title: "Known pickup time, unknown picker", Done: true, CompletedAt: &picked}, StoreName: "Any store"}}}}}
	before := board.Groups[0].Pending[0].Record
	page := makePage(board, true, false, attribution.Actor{PersonID: 99, Version: 1}, "")
	item := page.Groups[0].Items[0]
	if item.Creator != "Unknown historical attribution" || item.Created != "Unknown original creation time" {
		t.Fatal("internal row bookkeeping fabricated original creation metadata")
	}
	first := page.Picked[0]
	if first.Picker != "Unknown historical attribution" || first.PickedAt != "Unknown pickup time" || first.Creator != "Alex" {
		t.Fatal("unknown pickup was attributed to creator/current actor/Household")
	}
	second := page.Picked[1]
	if second.Picker != "Unknown historical attribution" || !strings.Contains(second.PickedAt, "8:10 AM EST") {
		t.Fatal("partially known pickup metadata was discarded or fabricated")
	}
	if !reflect.DeepEqual(before, board.Groups[0].Pending[0].Record) {
		t.Fatal("presentation mutated imported original metadata")
	}
	if page.ReadAt != "10:00 AM EST" {
		t.Fatal("read-as-of did not use household timezone")
	}
}

func TestShoppingPageKeepsArchivedLabelsAndAnyStoreAfterNamedStores(t *testing.T) {
	archived := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	id := int64(8)
	board := domain.Board{Scope: "all", ScopeName: "All stores", Timezone: "UTC", ReadAt: archived, PendingCount: 2, PickedCount: 1, Stores: []models.ShoppingStore{{ID: id, Name: "Any store", ArchivedAt: &archived}}, Groups: []domain.Group{{Name: "Any store", Pending: []domain.Item{{Record: models.ShoppingItem{ID: 1, Title: "Unassigned item"}, StoreName: "Any store"}}}, {Name: "Any store", StoreID: &id, Archived: true, Pending: []domain.Item{{Record: models.ShoppingItem{ID: 2, Title: "Archived store pending"}, StoreName: "Any store"}}, Picked: []domain.Item{{Record: models.ShoppingItem{ID: 3, Title: "Archived store picked", Done: true}, StoreName: "Any store"}}}}}
	page := makePage(board, false, false, attribution.Actor{}, "")
	if len(page.Groups) != 2 || page.Groups[0].AnyStore || !page.Groups[0].Archived || !page.Groups[1].AnyStore {
		t.Fatal("Any store identity/order was inferred from its editable name")
	}
	if page.Picked[0].StoreName != "Any store (archived)" {
		t.Fatal("picked item lost archived store label")
	}
	if page.Stores[2].Label != "Any store (archived)" {
		t.Fatal("archived filter option lost stable identity")
	}
	for _, group := range page.Groups {
		for _, item := range group.Items {
			if item.CanWrite {
				t.Fatal("approved display received write controls")
			}
		}
	}
}

func TestShoppingPreviewHasNoLiveMutationDestinations(t *testing.T) {
	board, e := domain.Demo("all", "ready")
	if e != nil {
		t.Fatal(e)
	}
	page := makePage(board, true, true, attribution.Actor{PersonID: 1, Version: 1}, "ready")
	if !page.Demo || page.BaseURL != "/preview/shopping" || page.PendingCount != 5 || page.PickedCount != 2 || len(page.Groups) != 3 {
		t.Fatal("approved fictional preview changed composition")
	}
	for _, group := range page.Groups {
		for _, item := range group.Items {
			if item.PickupURL != "" || item.EditURL != "" || !item.Demo {
				t.Fatal("preview points a row at a real mutation")
			}
		}
	}
	for _, item := range page.Picked {
		if item.PickupURL != "" || item.EditURL != "" {
			t.Fatal("preview pickup row points at real mutation")
		}
	}
	u, e := url.Parse(ListURL("none", true, "long"))
	if e != nil || u.Path != "/preview/shopping" || u.Query().Get("store") != "none" || u.Query().Get("scenario") != "long" {
		t.Fatal("preview navigation lost scope or state")
	}
	u, e = url.Parse(ListURL("all", false, "long"))
	if e != nil || u.Path != "/shopping" || u.Query().Get("scenario") != "" {
		t.Fatal("normal list retained fictional preview state")
	}
}

func TestShoppingDemoScopesStatesAndKnownFixedClock(t *testing.T) {
	for _, tc := range []struct {
		scope           string
		pending, picked int
	}{{"all", 5, 2}, {"none", 1, 0}, {"1", 3, 1}, {"2", 1, 1}, {"3", 0, 0}} {
		board, e := domain.Demo(tc.scope, "ready")
		if e != nil || board.PendingCount != tc.pending || board.PickedCount != tc.picked {
			t.Fatal("fictional scope broadened or lost items", tc.scope, e)
		}
		if board.ReadAt.Format(time.RFC3339) != "2026-12-02T09:40:00-05:00" || board.Timezone != "America/New_York" {
			t.Fatal("preview clock must remain fixed and explicitly local")
		}
		empty, e := domain.Demo(tc.scope, "empty")
		if e != nil || !makePage(empty, true, true, attribution.Actor{}, "empty").Empty {
			t.Fatal("empty preview retained fictional rows")
		}
	}
	for _, scope := range []string{"0", "-1", "01", "+1", "ALL", "999"} {
		if _, e := domain.Demo(scope, "ready"); e == nil {
			t.Fatal("invalid preview scope became all stores")
		}
	}
	if _, e := domain.Demo("all", "invalid"); e == nil {
		t.Fatal("invalid preview state accepted")
	}
	board, e := domain.Demo("all", "long")
	if e != nil {
		t.Fatal(e)
	}
	page := makePage(board, true, true, attribution.Actor{}, "long")
	if !strings.Contains(page.Groups[0].Items[0].Title, "longer household grocery") || page.Groups[0].Items[0].Creator != "Unknown historical attribution" || page.Picked[0].PickedAt != "Unknown pickup time" {
		t.Fatal("long preview no longer exercises wrapped content and unknown history")
	}
}
