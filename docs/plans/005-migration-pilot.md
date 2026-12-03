# Milestone 5 migration and pilot

Continue after verified M4 domain slices. User authorized the remaining roadmap;
complete synthetic importer/recovery/pilot tooling before requesting critical
private source/target/deployment decisions. No actual household database has been
inspected. M5 is not complete merely because its tooling or documentation exists.

## Database scope update — 2026-12-03

The user chose SQLite only to reduce dependencies on a low-traffic home server.
Earlier PostgreSQL results in this plan are historical. Current work removes the
PostgreSQL service/driver and converts independent-pool, HTTP, background job,
import and recovery verification to fresh temporary SQLite files. No actual
PostgreSQL data or old-app household data is being migrated or deleted. Web,
worker, scheduler and migrations must share one persistent local directory, and
backup/restore must include WAL commits through the SQLite backup API.

- [x] Full memory feature suite, file-backed concurrency/integration and real
  process scheduler/competing-worker/cache/restart checks.
- [x] Consistent SQLite backup/fresh-file restore, authentication/read/write,
  full inventory and next-ID evidence.
- [x] SQLite-only Compose/pilot configuration, guarded tooling and operator docs.
- [ ] Rebuilt containers on Docker-capable host; actual household/physical pilot
  remains deferred and is not proved by configuration checks.

## Source contracts found by read-only code audit

- Never call legacy `dashboard.Open` or its CLI `-backup`: application startup
  migrates schemas, creates settings/stores, changes permissions and deletes
  pending Spotify auth rows before backing up. Use an independent explicitly
  read-only SQLite backup path or a stopped consistent snapshot, including WAL
  consistency. Verify whole-file SHA-256 and SQLite integrity without startup.
- Source timezone comes from deployment `-timezone`/DASHBOARD_TIMEZONE, not a
  reliable household DB setting. Require an explicit IANA source timezone.
- Detect supported table/column/PK variants plus people_v1/recurrence_v1/
  shopping_stores_v1 markers. Reject unsupported/partial variants before writes.
  Never mutate the source to manufacture support.
- Split entries by kind and retain exact stable entry keys plus source numeric
  ID mappings. Numeric IDs can be reused; orphan credit/activity rows are valid.
  Never link retained history to a current row by reused numeric ID. Unsupported
  original key formats need exact provenance mapping or an explicit block.
- Completion state comes from completions for recurring tasks; retained credit
  comes only from chore_history. Done without credit remains done without
  invented stars/actor/time. The entry's last completer cannot fill every cycle.
  Preserve credited local day independently of UTC completion time.
- Preserve credited/assigned/created/acting identities and snapshots separately.
  Missing time/actor/assignment remains unknown. Calendar original creation time
  is distinct from target bookkeeping. Imported activity has no target version.
- Preserve people archival/eligibility and exact photo bytes/hashes; stores and
  assignments to archived stores; recurrence anchors/masks/bounds/wall times.
  Never merge people by display name or convert profiles into accounts/devices.
- Legacy per-person calendar modes remain provenance; new default mode is per
  browser. Legacy sports bundled slugs require typed conversion: Red Sox Stats
  team111 becomes ESPN `mlb:2`, Bruins `nhl:6`, Celtics `nba:2`, Patriots `nfl:17`,
  Revolution `usa.1:189`. Never confuse Stats and ESPN IDs.
- Legacy weather ZIP/name/coordinates/zone lacks a GeoNames ID. Never invent it
  or silently select a similarly named city. Preserve raw settings and require
  validated identity resolution/review. Do not import caches as fresh data.

## Deferred/private backup completeness

Keep the complete protected original snapshot, including notes, recipes,
recipe_cache, recipe_drafts, recipe_shopping_batches, weather_cache, sports_cache,
sports_logos, spotify_private, spotify_profile_epochs, media_devices,
media_credentials, every settings row and all person/recipe BLOBs. These may
contain real tokens, pairing secrets, PINs and device addresses: do not print,
publish or activate them. Preserve excluded modules privately for later work.
Browser-local state/cookies are outside SQLite and grant no Homebase authority.

## Import/recovery acceptance

- [x] Explicit source namespace, immutable snapshot hash/schema fingerprint,
  validation before writes, private counts/relationship/BLOB/credit evidence.
- [x] Supported current/older synthetic schemas; unsupported variants unchanged.
- [x] Transactional first-release records/provenance/receipt; full rollback on
  malformed relationships/timestamps. Empty-target preconditions prevent merges.
- [x] Same successful snapshot is a no-op; a changed snapshot requires explicit
  reconciliation and cannot overwrite target edits silently.
- [x] Reused IDs/orphan history/unknown attribution/uncredited done regressions.
- [x] Recurrence, archived assignments, photo hashes, preferences/settings policy.
- [x] PostgreSQL dump/restore into a fresh scratch DB, authentication/read/write
  verification and next-ID sequence evidence; no production provider activity.
