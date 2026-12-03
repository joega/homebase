# Homebase roadmap

## Product decisions

Homebase is a new Laravel Go version of Home HQ. It runs on a home server over
LAN/private VPN. The first usable release includes Today, weather, sports,
calendar, chores, shopping, people and device preferences. Notes, cookbook,
media/Spotify and further integrations follow later. This repository is separate
from the legacy application; existing household data remains untouched.

Use Go templates and htmx, SQLite, database-backed queues/cache and separate
web/worker/scheduler processes. Pin Laravel while its Go implementation is beta.
Keep provider requests centralized and snapshots shared across all devices.

Household settings, people, authenticated accounts and named devices are separate
concepts. An avatar selector provides attribution, not permission. Approved
shared displays can receive ordinary household capabilities without admin rights.

## Milestones

| Milestone | Outcome | Status |
| --- | --- | --- |
| 0 Foundation | Pinned framework, templates/fragments, forms/validation/CSRF, sign-in, PostgreSQL, queue/scheduler, restart/build evidence | Complete |
| 1 Household shell | First-run household/admin setup, accounts/roles, people, device approval/preferences, responsive navigation and Today fixture layout | Complete |
| 2 Weather | Shared validated ten-day forecasts, site-inspired browser UI, independent official alerts/AQ, observed US radar, Today summary | Complete — verification in `002-weather.md` |
| 3 Sports | Following, eight leagues, scores, supported standings, game details, schedules, Today summary | Complete — verification in `003-sports.md` |
| 4 Household tools | Calendar/recurrence, chores/history/charts, shopping/stores and integrated Today summaries | Complete — verification in `004-household-tools.md` |
| 5 Migration and pilot | Dry-run importer, reconciliation, restore rehearsal, home-server deployment, physical-device pilot | In progress — synthetic tooling in `005-migration-pilot.md`; actual access/physical evidence later |
| 6 Cutover | Final backup/import, verified data, device homepage changes and recovery procedure | Preparation ready — actual switch awaits M5 pilot and freeze/window evidence |

## First-release detail

Today combines current weather and important alerts, household agenda, due
chores, shopping summaries and favorite-team games. Each summary leads to a
focused section. Phone layouts favor quick actions; shared displays favor a
readable overview; personal views may emphasize preferences without changing
shared records.

Weather starts with current/hourly/ten-day forecasts, units, precipitation, wind,
UV, sunrise/sunset, current AQ, official US alerts and demand-loaded observed US
radar. Forecast maps, outdoor planning, forecast comparisons and push
notifications are later work. Animation is optional and requires a static
fallback and real-frame performance evidence.

Sports includes favorites/followed leagues, live/upcoming/completed games,
standings where supported, game details and team schedules. Native desktop
notifications and the ticker are later work. Provider failures are scoped by
league; an unavailable feed never becomes a confirmed empty schedule.

Calendar preserves existing local recurrence and views. Chores preserve
completion idempotence, reopening and retained credit. Shopping preserves
stores, quantities, attribution and scoped clearing. Cross-device edits must not
silently overwrite newer changes.

## Execution

The lead integrates changes and owns shared contracts. Delegate independent
audits, provider work, tests and review with explicit file ownership. Establish
the shell and snapshot contracts before parallel weather/sports implementation.
Do not launch every milestone at once. Complete and verify runnable slices,
update the active plan and continue within authorized scope.

## Migration contract

Import from a consistent read-only legacy SQLite snapshot into new Homebase SQLite entities.
Do not call legacy `dashboard.Open`, which performs migrations. Detect source
schema variants and reject unsupported versions without changing either source
or target. Preserve source identities/mappings, stable entry keys, occurrence
dates, completer/assignee distinction, historical snapshots and archived links.

Dry-run reports reconcile counts, relationships, representative records, blob
hashes and retained chore totals. Repeating the same import must not duplicate
records; changing snapshots needs an explicit reconciliation policy. A failed
import rolls back. Preserve the complete backup, including deferred modules;
integration credentials need explicit later handling.

