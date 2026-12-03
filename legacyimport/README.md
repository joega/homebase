# Private legacy import plans

`Build(data, report, options) (Plan, error)` is a pure validation/planning step.
It opens no files or databases, performs no writes, and creates no authenticated
accounts, device grants, jobs, provider settings or feeds. Its input is the
finalized typed data and evidence from `legacysnapshot.Read`. Plans and raw
provenance contain private household data and credentials: never print, log or
publish them. Only the separate fixed-message/count/hash summary is suitable for
the private operator workflow.

Options require a source namespace matching `[a-z0-9][a-z0-9._-]{0,79}`, matching
canonical snapshot SHA-256, the report's explicit valid IANA source timezone,
and a control-safe UTF-8 household name of 1–80 characters after trimming. Only
the inspector's three supported variants are accepted. First-release slice
counts must match the report; malformed identities, booleans, text, dates,
recurrence, timestamps, duplicate keys and relationships fail before any target
transaction. Errors identify only stable table/column names, never row values.
An error returns zero `Plan`.

## Identity, relationships and metadata

- Source numeric IDs are retained for people, stores, events, chores, shopping
  items, credit and activity. Completion IDs are allocated by apply. Source entry
  IDs are independent across the three target entry tables.
- Current/people source entry, credit and activity keys must be exactly 32
  lowercase hexadecimal characters. Unsupported keys require reconciliation;
  they are never silently rewritten. Duplicate current entry keys fail globally.
- Base snapshots have no stable keys. Generated entry keys are the first 16 bytes
  of SHA-256 over JSON `{Namespace, Entity:"entries", SourceID}`. Their provenance
  `SourceKey` stays blank, explicitly distinguishing generated from original
  identity. A base textual owner other than Household/Anyone/blank blocks import;
  the planner never creates or merges a person by display name.
- Positive person/store references must exist, including archived people/stores.
  Negative references fail. NULL and explicit actor/reference zero become unknown
  nil target IDs; exact original zero/NULL and snapshot strings remain in private
  provenance. Creator, assignee and actual completer remain separate. No account
  ID or permission is inferred from a profile.
- Store target name keys use the application's lowercase policy. Collisions
  including archived stores fail. Store create keys are deterministic namespaced
  hashes; create fingerprints are reserved import hashes, not native form replay
  fingerprints.
- People/store archive flags and chore eligibility remain exact. The plan has no
  invented historical archive timestamp. Apply may record its actual import time
  as target bookkeeping. Known creation/completion timestamps parse RFC3339Nano,
  convert to UTC and retain their original source string in provenance. Blank
  timestamps remain nil; malformed nonblank timestamps fail. Target row creation
  bookkeeping stays zero in the plan.
- Person photo bytes remain exact in `PersonRecord.Photo`; `PhotoPresent`
  distinguishes NULL from an empty BLOB. Person metadata payloads contain a photo
  hash/presence flag, never the raw photo. Apply stores the protected exact bytes
  separately.

## Recurrence, completion and retained credit

Legacy recurrence normalization retains daily defaults, interval bounds,
Monday-anchored custom weeks, inclusive bounds, month/leap clamping, and old
anchorless every-day chores. A source chore with an explicit repeat but a false
daily state flag requires reconciliation, because the source's SQL completion
lookup used that flag. Old `daily=1,repeat=""` retains the original daily
fallback. Current stable keys and original anchors are preserved.

Event clocks are validated structurally in UTC for valid `HH:mm`, required
start-before-end and effective blank-end behavior. A household DST gap on an
anchor does not destroy a valid recurring series: Calendar skips the nonexistent
occurrence and can render the next valid day. Household-local wall-clock rules
remain in the recurrence package; the importer never shifts the saved clock.

Every source chore completion row creates a done state for its exact dated
cycle. Historical dated states survive later schedule changes, including a
change to one-time. A current one-time chore with `done=1` additionally creates
its `once` state. The global entry done/completer fields never fill a recurring
cycle. Credit never creates completion state.