- [x] Recovery manifest with app/schema/image identity, protected environment/key
  backup and dump hashes; secrets excluded from logs/arguments/public artifacts.
- [ ] Isolated Compose pilot with unique project/ports/volume and cleanup guards.
- [ ] Actual read-only source, reviewed target identity policy, actual LAN/VPN
  endpoint and physical-frame checks. These require later user access/evidence.

## Critical later inputs

After software checks are concrete: consistent private source snapshot and its
timezone; target nonempty/account-link decisions; actual home-server endpoint/
access; physical display verification; and final write-freeze/cutover window.
Continue independent useful work until those inputs are necessary.

## Verified preparation progress

- M4 is committed/pushed after full acceptance. M5 remains in progress; no actual
  household source, account-link policy, server or physical display was accessed.
- `legacysnapshot.Inspect` validates three exact supported schema variants with
  read-only immutable/query-only SQLite access, whole-file/schema hashes,
  integrity checks, known deferred-table inventory and aggregate BLOB evidence.
  It rejects unsafe sidecars/symlinks/unknown schema and verifies source identity
  and content again before returning. It does not copy a live database.
- Guarded `Read` requires the expected snapshot SHA-256, uses the same session
  and final verification, and returns private typed records with raw identities,
  timestamps/unknowns, exact TEXT/BLOB settings and NULL/empty photos intact.
  Explicit row and 256MiB read budgets reject oversized inputs before allocation.
- Lead package tests and vet pass. Synthetic acceptance includes all variants,
  deferred inventory/BLOBs, true WAL without checkpoint/mutation, corruption,
  malformed/partial/future schema, changed/replaced files, cancellation, bounded
  reads and error redaction. The consistent standalone snapshot remains a caller
  precondition; transient concurrent mutations cannot be ruled out by inspection.

- Recovery schema adds private import receipts, source mappings/settings/preferences
  and exact person photo storage, with a singleton import lock. No public HTTP
  surface exposes these private records. Existing records are untouched.
- Lead verified real PostgreSQL custom-format dump/restore using two fresh random
  databases and protected temporary files. Exact complete public-table inventory,
  BLOBs/unknowns/local dates/keys, HTTP password sign-in and new writes/sequence
  high-water marks pass. Corrupt archives and SQL failures over an existing schema
  fail without partial target changes. No actual household backup was used.
- Seven manifest selftests pass: explicit protected dump/environment artifacts,
  binary/schema/image identity, input/output separation, restrictive permissions,
  redacted failures and guarded atomic output. The manifest records artifacts;
  it never declares actual recovery proven without a restore rehearsal.

- Transactional import/reconciliation CLI is verified: `homebase:legacy-inspect`,
  `homebase:legacy-import` (dry-run by default, explicit `--apply`) and
  `homebase:legacy-verify`. Namespace/snapshot/schema/normalized-plan identity
  protects replay; same identity is a no-op preserving newer target writes.
  Changed source/options or corrupted receipt metadata requires reconciliation.
  Empty household targets may retain unlinked accounts; profiles never become
  accounts or get linked by name.
- Nine feature groups pass SQLite/PostgreSQL; four independent-pool PostgreSQL
  groups cover concurrent same/different namespace imports, late-trigger full
  row rollback with redacted errors and native sequence continuity after all
  explicit source IDs. Pristine/current/older Verify, byte/credit/data/provenance
  drift and console redaction pass. Normalized equivalence ignores generated
  bookkeeping while the actual target hash records full saved identities.
- Review fixes handle JSON-tagged bookkeeping/archive fields, exact receipt
  identity, SQLite's nil representation of existing zero-byte NOT NULL BLOBs,
  structural clocks on DST-gap anchors and exhausted maximum sequence IDs.
  Unknown schema object names are excluded from diagnostics. Exact source
  timestamp strings remain private even when DB columns use microseconds.
- Full formatting/vet/SQLite/PostgreSQL/integration/build/Compose checks pass.
  Actual container smoke is blocked before build: the app process cannot access
  the local Docker socket even with available escalation. Standalone pilot
  configuration validates; sixteen fake-Docker guard tests pass. No build/up
  or resource mutation ran, and no rebuilt-container acceptance is claimed.
  Run the concrete isolated smoke from a Docker-capable host terminal.

- Frozen-source acquisition is implemented without opening original files with
  SQLite. Ten synthetic checks pass, including committed rows present only in
  WAL, copied hot-journal recovery, all original file hashes/identities unchanged,
  exact BLOB/deferred data, unsafe/hardlinked/conflicting sidecars, replacement,
  size limits and receipt-publication cleanup. Only owned private copies recover;
  the original freeze remains an externally verified operator requirement.
