package sports

import (
	"app/devices"
	"app/models"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Service struct{ Provider Provider }

func NewService(p Provider) *Service { return &Service{Provider: p} }

type Settings struct {
	Version             int64
	Followed, Favorites []string
}

func CurrentSettings(ctx context.Context) (Settings, error) {
	row, e := model.Find[models.SportsSetting](ctx, int64(1))
	if db.IsNotFound(e) {
		return Settings{}, nil
	}
	if e != nil {
		return Settings{}, e
	}
	s := Settings{Version: row.Version}
	if json.Unmarshal([]byte(row.Followed), &s.Followed) != nil || json.Unmarshal([]byte(row.Favorites), &s.Favorites) != nil {
		return Settings{}, errors.New("invalid saved sports settings")
	}
	return s, nil
}
func inputError(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
func unique(v []string) []string {
	out := []string{}
	for _, s := range v {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
func (s *Service) Configure(ctx context.Context, version int64, followed, favorites []string) (Settings, error) {
	if e := auth.Authorize(ctx, models.ManageHousehold()); e != nil {
		return Settings{}, e
	}
	old, e := CurrentSettings(ctx)
	if e != nil {
		return Settings{}, e
	}
	if old.Version != version {
		return Settings{}, ErrConflict
	}
	followed, favorites = unique(followed), unique(favorites)
	if len(followed) > 8 || len(favorites) > 32 {
		return Settings{}, inputError("favorites", "Choose at most eight leagues and 32 teams.")
	}
	for _, id := range followed {
		if _, ok := FindLeague(id); !ok {
			return Settings{}, inputError("followed", "Choose leagues from the list.")
		}
	}
	for _, id := range favorites {
		league, team, ok := strings.Cut(id, ":")
		if _, known := FindLeague(league); !ok || !known || !ValidID(team) {
			return Settings{}, inputError("favorites", "Choose teams from the saved team lists.")
		}
		if slices.Contains(old.Favorites, id) {
			continue
		}
		saved, e := s.read(ctx, Request{Kind: Catalog, League: league})
		if e != nil {
			return Settings{}, e
		}
		found := false
		for _, t := range saved.Data.Teams {
			found = found || t.ID == team
		}
		if !found {
			return Settings{}, inputError("favorites", "Load a current team list before choosing a new favorite.")
		}
	}
	f, _ := json.Marshal(followed)
	v, _ := json.Marshal(favorites)
	e = db.Transaction(ctx, func(ctx context.Context) error {
		if version == 0 {
			item := models.SportsSetting{ID: 1, HouseholdID: 1, Version: 1, Followed: string(f), Favorites: string(v)}
			e := model.Create(ctx, &item)
			if db.IsUniqueViolation(e) {
				return ErrConflict
			}
			return e
		}
		n, e := model.Query[models.SportsSetting]().WhereEq("id", int64(1)).WhereEq("version", version).Update(ctx, db.Values{"version": db.Raw("version + 1"), "followed": string(f), "favorites": string(v)})
		if e == nil && n != 1 {
			return ErrConflict
		}
		return e
	})
	return Settings{Version: version + 1, Followed: followed, Favorites: favorites}, e
}
func Key(r Request) string {
	b, _ := json.Marshal(r)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type Snapshot struct {
	Request                          Request
	Data                             Data
	State, Error                     string
	FetchedAt, FreshUntil, ExpiresAt *time.Time
}

func (s *Service) Read(ctx context.Context, requests []Request) ([]Snapshot, error) {
	if e := devices.RequireRead(ctx); e != nil {
		return nil, e
	}
	if len(requests) > 24 {
		return nil, inputError("league", "Choose fewer resources.")
	}
	out := make([]Snapshot, 0, len(requests))
	for _, r := range requests {
		if e := r.Validate(); e != nil {
			return nil, inputError("league", "Choose a supported sports view.")
		}
		v, e := s.read(ctx, r)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *Service) read(ctx context.Context, r Request) (Snapshot, error) {
	out := Snapshot{Request: r, State: "pending"}
	l, _ := FindLeague(r.League)
	if r.Kind == Standings && !l.Standings {
		out.State = "unsupported"
		return out, nil
	}
	f, e := model.Query[models.SportsFeed]().WhereEq("key", Key(r)).First(ctx)
	if db.IsNotFound(e) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	now := date.Now(ctx)
	out.FetchedAt, out.FreshUntil, out.ExpiresAt, out.Error = f.FetchedAt, f.FreshUntil, f.ExpiresAt, f.LastError
	if f.FetchedAt == nil {
		if f.LastError != "" {
			out.State = "unavailable"
		}
		return out, nil
	}
	if f.ExpiresAt == nil || !now.Before(*f.ExpiresAt) {
		out.State = "expired"
		return out, nil
	}
	if json.Unmarshal([]byte(f.Payload), &out.Data) != nil || ValidateData(r, out.Data) != nil {
		out.State = "unavailable"
		out.Data = Data{}
		return out, nil
	}
	out.State = "fresh"
	if f.LastError != "" || f.FreshUntil == nil || !now.Before(*f.FreshUntil) {
		out.State = "stale"
	}
	return out, nil
}

// Demand records bounded shared interest, never calls a provider. HTTP callers
// queue RefreshSports after this returns; jobs create current followed resources.
func (s *Service) Demand(ctx context.Context, requests []Request) error {
	if e := devices.RequireRead(ctx); e != nil {
		return e
	}
	if len(requests) == 0 || len(requests) > 24 {
		return inputError("league", "Choose at most 24 sports resources.")
	}
	house, e := model.Find[models.Household](ctx, int64(1))
	if e != nil {
		return e
	}
	for _, r := range requests {
		if e := r.Validate(); e != nil {
			return inputError("league", "Choose a supported sports view.")
		}
		if r.Kind == Scores {
			d, _ := time.Parse("2006-01-02", r.Date)
			z, _ := time.LoadLocation(house.Timezone)
			local := date.Now(ctx).In(z)
			today, _ := time.Parse("2006-01-02", local.Format("2006-01-02"))
			if r.Timezone != house.Timezone || d.Before(today.AddDate(0, 0, -30)) || d.After(today.AddDate(0, 0, 30)) {
				return inputError("date", "Choose a date within 30 days of today.")
			}
		}
	}
	return s.ensure(ctx, requests)
}
func (s *Service) ensure(ctx context.Context, requests []Request) error {
	return s.ensureFor(ctx, requests, 24*time.Hour)
}
func (s *Service) ensureFor(ctx context.Context, requests []Request, interest time.Duration) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, e := model.Query[models.Household]().WhereEq("id", int64(1)).LockForUpdate().First(ctx); e != nil {
			return e
		}
		now := date.Now(ctx).UTC()
		_, e := model.Query[models.SportsFeed]().WhereLe("desired_until", now.Add(-7*24*time.Hour)).WhereGroup(func(q *model.Builder[models.SportsFeed]) *model.Builder[models.SportsFeed] {
			return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
		}).Delete(ctx)
		if e != nil {
			return e
		}
		for _, r := range requests {
			key := Key(r)
			count, e := model.Query[models.SportsFeed]().Count(ctx)
			if e != nil {
				return e
			}
			existing, e := model.Query[models.SportsFeed]().WhereEq("key", key).First(ctx)
			if e == nil {
				desired := now.Add(interest)
				if existing.DesiredUntil.After(desired) {
					desired = existing.DesiredUntil
				}
				_, e = model.Query[models.SportsFeed]().WhereEq("id", existing.ID).Update(ctx, db.Values{"desired_until": desired})
				if e != nil {
					return e
				}
				continue
			}
			if !db.IsNotFound(e) {
				return e
			}
			if count >= 128 {
				return inputError("league", "The shared sports request limit is reached. Try again after older requests expire.")
			}
			b, _ := json.Marshal(r)
			item := models.SportsFeed{Key: key, Request: string(b), Kind: r.Kind, League: r.League, DesiredUntil: now.Add(interest), NextAttemptAt: now}
			if e = model.Create(ctx, &item); e != nil {
				return e
			}
		}
		return nil
	})
}
func validText(v string, cap int, required bool) bool {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > cap || required && strings.TrimSpace(v) == "" {
		return false
	}
	for _, c := range v {
		if c < 32 && c != '\n' && c != '\t' {
			return false
		}
	}
	return true
}
func ValidateData(r Request, d Data) error {
	bad := func() error { return &ProviderError{Kind: "invalid_data"} }
	if !validText(d.Source, 80, true) || !validText(d.Coverage, 300, true) || len(d.Teams) > 1000 || len(d.Games) > 1000 {
		return bad()
	}
	team := func(t Team) bool {
		return ValidID(t.ID) && validText(t.Name, 160, true) && validText(t.Abbreviation, 20, true)
	}
	seen := map[string]bool{}
	for _, t := range d.Teams {
		if !team(t) || seen[t.ID] {
			return bad()
		}
		seen[t.ID] = true
	}
	game := func(g Game) bool {
		return ValidID(g.ID) && g.League == r.League && team(g.Home) && team(g.Away) && g.Home.ID != g.Away.ID && (!g.TimeKnown || !g.StartAt.IsZero()) && slices.Contains([]string{"scheduled", "live", "intermission", "final", "postponed", "canceled", "unknown"}, g.Status) && validText(g.StatusText, 200, false) && validText(g.Period, 80, false) && validText(g.Clock, 80, false) && validText(g.Venue, 200, false) && validText(g.Broadcast, 200, false) && (g.HomeScore == nil || *g.HomeScore >= 0 && *g.HomeScore <= 1000) && (g.AwayScore == nil || *g.AwayScore >= 0 && *g.AwayScore <= 1000) && (g.Status != "scheduled" || g.HomeScore == nil && g.AwayScore == nil)
	}
	seen = map[string]bool{}
	for _, g := range d.Games {
		if !game(g) || seen[g.ID] {
			return bad()
		}
		seen[g.ID] = true
	}
	switch r.Kind {
	case Catalog:
		if len(d.Teams) == 0 {
			return bad()
		}
	case Detail:
		if d.Detail == nil || !game(d.Detail.Game) || d.Detail.Game.ID != r.ID || len(d.Detail.Stats) > 80 || len(d.Detail.Lines) > 40 || len(d.Detail.Notes) > 20 {
			return bad()
		}
		for _, n := range d.Detail.Notes {
			if !validText(n, 2000, false) {
				return bad()
			}
		}
		for _, list := range [][]Stat{d.Detail.Stats, d.Detail.Lines} {
			for _, v := range list {
				if !validText(v.Label, 120, true) || !validText(v.Home, 200, false) || !validText(v.Away, 200, false) {
					return bad()
				}
			}
		}
	case Schedule:
		for _, g := range d.Games {
			if g.Home.ID != r.ID && g.Away.ID != r.ID {
				return bad()
			}
		}
	case Standings:
		if d.Table == nil || len(d.Table.Columns) == 0 || len(d.Table.Columns) > 16 || len(d.Table.Groups) == 0 || len(d.Table.Groups) > 64 || !validText(d.Table.Season, 120, false) {
			return bad()
		}
		for _, c := range d.Table.Columns {
			if !validText(c.Label, 40, true) || !validText(c.Key, 40, true) {
				return bad()
			}
		}
		for _, g := range d.Table.Groups {
			if !validText(g.Name, 160, true) || len(g.Rows) > 128 {
				return bad()
			}
			for _, row := range g.Rows {
				if !team(row.Team) || row.Rank < 0 || len(row.Values) != len(d.Table.Columns) {
					return bad()
				}
				for _, v := range row.Values {
					if !validText(v, 80, false) {
						return bad()
					}
				}
			}
		}
	}
	return nil
}
func token() string {
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
