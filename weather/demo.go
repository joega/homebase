package weather

import (
	"app/models"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"time"
)

// Demo is fictional, deterministic and read-only. Only environment-gated preview
// handlers use it; neither saved settings nor provider caches are populated.
func Demo(scenario string, radar bool) (Reading, time.Time, error) {
	if scenario == "" {
		scenario = "ready"
	}
	if scenario != "ready" && scenario != "stale" && scenario != "unavailable" && scenario != "mixed" && scenario != "alert" && scenario != "empty" {
		return Reading{}, time.Time{}, errors.New("unknown weather preview")
	}
	zone, _ := time.LoadLocation("America/New_York")
	now := time.Date(2026, 12, 2, 9, 40, 0, 0, zone)
	value := func(v float64) *float64 { return &v }
	c := func(f float64) *float64 { return value((f - 32) * 5 / 9) }
	code, isDay := 2, true
	forecast := Forecast{Timezone: "America/New_York", Current: Sample{At: time.Date(2026, 12, 2, 9, 30, 0, 0, zone), TemperatureC: c(42), ApparentC: c(38), Humidity: value(65), WindMS: value(4.02336), WindDegrees: value(315), PrecipMM: value(0), PrecipProbability: value(0), UV: value(1), CloudCover: value(35), Code: &code, IsDay: &isDay}}
	start := time.Date(2026, 12, 2, 0, 0, 0, 0, zone)
	for i := range 240 {
		at := start.Add(time.Duration(i) * time.Hour)
		hour := at.In(zone).Hour()
		temp := 39.0
		switch hour {
		case 9, 10:
			temp = 42
		case 11:
			temp = 44
		case 12:
			temp = 46
		case 13:
			temp = 45
		case 14:
			temp = 44
		case 15:
			temp = 42
		case 16:
			temp = 40
		}
		day := hour >= 7 && hour < 17
		cloud := 2
		if hour >= 14 {
			cloud = 3
		}
		forecast.Hourly = append(forecast.Hourly, Sample{At: at, TemperatureC: c(temp), ApparentC: c(temp - 4), Humidity: value(65), WindMS: value(4.02336), WindDegrees: value(315), PrecipMM: value(0), PrecipProbability: value(math.Max(float64(hour-10), 0)), UV: value(1), CloudCover: value(35), Code: &cloud, IsDay: &day})
	}
	highs := []float64{46, 48, 52, 50, 49, 47, 48, 49, 50, 48}
	lows := []float64{34, 36, 40, 38, 36, 35, 36, 37, 38, 36}
	codes := []int{2, 3, 61, 2, 0, 2, 3, 2, 2, 3}
	for i := range 10 {
		day := start.AddDate(0, 0, i)
		rise, set := day.Add(7*time.Hour), day.Add(16*time.Hour+12*time.Minute)
		condition := codes[i]
		forecast.Daily = append(forecast.Daily, Day{Date: day.Format("2006-01-02"), HighC: c(highs[i]), LowC: c(lows[i]), PrecipMM: value(0), MaxUV: value(1), Code: &condition, Sunrise: &rise, Sunset: &set})
	}
	fetched, valid, fresh, expires := now.Add(-5*time.Minute), forecast.Current.At, now.Add(10*time.Minute), now.Add(110*time.Minute)
	status := FeedStatus{State: "fresh", FetchedAt: &fetched, ValidAt: &valid, FreshUntil: &fresh, ExpiresAt: &expires, NextAttemptAt: fresh}
	out := Reading{Location: &models.WeatherLocation{ID: 1, HouseholdID: 1, GeoID: 4930956, Name: "Boston", Region: "Massachusetts", Country: "United States", CountryCode: "US", Latitude: 42.3601, Longitude: -71.0589, Timezone: "America/New_York", Enabled: true, Version: 1}, Forecast: &forecast, ForecastStatus: status, Alerts: []Alert{}, AlertsStatus: status, AQ: &AirQuality{ValidAt: valid, USAQI: value(32), EuropeanAQI: value(15), PM25: value(4.2)}, AQStatus: status, RadarStatus: FeedStatus{State: "not_loaded"}}
	if scenario == "stale" {
		out.ForecastStatus.State = "stale"
		out.AlertsStatus.State = "stale"
		out.AQStatus.State = "stale"
	}
	if scenario == "unavailable" || scenario == "mixed" || scenario == "empty" {
		out.Forecast = nil
		out.ForecastStatus.State = "unavailable"
	}
	if scenario == "unavailable" {
		out.AlertsStatus.State = "unavailable"
		out.AQStatus.State = "unavailable"
		out.AQ = nil
		out.RadarStatus.State = "unavailable"
	}
	if scenario == "empty" {
		out.AQ = nil
		out.AQStatus.State = "unavailable"
	}
	if scenario == "alert" || scenario == "mixed" {
		onset := now.Add(time.Hour)
		out.Alerts = []Alert{{ID: "demo-alert", Event: "Winter weather advisory (demo)", Headline: "Fictional winter weather advisory", Severity: "Moderate", Urgency: "Expected", Certainty: "Likely", Sent: now.Add(-2 * time.Minute), Effective: now, Onset: &onset, Expires: now.Add(3 * time.Hour), Description: "Demo only. This is a fictional alert for testing the household display.", Instruction: "No real weather instruction is issued by this preview."}}
	}
	if radar {
		picture := image.NewNRGBA(image.Rect(0, 0, 512, 512))
		for y := range 512 {
			for x := range 512 {
				d := math.Hypot(float64(x-190), float64(y-235))
				if d < 70 {
					shade := color.NRGBA{R: 74, G: 170, B: 115, A: 180}
					if d < 35 {
						shade = color.NRGBA{R: 225, G: 193, B: 68, A: 210}
					}
					picture.SetNRGBA(x, y, shade)
				}
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, picture); err != nil {
			return Reading{}, time.Time{}, err
		}
		out.Radar = &Radar{ObservedAt: now.Add(-4 * time.Minute), West: -72.8, East: -69.3, South: 41.2, North: 43.5, PNG: data.Bytes()}
		out.RadarStatus = status
	}
	return out, now, nil
}
