package sportssettings

import (
	"app/households"
	"app/jobs"
	"app/models"
	"app/services"
	"app/sports"
	"errors"
	"go.laravel.com/auth"
	"go.laravel.com/queue"
	"go.laravel.com/web"
	"net/http"
	"slices"
	"strings"
)

type Choice struct {
	ID, Name string
	Checked  bool
}
type Form struct {
	Version                  int64    `json:"version"`
	Followed                 []string `json:"followed"`
	Favorites                []string `json:"favorites"`
	League                   string   `json:"league"`
	Leagues, Teams, Retained []Choice `json:"-"`
	Status, State, Updated   string   `json:"-"`
	Conflict                 bool     `json:"-"`
}

func allowed(r *web.Request) *web.Response {
	if e := auth.Authorize(r, models.ManageHousehold()); e != nil {
		return web.Fail(e)
	}
	h, e := households.Current(r)
	if e != nil {
		return web.Fail(e)
	}
	if h == nil {
		return web.Redirect("/")
	}
	return nil
}
func Show(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	q, e := r.Query[struct {
		League string `json:"league"`
	}]()
	if e != nil {
		return web.Fail(e)
	}
	settings, e := sports.CurrentSettings(r)
	if e != nil {
		return web.Fail(e)
	}
	form := Form{Version: settings.Version, Followed: settings.Followed, Favorites: settings.Favorites, League: q.League}
	if e = populate(r, &form); e != nil {
		return web.Fail(e)
	}
	form.Status, _ = r.Session().Value[string]("status")
	return render(form)
}
func Update(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	form, e := r.Bind[Form]()
	if e != nil {
		return web.Fail(e)
	}
	_, e = services.From(r).Sports.Configure(r, form.Version, form.Followed, form.Favorites)
	if e != nil {
		if p := populate(r, &form); p != nil {
			return web.Fail(p)
		}
		if errors.Is(e, sports.ErrConflict) {
			form.Conflict = true
			return render(form).WithStatus(http.StatusConflict)
		}
		var input *web.InputError
		if errors.As(e, &input) {
			return render(form).WithErrors(input).WithStatus(http.StatusUnprocessableEntity)
		}
		return web.Fail(e)
	}
	if _, e = queue.Dispatch(r, jobs.RefreshSports{}); e != nil {
		return web.Redirect("/settings/sports").With("status", "Following saved. The scheduled worker will update due sports feeds.")
	}
	return web.Redirect("/settings/sports?league="+form.League).With("status", "Sports following saved. Shared updates are queued.")
}
func LoadTeams(r *web.Request) *web.Response {
	if response := allowed(r); response != nil {
		return response
	}
	form, e := r.Bind[Form]()
	if e != nil {
		return web.Fail(e)
	}
	if _, ok := sports.FindLeague(form.League); !ok {
		return web.Abort(http.StatusNotFound)
	}
	if e = services.From(r).Sports.Demand(r, []sports.Request{{Kind: sports.Catalog, League: form.League}}); e != nil {
		return web.Fail(e)
	}
	message := "Shared team-list update queued. Refresh the view to check for saved teams."
	if _, e = queue.Dispatch(r, jobs.RefreshSports{}); e != nil {
		message = "Team-list request saved. The scheduled worker will retry later."
	}
	if r.Header.Get("HX-Request") == "true" {
		return web.HTML(message+" Your draft is unchanged. Save it before reloading the team list.").WithHeader("Cache-Control", "no-store")
	}
	return web.Redirect("/settings/sports?league="+form.League).With("status", message)
}
func populate(r *web.Request, f *Form) error {
	if _, ok := sports.FindLeague(f.League); !ok {
		f.League = "nhl"
	}
	requests := []sports.Request{}
	for _, l := range sports.Leagues {
		f.Leagues = append(f.Leagues, Choice{ID: l.ID, Name: l.Name, Checked: slices.Contains(f.Followed, l.ID)})
		requests = append(requests, sports.Request{Kind: sports.Catalog, League: l.ID})
	}
	saved, e := services.From(r).Sports.Read(r, requests)
	if e != nil {
		return e
	}
	names := map[string]string{}
	for _, s := range saved {
		for _, t := range s.Data.Teams {
			names[s.Request.League+":"+t.ID] = t.Name
		}
		if s.Request.League == f.League {
			f.State = s.State
			if s.FetchedAt != nil {
				f.Updated = s.FetchedAt.Format("2006-01-02 15:04 MST")
			}
			for _, t := range s.Data.Teams {
				key := s.Request.League + ":" + t.ID
				f.Teams = append(f.Teams, Choice{ID: key, Name: t.Name, Checked: slices.Contains(f.Favorites, key)})
			}
		}
	}
	for _, id := range f.Favorites {
		if strings.HasPrefix(id, f.League+":") && slices.ContainsFunc(f.Teams, func(c Choice) bool { return c.ID == id }) {
			continue
		}
		name := names[id]
		if name == "" {
			name = id + " · saved team identity"
		}
		f.Retained = append(f.Retained, Choice{ID: id, Name: name, Checked: true})
	}
	return nil
}
func render(f Form) *web.Response {
	return web.View("settings.sports", f).WithHeader("Cache-Control", "no-store")
}
