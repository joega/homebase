package sports

import (
	"app/models"
	"context"
	"encoding/json"
	"errors"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"sync"
	"time"
)

// Refresh owns provider work. A bounded worker pair processes oldest due feeds;
// row leases coalesce jobs across application processes, independent of browsers.
func (s *Service) Refresh(ctx context.Context) error {
	settings, e := CurrentSettings(ctx)
	if e != nil {
		return e
	}
	house, e := model.Find[models.Household](ctx, int64(1))
	if db.IsNotFound(e) {
		return nil
	}
	if e != nil {
		return e
	}
	zone, e := time.LoadLocation(house.Timezone)
	if e != nil {
		return e
	}
	now := date.Now(ctx).UTC()
	requests := []Request{}
	for _, league := range settings.Followed {
		requests = append(requests, Request{Kind: Scores, League: league, Date: now.In(zone).Format("2006-01-02"), Timezone: house.Timezone})
	}
	if len(requests) > 0 {
		if e = s.ensureFor(ctx, requests, 2*time.Minute); e != nil {
			return e
		}
	}
	// ensureFor stamps newly created rows using the current clock. Re-read it
	// before selecting due work so the first moving-clock worker includes them.
	now = date.Now(ctx).UTC()
	feeds, e := model.Query[models.SportsFeed]().WhereGt("desired_until", now).WhereLe("next_attempt_at", now).WhereGroup(func(q *model.Builder[models.SportsFeed]) *model.Builder[models.SportsFeed] {
		return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
	}).OrderBy("next_attempt_at").OrderBy("id").Limit(8).Get(ctx)
	if e != nil {
		return e
	}
	jobs := make(chan models.SportsFeed)
	errs := make(chan error, len(feeds))
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			for f := range jobs {
				if e := s.refreshFeed(ctx, f, house.Timezone); e != nil {
					errs <- e
				}
			}
		})
	}
	for _, f := range feeds {
		select {
		case jobs <- f:
		case <-ctx.Done():
			close(jobs)
			workers.Wait()
			return ctx.Err()
		}
	}
	close(jobs)
	workers.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			return e
		}
	}
	return ctx.Err()
}
func (s *Service) refreshFeed(ctx context.Context, feed models.SportsFeed, timezone string) error {
	now := date.Now(ctx).UTC()
	lease := token()
	until := now.Add(90 * time.Second)
	n, e := model.Query[models.SportsFeed]().WhereEq("id", feed.ID).WhereLe("next_attempt_at", now).WhereGt("desired_until", now).WhereGroup(func(q *model.Builder[models.SportsFeed]) *model.Builder[models.SportsFeed] {
		return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
	}).Update(ctx, db.Values{"lease_token": lease, "lease_until": until})
	if e != nil || n != 1 {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_, _ = model.Query[models.SportsFeed]().WhereEq("id", feed.ID).WhereEq("lease_token", lease).Update(cleanup, db.Values{"lease_token": "", "lease_until": nil})
	}()
	var request Request
	e = json.Unmarshal([]byte(feed.Request), &request)
	if e == nil {
		e = request.Validate()
	}
	if e != nil || request.Kind == Scores && request.Timezone != timezone {
		_, e = model.Query[models.SportsFeed]().WhereEq("id", feed.ID).WhereEq("lease_token", lease).Update(ctx, db.Values{"desired_until": now, "last_error": "obsolete", "lease_token": "", "lease_until": nil})
		return e
	}
	work, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	data, e := s.Provider.Fetch(work, request, now)
	if e == nil {
		e = work.Err()
	}
	if e == nil {
		e = ValidateData(request, data)
	}
	payload := []byte{}
	if e == nil {
		payload, e = json.Marshal(data)
		if len(payload) > 4<<20 {
			e = &ProviderError{Kind: "invalid_data"}
		}
	}
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	values := db.Values{"lease_token": "", "lease_until": nil}
	if e != nil {
		code, extra := "provider_unavailable", time.Duration(0)
		var p *ProviderError
		if errors.As(e, &p) {
			switch p.Kind {
			case "unsupported", "invalid_data", "invalid_request", "network_unavailable", "invalid_content_type", "provider_unavailable":
				code = p.Kind
			}
			extra = min(max(p.RetryAfter, 0), time.Hour)
		}
		if errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
			code = "cancelled"
		}
		failures := min(feed.FailureCount+1, int64(20))
		delay := min(time.Minute*time.Duration(1<<min(failures-1, int64(5))), 30*time.Minute)
		if extra > delay {
			delay = extra
		}
		if code == "unsupported" {
			delay = 24 * time.Hour
		}
		values["last_error"], values["failure_count"], values["next_attempt_at"] = code, failures, now.Add(delay)
	} else {
		fresh, expires := deadlines(request, data, now)
		values["payload"], values["fetched_at"], values["fresh_until"], values["expires_at"], values["next_attempt_at"] = string(payload), now, fresh, expires, fresh
		values["last_error"], values["failure_count"] = "", int64(0)
	}
	// A household timezone change while work was in flight cannot publish a stale
	// local-day context. Its old keyed feed is retired; new jobs use the new key.
	if request.Kind == Scores {
		house, err := model.Find[models.Household](save, int64(1))
		if err != nil {
			return err
		}
		if house.Timezone != request.Timezone {
			values = db.Values{"desired_until": now, "lease_token": "", "lease_until": nil, "last_error": "obsolete"}
		}
	}
	_, saveErr := model.Query[models.SportsFeed]().WhereEq("id", feed.ID).WhereEq("lease_token", lease).Update(save, values)
	if saveErr != nil {
		return saveErr
	}
	return ctx.Err()
}
func deadlines(r Request, d Data, now time.Time) (time.Time, time.Time) {
	fresh, expires := now.Add(10*time.Minute), now.Add(2*time.Hour)
	// Team listings can include today's ongoing game. Its score obeys the live
	// policy too, rather than inheriting the longer schedule retention window.
	if r.Kind == Schedule {
		for _, g := range d.Games {
			if g.Status == "live" || g.Status == "intermission" {
				return now.Add(time.Minute), now.Add(10 * time.Minute)
			}
		}
	}
	switch r.Kind {
	case Catalog:
		fresh, expires = now.Add(24*time.Hour), now.Add(7*24*time.Hour)
	case Standings, Schedule:
		fresh, expires = now.Add(time.Hour), now.Add(24*time.Hour)
	default:
		live := false
		games := d.Games
		if d.Detail != nil {
			games = []Game{d.Detail.Game}
		}
		for _, g := range games {
			if g.Status == "live" || g.Status == "intermission" {
				live = true
				fresh, expires = now.Add(time.Minute), now.Add(10*time.Minute)
				break
			}
		}
		if r.Kind == Scores {
			zone, _ := time.LoadLocation(r.Timezone)
			today := now.In(zone).Format("2006-01-02")
			if r.Date < today && !live {
				fresh, expires = now.Add(6*time.Hour), now.Add(48*time.Hour)
			} else if len(games) == 0 && d.Complete {
				fresh, expires = now.Add(time.Hour), now.Add(6*time.Hour)
			}
			if r.Date == today {
				local := now.In(zone)
				midnight := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, zone)
				if expires.After(midnight) {
					expires = midnight
				}
				if !fresh.Before(expires) {
					fresh = expires.Add(-time.Millisecond)
				}
			}
		}
	}
	return fresh, expires
}
