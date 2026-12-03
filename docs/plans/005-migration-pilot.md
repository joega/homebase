# Milestone 5 migration and pilot — preparation

Continue after verified M4 domain slices. User authorized the remaining roadmap;
complete synthetic importer/recovery/pilot tooling before requesting critical
private source/target/deployment decisions. No actual household database has been
inspected. M5 is not complete merely because its tooling or documentation exists.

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

- [ ] Explicit source namespace, immutable snapshot hash/schema fingerprint,
  validation before writes, private counts/relationship/BLOB/credit evidence.
- [ ] Supported current/older synthetic schemas; unsupported variants unchanged.
- [ ] Transactional first-release records/provenance/receipt; full rollback on
  malformed relationships/timestamps. Empty-target preconditions prevent merges.
- [ ] Same successful snapshot is a no-op; a changed snapshot requires explicit
  reconciliation and cannot overwrite target edits silently.
- [ ] Reused IDs/orphan history/unknown attribution/uncredited done regressions.
- [ ] Recurrence, archived assignments, photo hashes, preferences/settings policy.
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
