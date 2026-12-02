# Milestone 1 household shell

## Outcome and slices

Build the first usable household foundation on the verified M0 stack. Deliver
small runnable slices and commit each after its checks pass.

1. **M1a — household setup and authority:** explicit local administrator
   provisioning, authenticated setup, a singleton household with name/time zone,
   and an optional separate person linked to its administrator. Provide an
   honest empty home state; no invented live household/provider data.
2. **M1b — people and preferences:** administrator-managed people and household
   settings with conflict detection, member reads, archival and attribution.
3. **M1c — devices:** named browser/display identities, administrator approval,
   revocable access, explicit capabilities and independent layout preferences.
4. **M1d — Today composition:** responsive navigation and shared section
   summaries; local-only fixture preview for design validation. Preserve open
   forms, focus, scroll and explicit freshness boundaries for later providers.

## Design

`design/today-concept-v1.png` is the proposed Today direction generated with the
built-in Image Gen tool using Home HQ's Today screenshot as a style/information
architecture reference. It is a design reference, never a runtime UI asset.
The user approved this direction. It preserves paper/sky surfaces, serif section headings,
compact navigation, an agenda, household summaries and a sports strip. Sample
content must remain explicitly labeled demo data. Setup/login/empty states will
use the approved shared typography, palette, controls and spacing.

## M1a domain contract

- Add forward migrations. `households.id` is fixed to `1`, with a primary key
  and a database `CHECK (id = 1)`; name, time zone, version and timestamps are
  persisted. Weather location fields arrive with their actual M2 integration.
- `people` are separate stable identities with household reference, name,
  nullable archival time and timestamps. Names are not identity or permission.
- Accounts gain `role` restricted to `admin`/`member`, default member, plus a
  nullable unique `person_id`. Existing accounts remain members. No inferred
  first-user/browser/avatar administrator privilege.
- `homebase:user --admin` explicitly provisions a new administrator through the
  local CLI's hidden password prompt. Ordinary creation remains member-only.
- `households.Setup(ctx, SetupInput)` authorizes the account inside the domain
  mutation, validates name/time zone, then inserts household `1` and optional
  person/link in one transaction. Insert the singleton first. A competing
  singleton insert returns an already-configured conflict after rollback.
- Reject host-dependent `Local` and unknown time zones; accept named zones/UTC.
- `models.ManageHousehold()` is the administrator ability. Avatar/profile form
  fields cannot change account role or select another authenticated account.
- `/` requires sign-in: unconfigured admins go to setup, members see setup
  pending, configured accounts see an empty household home. `/setup` requires an
  administrator and cannot overwrite a configured household.
- Preserve M0's local `/foundation` diagnostic and its regression tests.

## M1a acceptance

- [x] Migration preserves M0 accounts and defaults them to member.
- [x] Local CLI administrator provisioning is explicit and password-safe.
- [x] Guests cannot read or mutate setup; members cannot administer it.
- [x] Valid setup persists one household and only the requested person/link.
- [x] Invalid names/time zones and repeated setup cannot change saved records.
- [x] Forged account/role/person fields never elevate permissions.
- [x] Competing real PostgreSQL setup calls yield one winner, one conflict and
  no orphan profiles or partial writes.
- [x] SQLite feature suite, PostgreSQL suite, real integration, vet and build pass.
- [x] Login/setup/empty-home flow passes real browser checks at desktop, phone
  and frame sizes. Product UI is checked against the approved concept/system.
- [x] Domain and HTTP/UI slices receive independent review; review fixes verified.

## Progress and decisions

- 2026-12-02: M1a contract established before parallel implementation. Device
  approvals and complete household-tool screens remain later slices.
- 2026-12-02: The first setup does not require geocoding or a network provider.
  Weather setup will own location identity when the real provider is integrated.
- 2026-12-02: Backend implemented in isolated `feat/household-setup` worktree.
  SQLite and PostgreSQL feature suites plus real PostgreSQL integration pass.
  Independent domain review found no blocking issue. PostgreSQL tests prove
  concurrent singleton arbitration, authority checks, rollback after a missing
  administrator link, and preservation of M0 accounts through forward migration.
- 2026-12-02: The partial-schema upgrade feature test explicitly uses a fresh
  SQLite database; PostgreSQL upgrade coverage uses a fresh scratch database and
  real old/new application instances. This avoids Laravel's shared migrated
  package template masking the original schema.
