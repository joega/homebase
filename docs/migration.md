# Private legacy import workflow

Homebase's importer moves supported Home HQ household records into an empty
Homebase household in a separate SQLite file. The source and target schemas
remain distinct: never point `DATABASE_URL` at the legacy file or migrate that
original in place. This importer does not convert an existing Homebase PostgreSQL
database, transfer its test accounts, deploy a server or switch any devices. Use this
workflow first with synthetic data and a disposable target, then repeat it only
with the reviewed private source, target and write-freeze decisions in
[the M5 plan](plans/005-migration-pilot.md). No actual household source or server
has been inspected or migrated by the work recorded here.

The examples use the current source CLI, `go run .`. A release rehearsal should
use the matching verified application binary and its complete static assets,
with the release identity recorded in the [recovery bundle](recovery.md).

## Operator inputs and private configuration

Identify these explicitly before running commands:

- The original SQLite database and the mechanism that freezes every source
  writer. Keep its complete original backup, including any WAL, shared-memory
  or rollback-journal companions.
- The source IANA timezone from the old deployment's `-timezone` or
  `DASHBOARD_TIMEZONE` configuration. Do not infer it from a ZIP code, current
  browser, database timestamp or default on the new server.
- A new private acquisition directory and a stable source namespace. Namespace
  syntax is `[a-z0-9][a-z0-9._-]{0,79}`. Keep that namespace for the same source;
  changing it is not a way to bypass reconciliation.
- The reviewed target Homebase SQLite file, original target environment/key
  material, application release and intended household display name. Configure
  `DATABASE_URL`, `APP_KEY` and other settings through a protected environment;
  never place credentials in command arguments, public logs or reports.

Keep shell tracing disabled and use `umask 077`. Keep snapshots, acquisition
receipts, JSON inventories, reconciliation reports, errors and environment
backups outside the repository in private storage. Counts and hashes reveal
inventory information even when no row values are printed. The raw plans and
provenance contain household strings, photos or settings that can include
credentials; do not print or publish them. Use a trusted operator terminal for
commands whose source path and reviewed household name are arguments.

Prepare shell variables `SOURCE_DATABASE`, `SNAPSHOT_DIR`, `SOURCE_TIMEZONE`,
`SOURCE_NAMESPACE` and `HOUSEHOLD_NAME` with the reviewed values. `SNAPSHOT_DIR`
must not already exist. No actual paths, connection secrets or household names
are supplied by this runbook. Do not continue after a failed command or treat an
empty/truncated output file as a successful report.

## Acquire a standalone source snapshot

Freeze the source externally before acquisition. Do not use legacy
`dashboard.Open`, the old application's startup or its `-backup` command:
startup can migrate data, create settings/stores, change permissions and delete
pending authentication rows before backing up.

```sh
set +x
umask 077
PYTHONDONTWRITEBYTECODE=1 python3 scripts/legacy-snapshot.py \
  --source "$SOURCE_DATABASE" \
  --output-dir "$SNAPSHOT_DIR" \
  --source-frozen
```

`--source-frozen` records the operator's assertion; the helper does not stop the
old application or independently prove its write freeze. Keep the source frozen
through acquisition. The helper pins and hashes the original database and all
present companions, copies them into its own private working directory, lets
SQLite recover only that copy, and creates a standalone `snapshot.sqlite` plus
an aggregate `receipt.json`. It checks the original identities/bytes again
before publication. It does not open the original through SQLite, checkpoint it
or remove its sidecars.

The new directory is `0700`; published files are `0600`. Existing output,
symlinks, changing files, conflicting/incomplete journal families and unsupported
multi-database rollback recovery are refused. The default acquisition bound is
1 GiB for the original file family and standalone result; `--max-bytes` changes
that explicit bound. Raising it does not bypass the importer's separate schema,
row or allocation limits. Failure is not permission to discard source modules
or companions to force acceptance. Preserve the originals for private review.

After successful acquisition:

```sh
SOURCE_SNAPSHOT="$SNAPSHOT_DIR/snapshot.sqlite"
REPORT_DIR="$SNAPSHOT_DIR/reports"
mkdir -m 700 "$REPORT_DIR"
```

