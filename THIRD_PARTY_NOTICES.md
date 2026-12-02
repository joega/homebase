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

No legacy household feature implementation, sports data/assets, weather media,
analytics, map tiles, native weather shaders or provider responses have been
copied into Homebase. Add appropriate provenance and notices when those
components are adapted.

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
