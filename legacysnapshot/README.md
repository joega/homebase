# Legacy snapshot inspection

`Inspect(ctx, path, sourceTimezone) (Report, error)` inventories a **standalone,
consistent copy** of the Home HQ SQLite database. It uses the existing modernc
SQLite driver with `mode=ro`, `immutable=1` and connection-level `query_only=1`.
It never calls `dashboard.Open`, the legacy backup command, a migration, a
checkpoint, or a target database. No source permission changes or directories
are created. This package does not copy a live database.

Supply an explicit IANA source timezone, such as `America/New_York` or `UTC`.
`Local`, a missing zone and an invalid zone fail. Home HQ's timezone is deployment
configuration; inspecting its settings cannot reliably recover it.

The path must exist and have no symlink components. Nonempty, symlink or
nonregular `-wal` / `-journal` sidecars fail **before** immutable mode is opened.
Empty regular sidecars are allowed and preserved. A read-only file descriptor
pins file-hash evidence. File identity, size, mode, modification time, sidecars
and the complete SHA-256 are checked again before returning, including when a
schema is rejected. `PRAGMA integrity_check` checks the complete database.
Driver diagnostics, paths, schema SQL and row values are never returned in an
error. Cancellation remains `context.Canceled` / `context.DeadlineExceeded`.

These checks detect changed/replaced snapshots; they cannot prove that another
process never produced and removed transient WAL while inspection ran. Obtain a
consistent snapshot through an independent read-only SQLite backup operation,
or stop the source and copy its fully checkpointed database. A hard link to a
live database does not satisfy the snapshot precondition. Keep the original
protected backup; inspection is not a replacement for it.

## Pinned source variants

The descriptors are adapted from the sibling Home HQ source, with its MIT notice
retained in `LICENSE`. Unknown/partial variants fail; inspection never upgrades
them. Column order may differ because legacy profile migrations used Go maps.
Names, declared types, nullability, primary-key positions, required unique keys
and foreign-key relationships must match the known layout exactly. Extra or
generated columns, unknown tables/indexes, views, triggers, virtual tables and
`WITHOUT ROWID` variants fail. Source row values and all relationship validity
still require importer validation; SQLite's historical orphan credit/activity
rows are deliberately retained.

| Variant | Required household shape | Migration markers |
| --- | --- | --- |
| `base-v0` | `entries`, `completions`, `settings`; original entry columns below | All three absent |
| `people-v1` | Base plus `entries.person_id,entry_key`, original `people` and `chore_history` | `people_v1=1`; other two absent |
| `current-v1` | People plus eligibility, profile/attribution columns, preferences/activity, recurrence and stores below | `people_v1=1`, `recurrence_v1=1`, `shopping_stores_v1=1` |

The original columns are:

- `entries`: `id,kind,title,owner,routine,quantity,date,start,end,daily,done`.
- `completions`: composite PK `(entry_id,day)`; entry FK deletes cascade.
- `settings`: `key,value`, with `key` as the primary key. Other setting rows are
  counted and preserved without decoding, printing or activating them.
- `people`: `id,name,active,photo`; name is unique. Current adds `chore_eligible`.
- `chore_history`: `id,entry_key,entry_id,cycle,day,completed_at,person_id,
  person_name,title`; `(entry_key,cycle)` is unique. Current adds
  `assigned_person_id,assigned_person_name`.

Current entries also require `created_by,created_by_name,created_at,completed_by,
completed_by_name,completed_at,repeat,repeat_every,repeat_days,repeat_until,
location,shop_id`. Current `person_preferences` has `person_id,calendar_mode`;
`entry_activity` has `id,entry_key,entry_id,kind,action,actor_id,actor_name,title,
occurred_at,cycle`; `shopping_stores` has `id,name,active` with a unique name.

`base-v0` has no original stable keys: a later importer must preserve that fact
and create deterministic provenance mappings. It must never claim generated
target keys were present in the source. `people-v1` has no explicit recurrence or
profiles; interpreting daily flags and unknown attribution belongs to its
explicit import branch. These names identify supported shapes, not a claim that
every historical Home HQ revision is supported.

## Complete private inventory

Every report has a `Tables` entry with an explicit `Present` flag for all known
household and deferred tables. Absent differs from present with zero rows.
Deferred tables have exact known column/PK layouts when present. Module groups
created together must be complete: sports cache/logos, Spotify private/epochs,
media devices/credentials, and recipes/cache/drafts/shopping-batches. Notes need
people. Weather cache is independently optional.

The complete deferred inventory includes `notes`, `recipes`, `recipe_cache`,
`recipe_drafts`, `recipe_shopping_batches`, `weather_cache`, `sports_cache`,
`sports_logos`, `spotify_private`, `spotify_profile_epochs`, `media_devices` and
`media_credentials`. Their settings, tokens, pending authorization, credentials,
addresses, private bodies and photos stay in the original protected backup.
Presence/count evidence does **not** mean those modules have been migrated.
Internal `sqlite_sequence` is validated and included in the schema fingerprint;
it is not reported as household data.

