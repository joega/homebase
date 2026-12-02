package weather

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"app/devices"
	"app/models"
	"go.laravel.com/auth"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

var ErrConflict = errors.New("weather settings changed while you were editing")

const (
	ForecastFeed = "forecast"
	AlertsFeed   = "alerts"
	AQFeed       = "airquality"
	RadarFeed    = "radar"
)

// Service has explicitly wired provider dependencies; reading never fetches.
type Service struct {
	Forecasts ForecastProvider
	Safety    SafetyProvider
	Images    RadarProvider
}

func NewService(f ForecastProvider, s SafetyProvider, r RadarProvider) *Service {
	return &Service{Forecasts: f, Safety: s, Images: r}
}

func CurrentLocation(ctx context.Context) (*models.WeatherLocation, error) {
	item, err := model.Find[models.WeatherLocation](ctx, int64(1))
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func locationPlace(item *models.WeatherLocation) Place {
	return Place{ID: item.GeoID, Name: item.Name, Region: item.Region, Country: item.Country, CountryCode: item.CountryCode, Latitude: item.Latitude, Longitude: item.Longitude, Timezone: item.Timezone}
}

func (s *Service) Search(ctx context.Context, query string) ([]Place, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < 2 {
		return []Place{}, nil
	}
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 100 {
		return nil, inputError("query", "Use a city name between 2 and 100 characters.")
	}
	sum := sha256.Sum256([]byte(strings.ToLower(query)))
	key := "weather:search:" + hex.EncodeToString(sum[:])
	if saved, ok, err := cache.Get[[]Place](ctx, key); err != nil {
		return nil, err
	} else if ok {
		return saved, nil
	}
	var places []Place
	acquired, err := cache.Lock(ctx, key+":lock", 15*time.Second).Run(ctx, func(ctx context.Context) error {
		if saved, ok, err := cache.Get[[]Place](ctx, key); err != nil {
			return err
		} else if ok {
			places = saved
			return nil
		}
		found, err := s.Forecasts.Search(ctx, query)
		if err != nil {
			return err
		}
		if len(found) > 8 {
			return &ProviderError{Kind: "invalid_data"}
		}
		for _, place := range found {
			if ValidatePlace(place) != nil {
				return &ProviderError{Kind: "invalid_data"}
			}
		}
		places = found
		return cache.Put(ctx, key, places, 15*time.Minute)
	})
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, &ProviderError{Kind: "busy"}
	}
	return places, nil
}

// Configure resolves provider identity on the server and publishes all setting
// and feed-generation changes in one transaction. It never commits fake input.
func (s *Service) Configure(ctx context.Context, providerID, version int64) (models.WeatherLocation, error) {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return models.WeatherLocation{}, err
	}
	if providerID < 1 || version < 0 {
		return models.WeatherLocation{}, inputError("location_id", "Choose a location from the search results.")
	}
	current, err := CurrentLocation(ctx)
	if err != nil {
		return models.WeatherLocation{}, err
	}
	if current == nil && version != 0 || current != nil && current.Version != version {
		return models.WeatherLocation{}, ErrConflict
	}
	place, err := s.Forecasts.Place(ctx, providerID)
	if err != nil {
		return models.WeatherLocation{}, err
	}
	if place.ID != providerID || ValidatePlace(place) != nil {
		return models.WeatherLocation{}, &ProviderError{Kind: "invalid_data"}
	}
	item := models.WeatherLocation{ID: 1, HouseholdID: 1, GeoID: place.ID, Name: place.Name, Region: place.Region, Country: place.Country, CountryCode: place.CountryCode, Latitude: place.Latitude, Longitude: place.Longitude, Timezone: place.Timezone, Enabled: true, Version: version + 1}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if version == 0 {
			if err := model.Create(ctx, &item); err != nil {
				if db.IsUniqueViolation(err) {
					return ErrConflict
				}
				return err
			}
			for _, kind := range []string{ForecastFeed, AlertsFeed, AQFeed, RadarFeed} {
				feed := models.WeatherFeed{WeatherLocationID: 1, LocationVersion: 1, Kind: kind, NextAttemptAt: date.Now(ctx).UTC()}
				if err := model.Create(ctx, &feed); err != nil {
					return err
				}
			}
		} else {
			changed, err := model.Query[models.WeatherLocation]().WhereEq("id", int64(1)).WhereEq("version", version).Update(ctx, db.Values{
				"geo_id": place.ID, "name": place.Name, "region": place.Region, "country": place.Country, "country_code": place.CountryCode, "latitude": place.Latitude, "longitude": place.Longitude, "timezone": place.Timezone, "enabled": true, "version": db.Raw("version + 1"),
			})
			if err != nil {
				return err
			}
			if changed != 1 {
				return ErrConflict
			}
			if err := resetFeeds(ctx, version+1); err != nil {
				return err
			}
		}
		item, err = model.Find[models.WeatherLocation](ctx, int64(1))
		return err
	})
	return item, err
}

