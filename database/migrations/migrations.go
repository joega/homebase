package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_02_000000_create_household_identity", Run: createHouseholdIdentity},
	{Name: "2026_12_02_000001_add_people_version", Run: addPeopleVersion},
	{Name: "2026_12_02_000002_create_devices", Run: createDevices},
	{Name: "2026_12_02_000003_create_weather", Run: createWeather},
	{Name: "2026_12_02_000004_create_sports", Run: createSports},
	{Name: "2026_12_02_000005_create_calendar", Run: createCalendar},
	{Name: "2026_12_02_000006_create_chores", Run: createChores},
	{Name: "2026_12_02_000007_create_shopping", Run: createShopping},
	{Name: "2026_12_02_000008_create_legacy_import", Run: createLegacyImport},
}
