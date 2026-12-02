package weather

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	omCurrentFields = "temperature_2m,apparent_temperature,relative_humidity_2m,weather_code,is_day,cloud_cover,wind_speed_10m,wind_direction_10m,precipitation"
	omHourlyFields  = omCurrentFields + ",precipitation_probability,uv_index"
	omDailyFields   = "temperature_2m_max,temperature_2m_min,weather_code,sunrise,sunset,precipitation_sum,uv_index_max"
)

// OpenMeteo reads the public forecast and GeoNames-backed location APIs. It
// returns canonical values; scheduling, persistence and display units belong to
// the caller, so another browser never creates another provider polling loop.
type OpenMeteo struct{ requester *Requester }

var _ ForecastProvider = (*OpenMeteo)(nil)

func NewOpenMeteo(requester *Requester) *OpenMeteo {
	if requester == nil {
		requester = NewRequester(nil)
	}
	return &OpenMeteo{requester: requester}
}

func (p *OpenMeteo) Search(ctx context.Context, query string) ([]Place, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if !omSafeText(query, 100, true) {
		return nil, omInvalid()
	}
	if utf8.RuneCountInString(query) < 2 {
		return []Place{}, nil
	}
	parameters := url.Values{"name": {query}, "count": {"8"}, "language": {"en"}, "format": {"json"}}
	data, _, err := p.requester.Get(ctx, "https://geocoding-api.open-meteo.com/v1/search?"+parameters.Encode(), 1<<20, "application/json")
	if err != nil {
		return nil, err
	}
	raw, err := omObject(data)
	if err != nil {
		return nil, err
	}
	if _, present := raw["results"]; !present {
		return []Place{}, nil
	}
	var results []json.RawMessage
	if err := json.Unmarshal(raw["results"], &results); err != nil || results == nil || len(results) > 100 {
		return nil, omInvalid()
	}
	places := make([]Place, 0, min(len(results), 8))
	seen := make(map[int64]bool)
	for _, result := range results {
		place, err := omPlace(result)
		if err != nil || seen[place.ID] {
			continue
		}
		seen[place.ID] = true
		places = append(places, place)
		if len(places) == 8 {
			break
		}
	}
	return places, nil
}

func (p *OpenMeteo) Place(ctx context.Context, id int64) (Place, error) {
	if err := ctx.Err(); err != nil {
		return Place{}, err
	}
	if id < 1 {
		return Place{}, omInvalid()
	}
	parameters := url.Values{"id": {strconv.FormatInt(id, 10)}, "language": {"en"}, "format": {"json"}}
	data, _, err := p.requester.Get(ctx, "https://geocoding-api.open-meteo.com/v1/get?"+parameters.Encode(), 1<<20, "application/json")
	if err != nil {
		return Place{}, err
	}
	place, err := omPlace(data)
	if err != nil || place.ID != id {
		return Place{}, omInvalid()
	}
	return place, nil
}

func (p *OpenMeteo) Forecast(ctx context.Context, place Place, now time.Time) (Forecast, error) {
	if err := ctx.Err(); err != nil {
		return Forecast{}, err
	}
	if !omValidPlace(place) || now.IsZero() {
		return Forecast{}, omInvalid()
	}
	parameters := url.Values{
		"latitude": {strconv.FormatFloat(place.Latitude, 'f', -1, 64)}, "longitude": {strconv.FormatFloat(place.Longitude, 'f', -1, 64)},
		"timezone": {place.Timezone}, "timeformat": {"unixtime"}, "forecast_days": {"10"},
		"temperature_unit": {"celsius"}, "wind_speed_unit": {"ms"}, "precipitation_unit": {"mm"},
		"current": {omCurrentFields}, "hourly": {omHourlyFields}, "daily": {omDailyFields},
	}
	data, _, err := p.requester.Get(ctx, "https://api.open-meteo.com/v1/forecast?"+parameters.Encode(), 4<<20, "application/json")
	if err != nil {
		return Forecast{}, err
	}
	return omForecast(data, place, now)
}

func omInvalid() error { return &ProviderError{Kind: "invalid_data"} }

type omMap map[string]json.RawMessage

func omObject(data []byte) (omMap, error) {
	var object omMap
	if !utf8.Valid(data) || json.Unmarshal(data, &object) != nil || object == nil {
		return nil, omInvalid()
	}
	if value, exists := object["error"]; exists {
		var failure bool
		if string(value) == "null" || json.Unmarshal(value, &failure) != nil || failure {
			return nil, omInvalid()
		}
	}
	return object, nil
}

func omSafeText(value string, maximum int, optional bool) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= maximum &&
		(optional || strings.TrimSpace(value) != "") && strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || r == utf8.RuneError }) < 0
}

func omText(raw omMap, field string, optional bool) (string, bool) {
	value, found := raw[field]
	if !found || string(value) == "null" {
		return "", optional
	}
	var text string
	if json.Unmarshal(value, &text) != nil || !omSafeText(text, 120, optional) {
		return "", false
	}
	return strings.TrimSpace(text), true
}

