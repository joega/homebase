package weather

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"time"
	"unicode/utf8"
)

// Safety keeps official alerts and modeled current air quality independent of
// forecasts. Its caller owns shared refresh, retention and location identity.
type Safety struct{ requests *Requester }

func NewSafety(requests *Requester) *Safety {
	if requests == nil {
		requests = NewRequester(nil)
	}
	return &Safety{requests: requests}
}

func (s *Safety) Alerts(ctx context.Context, place Place, now time.Time) ([]Alert, error) {
	if !safetyPlaceValid(place) || now.IsZero() {
		return nil, safetyInvalid()
	}
	if place.CountryCode != "US" {
		return nil, &ProviderError{Kind: "unsupported"}
	}
	query := url.Values{"point": {strconv.FormatFloat(place.Latitude, 'f', 6, 64) + "," + strconv.FormatFloat(place.Longitude, 'f', 6, 64)}}
	data, _, err := s.requests.Get(ctx, "https://api.weather.gov/alerts/active?"+query.Encode(), 1<<20, "application/geo+json, application/json")
	if err != nil {
		return nil, err
	}
	alerts, err := parseSafetyAlerts(data, now)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return alerts, err
}

func parseSafetyAlerts(data []byte, now time.Time) ([]Alert, error) {
	var payload struct {
		Type       string          `json:"type"`
		Features   json.RawMessage `json:"features"`
		Pagination json.RawMessage `json:"pagination"`
	}
	if safetyJSON(data, &payload) != nil || payload.Type != "FeatureCollection" || !safetyArray(payload.Features) {
		return nil, safetyInvalid()
	}
	// A bounded first page is not a complete feed. No provider-supplied URL is
	// followed, and an incomplete response must never establish a fresh all-clear.
	if len(payload.Pagination) > 0 && !bytes.Equal(payload.Pagination, []byte("null")) {
		var pagination map[string]json.RawMessage
		if json.Unmarshal(payload.Pagination, &pagination) != nil || pagination == nil {
			return nil, safetyInvalid()
		}
		if next, ok := pagination["next"]; ok && !bytes.Equal(next, []byte("null")) {
			var value string
			if json.Unmarshal(next, &value) != nil || value != "" {
				return nil, safetyInvalid()
			}
		}
	}
	var features []json.RawMessage
	if json.Unmarshal(payload.Features, &features) != nil || len(features) > 256 {
		return nil, safetyInvalid()
	}
	result := make([]Alert, 0, len(features))
	identities := make(map[string]Alert, len(features))
	for _, raw := range features {
		var feature struct {
			Type       string                     `json:"type"`
			ID         string                     `json:"id"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if json.Unmarshal(raw, &feature) != nil || feature.Type != "Feature" || feature.Properties == nil {
			return nil, safetyInvalid()
		}
		fields := feature.Properties
		status, ok := safetyText(fields["status"], 32, false)
		if !ok || !safetyOneOf(status, "Actual", "Test", "Exercise", "System", "Draft") {
			return nil, safetyInvalid()
		}
		if status != "Actual" {
			continue
		}
		message, ok := safetyText(fields["messageType"], 32, false)
		if !ok || !safetyOneOf(message, "Alert", "Update", "Cancel", "Ack", "Error") {
			return nil, safetyInvalid()
		}
		if message != "Alert" && message != "Update" {
			continue
		}
		sent, ok := safetyInstant(fields["sent"])
		if !ok || sent.After(now.Add(5*time.Minute)) {
			return nil, safetyInvalid()
		}
		expires, ok := safetyInstant(fields["expires"])
		if !ok || !expires.After(sent) {
			return nil, safetyInvalid()
		}
		effective := sent
		if value := fields["effective"]; len(value) > 0 && !bytes.Equal(value, []byte("null")) {
			effective, ok = safetyInstant(value)
			if !ok || !expires.After(effective) {
				return nil, safetyInvalid()
			}
		}
		onset, ok := safetyOptionalInstant(fields["onset"])
		if !ok {
			return nil, safetyInvalid()
		}
		ends, ok := safetyOptionalInstant(fields["ends"])
		if !ok || onset != nil && ends != nil && ends.Before(*onset) {
			return nil, safetyInvalid()
		}
		alert := Alert{Sent: sent, Effective: effective, Expires: expires, Onset: onset, Ends: ends}
		if alert.ID, ok = safetyText(fields["id"], 2048, true); !ok {
			return nil, safetyInvalid()
		}
		if alert.ID == "" {
			alert.ID = feature.ID
		}
		if !safetyStringValid(alert.ID, 2048, false) || alert.ID == "" {
			return nil, safetyInvalid()
		}
		if alert.Event, ok = safetyText(fields["event"], 512, false); !ok || alert.Event == "" {
			return nil, safetyInvalid()
		}
		if alert.Headline, ok = safetyText(fields["headline"], 2048, true); !ok {
			return nil, safetyInvalid()
		}
		if alert.Severity, ok = safetyText(fields["severity"], 32, false); !ok || !safetyOneOf(alert.Severity, "Extreme", "Severe", "Moderate", "Minor", "Unknown") {
			return nil, safetyInvalid()
		}
		if alert.Urgency, ok = safetyText(fields["urgency"], 32, false); !ok || !safetyOneOf(alert.Urgency, "Immediate", "Expected", "Future", "Past", "Unknown") {
			return nil, safetyInvalid()
		}
		if alert.Certainty, ok = safetyText(fields["certainty"], 32, false); !ok || !safetyOneOf(alert.Certainty, "Observed", "Likely", "Possible", "Unlikely", "Unknown") {
			return nil, safetyInvalid()
		}
		if alert.Description, ok = safetyText(fields["description"], 32000, true); !ok {
			return nil, safetyInvalid()
		}
		if alert.Instruction, ok = safetyText(fields["instruction"], 16000, true); !ok {
			return nil, safetyInvalid()
		}
		if !expires.After(now) {
			continue
		}
		if previous, exists := identities[alert.ID]; exists {
			if !reflect.DeepEqual(previous, alert) {
				return nil, safetyInvalid()
			}
			continue
		}
		identities[alert.ID] = alert
		result = append(result, alert)
	}
	return result, nil
}

func (s *Safety) AirQuality(ctx context.Context, place Place, now time.Time) (AirQuality, error) {
	if !safetyPlaceValid(place) || now.IsZero() {
		return AirQuality{}, safetyInvalid()
	}
	query := url.Values{
		"latitude": {strconv.FormatFloat(place.Latitude, 'f', 6, 64)}, "longitude": {strconv.FormatFloat(place.Longitude, 'f', 6, 64)},
		"current": {"us_aqi,european_aqi,pm2_5"}, "domains": {"cams_global"}, "timezone": {"GMT"}, "timeformat": {"unixtime"}, "forecast_days": {"1"},
	}
	data, _, err := s.requests.Get(ctx, "https://air-quality-api.open-meteo.com/v1/air-quality?"+query.Encode(), 16<<10, "application/json")
	if err != nil {
		return AirQuality{}, err
	}
	result, err := parseSafetyAirQuality(data, place, now)
	if ctx.Err() != nil {
		return AirQuality{}, ctx.Err()
	}
	return result, err
}

func parseSafetyAirQuality(data []byte, place Place, now time.Time) (AirQuality, error) {
	var payload struct {
		Error               json.RawMessage `json:"error"`
		Latitude, Longitude *float64
		Current             map[string]json.RawMessage `json:"current"`
		Units               map[string]json.RawMessage `json:"current_units"`
	}
	if safetyJSON(data, &payload) != nil || payload.Current == nil || payload.Units == nil || len(payload.Error) > 0 && !bytes.Equal(payload.Error, []byte("false")) && !bytes.Equal(payload.Error, []byte("null")) {
		return AirQuality{}, safetyInvalid()
	}
	if payload.Latitude == nil || payload.Longitude == nil || !safetyFinite(*payload.Latitude, -90, 90) || !safetyFinite(*payload.Longitude, -180, 180) || safetyDistance(place.Latitude, place.Longitude, *payload.Latitude, *payload.Longitude) > 250 {
		return AirQuality{}, safetyInvalid()
	}
	if safetyUnit(payload.Units["time"]) != "unixtime" || safetyUnit(payload.Units["interval"]) != "seconds" {
		return AirQuality{}, safetyInvalid()
	}
	interval := safetyMetric(payload.Current["interval"], 3600)
	epoch := safetyMetric(payload.Current["time"], 4102444800)
	if interval == nil || *interval != 3600 || epoch == nil || *epoch < 946684800 || math.Trunc(*epoch) != *epoch {
		return AirQuality{}, safetyInvalid()
	}
	valid := time.Unix(int64(*epoch), 0).UTC()
	if valid.After(now.Add(time.Minute)) || now.Sub(valid) >= 6*time.Hour {
		return AirQuality{}, safetyInvalid()
	}
	result := AirQuality{ValidAt: valid}
	for _, field := range []struct {
		key, unit   string
		maximum     float64
		destination **float64
	}{
		{"us_aqi", "USAQI", 1000, &result.USAQI}, {"european_aqi", "EAQI", 1000, &result.EuropeanAQI}, {"pm2_5", "μg/m³", 5000, &result.PM25},
	} {
		if safetyUnit(payload.Units[field.key]) == field.unit {
			*field.destination = safetyMetric(payload.Current[field.key], field.maximum)
		}
	}
	if result.USAQI == nil && result.EuropeanAQI == nil && result.PM25 == nil {
		return AirQuality{}, safetyInvalid()
	}
	return result, nil
}

func safetyMetric(raw json.RawMessage, maximum float64) *float64 {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var number float64
	if json.Unmarshal(raw, &number) != nil || !safetyFinite(number, 0, maximum) {
		return nil
	}
	return &number
}
func safetyUnit(raw json.RawMessage) string {
	var text string
	_ = json.Unmarshal(raw, &text)
	return text
}
func safetyText(raw json.RawMessage, maximum int, optional bool) (string, bool) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", optional
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return "", false
	}
	return text, safetyStringValid(text, maximum, true)
}
func safetyStringValid(text string, maximum int, multiline bool) bool {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maximum {
		return false
	}
	for _, r := range text {
		if r < 32 && !(multiline && (r == '\n' || r == '\r' || r == '\t')) || r >= 127 && r <= 159 {
			return false
		}
	}
	return true
}
func safetyInstant(raw json.RawMessage) (time.Time, bool) {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return time.Time{}, false
	}
	value, err := time.Parse(time.RFC3339Nano, text)
	return value.UTC(), err == nil && value.Year() >= 2000 && value.Year() <= 2100
}
func safetyOptionalInstant(raw json.RawMessage) (*time.Time, bool) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, true
	}
	value, ok := safetyInstant(raw)
	if !ok {
		return nil, false
	}
	return &value, true
}
func safetyOneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}
func safetyPlaceValid(place Place) bool {
	if !safetyFinite(place.Latitude, -90, 90) || !safetyFinite(place.Longitude, -180, 180) || len(place.CountryCode) != 2 {
		return false
	}
	for _, r := range place.CountryCode {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
func safetyFinite(value, low, high float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= low && value <= high
}
func safetyDistance(aLat, aLon, bLat, bLon float64) float64 {
	radians := math.Pi / 180
	a := math.Pow(math.Sin((bLat-aLat)*radians/2), 2) + math.Cos(aLat*radians)*math.Cos(bLat*radians)*math.Pow(math.Sin(math.Remainder(bLon-aLon, 360)*radians/2), 2)
	return 6371 * 2 * math.Asin(math.Sqrt(math.Min(1, a)))
}
func safetyArray(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '['
}
func safetyInvalid() error { return &ProviderError{Kind: "invalid_data"} }

// Bound nesting/node count and reject duplicate object keys before typed
// decoding. Otherwise a repeated field could silently replace alert status.
func safetyJSON(data []byte, destination any) error {
	if !utf8.Valid(data) {
		return safetyInvalid()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	nodes := 0
	var value func(int) error
	value = func(depth int) error {
		nodes++
		if depth > 32 || nodes > 30000 {
			return safetyInvalid()
		}
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			keys := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || keys[name] {
					return safetyInvalid()
				}
				keys[name] = true
				if err = value(depth + 1); err != nil {
					return err
				}
			}
		case '[':
			for decoder.More() {
				if err = value(depth + 1); err != nil {
					return err
				}
			}
		default:
			return safetyInvalid()
		}
		_, err = decoder.Token()
		return err
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return safetyInvalid()
	}
	return json.Unmarshal(data, destination)
}