- Concrete operator guides now cover acquisition/import/reconciliation, recovery,
  isolated pilot and M6 cutover. Actual source/timezone and home-server endpoint
  have been requested as critical inputs. Source/account decisions, Docker-capable
  host execution and physical-frame evidence remain necessary; software checks
  do not substitute for them.

- Local `homebase:user-link` makes later account/profile mapping explicit: exact
  account/person IDs plus required expected-current mapping, active household
  identity, unique ownership and row CAS. It preserves role, credentials and
  all nonmapping account fields. No HTTP/avatar capability calls it. Six feature
  groups pass SQLite/PostgreSQL; three independent-pool PostgreSQL races cover
  shared-person ownership, competing expected intent and archival serialization.
  Mutable command options are fresh per application in bootstrap.
- `make check` now includes `make test-ops`: all33 synthetic Python acquisition/
  manifest/pilot checks pass. An additional integration check runs actual Python
  acquisition on the strict source fixture and feeds its standalone/hash receipt
  into the pinned Go inspector/import plan, preserving the original source and
  deferred inventory.

## Manual evaluation and local account recovery — 2026-12-03

The user deferred actual data migration/cutover and is testing the current server
manually. Actual-source/server/cutover requests remain deferred until resumed.
A forgotten existing account password needs local recovery, without creating a
replacement account or changing household records.

`homebase:user-password` now prompts for email and hidden exact new password plus
confirmation, validates the existing account policy, replaces only its hash and
remember token, and invalidates old account sessions on their next request.
The pinned framework's Secret prompt trims spaces, so account creation/recovery
use a small raw hidden terminal reader. A real PTY/GoCLI/PostgreSQL regression
proves whitespace preservation and no echoed password; simulated inputs also
check confirmation and output redaction.

A focused auth-user provider adds hash CAS so an in-flight login bcrypt upgrade
cannot overwrite a concurrent recovery. Feature checks cover actual login/reset
interleaving, unchanged role/profile/identity, validation/unknown account, exact
Unicode/byte boundaries, cancellation and transactional failure redaction. Real
HTTP sessions across independent PostgreSQL apps test old-session revocation,
old-password denial, new login and a concurrent explicit profile link. Actual
account email/new password will be entered privately by the user in the host
terminal; no household database or real password was inspected or reset here.

Recovery verification passes full `make check` (including33 operator tests),
PostgreSQL feature/integration suites and binary build. The terminal test runs
the built command on a real PTY with a disposable PostgreSQL account; it asserts
no secret echo and exact leading/trailing spaces. The Docker image must be
rebuilt/recreated before running the recovery command against the user's own
account. No schema change, data import or actual password reset was performed.

## SQLite verification — 2026-12-03

Full `make check` passes (feature suite 5.279s, 42 synthetic Python operator
checks 3.633s). Full `make test-integration` passes in 4.602s using private local
SQLite files, with no external database URL/server. All prior independent-pool
CAS/replay, import, permission, forward-migration and real HTTP/session checks
remain active. A separate-process regression runs the built scheduler and two
competing workers against the same queue/cache and verifies restart persistence.
Subprocesses run outside the checkout to avoid loading its private environment.
The application/test dependency list contains no PostgreSQL driver or pgx package;
`go mod tidy` removes direct PostgreSQL requirements. Framework upstream checksum
entries may remain in go.sum without being linked into Homebase.

SQLite recovery passes online backup while the application remains open, exact
all-table inventory, fresh-file restore, HTTP authentication/read/write, retained
unknown attribution/BLOBs/local dates and noncolliding IDs. Eight Python recovery
checks also prove WAL-only committed rows survive and refuse corrupt/hash-mismatched
backups, existing outputs, even empty/dangling destination companions, unsafe
source aliases/permissions, changed source identity and publication failures.
The restore test now explicitly protects its fresh destination directory; its
initial permission refusal was a test setup failure, not weakened safety.

`CGO_ENABLED=0 make build`, normal Compose configuration, isolated pilot
configuration and 17 fake-Docker pilot guard checks pass. Docker container build,
startup and actual-device behavior are not claimed. Native storage defaults to
`storage/homebase.sqlite`; all container services share `homebase-data:/app/storage`.
The local database setting was switched with a private ignored copy of its prior
configuration. Actual database rows/old PostgreSQL volume were neither read for
fixtures nor converted/deleted; a new SQLite target needs its own administrator.

Testing exposed an existing hidden-input ordering race: the terminal prompt could
appear before echo was disabled. Linux maintenance now disables echo before each
prompt; actual PTY checks cover immediate input, exact whitespace, no echo and
Ctrl+C restoration. Other operating systems refuse unsupported interactive secret
entry with a fixed message. No actual account credential was changed by this work.