func (s *Service) Disconnect(ctx context.Context, version int64) error {
	if err := auth.Authorize(ctx, models.ManageHousehold()); err != nil {
		return err
	}
	if version < 1 {
		return inputError("version", "Load the saved weather settings before editing.")
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		changed, err := model.Query[models.WeatherLocation]().WhereEq("id", int64(1)).WhereEq("version", version).Update(ctx, db.Values{"enabled": false, "version": db.Raw("version + 1")})
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrConflict
		}
		return resetFeeds(ctx, version+1)
	})
}

func resetFeeds(ctx context.Context, version int64) error {
	_, err := model.Query[models.WeatherFeed]().WhereEq("weather_location_id", int64(1)).Update(ctx, db.Values{
		"location_version": version, "payload": "", "fetched_at": nil, "valid_at": nil, "fresh_until": nil, "expires_at": nil, "next_attempt_at": date.Now(ctx).UTC(), "failure_count": int64(0), "last_error": "", "lease_token": "", "lease_until": nil,
	})
	return err
}

func inputError(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

type FeedStatus struct {
	State                                     string
	FetchedAt, ValidAt, FreshUntil, ExpiresAt *time.Time
	NextAttemptAt                             time.Time
	ErrorCode                                 string
}

type Reading struct {
	Location       *models.WeatherLocation
	Forecast       *Forecast
	ForecastStatus FeedStatus
	Alerts         []Alert
	AlertsStatus   FeedStatus
	AQ             *AirQuality
	AQStatus       FeedStatus
	Radar          *Radar
	RadarStatus    FeedStatus
}

func (s *Service) Read(ctx context.Context) (Reading, error) {
	if err := devices.RequireRead(ctx); err != nil {
		return Reading{}, err
	}
	item, err := CurrentLocation(ctx)
	if err != nil {
		return Reading{}, err
	}
	none := FeedStatus{State: "not_connected"}
	out := Reading{Location: item, ForecastStatus: none, AlertsStatus: none, AQStatus: none, RadarStatus: none}
	if item == nil || !item.Enabled {
		return out, nil
	}
	feeds, err := model.Query[models.WeatherFeed]().WhereEq("weather_location_id", item.ID).WhereEq("location_version", item.Version).Get(ctx)
	if err != nil {
		return Reading{}, err
	}
	now := date.Now(ctx)
	out.ForecastStatus.State = "pending"
	out.AlertsStatus.State = "pending"
	out.AQStatus.State = "pending"
	out.RadarStatus.State = "not_loaded"
	for _, feed := range feeds {
		status := assessFeed(feed, now)
		usable := status.State == "fresh" || status.State == "stale"
		switch feed.Kind {
		case ForecastFeed:
			out.ForecastStatus = status
			if usable {
				var data Forecast
				if json.Unmarshal([]byte(feed.Payload), &data) == nil && coverage(data, now) {
					out.Forecast = &data
					zone, _ := time.LoadLocation(data.Timezone)
					todayKey := now.In(zone).Format("2006-01-02")
					remaining := 0
					for _, day := range data.Daily {
						if day.Date >= todayKey {
							remaining++
						}
					}
					if remaining < 10 && out.ForecastStatus.State == "fresh" {
						out.ForecastStatus.State = "stale"
					}
				} else {
					out.ForecastStatus.State = "unavailable"
				}
			}
		case AlertsFeed:
			out.AlertsStatus = status
			if usable {
				var data []Alert
				if json.Unmarshal([]byte(feed.Payload), &data) == nil {
					for _, alert := range data {
						if alert.Expires.After(now) {
							out.Alerts = append(out.Alerts, alert)
						}
					}
				} else {
					out.AlertsStatus.State = "unavailable"
				}
			}
		case AQFeed:
			out.AQStatus = status
			if usable {
				var data AirQuality
				if json.Unmarshal([]byte(feed.Payload), &data) == nil {
					out.AQ = &data
				} else {
					out.AQStatus.State = "unavailable"
				}
			}
		case RadarFeed:
			out.RadarStatus = status
			if usable {
				var data Radar
				if json.Unmarshal([]byte(feed.Payload), &data) == nil {
					out.Radar = &data
				} else {
					out.RadarStatus.State = "unavailable"
				}
			}
		}
	}
	if item.CountryCode != "US" {
		out.AlertsStatus.State = "unsupported"
		out.Alerts = nil
		out.RadarStatus.State = "unsupported"
		out.Radar = nil
	}
	// A setting change between the two reads cannot expose an older location's
	// payload as the newly selected household location.
	saved, err := CurrentLocation(ctx)
	if err != nil {
		return Reading{}, err
	}
	if saved == nil || saved.Version != item.Version || saved.Enabled != item.Enabled {
		state := FeedStatus{State: "pending"}
		if saved == nil || !saved.Enabled {
			state.State = "not_connected"
		}
		return Reading{Location: saved, ForecastStatus: state, AlertsStatus: state, AQStatus: state, RadarStatus: state}, nil
	}
	return out, nil
}

func assessFeed(feed models.WeatherFeed, now time.Time) FeedStatus {
	status := FeedStatus{State: "pending", FetchedAt: feed.FetchedAt, ValidAt: feed.ValidAt, FreshUntil: feed.FreshUntil, ExpiresAt: feed.ExpiresAt, NextAttemptAt: feed.NextAttemptAt, ErrorCode: feed.LastError}
	if feed.LastError == "unsupported" {
		status.State = "unsupported"
		return status
	}
	if feed.Payload == "" || feed.FetchedAt == nil || feed.ValidAt == nil || feed.FreshUntil == nil || feed.ExpiresAt == nil {
		if feed.Kind == RadarFeed && feed.LastError == "" {
			status.State = "not_loaded"
		} else if feed.LastError != "" {
			status.State = "unavailable"
		}
		return status
	}
	if feed.FetchedAt.After(now) || feed.ValidAt.After(now.Add(time.Minute)) || !feed.ExpiresAt.After(now) {
		status.State = "unavailable"
		return status
	}
	status.State = "fresh"
	if !feed.FreshUntil.After(now) || feed.LastError != "" {
		status.State = "stale"
	}
	return status
}

func coverage(f Forecast, now time.Time) bool {
	zone, err := time.LoadLocation(f.Timezone)
	if err != nil {
		return false
	}
	day := now.In(zone).Format("2006-01-02")
	foundDay, foundHour := false, false
	for _, d := range f.Daily {
		foundDay = foundDay || d.Date == day
	}
	for _, h := range f.Hourly {
		if !h.At.After(now) && h.At.Add(time.Hour).After(now) && h.TemperatureC != nil {
			foundHour = true
		}
	}
	return foundDay && foundHour && !f.Current.At.After(now.Add(time.Minute)) && now.Sub(f.Current.At) < 2*time.Hour
}

func randomLease() string { b := make([]byte, 16); _, _ = rand.Read(b); return hex.EncodeToString(b) }
