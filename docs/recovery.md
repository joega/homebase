# Protected SQLite backup and restore

Homebase uses one local SQLite database shared by web, worker and scheduler.
Keep backups private and outside the public repository. Existing PostgreSQL data
has not been converted; preserve its old volume independently. This procedure is
for Homebase SQLite. Frozen legacy-source acquisition remains a separate workflow
in [legacy-snapshot.md](legacy-snapshot.md).

## Recovery bundle

Keep these together in a protected, preferably encrypted/offline bundle:

- A standalone consistent SQLite backup, its SHA-256 and restore evidence.
- The matching binary and static assets, or immutable image identity and a
  retained copy of the image. A mutable image tag alone is insufficient.
- The exact migration/release identity and matching recovery instructions.
- The complete private environment backup, especially the original `APP_KEY`,
  configuration and any externally supplied secret files.
- A private manifest tying the artifacts together, and the original legacy
  snapshot/reconciliation evidence if an import occurred.

The database contains account hashes, sessions, device credentials, photos and
potentially private import settings. Protect the entire bundle; never publish
its contents or private inventory. Preserve a separately trusted manifest copy:
replacing a backup and its adjacent hash does not establish authenticity.
Losing the original `APP_KEY` can make encrypted state unusable. Database rows
alone are incomplete recovery. Provider caches remain historical observations.

## Create a consistent backup

Use host Python 3 with access to the explicitly identified database directory.
The distroless application image contains neither Python nor a SQLite CLI. For
Docker, identify the actual named volume and arrange host access with suitable
permissions; do not guess Docker storage paths or change volume ownership merely
to run this tool. Normal Compose stores the file at `/app/storage/homebase.sqlite`
inside its shared volume. A native deployment defaults to `storage/homebase.sqlite`.
Keep the active directory on a local filesystem, not a network share.

Stop household writes and the worker/scheduler for a final cutover backup. For an
ordinary live backup, SQLite's online backup API includes committed WAL content.
Copying only an active main file can omit committed data. The live backup opens
the source read-only but may use/update shared-memory read bookkeeping; it does
not promise byte-for-byte unchanged source companions. Use the frozen acquisition
tool for the separate legacy-source preservation contract.

Choose explicit private paths and a new backup filename. `RECOVERY_BUNDLE` must
be a directory owned by the operator with mode `0700`; keep shell tracing off.
The following placeholders must identify the intended instance, not a guessed
or default database:

```sh
set +x
umask 077
python3 scripts/sqlite-recovery.py backup \
  --source "$HOMEBASE_DATABASE" \
  --output "$RECOVERY_BUNDLE/household.sqlite"
```

Check the exit status before recording success. The tool uses SQLite's backup
API, verifies integrity, finalizes a standalone DELETE-journal database, and
publishes a new `0600` file without overwriting an existing destination. It
rejects symlink/nonregular paths and unsafe output directories. The default
logical database size limit is 1 GiB and the online backup duration limit is
60 seconds; use explicit `--max-bytes` and `--timeout` values if necessary. A
failed operation is not a backup and must not be masked by an older artifact.

Stage the matching binary as `homebase` and complete private environment as
`environment.backup`. Do not print, decode or activate secrets to hash them.
Record the actual release/migration identity and immutable image digest when
containers are used:

```sh
python3 scripts/recovery-manifest.py \
  --dump "$RECOVERY_BUNDLE/household.sqlite" \
  --binary "$RECOVERY_BUNDLE/homebase" \
  --environment-backup "$RECOVERY_BUNDLE/environment.backup" \
  --schema-identity 2026_12_02_000008_create_legacy_import \
  --for-restore --output "$RECOVERY_BUNDLE/manifest.json"
```

