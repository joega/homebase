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

M1a–M1d are complete: backend, HTTP and product browser checks pass,
independent review fixes are verified, and separate backend/UI commits are
integrated into `main`. The M1 household shell milestone is complete. Live
weather, sports and household-tool integrations remain M2–M4; physical-frame
compatibility remains a pilot check.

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

## M1c contract

- Each browser requests a named identity after household setup. A random 256-bit
  credential is stored in an encrypted, HttpOnly, SameSite=Lax cookie for 180
  days; only its SHA-256 hash is stored in the database. Clearing cookies does
  not restore access. The name and matching code are not credentials.
- Requests start pending with no access. An administrator enters the eight-digit
  hexadecimal code displayed on that browser within 24 hours. Approval grants
  household viewing and optionally person selection for attribution. Device
  approval never creates an account or grants household administration.
- Pending/approved/revoked states and authority versions persist. Revocation is
  terminal for that credential, takes effect on the next request, and retains
  the record and preferences. A fresh request needs a fresh credential. Absolute
  expiry requires new approval; there is no silent renewal.
- Every HTTP request resolves the credential against the database. Accounts take
  priority for authorization when signed in; signing out leaves independently
  approved device access available. Ordinary writes and household administration
  still require the appropriate authenticated account. Attribution choices are
  scoped separately to account ID or device ID and never grant permissions.
- The explicit device capabilities in this slice are viewing the household and
  optional attribution. Future chore/shopping mutations must define their own
  device capabilities before permitting account-free writes.
- Automatic, personal and shared-display layouts persist on the device, with an
  independent optimistic preference version. Saving is bound to the credential,
  never a submitted device ID, and checks approved status/expiry atomically.
  Revocation and preference saves serialize on the same database row. Changing
  preferences cannot modify authority or another browser's settings.
- Registration is CSRF protected and rate limited. A browser with an existing
  identity must explicitly forget it before requesting another. Forget removes
  this browser's credential; global revocation remains an administrator action.
- Forms use ordinary HTML with retained 422 errors and 409 drafts plus explicit
  saved-version recovery. No automatic page refresh, polling, or save retries.
  The UI extends the approved paper/sky design and remains responsive regardless
  of the chosen layout. Today composition remains M1d.

## M1c acceptance

- [x] Hashed durable credentials, matching-code approval and terminal revocation.
- [x] Domain authorization, expiry and independent versioned preference checks.
- [x] Independent-pool PostgreSQL approval/revocation and preference races.
- [x] M1b forward migration preserves existing household/people/account identity.
- [x] HTTP integration and permission/forgery/CSRF/error behavior verified.
- [x] Complete SQLite/PostgreSQL suites, integration, vet, build and Compose pass.
- [x] Desktop/phone/1024×600 browser flow and independent review pass.

## M1c progress

- 2026-12-02: Domain/model/forward migration and independent PostgreSQL tests
  implemented under the agreed contract. Focused SQLite feature tests, domain
  vet and five PostgreSQL integration tests pass. HTTP/UI integration was still in
  progress at that checkpoint; final verification is recorded below.

## M1c verification

- 2026-12-02: Backend checkpoint `4ca6248` adds the domain, schema, feature tests
  and five independent-pool PostgreSQL tests. Lead HTTP/UI integration extends
  the existing shell and leaves account-only administration intact.
- Final `make check`, `make test-postgres`, `make test-integration`, `make build`
  and `docker compose config --quiet` pass with `GOCACHE=/tmp/homebase-go-cache`
  (the default cache is read-only). PostgreSQL uses only dedicated disposable
  test databases. The full integration suite includes real HTTP, database
  sessions and scheduler/worker behavior, approval/revocation and preference
  races, restart/expiry and the M1b-to-M1c forward migration.
- Browser plugin not available; existing Playwright 1.65.2 with system Chromium
  checks a disposable PostgreSQL-backed app on random localhost port 45509.
  Viewports: 1280×900 desktop, 390×844 phone and 1024×600 frame. Page identity,
  meaningful content, no unexpected framework overlay, console, screenshots and
  interactions pass. Full-page screenshots additionally verify normal scrolling
  and containment; these do not prove physical frame compatibility.
- Verified browser path: guest request → pending code → administrator wrong-code
  422/retained input → matching-code approval → explicit Check approval → layout
  save/reload → independent read-only second device → attribution selection →
  permission off/on without device visit resets to Household → two-tab preference
  409/draft recovery → two-tab authority 409/recovery → member sign-in takes
  priority without elevation → sign-out retains only device access → revoke →
  copied credentials both lose access → explicit forget → fresh request.
- Browser checks also prove encrypted HttpOnly/SameSite cookie and lifetime,
  tampered-cookie rejection, absent cross-device preference changes, untouched
  dirty choice/focus/scroll during another-tab save and valid 80-character names
  wrapping. Expected 422/409/403 responses and a framework permission-error page's
  default `/favicon.ico` 404 are accounted for; no unexpected console/page errors.
- Independent reviews found and verified two fixes: device lists now derive an
  expiry-aware status; session device attribution binds to the authority version
  so a later grant never resurrects an old choice. Stale approval/revocation
  pages explicitly retain their requested action and choices even after state
  changes. Final review has no unresolved findings.
- Browser fixtures, scripts, secrets and screenshots stay outside Git; the
  fixture server and random scratch database are removed after verification.
  No existing household data, provider cache or credentials were inspected.
  Container rebuild and physical-device validation remain later work. M1c is
  complete at this checkpoint; M1d verification is recorded below.

## M1d contract

