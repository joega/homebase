package weather

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

var omUnitNames = map[string]string{
	"temperature_2m": "°C", "apparent_temperature": "°C", "relative_humidity_2m": "%", "weather_code": "wmo code",
	"is_day": "", "cloud_cover": "%", "wind_speed_10m": "m/s", "wind_direction_10m": "°", "precipitation": "mm",
	"precipitation_probability": "%", "uv_index": "", "temperature_2m_max": "°C", "temperature_2m_min": "°C",
	"sunrise": "unixtime", "sunset": "unixtime", "precipitation_sum": "mm", "uv_index_max": "",
}

func omUnits(raw omMap, key, fields string) bool {
	units, err := omObject(raw[key])
	if err != nil {
		return false
	}
	for _, field := range append([]string{"time"}, strings.Split(fields, ",")...) {
		var actual string
		if len(units[field]) == 0 || string(units[field]) == "null" || json.Unmarshal(units[field], &actual) != nil {
			return false
		}
		expected := omUnitNames[field]
		if field == "time" {
			expected = "unixtime"
		}
		if actual != expected {
			return false
		}
	}
	return true
}

func omForecast(data []byte, place Place, now time.Time) (Forecast, error) {
	raw, err := omObject(data)
	if err != nil {
		return Forecast{}, err
	}
	tz, valid := omText(raw, "timezone", false)
	if !valid || tz != place.Timezone {
		return Forecast{}, omInvalid()
	}
	latitude, latOK := omNumber(raw["latitude"], -90, 90)
	longitude, lonOK := omNumber(raw["longitude"], -180, 180)
	offset, offsetOK := omInteger(raw["utc_offset_seconds"], -50400, 50400)
	if !latOK || !lonOK || latitude == nil || longitude == nil || !offsetOK || offset == nil || math.Abs(*latitude-place.Latitude) > 1 || omLongitudeDistance(*longitude, place.Longitude) > 1 {
		return Forecast{}, omInvalid()
	}
	if !omUnits(raw, "current_units", omCurrentFields) || !omUnits(raw, "hourly_units", omHourlyFields) || !omUnits(raw, "daily_units", omDailyFields) {
		return Forecast{}, omInvalid()
	}
	current, err := omSample(raw["current"], false)
	if err != nil || current.At.After(now.Add(time.Minute)) || !current.At.After(now.Add(-2*time.Hour)) {
		return Forecast{}, omInvalid()
	}
	hourlyRaw, err := omArrays(raw["hourly"], omHourlyFields, 25, 384, true)
	if err != nil {
		return Forecast{}, err
	}
	hourly := make([]Sample, 0, len(hourlyRaw))
	for _, item := range hourlyRaw {
		sample, err := omSampleMap(item, true)
		if err != nil {
			return Forecast{}, err
		}
		hourly = append(hourly, sample)
	}
	if !omCovered(hourly, current.At, now) {
		return Forecast{}, omInvalid()
	}
	dailyRaw, err := omArrays(raw["daily"], omDailyFields, 10, 10, false)
	if err != nil {
		return Forecast{}, err
	}
	zone, _ := time.LoadLocation(place.Timezone)
	expectedDate, _ := time.Parse("2006-01-02", now.In(zone).Format("2006-01-02"))
	days := make([]Day, 0, 10)
	for index, item := range dailyRaw {
		at, _ := omInstant(item["time"])
		// The API fixes its response offset across DST. These are date labels,
		// not timezone-converted midnight instants; hourly and sun instants are
		// kept in UTC and localized separately by the display layer.
		boundary := at.Unix() + *offset
		date := time.Unix(boundary, 0).UTC().Format("2006-01-02")
		if boundary%86400 != 0 || date != expectedDate.AddDate(0, 0, index).Format("2006-01-02") {
			return Forecast{}, omInvalid()
		}
		day, err := omDay(item, date)
		if err != nil {
			return Forecast{}, err
		}
		days = append(days, day)
	}
	return Forecast{Timezone: tz, Current: current, Hourly: hourly, Daily: days}, nil
}

func omLongitudeDistance(a, b float64) float64 {
	difference := math.Abs(a - b)
	return math.Min(difference, 360-difference)
}

func omSample(raw json.RawMessage, hourly bool) (Sample, error) {
	object, err := omObject(raw)
	if err != nil {
		return Sample{}, err
	}
	return omSampleMap(object, hourly)
}

