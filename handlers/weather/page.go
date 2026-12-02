package weather

import (
	"app/models"
	domain "app/weather"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"time"
)

type CurrentView struct{ Temperature, Conditions, Icon, FeelsLike, High, Low, Context string }
type HourView struct {
	ID, URL, Label, FullLabel, Temperature, Precipitation, Icon string
	Selected                                                    bool
}
type DayView struct {
	Date, Label, Conditions, Icon, Low, High, Precipitation, UV, Sunrise, Sunset string
	Start, End                                                                   float64
}
type Metric struct{ Label, Value, Icon string }
type AlertView struct {
	ExpiresAtMillis                                                      int64
	Event, Headline, Severity, Timing, Expires, Description, Instruction string
	Upcoming                                                             bool
}

type Page struct {
	LocationVersion, AsOfMillis                                                                                                          int64
	ForecastFreshUntil, ForecastExpiresAt, AlertsFreshUntil, AlertsExpiresAt, AQFreshUntil, AQExpiresAt, RadarFreshUntil, RadarExpiresAt int64
	SelectedHour                                                                                                                         int64
	UnitPreference                                                                                                                       string
	Demo                                                                                                                                 bool
	Scenario, BaseURL, Place, Timezone, Date, Time, Unit, UnitLabel                                                                      string
	CanManage, Connected, HasForecast, Selected, Expanded                                                                                bool
	ForecastState, ForecastMessage, FetchedLabel, ModelLabel, MetricsHeading                                                             string
	Current                                                                                                                              CurrentView
	Hours                                                                                                                                []HourView
	Days                                                                                                                                 []DayView
	DayCount                                                                                                                             int
	ExpandURL, ReturnURL                                                                                                                 string
	Metrics                                                                                                                              []Metric
	AlertsState, AlertsMessage, AlertsChecked                                                                                            string
	Alerts                                                                                                                               []AlertView
	AlertsClear                                                                                                                          bool
	AQState, AQMessage, AQMetric, AQValue, AQCategory, AQValid, AQFetched, PM25, EuropeanAQI                                             string
	RadarState, RadarMessage, RadarURL, RadarTime, RadarBounds, RadarAction                                                              string
	RadarReady                                                                                                                           bool
	Status                                                                                                                               string
}