- Compose Today from focused section summaries: weather, calendar, chores,
  shopping and sports. Normal `/` shows explicit not-connected states until
  those modules are implemented; absent data never becomes a confirmed empty
  schedule or zero chores. Existing setup/account/device rules remain intact.
- Add `/preview/today` only in local/testing, behind household read access, with
  clearly labeled fictional ready/stale/unavailable/empty/mixed scenarios. No
  fixture inserts, public preview route, production demo toggle or provider calls.
- Snapshot metadata supplies observation/freshness/expiry independently per
  section. Retain dated data while stale; hide it when expired or unavailable.
  Stale empty results cannot assert that nothing is due/scheduled. These contracts
  do not decide the weather provider's future freshness policy.
- Use the accepted Today concept and existing design system. Module navigation
  links to real summary anchors until their full screens exist. Put people,
  household/device settings and attribution in accessible utilities. Preserve
  administrator/account/device separation and each device's layout preference.
- Render the household's local date and as-of time without background ticking,
  polling or page reloads. Forms save explicitly; failure/conflict drafts, focus
  and scroll remain untouched by other page visits or tab activity.
- Check native concept dimensions, desktop, phone and 1024×600 layouts; physical
  frame compatibility remains the pilot. Keep a concept comparison ledger and
  independently review state/privacy/access behavior before marking M1 complete.

## M1d acceptance

- [x] Honest normal Today and protected local-only fixture scenarios.
- [x] Independent section freshness/expiry and authoritative-empty behavior.
- [x] Working responsive navigation and device layouts without provider loops.
- [x] Account/device access and existing forms/attribution regressions pass.
- [x] Full SQLite/PostgreSQL, real integration, vet/build/Compose checks pass.
- [x] Native-size concept comparison, phone/frame browser QA and review pass.

## M1d progress

- 2026-12-02: Added a focused, pure `today` read model with per-section supplied
  snapshot windows, immutable payload composition and five deterministic demo
  scenarios. No provider calls, schema changes or fixture database writes.
  Domain tests cover exact freshness/expiry boundaries, malformed/future
  metadata, stale empty results, scoped failures, timezone/DST and payload
  isolation. Focused tests and vet pass. HTTP/UI integration and visual QA remain
  in progress; the M1 milestone is not yet claimed complete.

## M1d verification

- 2026-12-02: Summary-domain checkpoint `65531af` defines immutable per-section
  read models with supplied snapshot validity windows and deterministic fixtures.
  Thin handlers compose normal Today or the explicitly environment-gated preview.
  Request-local navigation is wired in bootstrap. No schema/provider service,
  credential configuration, fixture insertion or background loop was introduced.
- Final `make check`, `make test-postgres`, `make test-integration`, `make build`
  and `docker compose config --quiet` pass with `GOCACHE=/tmp/homebase-go-cache`.
  Pure tests cover timezone/DST, invalid/future metadata, exact freshness/expiry
  bounds, stale empty results, isolated failures and immutable/omitted payloads.
  Six independent HTTP tests prove preview access/setup gating, read-only fixtures,
  normal-root query isolation, production/staging route absence and fixed demo
  versus actual household dates. Full prior account/device, concurrency, forward
  migration and HTTP/scheduler/worker integration coverage remains green.
- Browser plugin not available; existing Playwright 1.65.2/system Chromium checks
  a random-port disposable PostgreSQL app at localhost:37609. Tested 1586×992
  accepted-concept native size, 1280×900 desktop, 390×844 phone and 1024×600 frame
  for normal/ready screens, approved personal/display layouts and long names.
  All five demo scenarios and scoped mixed failures pass. No unexpected console
  or page errors; the deliberate retained-validation 422 is accounted for.
- Browser flow: sign in → honest Today → ready preview → anchored module links
  with native focus → explicit scenario selection/submission → stale/unavailable/
  empty/mixed states → normal root cannot enable fixtures → Settings keyboard
  dismissal → household dirty draft survives another tab's preview/reload with
  value/focus/scroll unchanged → retained 422 → neutral attribution → member
  reads/admin denial → browser request/matching approval → real personal/display
  preference saves → all viewport captures → revoke → preview access denied →
  cross-page module navigation → persisted 80-character household/person names.
- Request observation confirms no browser calls to external providers and no
  timed navigation. Screenshot/DOM checks prove meaningful content, correct
  title, no unexpected overlay, normal scrolling, contained controls and no
  horizontal overflow. The complete primary ready composition fits the native
  992px viewport; optional preview controls are below it. Phone and frame use
  ordinary scrolling. These are browser viewport checks, not physical-frame or
  performance evidence.
- Used `view_image` on accepted concept and latest native render in one QA pass,
  plus phone/frame/personal captures. The design ledger records copy, structure,
  type, palette, icons, asset treatment, spacing and responsive comparisons.
  Fixed frame attribution squeeze, personal-shell layout and label wrapping,
  long-name header overflow, and preview controls displacing the composition.
  No material unexplained visual mismatch or independent review finding remains.
- Intentional extensions: role-aware Settings/account utilities, explicit as-of/
  source/timezone labels, demo source markings, anchored navigation until real
  modules arrive, and optional read-only preview state controls. Normal pages
  contain no fictional forecasts, chores, events, shopping items or games.
- The weather strip uses a 14 KiB generated WebP backdrop; actual UI/controls
  remain HTML/CSS/SVG. The accepted concept is never served as runtime UI.
  Fixtures, ephemeral credentials, scripts and screenshots remain outside Git;
  temporary fixture/server/database and scripts are removed after checks.
  No actual household data or sibling runtime cache was read or changed.
  Container rebuild and physical-device checks remain unclaimed. M1 is complete;
  M2 weather is next, including its still-open provider freshness policies.
