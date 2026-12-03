# Homebase

A new version of Home HQ for the whole household, built with Laravel Go,
server-rendered templates, htmx and SQLite. It will run on a home server,
reachable over the LAN and private VPN, with layouts for shared displays,
computers and phones.

The foundation and M1–M4 are complete: Today, household setup, people/settings,
approved devices, shared weather/sports, Calendar, Chores and Shopping.
An explicitly provisioned administrator can name the home, select its time zone
and optionally create a separate household profile. Members can sign in to the
shared homepage, browse people and choose attribution for their browser session.
Administrators can edit household settings and add, rename or archive people.
Today combines saved weather/alerts and favorite-team games with current
household agenda, due chores and needed shopping items. It never invents live
data or confirms an empty schedule from an unavailable source.

The diagnostic `/foundation` page remains available only in `local` and
`testing` environments to exercise htmx and the scheduler-to-worker heartbeat.

## Development setup

Requires Go 1.27+ and Python 3 for operator-tool checks. SQLite is embedded; no
database server is required. Docker Compose is optional for the container stack.
`make check` includes the synthetic `make test-ops` suite. Laravel Go is pinned
to `go.laravel.com v0.1.0`. No Node build is required.

```sh
cp .env.example .env
go mod download
go run . key:generate
mkdir -p -m 700 storage
chmod 700 storage
go run . migrate
go run . homebase:user --admin
go run .
```

Copy `.env.example` and generate a key only for a new environment; preserve an
existing `.env` and its `APP_KEY`. The host default is
`DATABASE_URL=sqlite:storage/homebase.sqlite`. The writable storage directory
holds the database and its WAL/shared-memory companions; keep it private.

If you previously used Homebase with PostgreSQL, preserve its old database and
former `postgres-data` volume. Update only the reviewed application configuration
to the new SQLite location; do not delete the old volume, run destructive volume
cleanup, or point SQLite at a legacy Home HQ file. Existing PostgreSQL accounts
and household records do not appear automatically in the new SQLite file. A
previous PostgreSQL test account must be created anew in the reviewed SQLite
target or moved by a separately planned conversion; changing its password does
not copy it. No existing PostgreSQL data has been converted. The legacy Home HQ
importer is a different workflow.

Keep the generated key private. The account command prompts for name, email and
a password of at least 12 characters
and at most 72 UTF-8 bytes; it never takes passwords as command-line arguments.
There is no public registration endpoint. `--admin` explicitly grants the new
account administrator authority; omitting it creates a member. Existing M0
accounts remain members. Household profiles are separate from account roles.
Shared displays use a separate administrator-approved browser identity. Hidden
interactive account maintenance currently uses Linux terminal support; run those
commands in an actual terminal, with an interactive TTY for containers.

Open <http://localhost:8000>, sign in as the administrator and complete household
setup. The browser suggests its time zone, which you can change before saving.
Without JavaScript, the form defaults to UTC and remains usable. A member sees
a setup-pending page until an administrator completes setup. Competing setup
requests cannot create multiple households or partially linked profiles.

After updating an existing checkout, run `go run . migrate` and restart the web
process to use new embedded views. Open **Settings** (the gear), then **People** or **Household settings**. Simultaneous edits return a conflict with your draft
retained; load the saved version explicitly before editing again. Archiving a
person preserves their identity, account link and history, while excluding them
from new attribution choices. The **Attributing to** selector affects this browser
session only and never changes the signed-in account's permissions. Selecting
Household explicitly keeps attribution neutral even for a linked account.

To approve a shared screen, open **This device** (or `/device`) on that browser,
name it and request access. In a separate administrator session, open **Devices**,
choose the request and enter the matching code shown on the screen. Requests
expire after 24 hours. Approval grants household viewing, with an optional
permission to choose a person for attribution. It never grants household
administration. Signed-in accounts retain their separate permissions; signing
out leaves independently approved device access available.

Approved devices can save automatic, personal or shared-display layouts under
**This device**. Preferences belong to that browser identity, persist across
sessions and use conflict detection. Selecting a person grants no permissions;
a changed device permission grant starts attribution at Household. An
administrator can revoke device access, effective on its next request. Revoked
records and preferences remain for review; restoring access requires a new
request. **Forget this device** removes this browser's credential. Revoke its
saved record to end access everywhere. Device credentials expire after 180 days
without automatic renewal. Use accounts to perform ordinary writes until later
modules define their explicit device capabilities.

All household section links open their focused screens. Fictional Today previews
retain in-page summary anchors and never mutate household records.
The header shows the household’s local date and a page as-of time; it does not
poll providers, tick a live clock or refresh over open forms. Other tabs cannot
replace a dirty form’s values, focus or scroll. Snapshot freshness belongs to
each section: stale populated results remain visibly dated until expiry, and
unavailable/expired/stale-empty results never assert that nothing is due.