func makePage(reading domain.Reading, now time.Time, unit string, hour int64, expanded bool, demo bool, scenario string, canManage bool) (Page, error) {
	page := Page{AsOfMillis: now.UnixMilli(), SelectedHour: hour, UnitPreference: unit, Demo: demo, Scenario: scenario, BaseURL: "/weather", CanManage: canManage, Expanded: expanded, Unit: unit, RadarAction: "/weather/radar", MetricsHeading: "Current model conditions"}
	if demo {
		page.BaseURL = "/preview/weather"
		page.RadarAction = "/preview/weather/radar?scenario=" + url.QueryEscape(scenario)
	}
	page.Connected = reading.Location != nil && reading.Location.Enabled
	if !page.Connected {
		page.ForecastState = "not_connected"
		page.ForecastMessage = "Choose a household weather location to get started."
		return page, nil
	}
	place := reading.Location
	page.LocationVersion = place.Version
	page.ForecastFreshUntil = epoch(reading.ForecastStatus.FreshUntil)
	page.ForecastExpiresAt = epoch(reading.ForecastStatus.ExpiresAt)
	page.AlertsFreshUntil = epoch(reading.AlertsStatus.FreshUntil)
	page.AlertsExpiresAt = epoch(reading.AlertsStatus.ExpiresAt)
	page.AQFreshUntil = epoch(reading.AQStatus.FreshUntil)
	page.AQExpiresAt = epoch(reading.AQStatus.ExpiresAt)
	page.RadarFreshUntil = epoch(reading.RadarStatus.FreshUntil)
	page.RadarExpiresAt = epoch(reading.RadarStatus.ExpiresAt)
	page.Place = place.Name
	if place.Region != "" && place.Region != place.Name {
		page.Place += ", " + place.Region
	}
	page.Timezone = place.Timezone
	zone, err := time.LoadLocation(place.Timezone)
	if err != nil {
		return Page{}, err
	}
	page.Date = now.In(zone).Format("Monday, January 2")
	page.Time = now.In(zone).Format("3:04 PM MST")
	if unit == "auto" {
		if place.CountryCode == "US" || place.CountryCode == "" {
			page.Unit = "f"
		} else {
			page.Unit = "c"
		}
	}
	page.UnitLabel = "°C"
	if page.Unit == "f" {
		page.UnitLabel = "°F"
	}
	page.ForecastState = reading.ForecastStatus.State
	page.ForecastMessage = statusMessage(reading.ForecastStatus, "forecast")
	page.FetchedLabel = clock(reading.ForecastStatus.FetchedAt, zone)
	page.HasForecast = reading.Forecast != nil
	link := func(selected int64, all bool) string {
		q := url.Values{}
		q.Set("version", strconv.FormatInt(page.LocationVersion, 10))
		if demo {
			q.Set("scenario", scenario)
		}
		if selected > 0 {
			q.Set("hour", strconv.FormatInt(selected, 10))
		}
		if all {
			q.Set("expanded", "1")
		}
		suffix := ""
		if len(q) > 0 {
			suffix = "?" + q.Encode()
		}
		return page.BaseURL + suffix + "#weather-content"
	}
	page.ExpandURL = link(hour, !expanded)
	page.ReturnURL = link(0, expanded)
	if f := reading.Forecast; f != nil {
		sample := f.Current
		if hour > 0 {
			found := false
			for _, h := range f.Hourly {
				if h.At.Unix() == hour {
					sample = h
					found = true
					break
				}
			}
			if !found {
				return Page{}, fmt.Errorf("selected hour is no longer available")
			}
			page.Selected = true
			page.MetricsHeading = "Selected-hour conditions"
		}
		kind, label := domain.Condition(sample.Code)
		icon := conditionIcon(kind, sample.IsDay)
		page.Current = CurrentView{Temperature: temperature(sample.TemperatureC, page.Unit), Conditions: label, Icon: icon, FeelsLike: temperature(sample.ApparentC, page.Unit), High: "Unavailable", Low: "Unavailable", Context: "Now"}
		if page.Selected {
			page.Current.Context = sample.At.In(zone).Format("Mon, Jan 2 · 3:04 PM MST")
		}
		page.ModelLabel = sample.At.In(zone).Format("3:04 PM MST")
		if sample.At.In(zone).Format("2006-01-02") != now.In(zone).Format("2006-01-02") {
			page.ModelLabel = sample.At.In(zone).Format("Mon, Jan 2 · 3:04 PM MST")
		}
		var selectedDay *domain.Day
		dayKey := sample.At.In(zone).Format("2006-01-02")
		for i := range f.Daily {
			if f.Daily[i].Date == dayKey {
				selectedDay = &f.Daily[i]
				break
			}
		}
		if selectedDay != nil {
			page.Current.High = temperature(selectedDay.HighC, page.Unit)
			page.Current.Low = temperature(selectedDay.LowC, page.Unit)
		}
		page.Hours = append(page.Hours, HourView{ID: "weather-hour-now", URL: link(0, expanded), Label: "Now", FullLabel: "Current model conditions", Temperature: temperature(f.Current.TemperatureC, page.Unit), Precipitation: percent(f.Current.PrecipProbability), Icon: conditionIconFor(f.Current), Selected: hour == 0})
		for _, h := range f.Hourly {
			if !h.At.After(now) || !h.At.After(f.Current.At) {
				continue
			}
			if len(page.Hours) >= 25 {
				break
			}
			page.Hours = append(page.Hours, HourView{ID: "weather-hour-" + strconv.FormatInt(h.At.Unix(), 10), URL: link(h.At.Unix(), expanded), Label: h.At.In(zone).Format("3 PM"), FullLabel: h.At.In(zone).Format("Mon, Jan 2 · 3:04 PM MST"), Temperature: temperature(h.TemperatureC, page.Unit), Precipitation: percent(h.PrecipProbability), Icon: conditionIconFor(h), Selected: h.At.Unix() == hour})
		}
		today := now.In(zone).Format("2006-01-02")
		var days []domain.Day
		for _, day := range f.Daily {
			if day.Date >= today {
				days = append(days, day)
			}
		}
		page.DayCount = len(days)
		low, high := math.Inf(1), math.Inf(-1)
		for _, day := range days {
			if day.LowC != nil {
				low = math.Min(low, *day.LowC)
			}
			if day.HighC != nil {
				high = math.Max(high, *day.HighC)
			}
		}
		span := math.Max(high-low, 1)
		for i, day := range days {
			if !expanded && i >= 5 {
				break
			}
			key, _ := time.Parse("2006-01-02", day.Date)
			label := key.Format("Mon")
			if day.Date == today {
				label = "Today"
			}
			kind, description := domain.Condition(day.Code)
			row := DayView{Date: day.Date, Label: label, Conditions: description, Icon: kind, Low: temperature(day.LowC, page.Unit), High: temperature(day.HighC, page.Unit), Precipitation: precip(day.PrecipMM, page.Unit), UV: number(day.MaxUV, 0), Sunrise: clock(day.Sunrise, zone), Sunset: clock(day.Sunset, zone)}
			if day.LowC != nil && day.HighC != nil {
				row.Start = (*day.LowC - low) / span * 100
				row.End = (*day.HighC - low) / span * 100
			}
			page.Days = append(page.Days, row)
		}
		if page.DayCount < 10 {
			page.ForecastMessage = "The saved forecast has fewer than ten remaining days. An updated snapshot is pending."
		}
		sunrise, sunset := "Unavailable", "Unavailable"
		if selectedDay != nil {
			sunrise = clock(selectedDay.Sunrise, zone)
			sunset = clock(selectedDay.Sunset, zone)
		}
		page.Metrics = []Metric{{"Wind", wind(sample.WindMS, sample.WindDegrees, page.Unit), "wind"}, {"Humidity", percent(sample.Humidity), "humidity"}, {"Precipitation", precip(sample.PrecipMM, page.Unit), "rain"}, {"UV index", number(sample.UV, 1), "sun"}, {"Sunrise", sunrise, "sunrise"}, {"Sunset", sunset, "sunset"}}
	}
	page.AlertsState = reading.AlertsStatus.State
	page.AlertsMessage = statusMessage(reading.AlertsStatus, "official alerts")
	page.AlertsChecked = clock(reading.AlertsStatus.FetchedAt, zone)
	page.AlertsClear = reading.AlertsStatus.State == "fresh" && len(reading.Alerts) == 0
	for _, alert := range reading.Alerts {
		timing := "Active"
		upcoming := false
		if alert.Onset != nil && alert.Onset.After(now) {
			timing = "Starts " + alert.Onset.In(zone).Format("Mon 3:04 PM MST")
			upcoming = true
		} else if alert.Effective.After(now) {
			timing = "Effective " + alert.Effective.In(zone).Format("Mon 3:04 PM MST")
			upcoming = true
		}
		page.Alerts = append(page.Alerts, AlertView{ExpiresAtMillis: alert.Expires.UnixMilli(), Event: alert.Event, Headline: alert.Headline, Severity: alert.Severity, Timing: timing, Expires: alert.Expires.In(zone).Format("Mon 3:04 PM MST"), Description: alert.Description, Instruction: alert.Instruction, Upcoming: upcoming})
	}
	page.AQState = reading.AQStatus.State
	page.AQMessage = statusMessage(reading.AQStatus, "modeled air quality")
	page.AQFetched = clock(reading.AQStatus.FetchedAt, zone)
	page.AQMetric = "US AQI"
	page.AQValue = "Unavailable"
	page.PM25 = "Unavailable"
	page.EuropeanAQI = "Unavailable"
	if aq := reading.AQ; aq != nil {
		page.AQValid = aq.ValidAt.In(zone).Format("Mon 3:04 PM MST")
		page.AQValue = number(aq.USAQI, 0)
		page.AQCategory = aqCategory(aq.USAQI)
		page.PM25 = number(aq.PM25, 1)
		page.EuropeanAQI = number(aq.EuropeanAQI, 0)
		if aq.USAQI == nil && aq.EuropeanAQI != nil {
			page.AQMetric = "European AQI"
			page.AQValue = number(aq.EuropeanAQI, 0)
			page.AQCategory = ""
		}
	}
	page.RadarState = reading.RadarStatus.State
	page.RadarMessage = statusMessage(reading.RadarStatus, "observed radar")
	if radar := reading.Radar; radar != nil {
		page.RadarReady = true
		page.RadarTime = radar.ObservedAt.In(zone).Format("Mon, Jan 2 · 3:04 PM MST")
		prefix := "/weather/radar/image"
		if demo {
			prefix = "/preview/weather/radar/image"
		}
		page.RadarURL = prefix + "?version=" + strconv.FormatInt(place.Version, 10) + "&time=" + strconv.FormatInt(radar.ObservedAt.Unix(), 10)
		page.RadarBounds = fmt.Sprintf("Centered on %s · Latitude %.2f° to %.2f° · Longitude %.2f° to %.2f°", place.Name, radar.South, radar.North, radar.West, radar.East)
	}
	return page, nil
}

