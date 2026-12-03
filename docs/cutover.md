# Household cutover runbook — preparation

This is the concrete operating sequence for a later reviewed household switch.
It has not been executed against a real source or home server. Synthetic tests,
a source-code review, a recovery manifest or this document do not complete M5
or M6. Current acceptance remains in [M5](plans/005-migration-pilot.md) and
[M6](plans/006-cutover.md).

Actual source access, target/account mapping, the server endpoint, physical
device evidence and the final write-freeze window must be recorded before
executing their corresponding operational steps.

## Identify the actual operation

Keep a private operator record of the source service/process identities, every
writer, explicit IANA source timezone, source namespace, final target SQLite file,
release/image identity, administrator/account policy, LAN/private-VPN URL,
devices, original homepages, freeze window and recovery owner. These values are
unknown here. Do not substitute the development database, a synthetic pilot or
a guessed service name. A source namespace identifies the same old household
across snapshots; it is not a way to bypass a changed-snapshot conflict.

Choose a fresh final SQLite target distinct from all synthetic and actual pilot
data. Preserve any previous Homebase PostgreSQL database/volume; no automatic
conversion, test-account transfer or deletion is part of this runbook. The legacy
Home HQ importer accepts its supported SQLite schemas, not Homebase PostgreSQL.
The importer requires empty household/person/device/Calendar/Chores/Shopping/
provider/import tables. Preprovisioned accounts may remain only when unlinked
to people. Do not complete first-run household/profile setup before import, or
delete existing records merely to pass the empty-target check. A nonempty target
needs an explicit migration/reconciliation decision; automatic merge is absent.

Use the matching built release with a protected, explicitly reviewed target
environment and working directory. Keep the complete environment and `APP_KEY`
backed up as described in [recovery.md](recovery.md). The database location,
provider tokens and application keys belong in that protected process configuration,
not command arguments, shell tracing or public logs. Do not let an unrelated
checkout's default `.env` choose the target.

Prepare a private `0700` cutover bundle with `umask 077`. Keep reports `0600` and
retain a separately trusted manifest copy. Use these logical artifact names;
their actual private parent path is operator supplied and must stay out of
public evidence:

| Private artifact | Evidence it preserves |
| --- | --- |
| `source/snapshot.sqlite` and `source/receipt.json` | Complete standalone final snapshot and acquisition/hash receipt |
| `inspect.json` | Snapshot/schema hashes, source shape and complete inventory |
| `dry-run.json` | Validated plan hash, counts, fixed warnings and target preflight |
| `pre-apply.sqlite` and its manifest | Consistent Homebase SQLite state and matching release/environment before apply |
| `apply.json` | Successful import identity/count receipt, or retained failure evidence |
| `verify.json` | Immediate normalized source/target reconciliation |
| `post-import.sqlite` and its manifest | Verified imported baseline before household writes |
| Private pilot/switch record | Account/device checks, endpoint, physical results and homepage changes |
| Later observation snapshots/reports | Evidence of new writes and any recovery decision |

No household name, source path, raw plan/provenance, account secret, image
credential or report content belongs in the public repository. Counts and
hashes are still private inventory. The importer retains settings/provenance
that can contain credentials; do not print those tables or activate their values.

## Freeze writers and obtain the final snapshot

1. Use the operator-reviewed deployment mechanism to stop or block every legacy
   writer: web mutations, workers/schedulers, CLI helpers and other automation.
   Record the exact service identities/commands privately. Do not invent a
   legacy read-only flag. A read-only-looking page is insufficient if another
   process or POST endpoint can still write. Keep Homebase household writes
   closed too until immediate post-import reconciliation is complete.
2. Verify that the old write freeze is effective and record the freeze time.
   Preserve a protected backup before any final operation. Keep the old database
   intact; do not move it into the new application or change its permissions
   simply to manufacture a frozen source.