- 2026-12-02: User approved the Today direction. Generated a coordinated setup
  reference before UI work; implementation uses real HTML controls and local
  fonts. The design ledger records copy/layout/type/palette/control comparison
  and responsive checks. No material mismatch remains for the setup surface.
- 2026-12-02: Browser checks passed styled sign-in, admin setup routing, time-zone
  suggestion, checkbox behavior, retained `422` errors, home creation, reload
  persistence, repeat-setup redirect, member reads/admin denial and sign-out.
  Checks cover a 1280px desktop/native concept-size capture, 390px phone and
  1024×600 frame viewport. A valid 80-character unbroken name layout fixture
  verifies the independent review's overflow fix. No unexpected console/page
  errors remain. Tests use disposable data; physical frame testing is later.

## Outcomes

M1a and M1b are complete: backend, HTTP and product browser checks pass,
independent review fixes are verified, and separate backend/UI commits are
integrated into `main`. Device approval and the full Today composition remain
subsequent M1 slices;
the whole M1 milestone is not complete.

## M1b contract

- Administrators edit household name/time zone with the saved version. Updates
  compare that version atomically and increment it; stale submissions return
  `409` with the submitted draft intact and an explicit link to load saved data.
- People have stable IDs and a forward-migrated positive version. Administrators
  add/rename/archive; members read. Archive retains the row, account link and
  historical attribution, excludes it from new selection and cannot change an
  account's role. Rename and archive compare the same saved version.
- Browser-session attribution is an explicit person selection, separate from
  the signed-in account. An active linked profile is the initial default; an
  explicit Household selection is neutral. Missing/archived selections fall
  back to Household, never another person. Selecting cannot change permissions.
- Forms use ordinary HTML submissions in this slice; there is no background
  refresh or automatic retry over open drafts. Device approvals remain M1c.
- Domain/migration and independent PostgreSQL concurrency coverage are delegated
  with separate file ownership; the lead owns handlers, navigation, UI and QA.

## M1b acceptance

- [x] Administrator-only mutations; member reads; guest/session/CSRF protection.
- [x] Validated settings/people persist; stale edits preserve saved data and draft.
- [x] Archival preserves IDs/account links and excludes new attribution selection.
- [x] Person selection persists in session and never grants account authority.
- [x] SQLite, PostgreSQL, independent-pool concurrency, vet and build pass.
- [x] Desktop/phone/frame viewport browser flows and independent review pass.

## M1b verification

- 2026-12-02: Domain checkpoint `247fd4c` adds versioned household edits, stable
  people management and a forward person-version migration. Independent review
  found no blocking domain, HTTP, permission or attribution issue.
- `make check`, PostgreSQL feature tests, full real PostgreSQL integration,
  `make build` and `docker compose config --quiet` pass. Real independent pools
  prove one winner/one conflict for competing household edits and person rename
  versus archive. Real M1a-to-M1b migration retains profile/account relationships.
  A test initially assumed generated person ID 1; PostgreSQL exposed it and all
  generated person paths now derive their real fixture IDs.
- Browser plugin not available; regular Playwright with system Chromium checks
  a disposable PostgreSQL-backed app at a random localhost port. Desktop
  1280×900, phone 390×844 and frame viewport 1024×600 pass page/content/overlay,
  console, screenshot and interaction checks. Frame content uses normal scrolling;
  this is not physical-device compatibility evidence.
- Browser flow: sign in → people → add/rename → settings validation → two-tab
  settings conflict/recovery → two-tab person conflict/recovery → member read
  and mutation denial → session person selection → archive → neutral fallback →
  explicit Household selection despite linked administrator → sign out. The
  untouched dirty form retains its value and focus while another tab saves.
  No unexpected console warnings/errors remain; three HTTP validation/conflict
  console messages are expected. Feature tests additionally prove sign-in account
  switching clears selection and keeps linked defaults separate from permissions.
- Visual review retained the approved paper/sky palette, local Lora/Inter and
  real controls. Fixed collapsed section spacing escaping the paper shell;
  reran the complete browser flow after the CSS fix. Fixtures/secrets/scripts
  remain outside Git and disposable servers/databases are cleaned up.
- M1c device approval/preferences is next. Full Today/provider summaries remain
  later; no actual household database was inspected or changed for these checks.
