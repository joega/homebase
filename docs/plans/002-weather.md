# Milestone 2 weather

## Outcome and slices

Deliver a shared, validated household forecast with a website-inspired browser
surface, real Today summary, independent official US alerts and modeled current
air quality, plus explicitly loaded observed CONUS radar. Keep runnable verified
checkpoints; the milestone is complete only after every acceptance check passes.

1. **M2a — location and shared forecast:** administrator city search/selection,
   forward schema, canonical ten-day forecast, durable shared snapshots,
   scheduler/worker ownership, transport bounds and concurrency/backoff/races.
2. **M2b — browser forecast and Today:** current/selected-hour context, next 24
   hours, five/ten-day views, units, precipitation/wind/UV/sun, truthful freshness,
   location-local dates/DST, and a protected read-only fixture preview.
3. **M2c — independent conditions:** NWS point-filtered alerts and modeled CAMS
   air quality with separate refresh/failure/expiry; never infer clear alerts
   from a failed or stale-empty response.
4. **M2d — observed radar and integration:** explicit-demand static NOAA image,
   shared coalescing, exact advertised observation time, bounds/legend/source,
   full PostgreSQL/HTTP/browser/race checks and independent review.

## Scope and shared contracts

- Use `../a-weather-site` source/model/view/tests as the primary behavior
  reference. Adapt native advanced-provider validation secondarily; preserve MIT
  notices. Do not copy per-browser API ownership, user data, caches or credentials.
- One versioned household weather location comes from server-resolved GeoNames
  identity through Open-Meteo geocoding. Searching/selecting is administrator-only;
  failed or conflicting changes retain the committed location and submitted form.
  Weather location timezone does not silently change the household timezone.
- Forecast, alerts, AQ and radar have independent durable rows bound to location
  revision. Atomic token/deadline leases coalesce work across processes. A changed
  location invalidates old payloads and prevents in-flight old-location publication.
- Normal page reads use saved snapshots only. A once-per-minute queued tick
  refreshes due forecast/alerts/AQ. Radar is fetched only after explicit demand.
  Manual refresh respects the same leases/due times/backoff. A browser never
  starts its own provider polling timer. Shared adapters allow at most two HTTP
  calls concurrently per process, with one leased operation per feed globally.
- Fixed HTTPS provider hosts/paths, identifying public project User-Agent,
  no redirects or returned-URL traversal, bounded bodies/content types, deadlines,
  cancellation and persisted exponential backoff/Retry-After. Reject malformed or
  partial payloads rather than turning them into empty weather/safety facts.
- Canonical measurements are nullable Celsius, m/s, mm and percentages. Zero is
  valid. Current model-valid time and retrieval time remain distinct. Units and
  array shapes are validated; hourly coverage spans the current context and next
  24 hours; ten consecutive daily dates start on the location-local fetch date.
  Daily date identity uses provider epoch plus its fixed response offset; actual
  hourly/current/solar instants use the named IANA zone, including DST repeats.
- Browser C/F/automatic preference is local to the browser and cannot change
  household data, another device's layout, people attribution or account roles.
  Forecast views preserve selected context, accessible focus and rail scroll;
  no timed whole-page refresh or automatic replay of failed writes.
- NWS alerts are queried by point, not forecast zone only. Validate a complete
  collection; preserve actual upcoming warnings and individual expiry. Non-US
  locations show unsupported availability. AQ is labeled modeled CAMS data via
  Open-Meteo; partial valid metrics survive while missing metrics remain unknown.
- NOAA/NWS WMS radar uses only advertised actual times, coverage and fixed
  location bounds. Validate XML and a bounded 512×512 PNG. Display observation
  time, coverage, reflectivity legend and location center; transparent pixels do
  not prove dry weather. Static images are the M2 surface. Animation, forecast
  maps, comparisons, push notifications and real-frame performance are later.

## Freshness decisions

These are Homebase policies, not provider guarantees or silent copies of the
website's six-hour fallback:

| Stream | Refresh/freshness | Hard expiry |
| --- | --- | --- |
| Forecast/current | refresh every 15 minutes; current sample validity also checked | Earlier of retrieval +2h or current valid time +2h |
| Official alerts | refresh/fresh for 2 minutes | Feed 15 minutes, plus each item's own expiry |
| Modeled current AQ | refresh hourly; visibly stale after 2h | 6h from the older of modeled validity/retrieval |
| Observed radar | explicit demand; reuse recent shared image, mark old frames after 15m | 30m from observation/retrieval |

Failure never advances last-good timestamps. Persist failures and shared retry
windows (one to thirty minutes exponential, with bounded provider Retry-After).
No current/today claim survives missing local-date/hour coverage. After midnight,
remaining daily coverage is labeled honestly until the next ten-day refresh.
A failed/expired/stale-empty alerts result never becomes “no active alerts.”

## Design and acceptance

Use the approved Homebase paper/sky shell and the weather website's readable
current/hourly/daily/metrics composition. Generate a coordinated full-screen
weather reference before new UI code, then compare actual rendered screenshots.
Fixture previews are local/testing only, access-controlled, clearly fictional
and read-only; production queries cannot turn them on.

