# Disposable local Compose pilot

This tooling starts a fresh, synthetic Homebase stack on the current computer.
It does not inspect or import household data, load the repository's `.env`,
reuse household accounts, connect to an existing database, deploy a server or
establish physical-frame compatibility. Actual LAN/private-VPN access and the
home-server/device pilot remain separate acceptance in
[the M5 plan](plans/005-migration-pilot.md).

The standalone `compose.pilot.yaml` uses the existing Dockerfile. Do not merge
it with the normal Compose file. Each run gets a random
`homebase-pilot-<hex>` project, a uniquely tagged application image, its own
PostgreSQL volume/network, a new random application key and a random hex database
password. PostgreSQL has no published port. Only web is published, on
`127.0.0.1` with a Docker-assigned ephemeral host port. No volume is external.

The application runs with `APP_ENV=production`, database sessions/cache/queue,
and no weather/sports configuration. Preview and diagnostic routes are absent.
Migrations run with `--force` after database health; web, worker and scheduler
depend on successful migration. The scheduler's local heartbeat is available;
unconfigured weather/sports do not create provider requests. No application
account or household is created by the pilot helper.

## Start, inspect and stop

Use a local Docker daemon with Compose v2 and a new, dedicated directory directly
under `/tmp`. The helper refuses remote Docker endpoints, existing state,
symbolic links and unsafe state permissions. Docker access/builds can require
host-terminal permission in a restricted environment. Do not substitute a
production Docker context or a household environment file.

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py start \
  --state-dir /tmp/homebase-pilot-example
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py status \
  --state-dir /tmp/homebase-pilot-example
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot.py stop \
  --state-dir /tmp/homebase-pilot-example
