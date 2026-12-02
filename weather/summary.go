package weather

import (
	"app/today"
	"fmt"
	"time"
)

// TodaySummary adapts shared saved weather, with its own location timezone and
// model-valid/retrieval clocks. It never contacts a provider or advances age.
func TodaySummary(reading Reading, now time.Time, preference string) (today.Weather, today.AlertSummary) {
	weather := today.Weather{Snapshot: today.Snapshot{State: today.NotConnected}}
	alerts := today.AlertSummary{}
	if reading.Location == nil || !reading.Location.Enabled {
		return weather, alerts
	}
	zone, err := time.LoadLocation(reading.Location.Timezone)
	if err != nil {
		weather.Snapshot.State = today.Unavailable
		return weather, alerts
	}
	unit := preference
	if unit != "c" && unit != "f" {
		unit = "c"
		if reading.Location.CountryCode == "US" || reading.Location.CountryCode == "" {
			unit = "f"
		}
	}
	temp := func(v *float64) string {
		if v == nil {
			return "—"
		}
		n := *v
		if unit == "f" {
			n = n*9/5 + 32
		}
		return fmt.Sprintf("%.0f°", n)
	}
	status := reading.ForecastStatus
	weather.Snapshot = today.Snapshot{State: today.Unavailable}
	if f := reading.Forecast; f != nil && status.FetchedAt != nil && status.ValidAt != nil && status.FreshUntil != nil && status.ExpiresAt != nil {
		base := *status.FetchedAt
		if status.ValidAt.Before(base) {
			base = *status.ValidAt
		}
		fresh := *status.FreshUntil
		if status.State == "stale" && fresh.After(now) {
			fresh = now.Add(-time.Nanosecond)
		}
		weather.Snapshot = today.Snapshot{State: today.Ready, Source: "Open-Meteo", ObservedAt: base, FreshUntil: fresh, ExpiresAt: *status.ExpiresAt}
		kind, label := Condition(f.Current.Code)
		weather.Icon = kind
		if f.Current.IsDay == nil && (kind == "clear" || kind == "partly-cloudy") {
			weather.Icon = "unknown"
		} else if f.Current.IsDay != nil && !*f.Current.IsDay {
			if kind == "clear" {
				weather.Icon = "night"
			}
			if kind == "cloudy" || kind == "partly-cloudy" {
				weather.Icon = "night-cloudy"
			}
		}
		weather.Location = reading.Location.Name
		weather.Temperature = temp(f.Current.TemperatureC)
		weather.Conditions = label
		weather.FeelsLike = temp(f.Current.ApparentC)
		weather.ModelTime = f.Current.At.In(zone).Format("3:04 PM MST")
		weather.RetrievedAt = status.FetchedAt.In(zone).Format("3:04 PM MST")
		key := now.In(zone).Format("2006-01-02")
		weather.High, weather.Low = "—", "—"
		for _, day := range f.Daily {
			if day.Date == key {
				weather.High = temp(day.HighC)
				weather.Low = temp(day.LowC)
				break
			}
		}
		for _, hour := range f.Hourly {
			if !hour.At.After(now) {
				continue
			}
			if len(weather.Hours) >= 4 {
				break
			}
			kind, _ := Condition(hour.Code)
			if hour.IsDay == nil && (kind == "clear" || kind == "partly-cloudy") {
				kind = "unknown"
			} else if hour.IsDay != nil && !*hour.IsDay {
				if kind == "clear" {
					kind = "night"
				}
				if kind == "partly-cloudy" || kind == "cloudy" {
					kind = "night-cloudy"
				}
			}
			weather.Hours = append(weather.Hours, today.Hour{Time: hour.At.In(zone).Format("3 PM MST"), Temperature: temp(hour.TemperatureC), Icon: kind})
		}
	}
	alerts.State = reading.AlertsStatus.State
	if reading.AlertsStatus.FreshUntil != nil {
		alerts.FreshUntil = reading.AlertsStatus.FreshUntil.UnixMilli()
	}
	if reading.AlertsStatus.ExpiresAt != nil {
		alerts.ExpiresAt = reading.AlertsStatus.ExpiresAt.UnixMilli()
	}
	if reading.AlertsStatus.FetchedAt != nil {
		alerts.Checked = reading.AlertsStatus.FetchedAt.In(zone).Format("3:04 PM MST")
	}
	switch alerts.State {
	case "fresh":
		alerts.Message = "No active official alerts"
	case "stale":
		alerts.Message = "Official alert status is out of date"
	case "unsupported":
		alerts.Message = "Official US alerts are not available for this location"
	case "pending":
		alerts.Message = "Official alerts update pending"
	default:
		alerts.Message = "Official alert status cannot be confirmed"
	}
	for _, alert := range reading.Alerts {
		alerts.Items = append(alerts.Items, today.AlertItem{ExpiresAtMillis: alert.Expires.UnixMilli(), Event: alert.Event, Headline: alert.Headline, Severity: alert.Severity})
	}
	if len(alerts.Items) > 0 {
		alerts.Message = fmt.Sprintf("%d official weather alert(s)", len(alerts.Items))
	}
	return weather, alerts
}