For visual QA in `APP_ENV=local` or `testing`, sign in or use an approved device,
then open `/preview/today` after household setup. It renders a clearly labeled
fictional household at a fixed time, without inserting sample records. Expand
**Demo preview · Change sample state** below the dashboard to choose ready,
out-of-date, unavailable, confirmed-empty or mixed states and submit explicitly.
The route is absent in production/staging; query flags on `/` cannot enable it.
The approved design and fidelity ledger are in `design/README.md`. All fonts,
icons and the small generated cloud backdrop are served locally.

For the original evaluation, visit `/foundation` and save your account name.
That form works as normal HTML and as an htmx fragment. Invalid htmx submissions
return a `422` form with field errors. All scripts and fonts are served locally.

Run these in separate terminals to exercise background work:

```sh
go run . queue:work
go run . schedule:work
```

The scheduler queues a heartbeat every minute; the worker records its execution
time in the database cache. Reload `/foundation` to see the last heartbeat. For
an immediate dispatch, run `go run . homebase:heartbeat`. Dispatch alone does
not claim that the worker executed the job. The heartbeat expires after ten
minutes.

The development database is a local SQLite file. Web, worker and scheduler use
the same file on this host; keep its directory and `APP_KEY` protected. The
Compose web port is loopback-only; LAN/VPN addressing and HTTPS configuration
belong to the deployment milestone.

## Weather

After upgrading, run `go run . migrate` and restart the web, queue worker and
scheduler processes. An administrator chooses a city under **Settings → Weather
settings**. The chosen location is shared; its time zone does not change the
household time zone. Temperature units are saved only for the current browser.

The scheduler queues due forecast, official US alerts and modeled CAMS air
quality updates. Page reads use shared database snapshots and never poll the
providers from a browser. Keep `queue:work` and `schedule:work` running. The
administrator refresh action uses the same shared due times and backoff; it
does not bypass provider limits. Normal pages show pending/unavailable states
until a successful update exists.

Observed radar is a static NOAA/NWS continental-US image loaded explicitly by a
household viewer. Recent images are shared, with observation time, bounds,
reflectivity legend and a location marker. Transparent areas do not confirm dry
weather or complete coverage. Non-US alerts and radar show unsupported states.
Air quality is modeled CAMS data, not a nearby station measurement.

Forecast, alerts, air quality and radar have independent source/retrieval times,
freshness, expiry and failure states. JavaScript ages the visible saved data
without fetching, including after tab suspension. Ordinary links/forms work
without JavaScript; reload to re-evaluate data age in that case. No automatic
save replay or whole-page refresh runs over forms. The Today weather and alerts
summaries use the same saved snapshots.

Location search sends the administrator's query to Open-Meteo. Updates send the
saved city coordinates to Open-Meteo and, for US locations, NWS/NOAA. API keys
are not required by these selected public endpoints. Household names, accounts,
people and device credentials are not sent to those providers. Homebase remains
a LAN/private-VPN application; a public source repository does not change its
hosting scope. See the [weather plan](docs/plans/002-weather.md) for exact age
limits and provider contracts.

In local/testing environments, authenticated household viewers can open
`/preview/weather` for clearly labeled fictional states. Preview reads do not
contact providers or change household records; production does not register
preview routes.

## Sports

After upgrading, migrate and restart web, worker and scheduler. An administrator
opens **Settings → Sports following** to choose shared followed leagues. Request
a saved team list, refresh the view after the worker finishes, choose favorites
and save. Favorite selection does not automatically follow a league. Up to eight
leagues and 32 favorite teams are shared across household viewers; changing a
person/avatar never changes permissions. Conflicting edits retain drafts and
require explicit recovery.

Supported leagues are NHL, NFL, MLB, NBA, NCAA Football, Premier League, MLS and
NCAA Men's Basketball. Standings are supported for the six professional leagues;
college standings are explicitly unavailable. College daily scoreboards cover
FBS football and Division I men's basketball and are labeled partial; catalog
teams outside those scopes may have team schedules but cannot establish an
empty daily slate. Scores retain scheduled/live/intermission/final/postponed/
canceled/unknown states, nullable scores and Time TBD.

**Sports** opens Following, league/date views, All/Live/Favorites filters,
standings, exact game details and listed team schedules. **Load data** queues a
shared request; **Refresh view** reads saved results. The scheduler maintains
followed leagues' current household date and explicitly requested resources.
Ordinary page reads never fetch providers, and another browser never starts a
polling loop. Keep the worker and scheduler running. Game details reuse newer
saved score/schedule data immediately; optional source details require a shared
request and retain their own age. Back preserves the selected context.

Team schedules list a bounded next-35-day window; unpublished phases/fixtures
can be absent. They never claim an exhaustive next game. NHL and ESPN supply
scores; MLB's bounded team schedules/details use official MLB StatsAPI with
verified team identity translation. Provider endpoints can change; failures,
leases, backoff and expiry are independent by resource/league. Source labels and
retrieval times remain visible, and stale/expired data cannot establish a clear
schedule. Live data, including overnight or team-listing games, expires quickly.
See the [sports plan](docs/plans/003-sports.md) for exact policies.