During pilot use separate disposable data. At cutover pause old writes, take a
fresh consistent backup, import/verify and switch devices. Deferred sections can
remain available read-only in the legacy app. Rollback after new writes requires
reconciliation; pointing back to an old database alone would lose changes.

## Decision log

- 2026-12-02: User selected Laravel Go; retain Go templates/htmx and build alongside Home HQ.
- 2026-12-02: User selected home-server LAN/private-VPN access and first release with Today, weather, sports, calendar, chores and shopping.
- 2026-12-02: Use `../a-weather-site` as the primary weather reference, replacing the initial native-app-first approach. Its live browser scope is forecasts/basic metrics; use native Go sources secondarily for advanced missing integrations.
- 2026-12-02: Use the available Laravel Go v0.1.0 starter/module for M0 because the CLI download cannot resolve GitHub in this session. Preserve upstream licensing and verify APIs against bundled module docs.
- 2026-12-02: M0 uses a plain local/test diagnostic page. M1 owns product visual design, device behavior and the real Today surface.
- 2026-12-02: User requested frequent commits. Checkpoint each verified slice. Initial session restrictions required host-terminal setup; filesystem and network access were subsequently restored so the lead can commit directly.
- 2026-12-02: User approved the paper/sky Today direction. M1a extends it to setup and sign-in using local fonts and real HTML controls. Full Today composition remains later in M1.

- 2026-12-02: M1c implemented and verified: durable hashed browser credentials, pending matching-code approval, revocation checked per request, optional attribution capability and independent versioned layout preferences. Today composition remains M1d.

- 2026-12-02: M1d completed against the accepted Today concept. Normal summaries remain honest until M2–M4 connect them; fictional previews are read-only and absent outside local/testing. Section links use real anchors until full module destinations exist.

- 2026-12-02: Started M2 with shared server-owned forecast/alert/AQ snapshots and explicit-demand NOAA observed radar. Chosen freshness/expiry policies are recorded in `docs/plans/002-weather.md`; the site’s six-hour fallback is not inherited.

## Current database decision — 2026-12-03

The user chose SQLite as the sole supported deployment database for this low-traffic,
single-server household. PostgreSQL is removed from runtime registration, Compose
and current test/backup/pilot workflows. Web, migration, worker and scheduler share
one local storage directory; the pinned driver enables WAL, foreign keys, immediate
write transactions and a five-second busy timeout. Keep the directory on a local
disk, with backups made through SQLite’s consistent backup API. In-memory feature
tests are supplemented by isolated file-backed integration and recovery checks.

Earlier PostgreSQL evidence below is historical, not a continuing requirement or
a claim that an existing database has been converted. Existing PostgreSQL volumes
and actual household data are untouched. Real legacy migration/cutover and physical
pilot remain deferred.

## Latest verification

The foundation passes formatting, vet, SQLite feature tests, binary build and
Compose configuration validation. Host-run PostgreSQL feature tests and the
real HTTP/scheduler/worker integration test also pass. Browser sign-in, htmx
saves/errors, session recovery and three viewport checks pass. Container build,
startup and background heartbeat pass. After a user-run restart, services were
observed offline and recovered with a new PostgreSQL start time, fresh heartbeat
and no failed jobs. M0 is complete; physical-device validation remains in pilot.

M1a is merged into `main` in separate backend and UI commits. Formatting, vet,
build, SQLite/PostgreSQL feature suites and real PostgreSQL integration pass.
The browser flow passes desktop, phone and frame viewport checks, including
retained validation, setup persistence, member denial and long-name wrapping.
The running Docker stack was built for M0; using M1a in containers requires a
normal rebuild/migration. No M1 household has been created in the real local
database by the agent; browser checks used disposable fixtures.