- [x] Administrator location setup/search/CAS and member/device read permissions.
- [x] Strict forecast/geocoder parsing, canonical nullable values and DST coverage.
- [x] Shared persistence, due/backoff/expiry, cancellation and location-generation races.
- [x] Current/hour/day/unit UI, ten-day view, Today real summary and no browser polling.
- [x] Independent validated alerts/AQ, fresh-empty versus unknown, individual expiry.
- [x] Explicit shared observed CONUS radar, exact timestamp, safe image and coverage.
- [x] Full SQLite/PostgreSQL suites, real HTTP/worker/scheduler integration, vet/build/Compose.
- [x] Desktop/phone/1024×600 browser/focus/scroll/failure states and independent review.
- [x] Bounded live-provider smoke against public sample coordinates, or honest blocker.

## Source verification

Official API/usage references checked 2026-12-02:

- [Open-Meteo forecast](https://open-meteo.com/en/docs),
  [geocoding](https://open-meteo.com/en/docs/geocoding-api),
  [terms](https://open-meteo.com/en/terms),
  [licence](https://open-meteo.com/en/licence).
- [NWS API](https://www.weather.gov/documentation/services-web-api),
  [alerts](https://www.weather.gov/documentation/services-web-alerts),
  [point/geolocation guidance](https://www.weather.gov/media/documentation/docs/NWS_Geolocation.pdf).
- [Open-Meteo air quality](https://open-meteo.com/en/docs/air-quality-api).
- [NWS OGC service directory](https://opengeo.ncep.noaa.gov/geoserver/www/index.html).

Provider documentation supports the selected request contracts; normal tests use
fakes. No live household location, data, credentials or caches were inspected.

## Progress

- 2026-12-02: Audits completed before parallel provider implementation. Lead
  established DTO/transport/provider contracts and owns shared schema/service,
  jobs/bootstrap, UI and integration. Provider adapters/tests have separate file
  ownership. Static radar avoids importing the native single-owner controller.
- 2026-12-02: User supplied public `https://github.com/joega/homebase`. Both lead
  and independent audits checked current files and all 170 reachable blobs across
  15 commits: no private environment files, secrets, household data, databases or
  runtime/build artifacts found. Examples use documented local/test defaults.
  User confirmed the expected author identity; existing history was retained and
  pushed. `origin` now points to that repository and `main` tracks `origin/main`.
  Review future snapshots/fixtures for public suitability before pushing.

- 2026-12-02: Backend providers, forward schema, explicit bootstrap services,
  durable independent feed leases/backoff, versioned location configuration and
  conditional scheduler/worker integration are implemented. Provider unit/race
  tests, service/permission/expiry tests, real independent-pool PostgreSQL races
  and forward migration checks pass. Null current values retain usable forecasts;
  local date coverage and source validity remain independent of retrieval age.
  Forecast/radar interactions bind to location revision, protecting the outer
  location/safety context from cross-city fragment swaps. UI/browser QA is still
  in progress; M2 is not yet claimed complete.

- 2026-12-02: M2 browser/Today integration completed. Weather and Today read shared
  snapshots; location search/configuration is administrator-only, own units are
  browser-local, and observed radar loads on explicit household-viewer demand.
  Hour/day/radar fragments are bound to the saved location revision; mismatches
  retain the current DOM and unsaved units, with explicit recovery. Read-only
  preview states remain access-controlled and absent in production.
- 2026-12-02: Final formatting/vet/SQLite suite (`make check`), full PostgreSQL
  suite, real PostgreSQL HTTP/queue-worker/scheduler integration, `make build`
  and `docker compose config --quiet` pass. Independent review found no remaining
  blocker after fixing nullable-current retention, cross-city fragment swaps,
  daily coverage labeling and suspend-aware DOM expiry.
- 2026-12-02: Lead reproduced the bounded live smoke against public Boston
  GeoNames identity 4930956: search/place, 240 validated hourly samples and ten
  daily dates, a complete empty official-alert collection, modeled CAMS AQ and
  validated 512px NOAA radar at an advertised observation ~201 seconds old.
  These calls used public sample coordinates, not household data. Tests use fakes.
- 2026-12-02: Playwright/system Chromium on a disposable PostgreSQL household
  verified initial setup, saved weather/Today, independent browser units,
  hour/day selection and expansion, native disclosures/focus/scroll, snapshot-only
  reads, shared radar reuse, two-tab CAS conflicts, cross-location `409` recovery,
  member/device permissions, six preview states, local stale/hard and individual
  alert expiry with no network, monotonic/wall-clock suspend/rollback handling,
  restored DOM aging, and ordinary no-JavaScript links/forms. No relevant page
  errors or horizontal overflow. Native 1505×1045, desktop 1280×900, phone 390×844
  and frame 1024×600 were checked; all three saved device layouts passed.
  Compared concept and final screenshots with `view_image`; the copy/fidelity
  ledger is in `design/README.md`. Browser plugin was unavailable, so existing
  Playwright/system Chromium was used. Screenshots/fixtures stay outside Git.
- 2026-12-02: M2 acceptance checks are complete. Actual physical-frame/browser
  support, performance and container rebuild/run of this milestone remain pilot
  work; Compose validation alone does not claim a rebuilt image. Freshness aging
  without JavaScript requires a normal reload, as documented. M3 sports is next.
