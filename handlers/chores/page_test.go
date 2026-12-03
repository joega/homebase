package chores

import (
	"app/attribution"
	domain "app/chores"
	"app/models"
	"bytes"
	"html/template"
	"net/url"
	"os"
	"strings"
	"testing"
)

func renderPresentation(t *testing.T, name string, data any) string {
	t.Helper()
	tmpl := template.New("layout").Funcs(template.FuncMap{"csrfField": func() template.HTML { return `<input name="_token" value="test">` }})
	tmpl = template.Must(tmpl.Parse(`{{define "layout"}}{{template "content" .}}{{end}}`))
	for _, file := range []string{name, "item"} {
		body, e := os.ReadFile("../../resources/views/chores/" + file + ".html")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tmpl.New("chores." + file).Parse(string(body)); e != nil {
			t.Fatal(e)
		}
	}
	var out bytes.Buffer
	if e := tmpl.ExecuteTemplate(&out, "chores."+name, data); e != nil {
		t.Fatal(e)
	}
	return out.String()
}
func TestChoreListPreservesCompleterAndDisablesFutureActions(t *testing.T) {
	b := domain.Demo(domain.Filter{Scope: "all"}, "")
	p := makePage(b, true, false, attribution.Actor{PersonID: 2, Version: 7}, "")
	if p.DueCount != 4 || p.DoneCount != 2 {
		t.Fatalf("counts %+v", p)
	}
	var future, completed ItemView
	for _, g := range p.Groups {
		for _, v := range g.Pending {
			if v.ID == 7 {
				future = v
			}
		}
	}
	for _, v := range p.Done {
		if v.ID == 5 {
			completed = v
		}
	}
	if future.CanComplete || !future.CanWrite || !strings.Contains(future.Schedule, "2026-12-05") {
		t.Fatal("future chore can be completed or lost its schedule")
	}
	if completed.Assignee != "Alex" || !strings.Contains(completed.Completion, "Jamie") {
		t.Fatal("completer confused with assignee")
	}
	body := renderPresentation(t, "show", struct{ Chores Page }{p})
	if strings.Contains(body, `action="/chores/7/complete"`) || !strings.Contains(body, `name="actor_person" value="2"`) || !strings.Contains(body, `name="actor_version" value="7"`) || !strings.Contains(body, `name="done" value="false"`) {
		t.Fatal("completion permissions or explicit version fields lost")
	}
}
func TestChoreDeviceAndDemoAreReadOnly(t *testing.T) {
	for _, test := range []struct{ write, demo bool }{{false, false}, {true, true}} {
		p := makePage(domain.Demo(domain.Filter{}, ""), test.write, test.demo, attribution.Actor{}, "")
		body := renderPresentation(t, "show", struct{ Chores Page }{p})
		if strings.Contains(body, `method="post"`) || strings.Contains(body, `href="/chores/create`) || strings.Contains(body, `/edit?`) || strings.Contains(body, `href="/chores/settings`) {
			t.Fatal("read-only view contains write actions")
		}
		if !strings.Contains(body, "Completed by Jamie") {
			t.Fatal("read-only view lost completion attribution")
		}
	}
}
func TestContributionDatesAndIndependentFilters(t *testing.T) {
	p := makeChartsPage(domain.DemoChart(domain.ChartFilter{Period: "month", Date: "2026-01-31"}), false)
	p.SetFilters(domain.Filter{Person: "2", Routine: "Evening", Scope: "all"}, "1", domain.Demo(domain.Filter{}, "").People)
	u, _ := url.Parse(p.NextURL)
	q := u.Query()
	if q.Get("date") != "2026-02-01" || q.Get("person") != "2" || q.Get("chart_person") != "1" || q.Get("routine") != "Evening" || q.Get("scope") != "all" {
		t.Fatal("month navigation lost its independent filters:", p.NextURL)
	}
	body := renderPresentation(t, "charts", struct{ Charts ChartPage }{p})
	if !strings.Contains(body, `name="chart_person"`) || !strings.Contains(body, `name="person" value="2"`) {
		t.Fatal("chart/person filters were coupled")
	}
}
func TestRetainedHistoryPreservesUnknownAndPagination(t *testing.T) {
	p := makeHistoryPage([]models.ChoreCredit{{Title: "<Removed chore>", PersonName: "Former name", AssignedPersonName: "", Day: "2020-02-29"}}, 41, false)
	p.SetEntryKey(strings.Repeat("a", 32))
	body := renderPresentation(t, "history", struct{ History HistoryPage }{p})
	for _, want := range []string{"&lt;Removed chore&gt;", "Former name (unknown person)", "Unknown assignee", "Time unknown", "2020-02-29"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing retained history %q", want)
		}
	}
	u, _ := url.Parse(p.NextURL)
	if u.Query().Get("key") != strings.Repeat("a", 32) || u.Query().Get("before") != "41" {
		t.Fatal("history pagination lost exact chore identity")
	}
}
func TestContributionZerosAndContextAreAccessible(t *testing.T) {
	p := makeChartsPage(domain.DemoChart(domain.ChartFilter{Period: "day", Date: "2026-12-02"}), true)
	if len(p.Bars) != 7 {
		t.Fatal("day context must include seven dates")
	}
	body := renderPresentation(t, "charts", struct{ Charts ChartPage }{p})
	if !strings.Contains(body, "Totals and badges describe the selected day") || !strings.Contains(body, "2026-12-02:") || strings.Contains(body, "ZgotmplZ") {
		t.Fatal("chart lacks accessible exact date/count or safe CSS")
	}
	empty := makePage(domain.Demo(domain.Filter{}, "empty"), false, true, attribution.Actor{}, "empty")
	if !empty.Empty || empty.DueCount != 0 {
		t.Fatal("empty demo fabricated chores")
	}
	shared := domain.DemoChart(domain.ChartFilter{Period: "month", Date: "2026-11-02", Person: "household"})
	if shared.Total != 0 || len(shared.People) != 1 || shared.People[0].Name != "Household" || shared.People[0].Badge != "Shared stars" {
		t.Fatal("preview household filter assigned unknown historical credit", shared)
	}
}
