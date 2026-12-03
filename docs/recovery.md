# Protected backup and restore rehearsal

Homebase runs on a home server over LAN or a private VPN. Its public source
repository is not a backup destination. This runbook prepares recovery; actual household import, deployment, endpoint
changes and cutover still require
reviewed source/target/server decisions and their verification evidence.
No actual household database or runtime environment was used for the synthetic
rehearsal described below. Physical-frame and actual-server pilot checks remain
open in [the M5 plan](plans/005-migration-pilot.md).

## Recovery bundle

Keep a private, preferably encrypted/offline copy of all of these together:

- A successful PostgreSQL custom-format dump, with its SHA-256 and restore evidence.
- The exact application binary and complete release assets, or the immutable
  container image digest and a retained copy of that image. A mutable image tag
  alone is insufficient. Static files accompany a native binary.
- The exact database migration/release identity and versioned recovery runbook.
- A complete protected environment/secret backup, including the original
  `APP_KEY`, database credentials, application configuration and any externally
  supplied secret files. A repository example environment is not that backup.
- A private manifest tying those artifacts together, plus the independent
  original legacy snapshot and reconciliation evidence if migration occurred.

The database includes authentication/device/session material and potentially
private migration settings or photos. Protect dumps, environment backups,
inventory reports and manifests; never commit or publish them. Keep separate
trusted copies of the manifest so replacing a dump and its adjacent manifest
cannot establish authenticity by itself. SHA-256 detects a mismatch against
trusted evidence; it does not prove that a backup is complete or restorable.

Losing or replacing `APP_KEY` can make encrypted browser preferences and other
encrypted state unusable. Restoring database rows without their matching
environment is incomplete recovery. Preserve account/person/device separation;
do not turn imported profiles into accounts or reuse browser cookies as proof
of authority. Provider caches are historical saved data, not fresh observations.

## Prepare a reviewed backup

Before real operation, the operator must identify the actual server, source
database, release, complete environment backup and write-freeze window. None
of the placeholder commands below has been run against a real household here.

1. Record the release/binary/image and migration identity. Arrange a private
   destination with directory mode `0700`; use `umask 077`. Keep shell tracing
   disabled. Do not place connection URLs or passwords in command arguments,
   shell history, public issue reports or application logs.
2. Stop web writes and the worker/scheduler for a final cutover backup, or use a
   PostgreSQL-consistent snapshot for an ordinary backup. `pg_dump` is consistent
   for its database, but it cannot freeze later household writes. Record what
   write window the backup represents. Keep the original source backup intact.
3. Use PostgreSQL client tools compatible with the server. Supply `PGHOST`,
   `PGPORT`, `PGUSER`, `PGDATABASE`, the reviewed TLS parameters and a password
   through a private process environment or protected PostgreSQL password file.
   For an interactive password, use `read -r -s PGPASSWORD` followed by
   `export PGPASSWORD`; never type a password-bearing URL into a command.
4. Create a custom archive into the private destination. Check the exit status
   before recording success. Do not hide a failed dump behind a successful
   checksum or an old file left from an earlier run.

   ```sh
   set +x
   umask 077
   # RECOVERY_BUNDLE is an operator-reviewed private directory, not a repo path.
   pg_dump --format=custom --no-owner --no-privileges --no-password \
     --file "$RECOVERY_BUNDLE/household.dump"
   ```

5. Stage the exact binary as `homebase` and the complete protected environment
   backup as `environment.backup`. Do not decode, print or activate the backup
   merely to hash it. Record an immutable image digest when using containers.
   Review which application configuration and secret-file mounts are required;
   the manifest script cannot infer missing values or verify their meaning.
6. Create a manifest. Replace the example migration identifier with the exact
   identity verified for that database/release. For a container deployment add
   `--image-digest` with its immutable `sha256:…` or `repository@sha256:…` identity.

   ```sh
   python3 scripts/recovery-manifest.py \
     --dump "$RECOVERY_BUNDLE/household.dump" \
     --binary "$RECOVERY_BUNDLE/homebase" \
     --environment-backup "$RECOVERY_BUNDLE/environment.backup" \
     --schema-identity 2026_12_02_000008_create_legacy_import \
     --for-restore --output "$RECOVERY_BUNDLE/manifest.json"
   ```

The script uses Python's standard library and streams file bytes into hashes.
It records sizes/modes and identities, without recording input paths or raw
environment values. Sensitive inputs must be owned by the current user with
mode `0400` or `0600`. The binary may be readable/executable by others, but
cannot be writable by group/others or carry special permission bits. Symbolic
links, nonregular inputs, same-file inputs/output and unsafe output permissions
are refused. Output is atomic `0600` in a private owned directory. Existing
output is preserved unless the operator explicitly passes `--overwrite`.

Without `--for-restore`, a manifest may describe preparation artifacts without
an environment backup. Its explicit `missing-not-restore-ready` marker must not
be interpreted as permission to recover a real server. Even `--for-restore`
means only that required artifacts were recorded; rehearsal is still required.