Retained credit comes **only** from `chore_history`. It keeps exact stable key,
cycle, local credited day, actor/assignee snapshots and nullable completion time.
Historical cycles need not match the current recurrence schedule or current due
date. Orphan/deleted-entry credit remains valid, even when its old numeric entry
ID has been reused. A credit whose stable key identifies a current nonchore is a
malformed relationship and fails; numeric IDs never establish that relationship.
Activity follows the same stable-key/kind check while retaining independently
keyed orphan activity, unknown actor/time and `EntryVersion=0`.

Recurring state actor/time comes only from a retained credit matching its exact
`(entry_key,cycle)`. A done cycle without credit remains done with unknown
attribution/time and earns no invented star. One-time state actor/time comes
only from that entry's explicit completion metadata. Its day comes from exact
`once` credit when present, otherwise the household date of a known completion
timestamp, otherwise blank/unknown. Credit day is never recomputed from UTC
completion time.

## Provenance and deterministic receipts

`Records` map source entity/ID/key to target table/ID/key. Original source fields
are JSON metadata payloads, including original entry IDs for orphan/reused-ID
credit/activity. NULL versus explicit zero remains distinguishable there.
Completion mappings carry `Cycle` separately; target keys remain at most 32
characters. Actual source completion provenance uses `entryID/day` as its source
key. Derived one-time states use the explicit `entry_done` entity. Settings and
preferences map only to private provenance, with no active configuration target.

All source settings bytes and actual TEXT/BLOB storage flags are retained
privately, including credentials. Per-person legacy calendar preferences remain
raw provenance; they never change Homebase's browser preference. Fixed warnings
require weather GeoNames identity resolution and typed sports-following review
before activation, and explain authorization, cache/deferred-backup and unknown
credit policies. Deferred raw rows remain in the complete protected source
snapshot; their presence/count/hash evidence remains in `Plan.Source`.

Plan collections are normalized to stable order. `Digest` is SHA-256 of the
normalized JSON plan with `Digest` blank, through the shared digest helper.
It contains no import-time clock or local file path. Target counts cover all
planned first-release records, photos, completion states and private provenance.
Changing the snapshot, namespace, options, source metadata or plan contents
changes this receipt identity; the apply layer owns empty-target checks,
transactional writes, same-snapshot no-op and changed-snapshot reconciliation.

The synthetic planner tests cover all three variants, malformed preflight and
redacted errors, deterministic order/digest, photo NULL/empty BLOB, archival and
eligibility, exact raw settings/preferences, original metadata, historical cycle
changes, uncredited done state, unknown attribution, orphan/reused IDs, local
DST day versus UTC time, DST-gap anchors and target store case collisions.

Target timestamp columns use the configured database precision (microseconds by
default), while exact original timestamp strings remain in private source
provenance. Archive timestamps record when archived state entered Homebase; the
source's original boolean state is retained without inventing an original
archival time.

## Apply and reconciliation

`Prepare(ctx,path,options)` finalizes the guarded source read and pure Build
before target access. `CheckTarget` is a passive preflight; `Apply` repeats the
precondition under a singleton lock and writes all records, photos, raw settings/
preferences, mappings and receipt in one SQLite transaction. SQLite advances
autoincrement identities for explicit imported IDs. An identical receipt returns a no-op,
including after later household edits; a changed snapshot/options or damaged
receipt requires explicit reconciliation. Nonempty household targets never merge
automatically. Preprovisioned unlinked accounts remain unchanged.

`Verify` independently rebuilds the source plan, then compares normalized
first-release rows, raw bytes/provenance and exact completion mapping integrity
under one household revision. It returns only aggregate table differences and
hashes, makes no repairs and does not erase new writes. Target timestamp
bookkeeping/generated completion IDs are excluded from semantic equivalence;
the actual imported-table inventory hash includes saved identities and bookkeeping.
An absent photo row stays distinct from an existing zero-byte photo. Account,
device and provider checks remain separate operational acceptance.

See [the private CLI workflow](../docs/migration.md) for inspect, default dry-run,
apply, verify and the actual-source/pilot decisions still required.