`RetainedCredits` counts all `chore_history` rows, including orphan history. It
does not infer credit from completed entries, completions or activity. No source
numeric ID is used to relink retained history during inspection.

`SnapshotSHA256` covers the entire file. `SchemaSHA256` hashes sorted
`sqlite_master` objects and ordered extended column metadata, including original
DDL and defaults. It is an evidence fingerprint; it is not an allowlist hash.

Per-table BLOB totals include every actual SQLite `typeof(value)='blob'` value,
even in a declared TEXT settings column. NULL and empty BLOB remain distinct.
Each column hashes rows in ascending SQLite rowid order, framing each with an
8-byte big-endian rowid and an 8-byte big-endian byte length, then exact bytes.
Values are read in at most 64 KiB pieces. Column evidence is sorted by column
name. Table BLOB SHA-256 hashes its JSON column-evidence list plus newline. No
individual row key, name, title, token or raw BLOB appears in the report. Protect
reports as private inventory metadata even though they contain only counts and
hashes.

## Guarded typed read

`Read(ctx, path, sourceTimezone, expectedSHA) (Data, Report, error)` requires the
canonical lowercase 64-hex SHA-256 from an earlier reviewed inspection. A missing,
malformed or changed expected hash returns `ErrExpectedHash` before row loading.
Read reuses the same private database session and complete guards as inspection.
The database and file handles close, and final identity/hash checks finish,
**before** it returns. Any failure returns zero `Data` and zero `Report`.

`Data` is private migration input. Never print, log, or marshal it into public
output. It has no `String` method and contains no raw database handle. Its slices
are `Entries`, `People`, `Completions`, `Credits`, `Activities`, `Stores`,
`Preferences` and `Settings`. Deferred raw rows remain in the original backup;
their presence, counts and BLOB evidence stay in `Report`.

The exported record structs retain source values:

- `Entry`: source `ID`, raw integer `Daily`, `Done`, `RepeatEvery`, `RepeatDays`;
  nullable `PersonID`, `CreatedByID`, `CompletedByID`, `ShopID`; and raw strings
  `EntryKey`, `Kind`, `Title`, `Owner`, `Routine`, `Quantity`, `Date`, `Start`,
  `End`, `Repeat`, `RepeatUntil`, `Location`, `CreatedByName`, `CreatedAt`,
  `CompletedByName`, `CompletedAt`.
- `Person`: `ID`, `Name`, raw integer `Active` and `ChoreEligible`, exact `Photo`
  bytes and `PhotoPresent`. NULL and a present zero-byte photo remain distinct.
- `Completion`: `EntryID`, `Day`.
- `Credit`: source `ID`, `EntryID`, `EntryKey`, `Cycle`, `Day`, `CompletedAt`,
  nullable `PersonID` and `AssignedPersonID`, `PersonName`, `Title`, and
  `AssignedPersonName`. Orphan/reused numeric entry IDs are never relinked.
- `Activity`: `SourceID`, `EntryID`, `EntryKey`, `Kind`, `Action`, nullable
  `ActorID`, `ActorName`, `Title`, `OccurredAt`, `Cycle`.
- `Store`: `ID`, `Name`, raw integer `Active`.
- `Preference`: `PersonID`, `CalendarMode`.
- `Setting`: `Key`, exact `Value` bytes, and `Blob` indicating actual SQLite BLOB
  versus TEXT storage. Embedded NUL, non-UTF-8 bytes, empty TEXT and empty BLOB
  are preserved. Settings are not decoded or activated.

Every numeric field is `int64`; nullable IDs are `*int64`. A NULL ID differs from
an explicit zero ID. Boolean-like source integers are retained for importer
validation, including values outside 0/1 when source constraints permit them.
Times remain raw strings: inspection/reading never invents an unknown time or
recomputes a credited local day from a timestamp. Missing old fields remain
zero/blank/nil; missing old eligibility alone becomes 1. `Report.Variant` governs
the importer's explicit interpretation of older records.

Read returns `ErrCapacity` above 100,000 entries, 20,000 people or stores,
1,000,000 completions/credits/activities each, or 100,000 settings/preferences.
Before allocating returned records, it charges backing-array struct sizes,
conservative nullable-ID allocation sizes and exact raw string/BLOB byte lengths
against a combined 256 MiB budget. This bounds returned DTO allocations, not the
SQLite engine's own page cache or other temporary runtime memory. Large values
fail length preflight before their full bytes are loaded into a DTO. No capacity
failure silently truncates data.

An importer should use this finalized typed read, then validate all domain
values, timestamps, stable-key mappings and relationships before opening the
target write transaction. Calling `Inspect`, reopening an unguarded source, and
assuming the old report still applies leaves an identity/content race. Raw
driver errors and private source paths must remain outside public CLI output
and logs. Target rollback/reconciliation remains the importer's responsibility.

This package has no target writes, import receipt, reconciliation, backup,
restore, account linking or cutover behavior. Its synthetic tests exercise
supported variants, every deferred module, BLOB preservation evidence, true live
WAL rejection, malformed/partial schemas, private-error redaction, corruption,
file replacement/content changes, cancellation and unchanged-source checks.