## Restore into a fresh isolated database

Keep production writers stopped or leave the production instance completely
separate. Create a new database with a unique recovery name and a separate
pilot configuration/port. Do not restore over an existing application database,
run migrations before restoring its schema, or point a test at production.

1. Verify the protected artifact hashes against a separately trusted manifest.
   The following example prints no artifact paths or hashes. It does not read
   environment settings into shell variables or activate them.

   ```sh
   python3 - "$RECOVERY_BUNDLE" <<'PY'
   import hashlib, json, pathlib, sys
   try:
       root = pathlib.Path(sys.argv[1])
       manifest = json.loads((root / "manifest.json").read_text())
       for key, name in [("dump", "household.dump"), ("binary", "homebase"),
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

2. Independently review the exact database identity before creating it. Use the
   prepared PostgreSQL environment, never a password-bearing argument. This
   example refuses an ordinary household database name. Do not add a cleanup
   command targeting an unreviewed name.

   ```sh
   case "$RESTORE_DATABASE" in
     homebase_recovery_?*) ;;
     *) echo 'Choose a new isolated recovery database.' >&2; exit 1 ;;
   esac
   if ! createdb --maintenance-db postgres --no-password "$RESTORE_DATABASE"; then
     echo "Fresh restore database creation failed; restore was not attempted." >&2
     exit 1
   fi
   pg_restore --dbname "$RESTORE_DATABASE" --single-transaction \
     --exit-on-error --no-owner --no-privileges --no-password \
     "$RECOVERY_BUNDLE/household.dump"
   ```

   Check both exit statuses. An existing schema, corrupt archive, missing role,
   client/server version mismatch, disk failure or failed SQL is a failed
   rehearsal. Never continue to acceptance based on partial tables. These flags
   recreate schema/data transactionally without assuming source role ownership;
   the reviewed restore role must own or have the required target privileges.

3. Start the matching release with a separate protected configuration pointing
   only at the new database, preserving the required original `APP_KEY`. Keep
   real provider integrations disabled/unconfigured during a synthetic rehearsal.
   Bind the pilot to a reviewed LAN/private-VPN address and isolated port; do not
   publish it to the public internet. Avoid sharing its sessions or device
   credentials with the current instance.
4. Compare migration history, all relevant table counts and important exact
   records. Check stable entry keys, recurrence anchors/bounds, account links,
   archived/eligible people, exact photo hashes, stores/archived assignments,
   quantities, completion state, orphan/retained credit and unknown attribution
   or original time. A credited local date must not be recomputed from UTC time.
   For imports, compare receipts/provenance and next-ID sequence values too.
5. Sign in with a real restored account using the normal HTTP login. Read
   Calendar, Chores/history/charts, Shopping and Today. Make a fictional new
   write in the isolated copy and verify persistence and a noncolliding new ID.
   Verify account/device permission boundaries, source freshness and failed jobs.
   Confirm that opening more browsers does not create provider polling loops.
6. Record successful commands/checks, artifact identity, operator and remaining
   limitations privately. Close the isolated application before cleanup. Delete
   only the positively identified disposable database/project/volume. Never use
   an unscoped `docker compose down -v` or a database-name wildcard for cleanup.

## Automated synthetic evidence

`TestRecoveryPostgresCustomDumpRestoreAuthenticationAndNextIDs` creates two random
`homebase_m0_*` databases using the existing integration scratch helper. The
named `_test` database supplies connection settings only and is never dumped.
The test uses installed `pg_dump`/`pg_restore`, a private temporary archive,
environment-only child credentials and redacted subprocess diagnostics. It
seeds fictional account/profile linkage, recurrence, retained completion credit,
unknown metadata, distinct local/UTC dates, stores/shopping and exact photo bytes.
It checks a corrupt-archive failure, failure against an existing schema, exact
restored table contents, HTTP password authentication/read/write, native next
IDs and absence of external provider jobs. No target migration precedes restore.

```sh
TEST_DATABASE_URL='postgres://…/homebase_test?sslmode=disable' \
  go test -tags integration -count=1 -timeout 90s ./tests/integration \
  -run '^TestRecoveryPostgres'
PYTHONDONTWRITEBYTECODE=1 python3 scripts/recovery_manifest_test.py
```

This establishes a synthetic native-data recovery path. It does not establish
actual household backup completeness, imported explicit-ID sequence correction,
real-server/image availability, actual environment recovery or physical-frame
compatibility. Those checks require their own importer/pilot evidence.

## Rollback after new writes

Changing the application binary/image is different from restoring old data.
Once Homebase has accepted new household writes, restoring an earlier dump or
returning to the old application can lose them. Freeze both sides, preserve a
fresh backup of the new state, inventory changes and reconcile before any data
rollback. Never automatically replay failed saves or restore stale data over
the current household. Final endpoint/device-homepage changes require the
reviewed write-freeze and recovery decision in [the M6 plan](plans/006-cutover.md).
