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

M1a is complete: backend, HTTP and product browser checks pass, independent
review fixes are verified, and separate backend/UI commits are integrated into
`main`. People/settings editing,
device approval and the full Today composition remain subsequent M1 slices;
the whole M1 milestone is not complete.