func omValidPlace(place Place) bool {
	if place.ID < 1 || !omSafeText(place.Name, 120, false) || !omSafeText(place.Region, 120, true) || !omSafeText(place.Country, 120, true) ||
		!omFinite(place.Latitude, -90, 90) || !omFinite(place.Longitude, -180, 180) || len(place.CountryCode) != 2 ||
		place.CountryCode[0] < 'A' || place.CountryCode[0] > 'Z' || place.CountryCode[1] < 'A' || place.CountryCode[1] > 'Z' ||
		place.Timezone == "" || place.Timezone == "Local" || !omSafeText(place.Timezone, 120, false) {
		return false
	}
	_, err := time.LoadLocation(place.Timezone)
	return err == nil
}

func omPlace(data []byte) (Place, error) {
	raw, err := omObject(data)
	if err != nil {
		return Place{}, err
	}
	var place Place
	if json.Unmarshal(raw["id"], &place.ID) != nil || json.Unmarshal(raw["latitude"], &place.Latitude) != nil ||
		json.Unmarshal(raw["longitude"], &place.Longitude) != nil || string(raw["latitude"]) == "null" || string(raw["longitude"]) == "null" {
		return Place{}, omInvalid()
	}
	var valid bool
	if place.Name, valid = omText(raw, "name", false); !valid {
		return Place{}, omInvalid()
	}
	if place.Region, valid = omText(raw, "admin1", true); !valid {
		return Place{}, omInvalid()
	}
	if place.Country, valid = omText(raw, "country", true); !valid {
		return Place{}, omInvalid()
	}
	if place.CountryCode, valid = omText(raw, "country_code", false); !valid {
		return Place{}, omInvalid()
	}
	if place.Timezone, valid = omText(raw, "timezone", false); !valid || !omValidPlace(place) {
		return Place{}, omInvalid()
	}
	return place, nil
}

func omFinite(value, low, high float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= low && value <= high
}

func omNumber(raw json.RawMessage, low, high float64) (*float64, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	if string(raw) == "null" {
		return nil, true
	}
	var value float64
	if json.Unmarshal(raw, &value) != nil || !omFinite(value, low, high) {
		return nil, false
	}
	return &value, true
}

func omInteger(raw json.RawMessage, low, high int64) (*int64, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	if string(raw) == "null" {
		return nil, true
	}
	var value int64
	if json.Unmarshal(raw, &value) != nil || value < low || value > high {
		return nil, false
	}
	return &value, true
}

func omInstant(raw json.RawMessage) (time.Time, bool) {
	seconds, valid := omInteger(raw, 946684800, 4102444800)
	if !valid || seconds == nil {
		return time.Time{}, false
	}
	return time.Unix(*seconds, 0).UTC(), true
}

// Condition preserves freezing precipitation, thunderstorm and missing/unknown
// distinctions. Unknown codes never become a clear-weather or dry-sky claim.
func Condition(code *int) (kind, label string) {
	if code == nil {
		return "unknown", "Conditions unavailable"
	}
	switch *code {
	case 0:
		return "clear", "Clear sky"
	case 1:
		return "partly-cloudy", "Mainly clear"
	case 2:
		return "partly-cloudy", "Partly cloudy"
	case 3:
		return "cloudy", "Overcast"
	case 45:
		return "fog", "Fog"
	case 48:
		return "fog", "Rime fog"
	case 51:
		return "drizzle", "Light drizzle"
	case 53:
		return "drizzle", "Drizzle"
	case 55:
		return "drizzle", "Heavy drizzle"
	case 56:
		return "sleet", "Light freezing drizzle"
	case 57:
		return "sleet", "Heavy freezing drizzle"
	case 61:
		return "rain", "Light rain"
	case 63:
		return "rain", "Rain"
	case 65:
		return "rain", "Heavy rain"
	case 66:
		return "sleet", "Light freezing rain"
	case 67:
		return "sleet", "Heavy freezing rain"
	case 71:
		return "snow", "Light snow"
	case 73:
		return "snow", "Snow"
	case 75:
		return "snow", "Heavy snow"
	case 77:
		return "snow", "Snow grains"
	case 80:
		return "rain", "Light rain showers"
	case 81:
		return "rain", "Rain showers"
	case 82:
		return "rain", "Heavy rain showers"
	case 85:
		return "snow", "Snow showers"
	case 86:
		return "snow", "Heavy snow showers"
	case 95:
		return "thunderstorm", "Thunderstorm"
	case 96:
		return "thunderstorm", "Thunderstorm with hail"
	case 97:
		return "thunderstorm", "Heavy thunderstorm"
	case 99:
		return "thunderstorm", "Thunderstorm with heavy hail"
	default:
		return "unknown", "Conditions unavailable"
	}
}