3. Obtain an independent SQLite-consistent snapshot using a reviewed read-only
   SQLite backup operation, or a stopped, fully checkpointed consistent copy.
   A plain database-file copy while WAL contains committed state is insufficient.
   Do not delete WAL/journal files or call a checkpoint on the original to make
   inspection pass. A hard link to a live database is not a standalone snapshot.
   The [snapshot acquisition helper](../scripts/legacy-snapshot.py) accepts the
   operator-frozen original, pins/checks its database and sidecars, works on
   private copies and publishes a standalone snapshot plus receipt. After the
   actual freeze has been independently established, its command template is:

   ```sh
   PYTHONDONTWRITEBYTECODE=1 python3 scripts/legacy-snapshot.py \
     --source "$FROZEN_SOURCE_DATABASE" --source-frozen \
     --output-dir "$CUTOVER_BUNDLE/source"
   ```

   That output directory must be new. Check exit status and preserve both
   `source/snapshot.sqlite` and `source/receipt.json`; set `SOURCE_SNAPSHOT` to
   that finalized snapshot path. The `--source-frozen` flag is an operator
   assertion, not proof supplied by the helper. A failed acquisition requires
   review, not manual source-journal deletion or legacy startup.
4. Never call legacy `dashboard.Open`, start the old application against the
   protected snapshot, or use its legacy backup command. Legacy startup can
   migrate tables, alter settings/permissions and remove pending authorization
   data. Follow the guards in
   [the snapshot contract](../legacysnapshot/README.md).
5. Preserve the complete original snapshot, including deferred notes, recipes,
   caches, media/Spotify credentials, settings and all BLOBs. First-release import
   does not mean deferred modules migrated. Any later legacy viewing needs a
   separately verified read-only path/copy; do not restart a mutating
   legacy startup on the protected original.

## Inspect, dry-run and protect the target baseline

The commands below are templates for the operator's protected environment.
`HOMEBASE_BINARY`, `SOURCE_SNAPSHOT`, `SOURCE_TIMEZONE`, `SOURCE_NAMESPACE`,
`REVIEWED_HOUSEHOLD` and `CUTOVER_BUNDLE` must refer to that reviewed operation.
No such values are supplied or executed by this document.

First migrate the fresh target schema using the matching release
(`migrate --force`) while its household writers remain closed. Provision any
reviewed unlinked account separately with the interactive password command;
profiles are not authentication. Confirm that this is the intended target
before any CLI that can write.

```sh
"$HOMEBASE_BINARY" homebase:legacy-inspect \
  --source "$SOURCE_SNAPSHOT" --timezone "$SOURCE_TIMEZONE" \
  > "$CUTOVER_BUNDLE/inspect.json"
```

Check the command's exit status. Review its supported schema variant, complete
deferred inventory and BLOB evidence. Set `SNAPSHOT_SHA256` to the canonical
lowercase `SnapshotSHA256` from that private result, matching the acquisition
receipt's final snapshot hash. A filename, modification
time or older pilot hash is not a substitute. Inspection does not prove the
caller obtained a consistent snapshot; that prerequisite was established above.

```sh
"$HOMEBASE_BINARY" homebase:legacy-import \
  --source "$SOURCE_SNAPSHOT" --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" --namespace "$SOURCE_NAMESPACE" \
  --household "$REVIEWED_HOUSEHOLD" \
  > "$CUTOVER_BUNDLE/dry-run.json"
```

Import defaults to **dry-run**. Check exit status and review source/schema/plan
hashes, exact planned counts, relationships and fixed policy warnings. Validate
recurrence anchors/masks/bounds, archived/eligible people, exact photo hashes,
archived-store assignments, quantities, original unknown metadata, retained
credit and credited local dates independently of UTC timestamps. Reused numeric
IDs must not relink orphan history. Uncredited historical done state must not
gain invented credit or attribution.