Keep the acquisition receipt and independent original backup alongside the
snapshot evidence. The importer consumes the standalone snapshot, not the live
source file family.

## Prepare the empty household target

Use a reviewed isolated target and matching protected configuration. Apply the
release's migrations before importer preflight:

```sh
go run . migrate --force
```

A target may contain unlinked authenticated accounts. If an administrator is
needed, the current provisioning command prompts for a password without echoing
it:

```sh
go run . homebase:user --admin
```

Do not complete first-run household setup before import. The target must have no
household, people/photos, devices, household records/history, provider
configuration/feeds or previous unrelated import. Accounts already linked to a
person are refused. Source profiles never become authenticated accounts or
approved devices; matching display names do not create links or permissions.
Keep any later account/person association as an explicit reviewed identity step.

Make a consistent backup of the target SQLite database and its matching
protected environment before actual import. Use the [recovery workflow](recovery.md),
not a plain live-file copy that can omit committed WAL data.
Dry-run success does not reserve the target: Apply repeats the empty-target
check under its import lock and refuses an intervening setup or unrelated import.

## Inspect, dry-run, apply, verify

All four commands print aggregate JSON on success, with fixed/redacted errors.
Keep both output streams private and check each exit status before continuing.

First inspect the acquired snapshot with the explicit source timezone:

```sh
go run . homebase:legacy-inspect \
  --source "$SOURCE_SNAPSHOT" \
  --timezone "$SOURCE_TIMEZONE" \
  >"$REPORT_DIR/inspect.json" 2>"$REPORT_DIR/inspect.err"
```

Review supported schema variant, table presence/counts, retained credits and BLOB
evidence. Absent deferred modules are distinguished from present empty ones.
Privately set `SNAPSHOT_SHA256` to the report's canonical lowercase
`SnapshotSHA256`, and compare it with `snapshot.sha256` in the acquisition
receipt. Keep the standalone bytes unchanged after this review. The inspector
rejects unsafe paths/sidecars, corrupt databases and unsupported/partial schema;
it never updates an older source to make it supported.

Dry-run is the import command's default. It validates every first-release record
and checks target preconditions without writing household records:

```sh
go run . homebase:legacy-import \
  --source "$SOURCE_SNAPSHOT" \
  --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" \
  --namespace "$SOURCE_NAMESPACE" \
  --household "$HOUSEHOLD_NAME" \
  >"$REPORT_DIR/dry-run.json" 2>"$REPORT_DIR/dry-run.err"
```

Review `Mode: "dry_run"`, snapshot/schema/plan hashes, exact target table counts
and fixed policy warnings. The source SHA identifies the immutable file; the
schema SHA identifies its supported structure; the plan SHA binds the reviewed
records and options. Unsupported keys, malformed dates/relationships/timestamps,
capacity failures or any reconciliation requirement block import before writes.
Do not edit the source or change namespace/options merely to evade a failure.

When the reviewed target, hashes and identity policy are still the same, apply
with the one additional flag:

```sh
go run . homebase:legacy-import \
  --source "$SOURCE_SNAPSHOT" \
  --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" \
  --namespace "$SOURCE_NAMESPACE" \
  --household "$HOUSEHOLD_NAME" \
  --apply \
  >"$REPORT_DIR/apply.json" 2>"$REPORT_DIR/apply.err"
```

The first apply stores records, protected provenance and one import receipt
atomically. A database failure rolls back the import rather than leaving a
partial household. Compare the resulting hashes/counts with the dry run. Do not
run unrelated writers during actual import and initial reconciliation.

Reconcile against the same source and original reviewed options:

```sh
go run . homebase:legacy-verify \
  --source "$SOURCE_SNAPSHOT" \
  --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" \
  --namespace "$SOURCE_NAMESPACE" \
  --household "$HOUSEHOLD_NAME" \
  >"$REPORT_DIR/verify.json" 2>"$REPORT_DIR/verify.err"
```

A pristine import requires `Matches: true` and zero table differences. Verify
checks normalized first-release records plus exact private bytes/payloads and
completion key/cycle mappings. Target bookkeeping and generated IDs do not
create false source-data differences; the actual target inventory hash still
tracks actual stored rows. A mismatch prints aggregate differences/hashes and
returns failure. Verify never repairs records. Review mismatches privately
before any next operational step.

