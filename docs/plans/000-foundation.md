# Milestone 0 foundation evaluation

## Outcome

Prove that pinned Laravel Go supports Homebase's chosen server-rendered stack,
database, authentication and background processing before building household
features. The local diagnostic is an evaluation surface; the product design is
M1. Framework reference: `go.laravel.com v0.1.0/docs` via
`sh scripts/framework-docs.sh`.

## Implementation

Adapt the starter's entry point, user model, factory and migrations. Register
PostgreSQL for deployment and SQLite for isolated fast tests. Omit React,
Inertia, Vite and unrelated example listeners. Embed templates and timezone data;
vendor htmx with its license. Use session authentication, login throttling and
CSRF middleware. Provision accounts through a hidden CLI password prompt;
registration and roles are outside M0.

`/foundation` is authenticated and only registered in local/testing. Its account
name form proves full-page and htmx fragment rendering, field errors, escaped
input and persistence scoped to the signed-in account. A heartbeat job writes a
ten-minute cache timestamp; CLI and scheduler dispatch it. Web, scheduler and
worker must share the database cache in integration evaluation.

## Acceptance checks and progress

- [x] Source scaffold and exact dependency pin.
- [x] Session sign-in/out and local account creation implemented.
- [x] Full document/fragment rendering and `422` htmx form behavior implemented.
- [x] Scheduled queued heartbeat and independent dispatch/execution tests implemented.
- [x] Compose services, migration dependency and loopback development ports configured; configuration validates.
- [x] Formatting, vet, full SQLite feature suite and binary build pass.
- [x] Full feature suite passes against dedicated PostgreSQL test databases.
- [x] Real PostgreSQL migrations, scheduler dispatch, separate worker application and real HTTP sessions/forms execute; profile, session and heartbeat survive reopening web. Heartbeat expiry is covered by controlled-clock feature tests; separate OS-process lifecycle is additionally verified with SQLite.
- [x] Local browser sign-in/form/validation/logout and vendored script loading verified.
- [x] Container build/start/stop and fresh-stack migration verified.
- [x] Independent source review fixes integrated: htmx session expiry redirects to login; ordinary validation retains submitted input.

## Commands

Run `make check`, `make build` and `docker compose config --quiet`.
For PostgreSQL, set `TEST_DATABASE_URL` to a dedicated `homebase_test` connection
and run `make test-postgres`. Tests use Laravel's separate numbered databases.

For process checks, prepare ignored `.env`, run `go run . migrate`, provision
an evaluation account using `go run . homebase:user`, then start web,
`queue:work` and `schedule:work` in separate processes. Queue an immediate
heartbeat with `homebase:heartbeat`. Verify cache visibility from web and a fresh
process, restart web, then verify normal scheduled updates. Keep credentials out
of terminal output and tracked artifacts.

## Environment evidence

- Available: Go 1.27.4, Laravel CLI 0.4.0, Node, Docker client and PostgreSQL client.
- CLI starter download failed because this session cannot resolve GitHub. The
  existing sibling starter and exact cached framework were used instead.
- The initial session mounted `.git` read-only. The user successfully ran
  `git init` from their normal terminal. Filesystem and network access were
  subsequently restored, allowing direct staging and commits.
- Initial dependency resolution failed against missing modules in the read-only
  cache. The user ran `go mod tidy` externally; compilation now reaches the app's
  feature suite.
- Initial Docker daemon access and sockets were denied in-session. TCP connect
  and listener bind returned `EPERM`; the user started PostgreSQL and ran the
  integration checks externally. Network access has since been restored;
  container/browser gates still need their own verification.
- `make check`, `make build`, `docker compose config --quiet`, ignored-secret
  checks and whitespace checks across new files pass. The feature suite includes authenticated
  account-scoped writes, CSRF rejection, throttling, escaping, normal/htmx
  validation, session recovery, account provisioning and heartbeat behavior.
- A temporary SQLite scratch database passed real binary migration, CLI
  dispatch, a separate `queue:work --stop-when-empty`, `schedule:run` and another
  worker. Dispatch did not falsely claim execution; both queue runs drained
  successfully and no failed jobs remained. This is SQLite process evidence,
  not a substitute for PostgreSQL or browser evidence.
- The user ran the host checks with a dedicated PostgreSQL test URL. The log at
  `/tmp/homebase-m0-check.log` confirms `make test-postgres` passed (feature suite
  0.217s) and `make test-integration` passed (0.493s). The latter uses a random
  scratch database and real HTTP, with separate scheduler/worker/web application
  instances. It confirms migrations, database sessions/cache/queues, CSRF,
  ordinary/htmx forms, static htmx serving, logout and persistence across web
  application restart. It does not execute browser JavaScript or containers.
- A Playwright browser run against a disposable PostgreSQL fixture passed
  sign-in, local htmx loading, in-place saves without document replacement,
  `422` field-error swaps, persistence after reload, sign-out and full login
  navigation after session expiry. Desktop 1280×800, phone 390×844 and frame
  1024×600 viewports had no horizontal overflow. Screenshots were inspected.
  Browser plugin was not available; system Chromium was used through an
  isolated temporary Playwright install. No unhandled page errors or unexpected
  console errors remained; Chromium's resource message for the deliberately
  exercised `422` was expected. The missing favicon request was fixed.
- User-run container build/start succeeded. HTTP `/up` and `/login` respond;
  the database queue is empty, no failed jobs exist and the containerized
  scheduler/worker produced a shared heartbeat.
- After the user-run stop/restart, database and web endpoints were observed
  offline and subsequently recovered. PostgreSQL reports a new start time of
  2026-12-02 20:48:39 UTC; HTTP endpoints respond, the heartbeat is fresh and no
  failed jobs remain. The requested restart log was not present, so recovery
  evidence is the observed service transition and shared database state.

## Discoveries and decisions

- Starter `resources.Views` must be an `fs.Sub` rooted at `views`; embedding the
  parent directory alone compiles but cannot resolve named views.
- Laravel v0.1.0 supports lowercase/uppercase binding transforms, not a trim tag.
  Trim relevant fields explicitly before their validation rules run.
- The test HTTP client sends `Sec-Fetch-Site: same-origin` by default. CSRF
  rejection tests must explicitly clear that header to exercise token validation.
- Keep the heartbeat operational and repeatable; dispatch locks do not guarantee
  exactly-once job execution.
- This Go framework sets job retries/timeouts through `JobOptions`; its
  `queue:work` CLI does not support PHP's `--tries`/`--timeout` flags. Compose
  uses the verified worker CLI and the heartbeat defines its own options.

## Outcomes

M0 is complete. Formatting, vet, build, SQLite/PostgreSQL feature tests, real HTTP
integration, browser flows and container startup/recovery pass. Browser viewport
checks are not physical frame validation; that remains a pilot requirement. No
household records have been imported, no sibling source has been modified and
no remote deployment has occurred.