Unsupported schema, malformed data, unexpected keys, changed snapshot identity,
nonempty target or receipt conflict is a failed preflight. Keep source and target
unchanged and resolve the actual issue; do not repair private input by guessing,
change namespace to force a merge or repeatedly retry against an evolving target.

Before apply, make a fresh protected, consistent SQLite snapshot of the reviewed
target, including its schema/accounts and any allowed baseline. Use SQLite backup
semantics or a verified stopped consistent copy; do not copy an active main file
while ignoring its WAL/shared-memory companions. Record the exact
binary/schema/image and complete environment backup with a private manifest.
Follow [the backup/restore procedure](recovery.md); never overwrite an older
protected backup. Verify recovery in a fresh isolated SQLite database before the actual
switch. The final source hash and pre-apply snapshot must describe this final freeze,
not just an earlier synthetic or pilot run.

## Apply once and reconcile before admitting writes

Keep the source snapshot immutable and all household writers closed. Apply with
the exact reviewed options/hash from dry-run:

```sh
"$HOMEBASE_BINARY" homebase:legacy-import --apply \
  --source "$SOURCE_SNAPSHOT" --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" --namespace "$SOURCE_NAMESPACE" \
  --household "$REVIEWED_HOUSEHOLD" \
  > "$CUTOVER_BUNDLE/apply.json"
```

Check exit status before declaring success. Household records, private provenance
and receipt are transactional. Preserve a failure report and the still-closed
candidate for review; do not expose a partially understood result to devices.
The importer does not grant account/device permissions, fetch providers, activate
source credentials or merge into an existing household.

Repeating the exact successfully imported snapshot/plan returns
`AlreadyImported=true` without reapplying records. That receipt alone does not
prove current target data still matches: a user could have edited it afterward.
A changed snapshot/plan for the namespace requires explicit reconciliation.
Always run the separate reconciliation command:

```sh
if ! "$HOMEBASE_BINARY" homebase:legacy-verify \
  --source "$SOURCE_SNAPSHOT" --timezone "$SOURCE_TIMEZONE" \
  --sha256 "$SNAPSHOT_SHA256" --namespace "$SOURCE_NAMESPACE" \
  --household "$REVIEWED_HOUSEHOLD" \
  > "$CUTOVER_BUNDLE/verify.json"; then
  echo 'Reconciliation failed; preserve both states and review.' >&2
  exit 1
fi
```

Require `Matches=true` and no unexplained differences. The CLI returns nonzero
on normalized drift and never repairs, overwrites or copies back target writes.
Keep the original import options for later comparisons. Verify covers its
first-release imported records/provenance, not every later account, device,
provider or operational setting; those require the checks below. After legitimate
new household writes, drift against the original source can be expected evidence
to review, never an instruction to restore the old state automatically.

Preserve the successful receipt/reconciliation and a fresh consistent post-import
SQLite snapshot plus matching private manifest. In a restored isolated copy,
verify imported next-ID allocation by creating new fictional records and checking
noncolliding IDs. Test
real HTTP password authentication, persistence and recovery against the same
release/environment. Do not add fictional acceptance data to the final household
target to make a test pass. Keep its immediate reconciled baseline intact until
the first intentional household write.

## Accounts, settings, actual pilot and device switch