The existing `--dump` option names the SQLite backup artifact. Add
`--image-digest` with the immutable `sha256:…` or `repository@sha256:…` identity.
The manifest records hashes, sizes and modes without input paths or raw values.
Private inputs must be owned by the operator with mode `0400` or `0600`; the
binary cannot be writable by group/others. The output is atomic `0600` in a
private owned directory, separate from every input. Existing output is refused
unless explicitly replaced with `--overwrite`. A manifest records artifacts;
it does not prove their completeness or that a restore works. Without
`--for-restore`, missing environment/schema evidence is preparation only.

## Restore to a fresh isolated file

Keep the active instance separate. Use a new private directory owned by the
operator, with no database or WAL/SHM/journal companions at the destination.
Never restore over the current database or run migrations on a restore target
before checking its restored schema and migration history.

First verify all artifact hashes against the separately trusted manifest. This
example reads no environment values into shell variables and prints no hashes:

```sh
python3 - "$RECOVERY_BUNDLE" <<'PY'
import hashlib, json, pathlib, sys
try:
    root = pathlib.Path(sys.argv[1])
    manifest = json.loads((root / "manifest.json").read_text())
    for key, name in [("dump", "household.sqlite"), ("binary", "homebase"),
                      ("environment_backup", "environment.backup")]:
        digest = hashlib.sha256()
        with (root / name).open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(chunk)
        if digest.hexdigest() != manifest[key]["sha256"]:
            raise ValueError("mismatch")
except Exception:
    raise SystemExit("Recovery artifact verification failed.")
print("Recovery artifact hashes verified.")
PY
```

Supply the expected backup hash from that trusted manifest, not a newly invented
identity for an unverified file:

```sh
python3 scripts/sqlite-recovery.py restore \
  --source "$RECOVERY_BUNDLE/household.sqlite" \
  --sha256 "$EXPECTED_BACKUP_SHA256" \
  --output "$RESTORE_DIRECTORY/homebase.sqlite"
```

Restore requires a protected standalone source, checks its expected SHA-256 and
identity before and after copying, verifies integrity, and publishes only to a
fresh file. Corruption, mismatched hashes, existing destinations or stale
companions are failures. Existing data is not replaced automatically.

Start the matching release with a separate private configuration pointing only
to the restored file. Preserve the required original `APP_KEY`. Use a separate
browser profile and isolated endpoint so current account/device cookies are not
shared with the rehearsal. Disable external providers during synthetic checks.
Verify migration history and complete table inventory, exact photo/settings
bytes, stable entry keys, recurrence, archived identities/assignments, quantities,
completion state, retained/orphan credit and unknown actors/times. Preserve local
credited dates independently of UTC timestamps and check import receipts when
applicable. Sign in over HTTP, read household modules, make a fictional write in
the isolated copy, and verify persistence and a noncolliding next ID. Check
permissions, snapshot freshness and failed jobs. Record evidence privately.

Close the isolated application before cleanup. Delete only positively identified
disposable files/projects/volumes. A successful native restore does not establish
container availability, actual household completeness or physical-device evidence.

## Automated synthetic checks

`TestRecoverySQLiteOnlineBackupRestoreAuthenticationAndNextIDs` backs up an open
file-backed application, restores into a fresh file without migrations, compares
all table contents, then tests restored HTTP authentication/read/write and next
IDs. Fixtures include exact BLOBs, recurrence, retained credit, unknown attribution
and distinct local/UTC dates. Corrupt backup and existing-target failures preserve
the destination. Separate Python checks prove committed WAL-only rows survive,
private publication/error handling and destination/source guards.

```sh
make test-integration
make test-ops
```

All inputs are disposable synthetic data. Actual household backup, environment
recovery, container startup and physical-frame acceptance remain separate
[M5](plans/005-migration-pilot.md) evidence.

## Recovery after new writes

Changing the binary/image differs from restoring old data. Once Homebase accepts
new household writes, restoring an earlier backup or returning to the old app can
lose them. Freeze both sides, preserve the new state and reconcile changes before
any data rollback. Never replay failed saves or restore stale data automatically.
Actual endpoint/device-homepage changes remain deferred under
[M6](plans/006-cutover.md).