Today shows saved favorite-team games from followed leagues with independent
source status. No household names, account/person information or device
credentials are sent to sports providers. Requests contain public league/team/
event identities and dates. No remote team logos, betting, ticketing, desktop
notifications or ticker is introduced.

The local/testing `/preview/sports` is protected, clearly fictional and read-only;
production does not register preview routes. JavaScript retires saved labels and
scores locally without networking; ordinary links/forms work without JavaScript,
with age re-evaluated on reload. Team-list update requests preserve the current
form with htmx; without JavaScript, save the draft before requesting an update or
switching lists.

## Checks

```sh
make check
make build
docker compose config --quiet
```

Default feature tests use isolated in-memory SQLite, memory sessions/cache and
fake or synchronous side effects. They override `DATABASE_URL`, so the normal
household database is not used by the default test run.

The integration checks use private temporary file-backed SQLite databases and
real HTTP, sessions, migrations, scheduler and worker application instances:

```sh
make test-integration
```

Independent application connections share only each test's disposable database.
No household database or existing environment is read. Local HTTP listener access
may still require an authorized host terminal in a restricted session.

Read the exact framework documentation installed for this app:

```sh
sh scripts/framework-docs.sh
```

## Container evaluation

After preparing `.env`, build and start the stack:

```sh
docker compose up --build -d
docker compose run --rm --no-deps web homebase:user --admin
docker compose logs web worker scheduler
```

When replacing the former PostgreSQL stack, use
`docker compose up --build -d --remove-orphans` to retire its database container.
This keeps the old database volume. The new SQLite file starts empty; provision
its administrator with the command above.

The migration service must complete before web, worker and scheduler start.
The named `homebase-data` volume is shared at `/app/storage` by migration, web,
worker and scheduler, containing `homebase.sqlite` and its SQLite companions.
The image prepares that directory for its non-root user. A volume is not a
backup; use a consistent SQLite backup and verify restore before household
cutover. Preserve any former `postgres-data` volume; this stack does not convert
or delete its records.
The Go binary embeds templates and time-zone data; static assets accompany it.
Docker image tags and the full container lifecycle require runtime verification
as recorded in the active plan.

## Forgotten local account password

Reset an existing account from your local terminal. The command asks for the
account email, a new password and its confirmation. Password entry stays hidden,
preserves spaces exactly and uses the same 12-character/72-byte policy as account
creation. It keeps household records, the account role and profile link intact.
Existing account sessions must sign in again.

For the Docker stack, update the web service with the recovery/authentication
safeguards, then run a one-off command against the same database:

```sh
docker compose up -d --build web
docker compose run --rm --no-deps web homebase:user-password
```

For a host-run server using this checkout's environment, run
`go run . homebase:user-password`. The reset is privileged local maintenance;
there is no unauthenticated web reset endpoint or password command-line flag.

## Sources and scope

- `../home-dashboard`: household workflows, recurrence/history rules and migration reference.
- `../sportray`: scores, standings, schedules, provider normalization and refresh behavior.
- `../a-weather-site`: primary weather UI and browser interaction reference.
- `../a-weather-app`: secondary native Go source for advanced weather integrations absent from the site.

The weather website has live forecasts and basic metrics. Its radar, air-quality
and official-alert demonstrations are native-app media, not existing live web
integrations. Those features need explicit server/browser implementation here.

The [roadmap](docs/roadmap.md) records scope and milestones; the
[foundation plan](docs/plans/000-foundation.md),
[household shell plan](docs/plans/001-household-shell.md),
[weather plan](docs/plans/002-weather.md) and
[sports plan](docs/plans/003-sports.md) record implementation and verification.
Adapted assets and starter code retain their
[third-party notices](THIRD_PARTY_NOTICES.md).

Calendar, Chores/contributions/history and Shopping/stores are now available to
household accounts, with read-only access on approved devices. Native forms use
explicit saves and retain conflicting drafts. Today reads database summaries
without starting background provider work; saved household facts expire locally.
See `docs/plans/004-household-tools.md` for acceptance evidence. M5 migration and
pilot tooling is in progress; no actual household migration/cutover is claimed.

## Migration and recovery

The [private migration workflow](docs/migration.md) covers guarded source
inspection, default dry-run, transactional import and read-only reconciliation.
Use [frozen-source acquisition](docs/legacy-snapshot.md) instead of the mutating
legacy backup command. Keep snapshots, photos, settings, reports and complete
environment/key backups private. Imported profiles never become accounts or
device grants; active provider settings need explicit identity review.

The [recovery runbook](docs/recovery.md) describes consistent SQLite backup/restore
and the protected artifact manifest helper. The [isolated local pilot](docs/pilot.md)
has its own application key, SQLite storage, image and loopback port. Its configuration/guard tests pass; actual container smoke
is blocked by this app's Docker socket access. Real source/server/device work
and the final [cutover](docs/cutover.md) remain operational acceptance.

After the reviewed import, `homebase:user-link --account=… --person=…
--expected-person=…` explicitly links or unlinks an account and active household
profile while preserving account authority. Every ID/current mapping must be
provided; display names and avatar choices never perform account linking.
