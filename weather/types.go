// Package weather owns shared household weather snapshots and provider adapters.
package weather

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Place struct {
	ID                                 int64
	Name, Region, Country, CountryCode string
	Latitude, Longitude                float64
	Timezone                           string
}

type Sample struct {
	At                                                     time.Time
	TemperatureC, ApparentC, Humidity, WindMS, WindDegrees *float64
	PrecipMM, PrecipProbability, UV, CloudCover            *float64
	Code                                                   *int
	IsDay                                                  *bool
}

type Day struct {
	Date                         string
	HighC, LowC, PrecipMM, MaxUV *float64
	Code                         *int
	Sunrise, Sunset              *time.Time
}

type Forecast struct {
	Timezone string
	Current  Sample
	Hourly   []Sample
	Daily    []Day
}

type Alert struct {
	ID, Event, Headline, Severity, Urgency, Certainty string
	Sent, Effective                                   time.Time
	Onset, Ends                                       *time.Time
	Expires                                           time.Time
	Description, Instruction                          string
}

type AirQuality struct {
	ValidAt                  time.Time
	USAQI, EuropeanAQI, PM25 *float64
}

type Radar struct {
	ObservedAt               time.Time
	West, South, East, North float64
	PNG                      []byte
}

type ForecastProvider interface {
	Search(context.Context, string) ([]Place, error)
	Place(context.Context, int64) (Place, error)
	Forecast(context.Context, Place, time.Time) (Forecast, error)
}

type SafetyProvider interface {
	Alerts(context.Context, Place, time.Time) ([]Alert, error)
	AirQuality(context.Context, Place, time.Time) (AirQuality, error)
}

type RadarProvider interface {
	Radar(context.Context, Place, time.Time) (Radar, error)
}

type ProviderError struct {
	Kind       string
	RetryAfter time.Duration
}

func (e *ProviderError) Error() string { return "weather provider: " + e.Kind }

// ValidatePlace checks the canonical location at every persistence boundary.
func ValidatePlace(place Place) error {
	zone, err := time.LoadLocation(place.Timezone)
	validText := func(value string, required bool) bool {
		n := utf8.RuneCountInString(value)
		return utf8.ValidString(value) && n <= 120 && (!required || n > 0) && strings.TrimSpace(value) == value
	}
	if place.ID < 1 || !validText(place.Name, true) || !validText(place.Region, false) || !validText(place.Country, true) ||
		!regexp.MustCompile(`^[A-Z]{2}$`).MatchString(place.CountryCode) || math.IsNaN(place.Latitude) || math.IsInf(place.Latitude, 0) || math.IsNaN(place.Longitude) || math.IsInf(place.Longitude, 0) || place.Latitude < -90 || place.Latitude > 90 || place.Longitude < -180 || place.Longitude > 180 || place.Timezone == "" || place.Timezone == "Local" || len(place.Timezone) > 255 || err != nil || zone == nil {
		return errors.New("invalid weather location")
	}
	return nil
}
