# Homebase

Homebase replaces the sibling Home HQ dashboard with a Laravel Go household
application. Read `docs/roadmap.md` and the active plan under `docs/plans/` before
starting a work unit. Keep both current when scope, decisions, or evidence change.

## Product and architecture

- Run on a home server over LAN/private VPN. Public hosting is outside the agreed scope.
- First release: Today, weather, sports, calendar, chores, shopping, people and device preferences. Notes, cookbook and media follow later.
- Use Laravel Go, Go HTML templates, htmx and PostgreSQL. Keep the application a modular monolith. Do not introduce React/Inertia or separate frontend services.
- Pin the framework version. Before using an API, run `sh scripts/framework-docs.sh` and read the matching installed Markdown guide. Never infer APIs from PHP Laravel or another Go framework.
- Thin resource handlers own HTTP exchanges. Domain rules belong in focused packages; application dependencies are wired explicitly in bootstrap. Avoid a universal page struct or speculative abstraction layers.
- External provider requests belong to server-owned jobs/services with bounded concurrency, shared snapshots, explicit freshness, cancellation, backoff and expiry. Opening another browser must not create another provider polling loop.
- Accounts authenticate; people provide household identity/attribution; device permissions authorize shared displays. Selecting an avatar must never elevate permissions.
- Preserve original event/chore recurrence semantics and retained completion credit. Use stable legacy task keys, keep completer separate from assignee, and retain unknown historical attribution as unknown.
- Prefer `../a-weather-site` for weather UI and browser behavior, `../sportray` for sports behavior, and `../home-dashboard` for household behavior and migration. Native weather code is secondary for advanced capabilities absent from the website.
- Sibling repositories are references. Do not modify them or inspect actual household databases, credentials or runtime caches to implement fixtures.

## Execution and delegation

- The lead owns architecture, shared contracts, bootstrap, integration and final verification.
- Use subagents for independent audits, bounded implementation and review when they improve speed or confidence. Assign explicit file ownership and acceptance checks. They share the workspace; do not assume isolation.
- Establish shared contracts before parallel writes. Serialize shared schema, navigation and configuration edits. Use worktrees when independent write-heavy work benefits from isolation.
- Keep work units small and runnable. Inspect Git status and preserve unrelated work. Commit often: create a coherent commit after each verified slice rather than accumulating a whole milestone. If Git metadata is read-only, prepare a reviewable checkpoint and arrange the host-terminal commit. Never push or deploy without the user's authorization.
- A milestone is complete only when its acceptance checks pass. Record blocked checks honestly and continue independent useful work. A subagent summary alone is not integration evidence.
- Keep secrets, household data, generated binaries, caches and `.env` files out of Git. Keep third-party notices with adapted code/assets.

## Verification

- `make check`: formatting, vet and application tests using isolated in-memory SQLite.
- `make test-postgres TEST_DATABASE_URL='postgres://…/homebase_test?sslmode=disable'`: same behavior against dedicated PostgreSQL test databases. PostgreSQL is the deployment target; SQLite results do not replace PostgreSQL evidence.
- `make build`: compile the deployable binary into ignored `bin/`.
- `docker compose config --quiet`: validate service configuration; this does not validate images or prove a container build/run.
- Test application behavior, permissions, persistence and failure cases. Use Laravel's feature helpers and subsystem fakes; do not mirror implementation details in tests.
- Check browser behavior for rendered UI changes. Test phone, desktop and 1024×600 frame layouts; actual frame compatibility needs a physical-device check.
- Never refresh entire pages over dirty forms or replay failed saves automatically. Test htmx validation responses, focus, scroll and stale-data behavior where relevant.
- M0's `/foundation` is a plain local/test diagnostic surface. Product design belongs to M1; do not present the diagnostic as the finished household UI.

## Current commands

- `go run . migrate`
- `go run . homebase:user --admin` (explicit administrator; hidden password prompt)
- `go run . homebase:user` (ordinary member; hidden password prompt)
- `go run .` (web server)
- `go run . homebase:heartbeat` (queue a heartbeat)
- `go run . queue:work`
- `go run . schedule:work`

See the README for setup, isolated integration checks and current limitations.