## Replay, drift and preservation policy

Repeating the same successful snapshot, namespace and original options reports
`AlreadyImported: true` and makes no import writes, even if people or household
records have since been edited. This is replay protection, not proof that the
current target still matches the source. Run Verify to detect drift; replay does
not erase new writes or restore removed credit/photos/settings.

A changed snapshot/schema/plan or changed receipt/options under that namespace
requires explicit reconciliation. A different namespace cannot merge into an
already populated target. There is no automatic merge or force-overwrite mode.
Retain both source and target backups and define a reviewed reconciliation plan;
do not delete receipts, clear the target or restore stale data to silence drift.

The first-release import preserves:

- Stable source keys and numeric provenance, recurrence anchors/masks/bounds and
  household-local wall times. Old schemas without keys receive deterministic
  namespaced keys while retaining their original absence in provenance.
- People archival/eligibility, exact NULL-versus-empty photo presence and photo
  bytes/hashes, stores/archived assignments and free-text shopping quantities.
- Creator, assignee, actual completer/picker and historical snapshots separately.
  Unknown original times/attribution remain unknown. Completion state does not
  invent missing credit; retained orphan credit is not joined by reused numeric
  ID; credited local dates are not recomputed from UTC timestamps.
- Every raw settings row with its original TEXT/BLOB distinction, and private
  legacy calendar preferences. These are protected provenance, not active
  provider configuration, account/device grants or new browser preferences.

Notes, cookbook/recipe data, private media credentials/devices, provider caches
and other deferred modules remain in the complete protected source snapshot;
their inventory/BLOB evidence is retained for later work. Keep that original
backup even after a successful first-release import. Cached provider responses
are never imported as fresh observations. Resolve weather against a validated
GeoNames identity and review typed sports league/team identities before enabling
following. A legacy ZIP/city label or bundled team slug alone is insufficient.
No real provider configuration or credential is activated by import.

## Deliberate account-to-person links

After import and initial reconciliation, an operator may link a preprovisioned
account to an active imported person through local maintenance. Read the exact
account/person IDs from the private operator inventory; never match by display
name or infer identity from an avatar. The explicit expected mapping protects
against overwriting a concurrent link:

```sh
"$HOMEBASE_BINARY" homebase:user-link \
  --account="$ACCOUNT_ID" --person="$PERSON_ID" \
  --expected-person="$CURRENT_PERSON_ID"
```

Use `CURRENT_PERSON_ID=0` only for a currently unlinked account. `PERSON_ID=0`
explicitly unlinks. Missing, malformed, stale, archived or already-linked target
choices fail with fixed diagnostics. The operation preserves the account's role,
password and identity; no HTTP/avatar capability performs it. Record the reviewed
mapping in the private pilot evidence. Household profiles and account authority
remain separate.

## Evidence and remaining operational steps

Synthetic acceptance covers current, people-era and base-era schemas, unchanged
sources, private BLOB/settings preservation, unknown/uncredited history, reused
IDs, target-name collisions, no-op replay, changed-intent refusal, redacted late
failure rollback and noncolliding next native IDs. File-backed SQLite integration
checks exercise independent application connections, HTTP and recovery in private
temporary directories. CLI inspect/dry-run/apply/verify and reconciliation drift
have separate acceptance. See the active plan for current results and
[recovery](recovery.md) for consistent SQLite backup/restore checks.

An actual isolated Compose attempt could not access the local Docker socket,
including under the available sandbox escalation. Configuration validation and
[faked Docker pilot tests](pilot.md) do not establish image-build, container
start, worker heartbeat or container cleanup evidence. An authorized host must
run that concrete pilot before claiming container acceptance.

The actual household source and timezone, target identity/account policy,
home-server access and LAN/private-VPN endpoint, physical display checks and
final write-freeze/cutover window are still missing. Continue with the concrete
[disposable pilot](pilot.md), [protected recovery rehearsal](recovery.md),
[M5 acceptance](plans/005-migration-pilot.md) and
[M6 cutover plan](plans/006-cutover.md). Once Homebase receives new writes,
returning to the old application/database requires preservation and
reconciliation of those writes; a binary rollback is not a data rollback.
