package models

import "time"

// WeatherLocation is a household setting, not a person's attribution/location.
type WeatherLocation struct {
	ID, HouseholdID, GeoID             int64
	Name, Region, Country, CountryCode string
	Latitude, Longitude                float64
	Timezone                           string
	Enabled                            bool
	Version                            int64
	CreatedAt, UpdatedAt               time.Time
}

type WeatherFeed struct {
	ID, WeatherLocationID, LocationVersion    int64
	Kind                                      string
	Payload                                   string `json:"-"`
	FetchedAt, ValidAt, FreshUntil, ExpiresAt *time.Time
	NextAttemptAt                             time.Time
	FailureCount                              int64
	LastError                                 string
	LeaseToken                                string `json:"-"`
	LeaseUntil                                *time.Time
	CreatedAt, UpdatedAt                      time.Time
}
