package feature_test

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/accounts"
	"app/calendar"
	"app/households"
	"app/models"
	"app/people"
	"app/shopping"
	"app/tests"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"golang.org/x/net/html"
)

// Submit the actual native form controls, including captured versions, scope,
// attribution and CSRF, rather than synthesizing a handler-specific payload.
func shoppingHTTPControls(t *testing.T, body, action string) url.Values {
	t.Helper()
	doc, e := html.Parse(strings.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	f := url.Values{}
	found := false
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inForm bool) {
		attrs := map[string]string{}
		for _, a := range n.Attr {
			attrs[a.Key] = a.Val
		}
		if n.Type == html.ElementNode && n.Data == "form" {
			inForm = attrs["action"] == action
			if inForm {
				found = true
			}
		}
		if inForm && n.Type == html.ElementNode {
			_, disabled := attrs["disabled"]
			name := attrs["name"]
			if name != "" && !disabled {
				switch n.Data {
				case "input":
					typ := attrs["type"]
					_, checked := attrs["checked"]
					if typ != "submit" && ((typ != "checkbox" && typ != "radio") || checked) {
						f.Add(name, attrs["value"])
					}
				case "select":
					value, selected, first := "", false, true
					for o := n.FirstChild; o != nil; o = o.NextSibling {
						if o.Type != html.ElementNode || o.Data != "option" {
							continue
						}
						v := ""
						chosen := false
						for _, a := range o.Attr {
							if a.Key == "value" {
								v = a.Val
							}
							if a.Key == "selected" {
								chosen = true
							}
						}
						if first {
							value = v
							first = false
						}
						if chosen {
							value = v
							selected = true
						}
						if selected && chosen {
							break
						}
					}
					f.Add(name, value)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, inForm)
		}
	}
	walk(doc, false)
	if !found || f.Get("_token") == "" {
		t.Fatalf("response omitted native POST form %s or its CSRF control", action)
	}
	return f
}
func shoppingHTTPNew(t *testing.T, b *laraveltest.Client, scope string) url.Values {
	t.Helper()
	page := b.Get("/shopping/create?store="+url.QueryEscape(scope)).AssertOK().AssertHeader("Cache-Control", "no-store")
	f := shoppingHTTPControls(t, page.Body, "/shopping")
	if len(f.Get("key")) != 32 {
		t.Fatal("new item form omitted stable create identity")
	}
	f.Set("title", "Fictional shopping item")
	f.Set("quantity", "2 bags")
	return f
}
func shoppingHTTPLast(t *testing.T, b *laraveltest.Client) models.ShoppingItem {
	t.Helper()
	item, e := model.Query[models.ShoppingItem]().OrderByDesc("id").First(b.Context())
	if e != nil {
		t.Fatal(e)
	}
	return item
}
func shoppingHTTPPath(item models.ShoppingItem) string { return fmt.Sprintf("/shopping/%d", item.ID) }
func shoppingHTTPPickup(t *testing.T, b *laraveltest.Client, item models.ShoppingItem, scope string) url.Values {
	t.Helper()
	return shoppingHTTPControls(t, b.Get("/shopping?store="+url.QueryEscape(scope)).AssertOK().Body, shoppingHTTPPath(item)+"/pickup")
}

func TestShoppingHTTPActualMemberCreateReplayManualDuplicateAndLexicalValidation(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects().WithHeader("Sec-Fetch-Site", "")
	f := shoppingHTTPNew(t, b, "all")
	for _, tc := range []struct{ field, value string }{{"title", ""}, {"quantity", strings.Repeat("q", 81)}, {"store_id", "abc"}, {"version", "-1"}, {"household_version", "1e0"}} {
		draft := f.Clone()
		draft.Set(tc.field, tc.value)
		r := b.WithHeader("HX-Request", "true").Post("/shopping", draft).AssertUnprocessable()
		retained := shoppingHTTPControls(t, r.Body, "/shopping")
		if retained.Get("key") != f.Get("key") || retained.Get(tc.field) != tc.value || retained.Get("quantity") != draft.Get("quantity") {
			t.Fatal("validation discarded entered fields or create intent")
		}
	}
	noToken := f.Clone()
	noToken.Del("_token")
	b.Post("/shopping", noToken).AssertStatus(419)
	b.Post("/shopping", f).AssertRedirect("/shopping?store=all")
	b.Post("/shopping", f).AssertRedirect("/shopping?store=all")
	c.AssertDatabaseCount("shopping_items", 1)
	c.AssertDatabaseCount("entry_activities", 1)
	changed := f.Clone()
	changed.Set("title", "Changed replay intent")
	b.Post("/shopping", changed).AssertStatus(409).AssertSeeHTML(`value="Changed replay intent"`)
	manual := shoppingHTTPNew(t, b, "all")
	b.Post("/shopping", manual).AssertRedirect("/shopping?store=all")
	c.AssertDatabaseCount("shopping_items", 2)
	c.AssertDatabaseCount("entry_activities", 2)
	c.AssertDatabaseCount("chore_credits", 0)
	b.Get("/shopping").AssertOK().AssertSee("2 needed").AssertDontSee("Manage stores")
}

func TestShoppingHTTPGuestAndAttributedDisplayRemainReadOnly(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	signed := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	form := shoppingHTTPNew(t, signed, "all")
	signed.Post("/shopping", form).AssertStatus(302)
	item := shoppingHTTPLast(t, signed)
	path := shoppingHTTPPath(item)
	for _, p := range []string{"/shopping", "/shopping/create", path + "/edit", "/shopping/clear", "/shopping/stores"} {
		c.NewBrowser().WithoutRedirects().Get(p).AssertRedirect("/login")
	}
	manager := c.NewBrowser().ActingAs(&a)
	display, pending := requestedBrowser(t, c, "Shopping frame")
	display.WithoutRedirects().Get("/shopping").AssertRedirect("/device")
	approveBrowser(t, manager, pending, true)
	profile, e := model.Query[models.Person]().First(manager.Context())
	if e != nil {
		t.Fatal(e)
	}
	display.WithoutRedirects().Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertRedirect("/")
	display.Get("/shopping").AssertOK().AssertSee(item.Title).AssertSee("This device is read-only.").AssertDontSee("Add item").AssertDontSee("Manage stores").AssertDontSeeHTML(`action="` + path + `/pickup"`)
	for _, p := range []string{"/shopping/create", path + "/edit", path + "/remove", "/shopping/clear", "/shopping/stores"} {
		display.WithoutRedirects().Get(p).AssertRedirect("/login")
	}
	for _, p := range []string{"/shopping", path, path + "/remove", path + "/pickup", "/shopping/clear", "/shopping/stores"} {
		forged := form.Clone()
		if p == path {
			forged.Set("_method", "PATCH")
		}
		display.WithoutRedirects().Post(p, forged).AssertRedirect("/login")
	}
	signed.Get("/shopping/stores").AssertForbidden()
	signed.Post("/shopping/stores", url.Values{"name": {"Unauthorized"}}).AssertForbidden()
	c.AssertDatabaseCount("shopping_items", 1)
	c.AssertDatabaseCount("shopping_stores", 0)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestShoppingHTTPEditConflictsRetainDraftAndOriginalMetadata(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := shoppingHTTPNew(t, b, "none")
	b.Post("/shopping", f).AssertStatus(302)
	item := shoppingHTTPLast(t, b)
	path := shoppingHTTPPath(item)
	edit := shoppingHTTPControls(t, b.Get(path+"/edit?store=none").AssertOK().Body, path)
	if edit.Get("_method") != "PATCH" {
		t.Fatal("edit omitted native PATCH spoofing")
	}
	edit.Set("title", "Saved title")
	b.Post(path, edit).AssertRedirect("/shopping?store=none")
	edit.Set("title", "Retained <stale> draft")
	b.WithHeader("HX-Request", "true").Post(path, edit).AssertStatus(409).AssertSeeHTML(`value="Retained &lt;stale&gt; draft"`).AssertSee("Household").AssertSee(item.OriginalCreatedAt.UTC().Format(time.RFC3339)).AssertSee("Load").AssertSeeHTML(`type="submit" disabled`)
	fresh := shoppingHTTPControls(t, b.Get(path+"/edit?store=none").AssertOK().Body, path)
	fresh.Set("quantity", "Draft quantity")
	_, e := households.Update(admin.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	b.Post(path, fresh).AssertStatus(409).AssertSeeHTML(`value="Draft quantity"`)
	remove := shoppingHTTPControls(t, b.Get(path+"/remove?store=none").AssertOK().Body, path+"/remove")
	b.Get(path + "/remove?store=none").AssertOK()
	c.AssertDatabaseHas("shopping_items", db.Values{"id": item.ID, "version": 2, "deleted_at": nil})
	b.Post(path+"/remove", remove).AssertRedirect("/shopping?store=none")
	b.Post(path, edit).AssertStatus(409).AssertSee(item.OriginalCreatedAt.UTC().Format(time.RFC3339)).AssertSeeHTML(`value="Retained &lt;stale&gt; draft"`)
	b.Get(path + "/edit").AssertNotFound()
	c.AssertDatabaseCount("entry_activities", 3)
}

func TestShoppingHTTPAttributionChangesCannotSilentlyReassignAnAction(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	profile, e := model.Query[models.Person]().First(admin.Context())
	if e != nil {
		t.Fatal(e)
	}
	id := strconv.FormatInt(profile.ID, 10)
	b.Post("/attribution", url.Values{"person_id": {id}}).AssertStatus(302)
	f := shoppingHTTPNew(t, b, "all")
	b.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	b.Post("/shopping", f).AssertStatus(409).AssertSeeHTML(`value="Fictional shopping item"`)
	b.Post("/attribution", url.Values{"person_id": {id}}).AssertStatus(302)
	f = shoppingHTTPNew(t, b, "all")
	renamed, e := people.Update(admin.Context(), profile.ID, profile.Version, "Renamed actor")
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/shopping", f).AssertStatus(409)
	f = shoppingHTTPNew(t, b, "all")
	if e = people.Archive(admin.Context(), profile.ID, renamed.Version); e != nil {
		t.Fatal(e)
	}
	b.Post("/shopping", f).AssertStatus(409)
	neutral := shoppingHTTPNew(t, b, "all")
	b.Post("/shopping", neutral).AssertStatus(302)
	saved := shoppingHTTPLast(t, b)
	if saved.CreatedByPersonID != nil || saved.CreatedByName != "Household" {
		t.Fatal("archived explicit actor did not require fresh neutral form")
	}
	c.AssertDatabaseCount("shopping_items", 1)
	c.AssertDatabaseCount("entry_activities", 1)
}

func TestShoppingHTTPPickupUsesActualPickerAndIdempotentNativeControls(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	f := shoppingHTTPNew(t, b, "all")
	b.Post("/shopping", f).AssertStatus(302)
	item := shoppingHTTPLast(t, b)
	path := shoppingHTTPPath(item)
	profile, e := model.Query[models.Person]().First(admin.Context())
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/attribution", url.Values{"person_id": {strconv.FormatInt(profile.ID, 10)}}).AssertStatus(302)
	pick := shoppingHTTPPickup(t, b, item, "all")
	if pick.Get("picked") != "true" || pick.Get("actor_person") != strconv.FormatInt(profile.ID, 10) {
		t.Fatal("actual pickup controls omitted desired state/current actor")
	}
	b.Post(path+"/pickup", pick).AssertRedirect("/shopping?store=all")
	b.Post(path+"/pickup", pick).AssertRedirect("/shopping?store=all")
	saved, e := shopping.Find(b.Context(), item.ID)
	if e != nil {
		t.Fatal(e)
	}
	if saved.Version != 2 || saved.CreatedByName != "Household" || saved.CreatedByPersonID != nil || saved.CompletedByPersonID == nil || *saved.CompletedByPersonID != profile.ID || saved.CompletedByName != "Alex" || saved.CompletedByAccountID == nil || *saved.CompletedByAccountID != m.ID || saved.CompletedAt == nil {
		t.Fatal("pickup rewrote creator or lost actual picker")
	}
	b.Get("/shopping").AssertOK().AssertSee("Picked up by").AssertSee("Alex").AssertSee("Reopen")
	reopen := shoppingHTTPPickup(t, b, saved, "all")
	if reopen.Get("picked") != "false" {
		t.Fatal("picked item did not expose Reopen")
	}
	b.Post(path+"/pickup", reopen).AssertStatus(302)
	b.Post(path+"/pickup", reopen).AssertStatus(302)
	reopened, e := shopping.Find(b.Context(), item.ID)
	if e != nil || reopened.Done || reopened.CompletedAt != nil || reopened.CompletedByPersonID != nil {
		t.Fatal("reopen failed to retract pickup metadata", e)
	}
	b.Post(path+"/pickup", pick).AssertStatus(409)
	b.Post("/attribution", url.Values{"person_id": {"0"}}).AssertStatus(302)
	b.Post(path+"/pickup", pick).AssertStatus(409)
	c.AssertDatabaseCount("entry_activities", 3)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingHTTPListScopesAndReviewedClearRemainNarrowAndAtomic(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	b := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	store := shoppingMustStore(t, admin.Context(), "Market")
	other := shoppingMustStore(t, admin.Context(), "Warehouse")
	scope := strconv.FormatInt(store.ID, 10)
	create := func(title string, storeID int64, picked bool) models.ShoppingItem {
		in := shoppingInput()
		in.Title, in.StoreID = title, storeID
		item := shoppingMustCreate(t, b.Context(), in, shopping.Actor{})
		if picked {
			return shoppingMustPick(t, b.Context(), item, shopping.Actor{})
		}
		return item
	}
	first := create("First captured", store.ID, true)
	second := create("Second captured", store.ID, true)
	pending := create("Pending retained", store.ID, false)
	outside := create("Other store retained", other.ID, true)
	any := create("Any store retained", 0, false)
	b.Get("/shopping?store=" + scope).AssertOK().AssertSee(first.Title).AssertSee(second.Title).AssertSee(pending.Title).AssertDontSee(outside.Title).AssertDontSee(any.Title)
	b.Get("/shopping?store=none").AssertOK().AssertSee(any.Title).AssertDontSee(first.Title)
	for _, invalid := range []string{"invalid", "0", "-1", "999999", "01"} {
		b.Get("/shopping?store=" + invalid).AssertUnprocessable().AssertDontSee(first.Title).AssertDontSee(outside.Title)
	}
	review := b.Get("/shopping/clear?store="+scope).AssertOK().AssertHeader("Cache-Control", "no-store")
	captured := shoppingHTTPControls(t, review.Body, "/shopping/clear")
	if len(captured["items[]"]) == 0 && len(captured["items"]) == 0 {
		t.Fatal("review omitted captured item identities")
	}
	c.AssertDatabaseHas("shopping_items", db.Values{"id": first.ID, "deleted_at": nil})
	forged := captured.Clone()
	forged.Add("items[]", fmt.Sprintf("%d:%d:%s", outside.ID, outside.Version, outside.EntryKey))
	b.Post("/shopping/clear", forged).AssertUnprocessable().AssertSee("Nothing was cleared")
	invalidScope := captured.Clone()
	invalidScope.Set("store", "invalid")
	b.Post("/shopping/clear", invalidScope).AssertUnprocessable().AssertSee("Nothing was cleared")
	c.AssertDatabaseHas("shopping_items", db.Values{"id": first.ID, "deleted_at": nil})
	later := create("Newly picked after review", store.ID, true)
	reopened, e := shopping.SetPicked(b.Context(), second.ID, second.Version, 1, false, shopping.Actor{})
	if e != nil {
		t.Fatal(e)
	}
	b.Post("/shopping/clear", captured).AssertStatus(409).AssertSee("Nothing was cleared")
	for _, item := range []models.ShoppingItem{first, second, pending, outside, any, later} {
		if _, e = shopping.Find(b.Context(), item.ID); e != nil {
			t.Fatal("conflicted clear partially removed an item", e)
		}
	}
	shoppingMustPick(t, b.Context(), reopened, shopping.Actor{})
	fresh := shoppingHTTPControls(t, b.Get("/shopping/clear?store="+scope).AssertOK().Body, "/shopping/clear")
	newer := create("Unreviewed later purchase", store.ID, true)
	b.Post("/shopping/clear", fresh).AssertRedirect("/shopping?store=" + scope)
	b.Post("/shopping/clear", fresh).AssertRedirect("/shopping?store=" + scope)
	for _, item := range []models.ShoppingItem{pending, outside, any, newer} {
		if _, e = shopping.Find(b.Context(), item.ID); e != nil {
			t.Fatal("captured clear swept pending/other/unreviewed item", e)
		}
	}
	for _, item := range []models.ShoppingItem{first, second, later} {
		if _, e = shopping.Find(b.Context(), item.ID); !db.IsNotFound(e) {
			t.Fatal("reviewed completed item remained visible", e)
		}
	}
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingHTTPPreviewIsReadOnlyAndAbsentInProduction(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	b.Get("/preview/shopping").AssertOK().AssertSee("Demo list").AssertSee("Oats").AssertSee("5 needed").AssertSee("2 picked up").AssertDontSeeHTML(`action="/shopping/1/pickup"`)
	b.Get("/preview/shopping?store=none&scenario=ready").AssertOK().AssertSee("Dish soap").AssertDontSee("Oats")
	b.Get("/preview/shopping?scenario=long").AssertOK().AssertSee("longer household grocery").AssertSee("Unknown historical attribution").AssertSee("Unknown pickup time")
	b.Get("/preview/shopping?scenario=empty").AssertOK().AssertSee("Nothing on this list").AssertDontSee("Oats")
	b.Get("/preview/shopping?scenario=invalid").AssertNotFound()
	b.Get("/shopping?demo=1&scenario=ready").AssertOK().AssertDontSee("Oats")
	c.AssertDatabaseCount("shopping_items", 0)
	c.AssertDatabaseCount("shopping_stores", 0)
	c.AssertDatabaseCount("jobs", 0)
}

func TestShoppingHTTPPreviewAbsentInNonLocalEnvironments(t *testing.T) {
	for _, env := range []string{"production", "staging"} {
		t.Run(env, func(t *testing.T) {
			c := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": env}))
			a, e := accounts.CreateAdministrator(c.Context(), "Owner", "owner@example.invalid", "administrator test password")
			if e != nil {
				t.Fatal(e)
			}
			b := c.ActingAs(&a)
			_, e = households.Setup(b.Context(), households.SetupInput{Name: "Real household", Timezone: "UTC"})
			if e != nil {
				t.Fatal(e)
			}
			b.Get("/preview/shopping").AssertNotFound()
			c.NewBrowser().WithoutRedirects().Get("/preview/shopping").AssertNotFound()
		})
	}
}

func TestShoppingHTTPAdministratorStoreFormsValidateCASAndRetainAssignments(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a).WithoutRedirects()
	member := c.NewBrowser().ActingAs(&m).WithoutRedirects()
	create := shoppingHTTPControls(t, admin.Get("/shopping/stores/create").AssertOK().Body, "/shopping/stores")
	create.Set("name", "Market")
	bad := create.Clone()
	bad.Set("name", strings.Repeat("s", 61))
	admin.Post("/shopping/stores", bad).AssertUnprocessable().AssertSeeHTML(`value="` + strings.Repeat("s", 61) + `"`)
	admin.Post("/shopping/stores", create).AssertRedirect("/shopping/stores")
	admin.Post("/shopping/stores", create).AssertRedirect("/shopping/stores")
	c.AssertDatabaseCount("shopping_stores", 1)
	store, e := model.Query[models.ShoppingStore]().First(admin.Context())
	if e != nil {
		t.Fatal(e)
	}
	path := fmt.Sprintf("/shopping/stores/%d", store.ID)
	scope := strconv.FormatInt(store.ID, 10)
	in := shoppingHTTPNew(t, member, scope)
	if in.Get("store_id") != scope {
		t.Fatal("new scoped item ignored selected store")
	}
	member.Post("/shopping", in).AssertStatus(302)
	item := shoppingHTTPLast(t, member)
	staleArchive := shoppingHTTPControls(t, admin.Get("/shopping/stores").AssertOK().Body, path+"/archive")
	rename := shoppingHTTPControls(t, admin.Get(path+"/edit").AssertOK().Body, path)
	if rename.Get("_method") != "PATCH" {
		t.Fatal("store rename needs native PATCH spoofing")
	}
	rename.Set("name", "Corner Market")
	admin.Post(path, rename).AssertRedirect("/shopping/stores")
	rename.Set("name", "Retained store draft")
	admin.Post(path, rename).AssertStatus(409).AssertSeeHTML(`value="Retained store draft"`)
	admin.Post(path+"/archive", staleArchive).AssertStatus(409)
	archive := shoppingHTTPControls(t, admin.Get("/shopping/stores").AssertOK().Body, path+"/archive")
	admin.Post(path+"/archive", archive).AssertRedirect("/shopping/stores")
	admin.Get("/shopping/stores").AssertOK().AssertSee("Corner Market (archived)").AssertSee("Restore")
	member.Get("/shopping?store=" + scope).AssertOK().AssertSee(item.Title).AssertSee("Corner Market").AssertSee("(archived)")
	edit := shoppingHTTPControls(t, member.Get(shoppingHTTPPath(item)+"/edit?store="+scope).AssertOK().AssertSee("Corner Market (archived)").Body, shoppingHTTPPath(item))
	if edit.Get("store_id") != scope {
		t.Fatal("archived existing assignment disappeared")
	}
	edit.Set("quantity", "3 packages")
	member.Post(shoppingHTTPPath(item), edit).AssertStatus(302)
	fresh := shoppingHTTPNew(t, member, "all")
	fresh.Set("store_id", scope)
	member.Post("/shopping", fresh).AssertUnprocessable().AssertSee("Corner Market (archived)")
	duplicate := shoppingHTTPControls(t, admin.Get("/shopping/stores/create").AssertOK().Body, "/shopping/stores")
	duplicate.Set("name", "CORNER MARKET")
	admin.Post("/shopping/stores", duplicate).AssertUnprocessable().AssertSeeHTML(`value="CORNER MARKET"`)
	restore := shoppingHTTPControls(t, admin.Get("/shopping/stores").AssertOK().Body, path+"/archive")
	if restore.Get("archived") != "false" {
		t.Fatal("archived store did not expose desired Restore state")
	}
	admin.Post(path+"/archive", restore).AssertRedirect("/shopping/stores")
	admin.Post(path+"/archive", restore).AssertStatus(409)
	saved, e := shopping.Find(member.Context(), item.ID)
	if e != nil || saved.StoreID == nil || *saved.StoreID != store.ID || saved.Quantity != "3 packages" {
		t.Fatal("store lifecycle rewrote stable assignment", e)
	}
	c.AssertDatabaseCount("shopping_stores", 1)
	c.AssertDatabaseCount("shopping_items", 1)
	admin.WithHeader("Sec-Fetch-Site", "").Post(path+"/archive", url.Values{"version": {"4"}, "household_version": {"1"}, "archived": {"true"}}).AssertStatus(419)
}

func shoppingHTTPSection(t *testing.T, body, id string) *html.Node {
	t.Helper()
	doc, e := html.Parse(strings.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for _, a := range n.Attr {
			if a.Key == "id" && a.Val == id {
				found = n
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if found == nil {
		t.Fatal("response omitted expected household summary section")
	}
	return found
}
func shoppingHTTPAttrs(n *html.Node) map[string]string {
	out := map[string]string{}
	for _, a := range n.Attr {
		out[a.Key] = a.Val
	}
	return out
}
func TestShoppingHTTPTodayCountsOnlyPendingAndBoundsFreshEmptyClaims(t *testing.T) {
	c, a, m := calendarDomainFixture(t)
	admin := c.NewBrowser().ActingAs(&a)
	member := c.NewBrowser().ActingAs(&m)
	store := shoppingMustStore(t, admin.Context(), "Market")
	items := []models.ShoppingItem{}
	for _, storeID := range []int64{0, store.ID} {
		in := shoppingInput()
		in.StoreID = storeID
		items = append(items, shoppingMustCreate(t, member.Context(), in, shopping.Actor{}))
	}
	picked := shoppingMustCreate(t, member.Context(), shoppingInput(), shopping.Actor{})
	shoppingMustPick(t, member.Context(), picked, shopping.Actor{})
	page := member.Get("/").AssertOK().AssertSee("2 needed").AssertSee("Market").AssertSee("Any store").AssertSee("Open Shopping")
	attrs := shoppingHTTPAttrs(shoppingHTTPSection(t, page.Body, "shopping"))
	now := time.Date(2026, 12, 2, 14, 40, 0, 0, time.UTC)
	for key, want := range map[string]string{"data-snapshot-kind": "shopping", "data-snapshot-now": strconv.FormatInt(now.UnixMilli(), 10), "data-snapshot-fresh": strconv.FormatInt(now.Add(time.Minute).UnixMilli(), 10), "data-snapshot-expires": strconv.FormatInt(now.Add(5*time.Minute).UnixMilli(), 10)} {
		if attrs[key] != want {
			t.Fatalf("shopping summary omitted bounded freshness field %s", key)
		}
	}
	for _, item := range items {
		shoppingMustPick(t, member.Context(), item, shopping.Actor{})
	}
	empty := member.Get("/").AssertOK().AssertSee("Nothing needed")
	root := shoppingHTTPSection(t, empty.Body, "shopping")
	claims := 0
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, retires bool) {
		for _, a := range n.Attr {
			if a.Key == "data-snapshot-clear" {
				retires = true
			}
		}
		if n.Type == html.TextNode && (strings.Contains(n.Data, "Nothing needed") || strings.Contains(n.Data, "Up to date")) {
			claims++
			if !retires {
				t.Error("shopping fresh-empty claim survives stale/expiry")
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, retires)
		}
	}
	walk(root, false)
	if claims == 0 {
		t.Fatal("fixture omitted confirmed-empty shopping claims")
	}
	_, e := households.Update(admin.Context(), households.UpdateInput{Name: "Maple House", Timezone: "America/New_York", Version: 1})
	if e != nil {
		t.Fatal(e)
	}
	c.TravelTo(time.Date(2026, 12, 3, 4, 59, 0, 0, time.UTC))
	late := member.Get("/").AssertOK().AssertSee("Wednesday, December 2")
	lateAttrs := shoppingHTTPAttrs(shoppingHTTPSection(t, late.Body, "shopping"))
	if lateAttrs["data-snapshot-expires"] != strconv.FormatInt(time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC).UnixMilli(), 10) {
		t.Fatal("saved shopping freshness crossed household midnight")
	}
	c.AssertDatabaseCount("jobs", 0)
	c.AssertDatabaseCount("chore_credits", 0)
}

func TestShoppingHTTPOverCapacitySummaryPreservesOtherTodaySections(t *testing.T) {
	c, _, m := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&m)
	in := calendarInput()
	in.Title = "Calendar remains available"
	in.Start = "15:00"
	calendarMustCreate(t, b.Context(), in, calendar.Actor{})
	chore := models.Chore{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Fictional routine remains available", Routine: "Morning", Date: "2026-12-02", RepeatEvery: 1}
	if e := model.Create(b.Context(), &chore); e != nil {
		t.Fatal(e)
	}
	for range 1001 {
		item := models.ShoppingItem{HouseholdID: 1, Version: 1, EntryKey: shopping.NewKey(), Title: "Imported capacity fixture"}
		if e := model.Create(b.Context(), &item); e != nil {
			t.Fatal(e)
		}
	}
	page := b.Get("/").AssertOK().AssertSee("Calendar remains available").AssertSee("1 due today").AssertSee("Unavailable").AssertDontSee("Nothing needed").AssertDontSee("1001 needed")
	attrs := shoppingHTTPAttrs(shoppingHTTPSection(t, page.Body, "shopping"))
	if attrs["data-state"] != "unavailable" {
		t.Fatal("over-capacity shopping summary became a partial or confirmed-empty success")
	}
	b.Get("/shopping").AssertStatus(503).AssertDontSee("Nothing on this list")
	c.AssertDatabaseCount("jobs", 0)
}
