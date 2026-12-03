package feature_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"app/calendar"
	"golang.org/x/net/html"
)

func TestCalendarReviewRetainedEditKeepsKnownOriginalCreationMetadata(t *testing.T) {
	c, _, member := calendarDomainFixture(t)
	b := c.NewBrowser().ActingAs(&member).WithoutRedirects()
	f := calendarHTTPNew(t, b)
	b.Post("/calendar/events", f).AssertStatus(302)
	item := calendarHTTPLast(t, b)
	path := calendarHTTPPath(item)
	edit := calendarHTTPForm(t, b.Get(path+"/edit").AssertOK().Body)
	originalTime := item.OriginalCreatedAt.UTC().Format(time.RFC3339)
	invalid := edit.Clone()
	invalid.Set("title", "")
	invalid.Set("created_by", "Forged creator")
	invalid.Set("original_created", "Forged creation time")
	b.Post(path, invalid).AssertUnprocessable().AssertSee("Originally added by Household").AssertSee(originalTime).AssertDontSee("Forged creator").AssertDontSee("Forged creation time")
	newer := calendarInput()
	newer.Version = item.Version
	newer.Title = "A saved change from another browser"
	saved, err := calendar.Update(b.Context(), item.ID, newer, calendar.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	edit.Set("title", "Retained stale draft")
	b.Post(path, edit).AssertStatus(409).AssertSee("Originally added by Household").AssertSee(originalTime).AssertSeeHTML(`name="version" value="` + strconv.FormatInt(item.Version, 10) + `"`)
	if err := calendar.Remove(b.Context(), item.ID, saved.Version, 1, calendar.Actor{}); err != nil {
		t.Fatal(err)
	}
	b.Post(path, edit).AssertStatus(409).AssertSee("Originally added by Household").AssertSee(originalTime).AssertSeeHTML(`value="Retained stale draft"`)
}

func TestCalendarReviewEmptyFreshnessClaimsAllRetireWithTheSnapshot(t *testing.T) {
	c, _, member := calendarDomainFixture(t)
	response := c.NewBrowser().ActingAs(&member).Get("/").AssertOK().AssertSee("No events today")
	doc, err := html.Parse(strings.NewReader(response.Body))
	if err != nil {
		t.Fatal(err)
	}
	claims := 0
	var walk func(*html.Node, bool, bool)
	walk = func(n *html.Node, agenda, retiresAtStale bool) {
		for _, a := range n.Attr {
			if a.Key == "id" && a.Val == "calendar" {
				agenda = true
			}
			if a.Key == "data-snapshot-clear" {
				retiresAtStale = true
			}
		}
		if agenda && n.Type == html.TextNode && strings.Contains(n.Data, "Up to date") {
			claims++
			if !retiresAtStale {
				t.Error("fresh empty agenda label survives the snapshot's stale/expiry boundary")
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, agenda, retiresAtStale)
		}
	}
	walk(doc, false, false)
	if claims == 0 {
		t.Fatal("fixture did not render its fresh empty agenda claims")
	}
}
