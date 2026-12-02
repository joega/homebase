package migrations

import (
	"context"
	"go.laravel.com/schema"
)

func createWeather(ctx context.Context) error {
	if err := schema.Create(ctx, "weather_locations", func(t *schema.Blueprint) {
		t.BigInteger("id").Primary()
		t.ForeignID("household_id").Unique().Constrained().RestrictOnDelete()
		t.BigInteger("geo_id")
		t.String("name").Length(120)
		t.String("region").Length(120)
		t.String("country").Length(120)
		t.String("country_code").Length(2)
		t.Double("latitude")
		t.Double("longitude")
		t.String("timezone")
		t.Boolean("enabled")
		t.BigInteger("version")
		t.Timestamps()
		t.Check("weather_location_singleton", "id = 1")
		t.Check("weather_location_positive_version", "version >= 1")
		t.Check("weather_location_latitude", "latitude >= -90 AND latitude <= 90")
		t.Check("weather_location_longitude", "longitude >= -180 AND longitude <= 180")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "weather_feeds", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("weather_location_id").Constrained().RestrictOnDelete()
		t.BigInteger("location_version")
		t.Enum("kind", "forecast", "alerts", "airquality", "radar").Unique()
		t.Text("payload")
		t.Timestamp("fetched_at").Nullable()
		t.Timestamp("valid_at").Nullable()
		t.Timestamp("fresh_until").Nullable()
		t.Timestamp("expires_at").Nullable()
		t.Timestamp("next_attempt_at")
		t.BigInteger("failure_count").Default(0)
		t.String("last_error")
		t.String("lease_token")
		t.Timestamp("lease_until").Nullable()
		t.Timestamps()
		t.Check("weather_feed_positive_version", "location_version >= 1")
		t.Check("weather_feed_nonnegative_failures", "failure_count >= 0")
	})
}