func conditionIconFor(s domain.Sample) string {
	k, _ := domain.Condition(s.Code)
	return conditionIcon(k, s.IsDay)
}
func conditionIcon(kind string, isDay *bool) string {
	if isDay == nil && (kind == "clear" || kind == "partly-cloudy") {
		return "unknown"
	}
	if isDay != nil && !*isDay {
		if kind == "clear" {
			return "night"
		}
		if kind == "partly-cloudy" || kind == "cloudy" {
			return "night-cloudy"
		}
	}
	return kind
}
func temperature(v *float64, unit string) string {
	if v == nil {
		return "—"
	}
	value := *v
	if unit == "f" {
		value = value*9/5 + 32
	}
	return fmt.Sprintf("%.0f°", value)
}
func number(v *float64, places int) string {
	if v == nil {
		return "Unavailable"
	}
	return strconv.FormatFloat(*v, 'f', places, 64)
}
func percent(v *float64) string {
	if v == nil {
		return "Unavailable"
	}
	return fmt.Sprintf("%.0f%%", *v)
}
func precip(v *float64, unit string) string {
	if v == nil {
		return "Unavailable"
	}
	if unit == "f" {
		return fmt.Sprintf("%.2f in", *v/25.4)
	}
	return fmt.Sprintf("%.1f mm", *v)
}
func wind(speed, direction *float64, unit string) string {
	if speed == nil {
		return "Unavailable"
	}
	value, label := *speed*3.6, "km/h"
	if unit == "f" {
		value, label = *speed*2.2369362921, "mph"
	}
	prefix := ""
	if direction != nil {
		points := []string{"N", "NNE", "NE", "ENE", "E", "ESE", "SE", "SSE", "S", "SSW", "SW", "WSW", "W", "WNW", "NW", "NNW"}
		prefix = points[int(math.Round(*direction/22.5))%16] + " "
	}
	return fmt.Sprintf("%s%.0f %s", prefix, value, label)
}
func clock(t *time.Time, zone *time.Location) string {
	if t == nil {
		return "Unavailable"
	}
	return t.In(zone).Format("3:04 PM MST")
}
func aqCategory(v *float64) string {
	if v == nil {
		return ""
	}
	switch {
	case *v <= 50:
		return "Good"
	case *v <= 100:
		return "Moderate"
	case *v <= 150:
		return "Unhealthy for sensitive groups"
	case *v <= 200:
		return "Unhealthy"
	case *v <= 300:
		return "Very unhealthy"
	default:
		return "Hazardous"
	}
}
func statusMessage(s domain.FeedStatus, subject string) string {
	switch s.State {
	case "fresh":
		return "Up to date"
	case "stale":
		return "Out of date · The saved " + subject + " may have changed."
	case "pending":
		return "Weather update pending."
	case "unsupported":
		return "Not available for this location."
	case "not_loaded":
		return "Observed reflectivity · Continental US"
	case "not_connected":
		return "Not connected"
	default:
		return "Unavailable · Current " + subject + " cannot be confirmed."
	}
}

func canManage(user *models.User) bool { return user != nil && user.Role == models.RoleAdmin }

func epoch(value *time.Time) int64 {
	if value == nil {
		return 0
	}
	return value.UnixMilli()
}