M1b adds administrator household settings and people add/rename/archive, member
reads and browser-session attribution separate from account permissions. Stale
edits return `409` with retained drafts and explicit recovery. Archival retains
IDs, account links and history. SQLite/PostgreSQL suites, real independent-pool
concurrency/forward migration tests, build and Compose validation pass.
Playwright checks pass at 1280×900, 390×844 and 1024×600, including two-tab
conflicts, untouched dirty-form focus, selection persistence, archive fallback
and member denial. Independent review found no blocker. Container rebuild for
these slices and physical-frame validation are not claimed. M1c device approval/preferences is complete as recorded below; full Today composition follows.

M1c adds named browser requests, matching-code administrator approval, terminal
revocation, optional attribution and independently versioned device layouts.
Durable credentials are encrypted in HttpOnly cookies and stored only as hashes.
Every request checks saved access; changed permission grants reset attribution.
All SQLite/PostgreSQL feature suites, real independent-pool concurrency,
forward migration and HTTP/background integration, vet, build and Compose checks
pass. Browser checks pass desktop, phone and frame viewports, including dirty
form focus/scroll, two-tab draft recovery, tamper denial, independent layouts,
account/device separation and revocation of copied credentials. Independent
review fixes are verified. No actual household database was used. Container
rebuild and physical-device checks are not claimed; M1d completion follows below.

M1d completes the M1 household shell: Today follows the approved design with
responsive section navigation, a compact weather band, agenda, grouped chores/
shopping and sports strip. Normal sections honestly show not-connected states;
local/testing has a protected, read-only fictional preview with five scenarios.
Independent freshness/expiry/empty-state contracts, household timezone/as-of
labels, account/device permissions and all three device layouts are verified.
SQLite/PostgreSQL, integration, vet, build, Compose configuration, independent
review and native/desktop/phone/frame browser checks pass. Browser work used only
disposable PostgreSQL data; physical-device and container-rebuild checks remain
later. M2 completion and explicit provider age policies are recorded below.

M2 completes shared weather: administrator city configuration, canonical
current/hourly/ten-day forecast, browser units, Today weather/alert summaries,
independent official US alerts and modeled CAMS air quality, and explicit-demand
static observed CONUS radar. Durable leases, backoff, source-valid/retrieval
clocks, hard expiry and location revisions protect shared snapshots. Normal
reads never fetch providers. Browser interactions preserve selected context,
focus, scroll and drafts; cross-city fragments require explicit recovery.
Full SQLite/PostgreSQL suites, real HTTP/worker/scheduler integration, vet,
build, Compose configuration and independent review pass. Lead live smoke on
public Boston sample coordinates validated all selected providers. Chromium
checks pass native/desktop/phone/frame and all saved device layouts, including
conflicts, permissions, radar reuse, honest failure states, local expiry with
no network, suspend/clock handling and no-JavaScript controls. Fictional
screenshots/fixtures use disposable data only. The public repository audit found
no actual secrets or household data; author metadata remains the user's stated
`joe@gtno.net`. Physical frame and a rebuilt container are not claimed. M3 sports
is the next work unit.

M3 completes shared sports following/favorites, eight leagues, scores, six
supported standings, exact details, bounded listed team schedules and favorite
Today summaries. NHL/ESPN/MLB provider work is server-owned with durable feed
leases, bounded requests/concurrency/demand, backoff, cancellation and independent
freshness/expiry. GETs are passive. Scores retain unknown/TBD/null states and
partial feeds never prove emptiness. College score scope is explicit; college
standings remain unsupported. Detail views use the newest saved source and keep
actual event dates/return context. Administrative CAS drafts and htmx team-list
requests preserve unsaved selections. SQLite/PostgreSQL, real HTTP/worker/
scheduler, races/forward migration, vet/build/Compose, public live smoke and
independent review pass. Browser checks pass native/desktop/phone/frame and all
saved layouts, permissions, filters, failure/expiry/no-network behavior and
no-JavaScript controls. The public-source audit found no actual secrets or
household data. Physical device and rebuilt-container runtime are not claimed.
M4 household tools is next; detailed evidence is in `003-sports.md`.

