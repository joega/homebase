# Third-party notices

## Laravel Go starter

The entry point, user model/factory, initial migrations and module manifests were
adapted from the locally installed Laravel Go starter at `../example-app`, using
framework `go.laravel.com v0.1.0`. Upstream: <https://github.com/laravel/go>.

Copyright (c) Laravel Holdings Inc. The starter's MIT license is retained in
`LICENSE.md`. Homebase additions are Copyright (c) 2026 Joe Gaetano under the
same MIT terms.

## htmx

`public/vendor/htmx.min.js` and its license were copied from Home HQ's vendored
distribution. The original license is retained at
`public/vendor/htmx-LICENSE.txt`. Upstream: <https://htmx.org>.

## Fonts

Inter and Lora fonts are served from `public/fonts`, copied from Home HQ's
vendored distributions. Their original SIL Open Font License notices are
retained as `Inter-LICENSE.txt` and `Lora-LICENSE.txt` in that directory.

No household records, credentials, legacy runtime caches, analytics, map tiles
or native weather shaders have been copied into Homebase. Adapted source and
public sample fixtures are described below.

## Generated weather backdrop

`public/images/weather-sky-v1.webp` was generated for Homebase with the built-in
Image Gen tool using the approved Today concept only as a style reference.
It contains no provider data, logos or text. Generation prompt and provenance
are recorded in `design/README.md`; no legacy weather media was copied.

## Weather implementation and provider data

The canonical forecast validation/date rules and browser interaction behavior
adapt the MIT-licensed A Weather Site. Advanced NWS alerts, modeled air quality
and NOAA WMS/XML/PNG validation adapt source/reference contracts from A Weather
App. Copyright (c) 2026 Joe Gaetano (https://github.com/joega/a-weather-app).
The complete MIT notice is retained in `weather/LICENSE`. No native shader,
provider responses, real household locations or legacy runtime cache was copied.

Open-Meteo forecast and CAMS modeled air-quality data use CC BY 4.0 attribution;
GeoNames supplies geocoding. NWS supplies official alerts and observed radar.
The application includes nearby links and source/model/observation timestamps.
See https://open-meteo.com/en/licence, https://www.geonames.org/,
https://atmosphere.copernicus.eu/ and https://www.weather.gov/.

## Sports implementation and public sample fixtures

League/catalog identity, provider normalization, date/coverage/status contracts
and selected public sample fixtures adapt Sportray's MIT-licensed source and
tests. Copyright (c) 2026 Joe G. The complete notice is retained in
`sports/LICENSE`. No sibling runtime cache, household preference data or team
logo/image was copied. The Sports UI uses text abbreviations, not provider logos.

Public ESPN, NHL and MLB StatsAPI responses supply sports data at runtime. Team
names, scores and schedules retain their source labels and retrieval times;
provider data and trademarks are not relicensed by the application's MIT license.
Public sample fixtures under `sports/testdata` exercise parser contracts and
contain no household data. Sources: https://www.espn.com/,
https://www.nhl.com/ and https://www.mlb.com/.

## Household recurrence and calendar

The pure recurrence rules, local wall-time behavior and Calendar view contracts
adapt Home HQ source/tests, Copyright (c) 2026 Joe Gaetano, under MIT. Full
notices are retained in `recurrence/LICENSE` and `calendar/LICENSE`. Fixtures are
synthetic; no household databases, legacy runtime caches or private photos were
copied. Unknown historical attribution remains unknown.

## Chores and shopping

Chore due/completion/retained-credit/chart behavior and Shopping store/pickup/
scoped-clear contracts adapt Home HQ source/tests, Copyright (c) 2026 Joe Gaetano,
under MIT. Full notices are retained in `chores/LICENSE` and `shopping/LICENSE`.
All committed household records, names and history fixtures are synthetic. No
actual household database, photo, credential or runtime cache was copied.

## Legacy snapshot tooling

Exact supported source schemas and synthetic snapshot fixtures adapt Home HQ
source/tests under MIT, Copyright (c) 2026 Joe Gaetano. The complete notice is
retained in `legacysnapshot/LICENSE`, `legacyimport/LICENSE` and
`internal/legacyfixture/LICENSE`. Import planning and synthetic reconciliation
fixtures retain the same original notice. Inspection/read tooling does not run legacy
startup or copy any actual household data into the repository.
