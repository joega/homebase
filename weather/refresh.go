package weather

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"app/devices"
	"app/models"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Refresh is scheduler/worker-owned. Failed sources back off independently;
// they do not prevent another due source from being fetched.
func (s *Service) Refresh(ctx context.Context) error {
	location, err := CurrentLocation(ctx)
	if err != nil || location == nil || !location.Enabled {
		return err
	}
	for _, kind := range []string{ForecastFeed, AlertsFeed, AQFeed} {
		if err := s.refreshFeed(ctx, location, kind); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) LoadRadar(ctx context.Context) error { return s.LoadRadarVersion(ctx, 0) }

func (s *Service) LoadRadarVersion(ctx context.Context, version int64) error {
	if err := devices.RequireRead(ctx); err != nil {
		return err
	}
	location, err := CurrentLocation(ctx)
	if err != nil {
		return err
	}
	if location == nil || !location.Enabled {
		return inputError("location_id", "Choose a household weather location first.")
	}
	if version > 0 && location.Version != version {
		return ErrConflict
	}
	return s.refreshFeed(ctx, location, RadarFeed)
}

func (s *Service) refreshFeed(ctx context.Context, location *models.WeatherLocation, kind string) error {
	now := date.Now(ctx).UTC()
	token := randomLease()
	until := now.Add(time.Minute)
	changed, err := model.Query[models.WeatherFeed]().WhereEq("weather_location_id", location.ID).WhereEq("location_version", location.Version).WhereEq("kind", kind).
		WhereLe("next_attempt_at", now).WhereGroup(func(q *model.Builder[models.WeatherFeed]) *model.Builder[models.WeatherFeed] {
		return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
	}).
		Update(ctx, db.Values{"lease_token": token, "lease_until": until})
	if err != nil || changed != 1 {
		return err
	}
	// Also release if cancellation or a database error arrives between claim and
	// reading the row. A newer generation/token can never be cleared by this owner.
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer stop()
		_, _ = model.Query[models.WeatherFeed]().WhereEq("kind", kind).WhereEq("location_version", location.Version).WhereEq("lease_token", token).Update(cleanup, db.Values{"lease_token": "", "lease_until": nil})
	}()
	feed, err := model.Query[models.WeatherFeed]().WhereEq("kind", kind).WhereEq("lease_token", token).First(ctx)
	if err != nil {
		return err
	}
	timeout := 12 * time.Second
	if kind == RadarFeed {
		timeout = 25 * time.Second
	}
	work, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	place := locationPlace(location)
	var data any
	validAt := now
	switch kind {
	case ForecastFeed:
		var value Forecast
		value, err = s.Forecasts.Forecast(work, place, now)
		data = value
		validAt = value.Current.At
	case AlertsFeed:
		var value []Alert
		value, err = s.Safety.Alerts(work, place, now)
		if value == nil {
			value = []Alert{}
		}
		data = value
	case AQFeed:
		var value AirQuality
		value, err = s.Safety.AirQuality(work, place, now)
		data = value
		validAt = value.ValidAt
	case RadarFeed:
		var value Radar
		value, err = s.Images.Radar(work, place, now)
		data = value
		validAt = value.ObservedAt
	}
	if err == nil && work.Err() != nil {
		err = work.Err()
	}
	if err == nil && (validAt.IsZero() || validAt.After(now.Add(time.Minute))) {
		err = &ProviderError{Kind: "invalid_data"}
	}
	var payload []byte
	if err == nil {
		payload, err = json.Marshal(data)
		if len(payload) > 4<<20 {
			err = &ProviderError{Kind: "invalid_data"}
		}
	}
	// Cleanup has a short independent deadline so cancellation never publishes
	// partial work or leaves a live lease until the original job deadline.
	commitCtx, close := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer close()
	values := db.Values{"lease_token": "", "lease_until": nil}
	if err != nil {
		code, extra := failureDetails(err)
		failures := min(feed.FailureCount+1, int64(20))
		delay := time.Minute * time.Duration(1<<min(failures-1, int64(5)))
		if delay > 30*time.Minute {
			delay = 30 * time.Minute
		}
		if extra > delay {
			delay = extra
		}
		if code == "unsupported" {
			delay = 24 * time.Hour
		}
		values["last_error"], values["failure_count"], values["next_attempt_at"] = code, failures, now.Add(delay)
	} else {
		base := now
		if validAt.Before(base) {
			base = validAt
		}
		fresh, expires, next := now.Add(15*time.Minute), base.Add(2*time.Hour), now.Add(15*time.Minute)
		switch kind {
		case ForecastFeed:
			if cap := validAt.Add(time.Hour); cap.Before(fresh) {
				fresh = cap
			}
		case AlertsFeed:
			fresh, expires, next = now.Add(2*time.Minute), now.Add(15*time.Minute), now.Add(2*time.Minute)
		case AQFeed:
			fresh, expires, next = base.Add(2*time.Hour), base.Add(6*time.Hour), now.Add(time.Hour)
		case RadarFeed:
			fresh, expires, next = base.Add(15*time.Minute), base.Add(30*time.Minute), now.Add(5*time.Minute)
		}
		if !expires.After(now) {
			values["last_error"], values["failure_count"], values["next_attempt_at"] = "invalid_data", feed.FailureCount+1, now.Add(time.Minute)
		} else {
			values["payload"], values["fetched_at"], values["valid_at"], values["fresh_until"], values["expires_at"] = string(payload), now, validAt, fresh, expires
			values["last_error"], values["failure_count"], values["next_attempt_at"] = "", int64(0), next
		}
	}
	_, saveErr := model.Query[models.WeatherFeed]().WhereEq("id", feed.ID).WhereEq("location_version", location.Version).WhereEq("lease_token", token).Update(commitCtx, values)
	if saveErr != nil {
		return saveErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func failureDetails(err error) (string, time.Duration) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled", 0
	}
	var provider *ProviderError
	if errors.As(err, &provider) {
		allowed := map[string]bool{"unsupported": true, "invalid_data": true, "busy": true, "provider_unavailable": true, "network_unavailable": true, "invalid_content_type": true, "provider_warning": true, "invalid_response": true, "request_failed": true, "invalid_endpoint": true}
		if allowed[provider.Kind] {
			return provider.Kind, min(max(provider.RetryAfter, 0), time.Hour)
		}
	}
	return "provider_unavailable", 0
}