1. Authenticate with the reviewed administrator/member accounts. Imported people
   remain profiles; no display name automatically identifies an account. Review
   any desired account/profile mapping separately. The importer performs no
   linking, account creation or device grants. Use local `homebase:user-link`
   with the exact reviewed account/person IDs and explicit `--expected-person`
   value; see [the mapping workflow](migration.md#deliberate-account-to-person-links).
   Explicit browser attribution can remain
   Household or a separately selected active person without elevating authority.
2. Check administrator/member boundaries and newly approved displays. Existing
   legacy browser cookies do not grant Homebase access. Grant read/attribution
   capabilities through the actual device approval flow; an avatar never grants
   writes or administration. Confirm browser layout/preferences independently
   from imported legacy per-person calendar-mode provenance.
3. Review weather location through validated GeoNames identity resolution.
   Legacy ZIP/name/coordinates/timezone do not supply a GeoNames ID. Review
   typed sports-following conversion; legacy bundled IDs and ESPN/Stats IDs are
   not interchangeable. Activate only intentionally reviewed current settings.
   Imported raw settings, tokens and caches remain protected provenance, not
   active credentials or fresh observations. Deferred integrations stay inactive.
4. Run the actual home-server pilot on the reviewed LAN/private-VPN URL, with
   matching environment/release and recovery evidence. Check household timezone
   and date/DST behavior, all Calendar views/overflow, recurrence, Chores due/
   completer/assignee/history/chart eligibility, Shopping/store scopes and
   preserved unknowns. Check Today freshness, expired/empty/unavailable states,
   failed saves, dirty forms, conflicts, jobs and provider failure isolation.
5. Verify phone, desktop and the actual 1024×600 frame. Test real touch targets,
   scrolling, readability, device approval, saved layouts, browser restart and
   reconnect behavior on the physical device. Automated viewport captures and
   the [disposable local pilot](pilot.md) do not establish physical compatibility.
6. Record the reconciled baseline, exact release, private manifests, endpoint,
   actual-device results and first-write admission time. Keep the old application
   frozen. Change only the reviewed device/browser homepages to the reviewed
   private URL, preserving their previous URLs privately. Verify each physical
   device opens the intended instance with its intended permissions. Do not
   publish the application or change unrelated device/network configuration.

Observe the agreed initial operating interval: real writes persist, identities
and credits are correct, midnight/freshness behavior is truthful, queues/workers
progress and failures are bounded. More browsers must not create provider polling
loops. Keep new backups and meaningful incident evidence. An actual switch is
complete only after the operational and physical checks pass, not when a CLI or
container starts successfully.

## Choose recovery based on whether new writes exist

| Point of failure | Preserve and decide |
| --- | --- |
| Before successful apply | Keep the source frozen until the candidate is understood. Preserve failures and target baseline. If abandoning the attempt, confirm Homebase has admitted no household writes before deliberately reopening the old writer. |
| After apply, before first household write | Preserve the imported baseline and evidence. A reviewed return to the old writer or restore into a fresh candidate may be possible because no new household writes need reconciliation. Never assume that condition from a timestamp alone. |
| After any new Homebase household write | Freeze both sides. Take a fresh protected backup of the new state before changing anything. Inventory and reconcile those writes by stable identity/cycle with their true actors/times. Do not restore stale data, rerun import as a repair, or copy writes back automatically. |

A binary/image rollback is not a database rollback. Schema compatibility and
the matching environment/key still matter. Follow [recovery.md](recovery.md)
for a fresh-target restore; never replay failed saves or overwrite current data
as an automatic recovery action. If new writes cannot yet be reconciled, keep
both protected states and the write freeze while resolving that concrete decision.

## Evidence and current limits

The exact implementation/acceptance references are
[legacy CLI commands](../commands/legacy.go),
[guarded snapshot contracts](../legacysnapshot/README.md),
[frozen-source acquisition](../scripts/legacy-snapshot.py),
[import/receipt policy](../legacyimport/README.md),
[SQLite restore acceptance](../tests/integration/recovery_test.go),
[recovery manifests](../scripts/recovery-manifest.py) and
[isolated pilot tooling](../scripts/pilot.py).

Synthetic source, transactional import, reconciliation and recovery evidence
must be recorded separately from actual household results in the active plans.
The local Docker pilot is currently blocked at host socket access before build
or resource mutation, as recorded in [pilot.md](pilot.md). No actual consistent
household source, target/account-link decision, home-server URL, physical-frame
check or final freeze/switch has been supplied or performed here. Those remain
the critical operational inputs for completing M5/M6.
