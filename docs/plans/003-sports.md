# Milestone 3 sports

## Outcome and runnable slices

Deliver household following/favorite teams, all eight reference leagues,
saved scores, supported standings, game details, team schedules and real Today
summaries. Preserve the approved shell and provider independence. Desktop
notifications, ticker, watches, betting, tickets and remote team logos are later.

1. M3a: normalized strict providers, household following/CAS, shared feed schema,
   explicit bootstrap and server jobs, bounded transport/leases/backoff/expiry.
2. M3b: Sports/Following, league/date/filter browsing, six supported standings,
   details and listed team schedules, explicit demand/recovery and settings.
3. M3c: Today integration, production-gated fictional previews, complete
   PostgreSQL/HTTP/background/browser checks, independent review and public audit.

## Contracts and decisions

- Reference only source/tests/fixtures from `../sportray`; never inspect its
  runtime caches, credentials or actual databases. Retain MIT attribution.
- Exact leagues: NHL, NFL, MLB, NBA, NCAA Football, Premier League, MLS and NCAA
  Men's Basketball. NHL uses its official API; the other seven use ESPN's public
  endpoints. MLB’s bounded team schedules/details use official StatsAPI with a
  verified 30-team identity translation. ESPN endpoints are undocumented and
  have no service guarantee;
  validate actual payloads, fail independently and keep source attribution.
- Reference README and runtime metadata disagree on college standings. M3
  supports verified NHL/NFL/MLB/NBA/EPL/MLS shapes; colleges explicitly unsupported.
- Following and favorites are shared household settings managed by administrators;
  account/device viewers browse snapshots. Favorite selection does not silently
  follow a league or grant any account/attribution capability. Maximum eight
  followed leagues and 32 canonical league/team favorites. CAS conflicts retain
  drafts and require explicit recovery.
- Every feed key includes kind/league and relevant date/household timezone/team/
  event identity. Never traverse provider-returned URLs. Scoreboard adapters
  query bounded adjacent provider dates then filter actual start instants in the
  household timezone; preserve provisional dates and Time TBD. Unknown/partial
  results never establish an empty household day or an exhaustive next game.
- Fixed HTTPS destinations, no redirects, JSON only, 2 MiB per response, ten-second
  requests, maximum two in-flight requests per process, feed leases across
  processes, explicit cancellation/backoff and hard expiry. Saved metadata is
  sanitized; do not log raw provider URLs, bodies or internal errors in UI.
- Scheduled scores are nullable; zero remains valid when play has begun. Preserve
  live/intermission/final/postponed/canceled/unknown, with administrative states
  taking precedence. Preserve provider standings order/rank and season identity.
- Ordinary GETs never create provider work. The scheduler refreshes followed
  leagues' current day and explicitly demanded resources. Viewer POST demands
  queue server jobs and reuse shared leases/due times. No browser polling timer,
  whole-page refresh over forms or automatic replay of failed writes.
- Team schedules show bounded next-35-day provider listings and honest partial/
  unpublished coverage. Details preserve exact event identity and omit missing
  optional statistics. Saved live scores must never look current after expiry.

## Freshness policy

| Stream | Fresh / refresh | Hard expiry |
| --- | --- | --- |
| Current scoreboard / detail with live play | 1 minute | 10 minutes |
| Current scheduled/mixed scoreboard / detail | 10 minutes | 2 hours |
| Complete empty scoreboard | 1 hour | 6 hours, bounded by household date |
| Historical scoreboard without live play | 6 hours | 48 hours |
| Standings / listed team schedule | 1 hour | 24 hours |
| Team catalog | 24 hours | 7 days |

Failures retain last-good clocks and payload until hard expiry and visibly mark
stale. Retry at 1–30 minutes exponential, with provider Retry-After clamped to one
hour. Cancellation cannot publish or clear another owner's lease. Demanded feeds
have bounded lifetime/count and obsolete resources are pruned. Timezone changes
cannot mix score snapshots from a prior household day context.

## Acceptance

- [ ] All eight score/catalog/schedule adapters; strict statuses, identity,
  nullability, TBD, local dates, response bounds and incomplete admission.
- [ ] Six supported standings and optional game details with truthful sources.
- [ ] Following/favorite permissions, persistence, CAS and retained drafts.
- [ ] Independent durable feeds, leases, cancellation, backoff, expiry, bounded
  demands and passive reads; scheduler/worker integration and concurrency races.
- [ ] Sports/Following/date/filter/team/standings/detail UI and real Today summary.
- [ ] Protected local/testing fictional previews, no production query bypass.
- [ ] Full SQLite/PostgreSQL, real HTTP/worker/scheduler, vet/build/Compose checks.
- [ ] Desktop/phone/1024×600, saved layouts, keyboard/focus/scroll/form/conflict/
  failure/expiry browser checks; concept comparison and independent review.
- [ ] Bounded public live-provider smoke and privacy audit before public push.

## Progress

- 2026-12-02: Read roadmap/M2 completion, installed pinned framework guides and
  sports source audit. Established provider DTO/transport contracts before
  independent ESPN/NHL adapter writes. Lead owns schema/service/bootstrap,
  integration and final evidence. Coordinated sports concept generation started.
- Public API URLs were not readable through the web tool; bounded actual-client
  smoke will verify selected endpoints. Normal tests remain offline with fakes.

- Provider evidence: dated NHL catalog/scores/standings, bounded Boston35-day
  schedule and exact detail pass live normalization. All seven ESPN catalogs,
  scores and five supported ESPN standings pass live checks. MLB's full ESPN
  season schedule exceeds 2 MiB, so the bounded official StatsAPI schedule/detail
  path replaces it. All30 team mappings were checked against public catalogs.
  College score feeds retain FBS/D1 coverage labels and remain partial; a
  lower-division favorite cannot create a false empty-day claim.

- First backend slice verified: lead SQLite feature/provider tests, full PostgreSQL
  feature suite and real integration suite pass, including independent-pool
  CAS/leases/cancellation/forward migration. Shared settings, demand/feed limits,
  due/backoff/expiry and passive reads are implemented with explicit bootstrap
  services and scheduler/worker registration. Browser/Today/HTTP integration
  remains in progress; M3 is not yet complete.

- Lead reproduced all eight provider paths with publication-boundary validation.
  The college-football catalog is 1,858,278 bytes of reviewed structured JSON
  served as `application/ld+json`; transport now admits that exact JSON type as
  well as `application/json`, retaining the 2 MiB bound, schema checks, warning
  rejection and HTML denial. Regression tests pass. Historical-date games still
  in live/intermission state keep one-minute fresh/ten-minute hard expiry after
  household midnight; only finished/idle historical feeds use slower cadence.