```

Choose another state directory if that example already exists. An optional
`--project homebase-pilot-<12–32 random lowercase hex>` identity is accepted on
start only; normally let the helper generate it. `--wait-seconds` controls the
post-start health deadline from 1–300 seconds, default 90. Build and Compose
startup have their own finite deadlines of 900 and 180 seconds.

Start prints a fixed success message and the loopback URL after database health,
successful migration, running web/worker/scheduler and HTTP `/up` are verified.
Status checks the same service state and live loopback health. The health probe
ignores ambient proxies and refuses redirects. The application uses relative
browser links; `APP_URL` in this disposable environment remains the loopback base
without the dynamically assigned port. Do not treat it as a reviewed server URL
or configure external integrations against it.

The helper creates `0700` state with `0600` files:

- `pilot.env`: generated application/database settings plus Compose metadata;
- `compose.yaml`: a private copy of the standalone definition;
- `state.json`: project/image/ownership identity, local Docker endpoint and hashes
  of that exact configuration.

It passes an explicit `--env-file`, `--file`, `--project-name` and
`--project-directory` on every Compose call. Ambient application, PostgreSQL and
Compose settings are not forwarded. The local Unix-socket endpoint is pinned
for subsequent commands. No Docker `config` or container environment is printed.
Subprocess stdout/stderr are private temporary buffers, discarded after each
command; failures report fixed messages without dumping secrets or paths.

Startup failure preserves state and resources for review. Run `status` and then
the guarded `stop`; do not rerun `start` against the existing state directory.
A failed migration or health deadline is failed pilot evidence, even if some
containers are running. The helper does not retry saves, auto-provision accounts
or clean up another project to make startup succeed.

An unavailable or inaccessible local daemon has its own fixed preflight error,
separate from Compose configuration, image-build and service-startup failures.
Private state records the failed stage and whether a resource-mutating command
had begun. A sandbox escalation does not grant the operating-system permission
to use a Docker socket. If the host socket is inaccessible, preserve the state
and run the concrete pilot from an authorized host terminal later. Do not change
socket permissions, user groups or unrelated system configuration as a workaround.

Before stopping, the helper verifies the exact recorded project and ownership
nonce labels on every discovered container, network and volume, including
declared resource-name collisions without project labels. It checks the image's
ownership before removing its unique tag. Configuration changes, foreign labels,
unknown project prefixes or unsafe permissions cause cleanup to refuse.
Cleanup uses only that exact project and its own volumes; it does not run Docker
prune, force image removal or blanket host cleanup. State files remain private
after stop as audit evidence. Once stop succeeds, remove only that positively
identified state directory when the operator no longer needs it.

## Fictional acceptance

After the build is known to compile, start a disposable stack and record:

1. Successful migration and service/HTTP health. Confirm the printed URL is
   loopback, PostgreSQL has no host publication, and the normal household stack
   was not stopped or changed.
2. A real worker heartbeat, rather than only a queued-job acknowledgement. The
   guarded example below queues a local heartbeat, checks its unexpired database
   cache receipt and prints only a fixed outcome. Run from the repository root
   with the already created pilot state directory. No credentials are arguments.

   ```sh
   PYTHONDONTWRITEBYTECODE=1 python3 - /tmp/homebase-pilot-example <<'PY'
   import sys, time
   sys.path.insert(0, "scripts")
   import pilot
   try:
       path = pilot.state_directory(sys.argv[1])
       state = pilot.load_state(path)
       docker = pilot.Docker(path, state)
       docker.discover()
       pilot.resources(docker)
       docker.compose(["exec", "--no-TTY", "web", "/app/homebase", "homebase:heartbeat"])
       query = ("SELECT EXISTS (SELECT 1 FROM cache WHERE key = "
                "'homebase_pilot_cache_homebase:heartbeat' AND "
                "expiration > now());")
       deadline = time.monotonic() + 25
       while time.monotonic() < deadline:
           _, result = docker.compose(["exec", "--no-TTY", "db", "psql", "-U", "homebase",
                                       "-d", "homebase", "--tuples-only", "--no-align",
                                       "--command", query])
           if result.strip() == "t":
               print("Pilot worker heartbeat observed.")
               break
           time.sleep(1)
       else:
           raise RuntimeError("heartbeat deadline")
   except Exception:
       raise SystemExit("Pilot heartbeat verification failed; state is preserved.")
   PY
   ```

3. If exercising product flows, explicitly create only fictional pilot accounts
   using the existing administrator command's interactive password prompt. Keep
   passwords out of arguments, logs and public evidence. Complete a fictional
   household setup and test sign-in, permissions, Calendar/recurrence,
   Chores/credit/history and Shopping/store scopes. Do not import real snapshots
   or activate real provider settings during this isolated smoke check.
4. Stop using the helper. Confirm the project's containers/network/volume and
   unique image tag are gone, while unrelated resources remain. Preserve the
   private state and fixed outcome evidence until review is complete.

The helper does not provide an arbitrary `exec` or raw Docker cleanup endpoint.
Any later private inspection must use the recorded, label-verified project and
must keep credentials, container environment and application data out of public
logs. Lost or modified state requires careful private identity review; do not
fall back to wildcard deletion.

## Tooling checks and remaining evidence

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/pilot_test.py
```

These unit tests use faked Docker responses only. They check command scoping,
private state/key generation, startup/health deadlines, prefix/permission/symlink
guards, ambient environment isolation, port publication, project/image label
ownership, modified configuration, name collisions and exact cleanup. They do
not prove an image can build or a real container stack can start. Record the
actual isolated build/start/heartbeat/stop smoke separately after it passes.

On 2026-12-02, the actual isolated attempt reached local endpoint discovery but
failed `docker info` with operating-system socket permission denied, including
under the available sandbox escalation. The explicit private Compose definition
passed `docker compose ... config --quiet`. No build/up or resource-mutating
command ran; access failure occurred before resource preflight. Docker resource
inspection was unavailable for the same reason. The failed private state was
retained as a preflight audit receipt. Actual image build, container start,
worker heartbeat and stop remain unverified, requiring an authorized host-terminal
run with a new state directory. This is host-access evidence, not a compiler or
Compose configuration failure.

Keep [recovery artifacts](recovery.md) and the original protected legacy snapshot
separate from disposable pilot storage. An actual server pilot later needs a
reviewed LAN/VPN endpoint, full protected configuration, restored/imported data
reconciliation, real browser/device layouts and a physical-frame check. Final
homepages/cutover and any rollback after new writes require the decisions in
[the M6 plan](plans/006-cutover.md).