func omSampleMap(raw omMap, hourly bool) (Sample, error) {
	at, valid := omInstant(raw["time"])
	if !valid {
		return Sample{}, omInvalid()
	}
	sample := Sample{At: at}
	type measurement struct {
		name      string
		low, high float64
		target    **float64
	}
	fields := []measurement{
		{"temperature_2m", -150, 100, &sample.TemperatureC}, {"apparent_temperature", -150, 100, &sample.ApparentC},
		{"relative_humidity_2m", 0, 100, &sample.Humidity}, {"wind_speed_10m", 0, 200, &sample.WindMS},
		{"wind_direction_10m", 0, 360, &sample.WindDegrees}, {"cloud_cover", 0, 100, &sample.CloudCover},
		{"precipitation", 0, 1000, &sample.PrecipMM},
	}
	if hourly {
		fields = append(fields, measurement{"precipitation_probability", 0, 100, &sample.PrecipProbability}, measurement{"uv_index", 0, 100, &sample.UV})
	}
	for _, field := range fields {
		value, valid := omNumber(raw[field.name], field.low, field.high)
		if !valid {
			return Sample{}, omInvalid()
		}
		*field.target = value
	}
	code, codeOK := omInteger(raw["weather_code"], 0, 999)
	daylight, dayOK := omInteger(raw["is_day"], 0, 1)
	if !codeOK || !dayOK {
		return Sample{}, omInvalid()
	}
	if code != nil {
		integer := int(*code)
		sample.Code = &integer
	}
	if daylight != nil {
		day := *daylight == 1
		sample.IsDay = &day
	}
	return sample, nil
}

// omArrays checks every requested series before transposing it. Null values
// remain distinguishable from missing keys and truncated series.
func omArrays(raw json.RawMessage, fields string, minimum, maximum int, hourly bool) ([]omMap, error) {
	group, err := omObject(raw)
	if err != nil {
		return nil, err
	}
	var times []json.RawMessage
	if json.Unmarshal(group["time"], &times) != nil || len(times) < minimum || len(times) > maximum {
		return nil, omInvalid()
	}
	columns := make(map[string][]json.RawMessage)
	for _, field := range strings.Split(fields, ",") {
		var values []json.RawMessage
		if json.Unmarshal(group[field], &values) != nil || len(values) != len(times) {
			return nil, omInvalid()
		}
		columns[field] = values
	}
	rows := make([]omMap, 0, len(times))
	var previous time.Time
	for index, instant := range times {
		at, valid := omInstant(instant)
		if !valid || index > 0 && (!at.After(previous) || hourly && at.Sub(previous) != time.Hour) {
			return nil, omInvalid()
		}
		previous = at
		row := omMap{"time": instant}
		for name, values := range columns {
			row[name] = values[index]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func omCovered(hourly []Sample, current, now time.Time) bool {
	currentContext, nextHours := false, 0
	cutoff := now
	if current.After(cutoff) {
		cutoff = current
	}
	for _, sample := range hourly {
		if !sample.At.After(now) && now.Before(sample.At.Add(time.Hour)) && sample.TemperatureC != nil {
			currentContext = true
		}
		if sample.At.After(cutoff) && nextHours < 24 {
			if sample.TemperatureC == nil {
				return false
			}
			nextHours++
		}
	}
	return currentContext && nextHours == 24 && !current.Before(hourly[0].At) && current.Before(hourly[len(hourly)-1].At.Add(time.Hour))
}

func omDay(raw omMap, date string) (Day, error) {
	day := Day{Date: date}
	var valid bool
	if day.HighC, valid = omNumber(raw["temperature_2m_max"], -150, 100); !valid || day.HighC == nil {
		return Day{}, omInvalid()
	}
	if day.LowC, valid = omNumber(raw["temperature_2m_min"], -150, 100); !valid || day.LowC == nil || *day.LowC > *day.HighC {
		return Day{}, omInvalid()
	}
	if day.PrecipMM, valid = omNumber(raw["precipitation_sum"], 0, 10000); !valid {
		return Day{}, omInvalid()
	}
	if day.MaxUV, valid = omNumber(raw["uv_index_max"], 0, 100); !valid {
		return Day{}, omInvalid()
	}
	code, valid := omInteger(raw["weather_code"], 0, 999)
	if !valid {
		return Day{}, omInvalid()
	}
	if code != nil {
		integer := int(*code)
		day.Code = &integer
	}
	sun := func(field string) (*time.Time, bool) {
		if string(raw[field]) == "null" || string(raw[field]) == "0" {
			return nil, true
		}
		at, valid := omInstant(raw[field])
		if !valid {
			return nil, false
		}
		return &at, true
	}
	sunrise, riseOK := sun("sunrise")
	sunset, setOK := sun("sunset")
	if !riseOK || !setOK {
		return Day{}, omInvalid()
	}
	if sunrise != nil && sunset != nil && sunrise.Equal(*sunset) {
		sunrise, sunset = nil, nil
	}
	day.Sunrise, day.Sunset = sunrise, sunset
	return day, nil
}
