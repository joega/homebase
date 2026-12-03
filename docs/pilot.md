# Disposable local Compose pilot

This tooling starts a fresh synthetic Homebase stack using SQLite. It does not
inspect household data, load the repository's `.env`, reuse existing accounts,
convert an older database, deploy a server or establish physical-frame
compatibility. Actual LAN/private-VPN access and home-server/device acceptance
remain separate checks in [the M5 plan](plans/005-migration-pilot.md).

The standalone `compose.pilot.yaml` uses the existing Dockerfile. Do not merge
it with normal Compose. Each run gets a random `homebase-pilot-<hex>` project,
uniquely tagged application image, ownership nonce, application key, network and
SQLite storage volume. There is no database service, database password or
published database port. Only web is published, on `127.0.0.1` with a
Docker-assigned ephemeral host port. No volume is external.

Migration, web, worker and scheduler share `pilot-data:/app/storage` and
`DATABASE_URL=sqlite:///app/storage/homebase.sqlite`. The writable directory
contains the main database and its WAL/shared-memory companions on one host.
Docker initializes the new named volume from the image's storage directory,
prepared for its non-root user (UID 65532). Do not substitute a network filesystem
or separate database file for each service.

The application uses `APP_ENV=production` and database sessions/cache/queue.
Migrations run with `--force`; web, worker and scheduler depend on successful
migration. Weather/sports remain unconfigured, so their provider jobs do not
fetch data. Preview/diagnostic routes are absent. No account or household is
created by this helper.

## Start, inspect and stop

Use a local Docker daemon with Compose v2 and a new dedicated directory directly
under `/tmp`. The helper refuses remote Docker endpoints, existing state,
symlinks and unsafe permissions. Docker access/builds can require an authorized
host terminal in a restricted environment. Do not substitute a production Docker
context, household environment file or existing data volume.

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py start \
  --state-dir /tmp/homebase-pilot-sqlite-example
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py status \
  --state-dir /tmp/homebase-pilot-sqlite-example
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py stop \
  --state-dir /tmp/homebase-pilot-sqlite-example
```

Choose another path if it already exists. Optional
`--project homebase-pilot-<12–32 random lowercase hex>` applies to start only;
normally let the helper generate it. `--wait-seconds` bounds the post-start
health wait to 1–300 seconds, default 90. Build and Compose startup have their
own finite deadlines of 900 and 180 seconds.

Start prints a fixed success message and loopback URL after successful migration,
running web/worker/scheduler and HTTP `/up`. Status checks service state and live
loopback health. Health probes ignore ambient proxies and refuse redirects.
`APP_URL` remains the loopback base without the dynamic port; browser links are
relative. Do not treat this as a reviewed home-server URL or configure external
integrations against it.

The helper creates private `0700` state with `0600` files:

- `pilot.env`: generated SQLite/application settings and Compose metadata;
- `compose.yaml`: a private copy of the standalone definition;
- `state.json`: project/image/ownership identity, local Docker endpoint,
  configuration hashes, execution stage and whether mutation commands began.

Every Compose call supplies an explicit `--env-file`, `--file`, `--project-name`
and `--project-directory`. Ambient application/Compose configuration is not
forwarded. The local Unix-socket endpoint is pinned. Docker configuration and
container environments are never printed. Subprocess stdout/stderr are private
temporary buffers, discarded after each command; errors use fixed messages.

Startup failure preserves state and resources. Run `status`, then guarded
`stop`; do not rerun `start` against existing state. Migration failure or a health
deadline is failed evidence even when containers exist. Access, configuration,
build and startup failures have distinct fixed diagnostics. A sandbox escalation
does not grant operating-system Docker socket permission. Preserve blocked state
and later run from an authorized host terminal; do not change socket permissions,
user groups or unrelated system configuration as a workaround.

Before stop, the helper verifies the recorded project and nonce labels on every
container/network/volume, including declared resource-name collisions without
project labels, then checks image ownership. Changed configuration, foreign
labels, unknown prefixes and unsafe permissions refuse cleanup. Removal affects
only that disposable project, its volume and unique image tag. There is no
Docker prune, force image removal or blanket cleanup. State stays private after
stop for audit; remove only that identified directory when no longer needed.

The pilot volume is disposable and is deleted by its guarded stop command.
Normal `homebase-data` and any older database volume are separate and must remain
untouched. Existing PostgreSQL Homebase accounts/data are not copied into this
new SQLite pilot. Older pilot receipts are preserved historical configuration;
start the SQLite pilot with a new state directory rather than rewriting their
environment or hashes.

## Fictional acceptance

Once the image builds, record actual results for:

1. Successful migration, four expected services and loopback HTTP health. Confirm
   the SQLite directory is shared by all services and that unrelated household
   resources were unchanged.
2. A real worker heartbeat receipt. A guarded operator may queue the job with
   `/app/homebase homebase:heartbeat` through Compose exec in the label-verified
   pilot. Exec does not inherit the container entrypoint. Its queue acknowledgement
   alone does not prove worker execution. Confirm receipt through a supported
   private application check or isolated integration acceptance; do not invent a
   separate database service, rely on an unavailable SQLite CLI in the distroless
   image, or copy a live SQLite main file without its WAL to inspect it.
3. Optional fictional account/setup/product flows. Provision only fictional
   accounts using the existing administrator command's interactive password
   prompt, with passwords kept out of arguments/logs. Check authentication,
   authority, recurrence, retained credit and shopping scope. Do not import real
   snapshots or enable real provider settings in this isolated smoke.
4. Guarded stop and absence of this project's containers/network/volume/unique
   image tag, with unrelated resources preserved.

The helper has no arbitrary exec or raw cleanup endpoint. Later private
inspection must use its recorded, label-verified project and keep configuration
and data out of public logs. Lost/modified state requires private identity review,
never wildcard deletion.

## Tooling checks and current limits

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot_test.py
```

The SQLite standalone definition passes Compose configuration validation: all
four app services share the same storage mount, there is no database service or
password, and only the ephemeral loopback web port is published. No containers
were built or started by that check.

Fake-Docker unit tests cover private key/state generation, command scoping,
SQLite-only/shared-storage configuration, migration/readiness, bounded failures,
permission/symlink/prefix guards, ambient environment isolation, networking,
resource/image labels, name collisions and cleanup. Compose configuration
validation does not prove image build, container start, worker execution or stop.

The earlier 2026-12-02 attempt failed local Docker socket access before build or
resource mutation. Its former configuration passed `config --quiet`, but that
is historical evidence for the previous database stack. It does not establish a
SQLite container run. The private failure receipt remains intact. Actual SQLite
image/start/heartbeat/stop and physical-frame checks remain unverified until
recorded by an authorized host.

Keep [recovery artifacts](recovery.md) and original protected sources separate
from disposable storage. Actual server acceptance still needs reviewed private
configuration, LAN/VPN endpoint, reconciliation and real browser/device results.
Final homepages/cutover and rollback after new writes follow
[the M6 plan](plans/006-cutover.md).
