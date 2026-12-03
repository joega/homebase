# Milestone 6 cutover — preparation

M6 follows verified migration, restore rehearsal and actual pilot evidence.
User authorized continuing the roadmap; do not mark cutover complete from code,
runbooks or synthetic checks alone.

- [ ] Enforceable write freeze of the old application.
- [ ] Final consistent private snapshot and verified immutable backup.
- [ ] Transactional import and normalized reconciliation against that snapshot.
- [ ] Confirm authentication, people/account/device separation, household date,
  recurrence, retained credit, shopping scopes, source freshness and failed jobs.
- [ ] Switch reviewed LAN/VPN endpoint/device homepages and verify actual devices.
- [ ] Recovery procedure matched to whether Homebase received new writes.

A binary/image rollback is not a data rollback. Once new household writes exist,
returning to the old snapshot loses those writes unless reconciled. Never
automatically restore stale data. The final actual switch needs a concrete
write-freeze window and reviewed recovery evidence; request that critical
decision only after the authorized preparation is complete.

## Database scope update — 2026-12-03

The user selected SQLite only. Earlier PostgreSQL dump/restore results below are
historical preparation; the current recovery runbook and acceptance use consistent
SQLite backups and fresh local-file restore. Existing PostgreSQL volumes and the
old household database remain untouched. Actual migration/cutover is still deferred.

## Prepared software and procedure

The [cutover runbook](../cutover.md) now gives concrete freeze/acquisition, private
backup, inspect/dry-run/apply/reconcile, account/device/provider checks, physical
pilot, homepage switch and pre-/post-new-write recovery steps. Guarded acquisition
and transactional import/reconciliation pass synthetic acceptance; PostgreSQL
dump/restore and matching artifact-manifest checks pass. Isolated Compose
configuration/cleanup tests pass, but actual local container smoke is blocked
by app-process Docker access. These are preparation evidence, not actual M6
completion. All operational checkboxes above remain open until real M5 pilot
and reviewed source/target/window/device evidence are supplied and verified.
