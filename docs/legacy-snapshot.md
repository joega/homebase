# Acquire a protected legacy SQLite snapshot

Use `scripts/legacy-snapshot.py` to prepare a standalone source for Homebase's
read-only inspector/importer. It never calls Home HQ startup or `-backup`:
legacy startup can migrate schemas, change permissions/settings and delete
pending authorization before backing up. This tool never connects SQLite to
the original database, because even a read-only SQLite connection can create
or modify shared-memory files beside a WAL database.

No actual household database, runtime environment, server or physical display
was used to develop or test this procedure. The source path, server identity,
write-freeze window and actual pilot/cutover remain later operator decisions in
[the M5 plan](plans/005-migration-pilot.md) and [M6 plan](plans/006-cutover.md).

## Establish the actual freeze first

Identify the correct original database and every process that can use it.
Externally stop/freeze the old web application, workers, scheduler, command-line
tools and other database users. A browser banner or a verbal request to avoid
editing is not an enforceable freeze. Concurrent readers can also change WAL
shared-memory bytes. Preserve the original application/environment and the
complete original database/sidecar family privately; do not run the legacy app
merely to discover a source path or “clean up” its journal.

`--source-frozen` is a **required operator assertion**, not a way to establish or
prove a freeze. The script verifies file identities/hashes repeatedly, but it
cannot rule out every transient concurrent write or know that all writers were
stopped. Keep the source frozen until acquisition and independent review finish.

## Run against a reviewed source

Choose a new output directory under an existing reviewed location outside the
public repository. Do not reuse a prior output, point at an existing directory,
or overwrite the source. No parent directories are created automatically.

```sh
set +x
umask 077
python3 scripts/legacy-snapshot.py \
  --source "$REVIEWED_SOURCE_DATABASE" \
  --output-dir "$PRIVATE_NEW_SNAPSHOT_DIRECTORY" \
  --source-frozen
```

The only success output is a fixed status message. There are no row dumps,
paths, private names, tokens or driver tracebacks in normal success/failure
output. The final directory is owned by the invoking user, mode `0700`, with:

- `snapshot.sqlite`, mode `0600`: standalone committed SQLite state, including
  all tables, settings, deferred modules and exact BLOB bytes.
- `receipt.json`, mode `0600`: hashes/byte counts for fixed source file roles,
  the final snapshot hash/size, aggregate user-table/row counts and explicit
  operator-freeze/verification policy labels. It contains no original paths,
  schema-object names, row names, settings keys or values.

Both artifacts remain private inventory/backup material. Keep independent trusted
copies of their receipt/evidence; replacing a database and adjacent receipt does
not establish authenticity. Counts/hashes do not prove the actual freeze,
complete deployment backup, supported migration schema or successful import.

## What the tool does

1. Reject missing/nonregular/symlink source paths or ancestors and every unsafe
   existing `-wal`, `-shm` or `-journal` sidecar. Pin each present original with a
   read-only file descriptor, and record device/inode, size, mode, ownership,
   modification/change times and complete SHA-256. Absent sidecars are recorded
   as absent. Source atime can change through an ordinary permitted file read;
   no original content, permissions or modification time is changed.
   Database/sidecar hard-link aliases are refused; each role must be a separate
   regular file.
2. Create a new owned `0700` output directory and private working subdirectory.
   Copy the database and every present sidecar as independent `0600` files using
   bounded streaming reads; originals are never hard-linked or chmodded.
3. Open **only the private copies** with Python's SQLite library. Recover a
   normal single-database hot rollback journal or read committed WAL frames
   there, verify full integrity, and use SQLite's backup API to produce a new
   database. Force its journal mode to `DELETE`, check complete integrity again,
   close both SQLite connections and require no destination sidecars.
4. Hash the final standalone database, then recheck every original descriptor,
   named path, identity, hash and sidecar presence. A changed/replaced original
   or newly appearing/disappearing sidecar rejects acquisition.
5. Publish the final snapshot without overwrite and sync its name before
   publishing the receipt last. Clean only the tool's own working copies.
   Ordinary failures remove owned partial artifacts and never modify originals.
   A receipt is the acceptance marker; a snapshot alone after interruption is
   incomplete output. Keep interrupted directories private and review them
   before choosing another new destination.

The default byte bound is **1 GiB** for the aggregate original file family and
for the resulting logical database. An explicit positive `--max-bytes` can
change that bound for a reviewed source. The script streams file data in at
most 1 MiB chunks and never loads whole photos/cache values into Python. Allow
up to roughly three times the bound in transient private disk space for copies,
pager recovery and the standalone database, plus SQLite's own working memory.
Oversized or corrupt copies fail rather than silently truncating data.

Nonempty WAL and rollback-journal families together are refused, as is a
nonempty shared-memory file without its WAL file. A recognizable rollback
super-journal footer is also refused: multi-database `ATTACH` recovery can refer
to original external paths and needs a separately reviewed acquisition method.
The script never follows such references. It supports ordinary single-database
hot-journal recovery without deleting or recovering the original journal.

## Inspect, reconcile and retain the original

Use the resulting standalone file's hash as the expected immutable identity for
`homebase:legacy-inspect` and the guarded import workflow, with the explicitly
reviewed source IANA timezone. The acquisition tool does not discover timezone,
run application migrations, activate settings/credentials, create Homebase
accounts/devices or write to a target database. A complete SQLite backup may
still have an unsupported/partial schema, invalid relationships or other data
requiring reconciliation; those checks belong to inspection and import preflight.

Keep all deferred data protected for later migration, including notes, cookbook
drafts/photos, caches, Spotify private state and media credentials. Do not treat
copied caches as fresh observations or profile names/cookies as account authority.
The standalone backup contains committed state; uncommitted crashed transactions
are rolled back only in the private copy. Retain the untouched original family
and its independent protected backup until actual migration/pilot/cutover review.

Synthetic checks cover committed rows present only in WAL, unchanged original
WAL/SHM, crash-created hot rollback recovery, NULL/empty/large BLOBs, exact private
TEXT/BLOB settings, all deferred rows, SQLite-on-copy-only behavior, source
replacement/changes/new sidecars, explicit freeze assertion, byte limits,
symlinks/nonregular paths, conflicting/super journals, failure cleanup and redacted
output. The resulting snapshot opens read-only/immutable without sidecars.

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/legacy_snapshot_test.py
```