## Source audit findings

Legacy migration entities: people/photos; split event/chore/shopping entries;
completions; retained chore history; entry activity; stores; preferences and
classified settings. `entry_key` is durable identity because SQLite row IDs can
be reused. Historical credit can outlive its chore. Recurring cycles use
household dates; one-time chores use `once`. Charts count retained credit, not
audit activity. Unknown authors and times remain unknown.

Recurrence reference cases include inclusive bounds, Monday-anchored custom
weeks, month-end clamping, local wall-clock time and skipped nonexistent DST
times. Preserve fixtures from legacy recurrence/profile/chore/chart/store tests.

The weather site supplies plain ES modules, safe DOM rendering, canonical-unit
normalization, hourly/day selection, timezone and DST labels, city search,
optional WebGL atmosphere, responsive CSS and browser tests. Replace its
per-browser provider fetching/session cache with shared server jobs and durable
snapshots. Its age/coverage/race tests are reusable contracts. Browser component
lifecycles must support htmx teardown/reinitialization without duplicate work.

M2 explicitly keeps current/forecast hard expiry at two hours, with separately
supplied model validity and shared refresh/backoff; detailed policies are in the
active weather plan. The website’s six-hour stale fallback is not inherited.
Official alerts and AQ remain independent of forecast failures. Native radar
controllers cannot be shared unchanged across concurrent browsers.

M4a Calendar is complete: preserved recurrence, four views, replay/CAS whole-series
editing, explicit browser preferences and expiring Today agenda pass SQLite,
PostgreSQL, independent-pool integration, browser and review checks. Chores and
Shopping backend checkpoints are verified; their UI/Today integration follows.
Detailed acceptance and visual evidence are in `004-household-tools.md`.

M4 is complete: Calendar, Chores/contributions/retained history, Shopping/stores
and independently expiring Today summaries pass full database/integration/browser
checks and review. Concurrent household timezone updates cannot mix Today dates;
capacity failures remain scoped, and narrow chore filters recover. Actual saved
device layouts and no-JavaScript controls pass. M5 now owns importer/reconciliation,
private backup/restore rehearsal and isolated pilot preparation; actual household
source/access/physical-device/cutover evidence remains required.

M5 software now includes guarded frozen-source acquisition, strict snapshot
inspection/read, deterministic transactional import, private provenance and
read-only reconciliation, plus actual synthetic PostgreSQL backup/restore. Full
SQLite/PostgreSQL/integration/build checks pass. Isolated Compose/pilot guards
and M6 cutover/recovery procedure are prepared. Actual container smoke needs
Docker-capable host access; real source/timezone, target/account policy, home
server/private endpoint, physical-device pilot and final freeze/switch remain
critical operational inputs. M5/M6 are not marked complete from tooling alone.

- 2026-12-03: User deferred actual migration/cutover in favor of manual server
  evaluation. Added hidden local account password recovery and login-rehash CAS,
  preserving account roles/profile links and household records. Operational
  source/server/cutover inputs remain deferred until the user resumes that work.

- 2026-12-03: User explicitly selected SQLite and removal of PostgreSQL dependencies.
  Current implementation and acceptance now target local file-backed SQLite.

SQLite-only verification passes full formatting/vet/features, 42 operator checks,
all file-backed integration cases (including real scheduler/competing worker
processes, shared sessions/cache, concurrency and restart), static binary build
and Compose configuration. Consistent online backup/fresh-file restore preserves
all tables and supports restored HTTP authentication/read/write/next IDs. Actual
container startup remains a host-terminal check; existing PostgreSQL data is
preserved, not converted. Detailed evidence is in `005-migration-pilot.md`.
