# Milestone 4 household tools

## Outcome and execution

Deliver Calendar, Chores and Shopping with real Today summaries, preserving
legacy household semantics. Keep each slice runnable, tested and committed.
User authorized autonomous progress through the remaining roadmap; routine
choices use established contracts. Pause only for critical decisions or a step
requiring the user's access/physical check. M5 migration/pilot and M6 cutover
follow verified M4 slices; actual household cutover requires concrete evidence.

1. **M4a Calendar — complete:** event CRUD, four legacy views, recurrence,
   attribution, concurrency, Today and browser preferences.
2. **M4b Chores — complete:** routines, recurrence/due state, idempotent cycle completion,
   reopen, retained credits/history, eligibility and charts.
3. **M4c Shopping — complete:** quantities, stores, picked-up attribution, idempotence and
   snapshot-scoped clearing. Finish integrated Today and M4 acceptance.

## Calendar contracts

- Reference only `../home-dashboard` source/tests. No actual database, runtime
  cache or credentials; never call legacy `dashboard.Open`. Retain MIT notice.
- Day, 3-day, rolling week from selected date, Monday-first 42-cell month. Day
  shares one household timeline. Overflow always links to a complete date agenda.
- Events retain title1–120, local date, optional same-day start/end, location≤160,
  Household/person assignment and recurrence. Blank times mean all-day. No new
  multiday events, per-occurrence exceptions, external sync or iCal/export.
- One-time recurrence is empty; daily/weekdays/weekly/custom/monthly/yearly retain
  interval1–99, Sundaybit0 weekday mask, Monday-anchored custom weeks, inclusive
  until, original-anchor month/leap-day clamping and no materialized duplicates.
- Match UTC calendar dates, then resolve household-local wall times. Invalid
  DST start/explicitend occurrences are skipped. Folds retain Go parser's single
  occurrence selection. A blank end stays blank; its effective wall end is
  start+60minutes. Across a gap, the event ends at the first valid local minute
  after that target, matching legacy Today wall-minute behavior.
- Signed-in accounts may create/edit/remove household events; approved devices
  read. Person selection never grants write authority. Assignment, authenticated
  account and current attribution are separate. Retain creator snapshots and
  unknown legacy attribution. Archived existing assignment may stay; no new
  assignment to archived people. Stale actor forms require review.
- Immutable128-bit entry keys, replay-safe creates and row-version CAS edits/
  removals. Recurring changes affect the entire series. Retained conflicts never
  silently overwrite or retry. Household-version checks prevent stale form time
  interpretation after a timezone change. Soft removal hides the series while
  retaining identity/activity for reconciliation.
- Browser default calendar mode is an explicit-submit encrypted cookie; browsing
  never mutates a person's preference or shared records. No timed form refresh.
- Today reads current household-date occurrences and retains all-day/unfinished
  timed events only. Local expiry retires ended events and old confirmed-empty
  claims without fetching or replacing forms. Internal timestamps mean read-as-of,
  not provider observation. Calendar remains DB-owned, without provider jobs.

## Chore/shopping contracts from source audit

- Chore credit identity is `(entry_key,cycle)`; cycle is `once` or local date.
  Completer is separate from assignee. Repeated completion retains first credit;
  reopen retracts exactly that cycle. Other credit survives rename/reassignment/
  schedule changes/removal. Unknown historical completion never gains invented
  credit, actor or timestamps. Charts use retained credits, never activity logs.
- Eligibility is independent of person archival: excluded assignments display as
  Household without rewriting data, credit is retained but excluded from charts
  until re-enabled. Day/month/year charts preserve local dates/DST, independent
  list/chart filters, helpers, period best runs and reference badge thresholds.
- Shopping quantities remain free text≤80; manual duplicate titles are allowed.
  Stores are stable, case-insensitively unique (including archived), renameable,
  archiveable/restorable. Existing archived assignments can remain.
- Pick-up/reopen is idempotent, retains first actual actor and never earns chore
  credit. Invalid store scope never broadens to All. Clear uses explicit submitted
  scope plus captured IDs/versions, preserving pending/other/concurrently changed
  items. Creator and picked-up attribution remain separate.

## Acceptance

- [x] M4a domain/recurrence/identity/attribution/CAS and timezone races.
- [x] M4a four rendered views, forms/details, Today, preferences and browser QA.
- [x] M4b due/completion/reopen/retained-history/eligibility/chart behavior.
- [x] M4c shopping/stores/idempotence/snapshot-scoped clearing.
- [x] Integrated Today and permissions across accounts/devices/people.
- [x] Full SQLite/PostgreSQL, real HTTP/concurrency/forward migration, vet/build/
  Compose, native/desktop/phone/frame/saved-layout browser checks and review.
- [x] Public-source privacy audit, small verified commits and documentation.

## Progress

- 2026-12-02: Read roadmap/M3 completion and pinned framework guides. Source-only
  calendar/recurrence and chore/shopping audits completed. Lead establishes
  schema/domain contracts and owns integration; pure recurrence has bounded
  independent implementation. No household runtime data was inspected.

- Calendar backend slice verified: pure recurrence fixtures, account/actor/
  assignment boundaries, stable replay-safe creates, whole-series CAS/removal,
  timezone races, unknown original metadata and forward M3 migration pass on
  SQLite/PostgreSQL, including independent database pools. Original creation
  time is nullable and distinct from target row bookkeeping; activity time can
  remain unknown on import. Browser/Today acceptance remains in progress.

- Chores backend verified on SQLite and dedicated PostgreSQL: due dates and
  independent cycle versions, replay-safe creates/completion, stale forms, reopen,
  retained credit after schedule/assignment/title/removal changes, unknown
  imported completion, current completer versus original assignee, eligibility
  batch rollback/races, local credit dates, chart periods/badges and bounded
  capacity. Forward migration preserves Calendar and defaults existing people
  eligible. Historical weather/sports migration fixtures now use their original
  person columns, so they remain real old-schema upgrade checks. UI/Today and
  browser integration are still pending for Chores.

- Shopping backend verified: strict store scope, duplicate manual intents versus
  replay, row/household/actor CAS, pickup/reopen idempotence and separate creator/
  picker snapshots; captured clear is atomic and excludes new/unreviewed items.
  Archived store identity/assignments remain stable, new archived assignments
  fail, and administrator rename/archive/restore uses CAS. SQLite/PostgreSQL
  domain checks and five independent-pool PostgreSQL race/forward-migration
  groups pass. Rendered lists, review forms and Today remain pending.

### Calendar final evidence

- All four views, overlap/overflow complete-agenda links, 42 Monday-first month
  cells, empty/long/busy previews and native HTML controls are verified in
  Chromium at 1528×1029 concept size, 1280×900, 390×844 and 1024×600.
- Actual disposable PostgreSQL browser flow passes create/replay, selected
  recurrence occurrence versus original anchor, assignment, all-day events,
  ended-event filtering, retained DST422/edit409/timezone409 drafts, independent
  browser defaults, ordinary member writes, reviewed whole-series removal and
  retained activity. No timed requests replace dirty forms, focus or scroll.
- Final browser checks verify actual empty-agenda claims and footer labels retire
  after freshness/hard expiry with no network. Individual event expiry, all-day
  retention, bounded-more count, independent provider sections and one local timer
  also pass. No-JavaScript create and default-mode controls pass.
- Independent review fixes original creation metadata in retained error forms
  (read server-side even after soft removal) and retirement of the empty footer
  label. SQLite/PostgreSQL regressions, full integration after historical fixture
  repair, binary build and Compose configuration pass. No physical frame or
  rebuilt-container runtime claim.
- Design comparison ledger: cream panel/sky surround and serif hierarchy retained;
  date controls/view tabs/default control follow concept; three timeline lanes
  and all-day strip retain hierarchy; event tones and person/location metadata
  retained; complete-agenda links remain visible. Intentional extensions preserve
  the existing app nav/icons/Inter, use honest disabled preview Add controls,
  explicitly label static read-as-of time and original blank end, and provide
  scrollable phone/week/month layouts rather than unreadable condensed cells.
  Copy, all-day/timed distinctions and unknown creator/time are checked.

### Chores, Shopping and M4 final evidence

- Chores: eight HTTP acceptance groups pass SQLite/PostgreSQL, covering actual
  native form controls, retained422/409 drafts and creation metadata, member/
  device/admin boundaries, stale actor/household/date, independent completion
  versions, replay/reopen, retained credit, eligibility CAS and local-date charts.
  Blank historical attribution stays separate from known Household credit;
  Household chart filters never absorb unknown credit.
- Shopping: eleven HTTP groups pass SQLite/PostgreSQL, including manual duplicate
  intents versus replay, creator versus picker, lexical validation/CAS drafts,
  stable stores and archived assignments, admin-only CAS rename/archive/restore,
  passive clear review, complete captured-set atomicity, new-item retention and
  strict scopes. Pending-only Today summaries have one-minute freshness and
  five-minute/midnight expiry; capacity makes only Shopping unavailable.
- Actual disposable PostgreSQL Chromium flow passes Chores create/complete/replay/
  reopen/rename/history/conflict/eligibility and Shopping create/replay/pickup/
  edit conflict/captured scoped clear/new-item retention/store lifecycle/Today.
  Native no-JavaScript actions work. Local stale/hard expiry makes no requests;
  dirty forms retain focus, scroll and drafts.
- Preview list/charts/history checks pass native1528×1029, desktop1280×900,
  phone390×844 and frame1024×600. Shopping checks use native1532×1027 plus the
  same three viewports. Ready/empty/long/filter/disclosure states and all actual
  approved-device saved auto/personal/display layouts pass. QA devices were
  revoked. Physical hardware compatibility remains an M5 pilot check.
- Visual ledger: cream/sky panel, forest serif headings, clay action hierarchy,
  open routine/store bands, person/quantity metadata and separated completed
  sections follow the concepts. Existing horizontal shell/icons/fonts remain;
  read-only previews omit/disable writes, Any store means unassigned, and exact
  original creator/picker/unknown-time metadata adds readable detail. Long
  quantities wrap below titles instead of narrow columns. Charts have accessible
  count/date descriptions and independent list/chart filters. Lead inspected
  concept/native pairs and saved-personal result; browser assertions cover
  overflow/errors and full copy reachability.
- Full formatting/vet/SQLite/PostgreSQL/integration/build/Compose checks pass.
  Independent real-network80-vs80 timezone-update/Today-read test confirms one
  household revision across all DB summaries. A >10000-row chore fixture proves
  narrow routine/person/Household filters recover without false empty results.
  Independent privacy/license audit found no private records/secrets or tracked
  environment/database/cache/binary artifacts. Author remains the accepted
  joe@gtno.net. M4 is complete; no rebuilt-container/physical runtime claim.
