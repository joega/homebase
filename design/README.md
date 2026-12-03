# Homebase interface concepts

`today-concept-v1.png` is a proposed Today screen generated with the built-in
Image Gen tool on 2026-12-02. The user approved this direction. It is a design reference,
not an application asset or a representation of live household information.

Reference: Home HQ's `docs/screenshots/today.jpg`. The concept preserves its
household agenda and weather/paper character while adding the planned richer
weather and sports summaries. It contains fictional demo content.

`setup-concept-v1.png` extends that approved system to first-run setup. The
implementation uses real HTML controls and locally served Inter/Lora fonts;
neither concept image is served as application UI. M1d now implements Today
composition, with honest not-connected normal states and a protected fictional
local/testing preview.

## Setup concept brief

Built-in Image Gen used the Today concept as its shared-system reference. The
prompt requested a complete 1280×800-style desktop first-run screen with the
same pale-blue sky margin, warm paper shell, dark forest ink, terracotta
controls, Lora-like headings and Inter-like UI text. It specified a compact
Homebase/house icon header, Alex account label and Sign out; one open centered
form column without another enclosing card; heading `Set up your home`; sentence
`Choose a name and the time zone your household uses.`; Home name with
`e.g. Maple House`; Home time zone with `America/New_York`; checked `Create a
household profile for me`; helper `You can add everyone else later.`; and a
`Create home` button. Controls were to have 48px+ targets, restrained chevrons,
no decorative art, and no module navigation before setup. The generated native
reference is 1585×992.

## Setup verification ledger

The implemented setup was compared using `view_image` against its reference at
the reference's 1585×992 capture size (1280px CSS viewport with proportional
pixel density), plus 390px phone and 1024×600 frame-sized layouts.

| Comparison | Result |
| --- | --- |
| Copy and hierarchy | Setup title, description, field labels, profile choice/helper and primary action match. Account name and suggested time zone are real state. |
| Composition | Same inset shell, compact header and open centered 640px form. Initial excessive vertical offset was reduced. |
| Typography | Local Lora/Inter, explicit heading/field/control scales; primary button label enlarged to match. |
| Palette | Paper restored from a cool translucent cast to the reference's warm neutral; blue/cyan margin and quiet warm corner retained. |
| Controls and icons | Same soft field borders, chevron, house/person outline icons, terracotta action and rounded checkbox with keyboard semantics. |
| Responsive behavior | Phone layout stacks/wraps without horizontal overflow; frame controls remain accessible by normal scrolling. Long valid household names wrap. |

No material setup mismatch remains. Login, pending, conflict and empty-home
states extend the same system for required flows; full module navigation waits
until those modules have real destinations. The checkbox retains native input
semantics with explicit visual styling. Screenshots and temporary browser
fixtures stay outside committed source.

## People/settings extension verification

M1b extends the accepted system to ordinary household administration screens;
no new visual identity or generated bitmap UI is introduced. Checked real
rendered screenshots with `view_image` at 1280×900, 390×844 and 1024×600 viewport
sizes (full-page captures where scrolling is needed).

| Comparison | Result |
| --- | --- |
| Palette/surfaces | Same warm paper, sky margin, forest ink and terracotta action. Paper now contains the final section's spacing on tall pages. |
| Typography | Local Lora headings and Inter controls; administration headings use a compact 40px/32px scale. |
| Composition | Open centered column, thin row separators, clear people action; no additional nested card scaffolding. |
| Controls/copy | Real labeled inputs/radios, explicit save/archive actions and retained-draft conflict notice with recovery link. |
| Account/person distinction | Signed-in account stays in the header; separate attribution navigation and selector explains its scope. |
| Responsive behavior | Navigation wraps on phones, action stacks, names can wrap, frame uses normal scrolling; no horizontal overflow or content outside the shell. |

The three working destinations are now linked. Full module navigation still
waits for real module screens. No material mismatch with the approved shared
system remains; physical frame/browser support is a later pilot check.

## Devices extension verification

M1c uses the existing open form column, paper/sky palette, local Lora/Inter,
terracotta actions and native radio/checkbox controls. Screenshots reviewed at
1280×900, 390×844 and 1024×600 cover pending matching codes, approved layout
preferences, retained conflict choices and administrator device lists. Matching
codes remain readable; 80-character names wrap; navigation and controls stay
inside the paper shell with ordinary vertical scrolling. Automatic/personal/
shared-display preferences preserve responsive behavior. Personal layout caps
the shell width; shared display enlarges navigation and household typography.
No material mismatch with the accepted system remains. Screenshots and fixtures
are kept outside Git; physical-frame readability remains a pilot check.

## Today implementation verification (M1d)

Accepted spec: `design/today-concept-v1.png`, 1586×992 pixels. Final comparison
used `view_image` on that concept and the latest Chromium screenshot at exactly
1586×992, plus 1280×900, 390×844 and 1024×600 captures. The entire primary ready
composition fits the native viewport; optional demo controls follow below it.
All rendered text and controls are real HTML, CSS and SVG. The normal page
contains no invented household/provider data.

| Comparison | Concept evidence and rendered result |
| --- | --- |
| Copy | Today/Calendar/Chores/Shopping/Weather/Sports, Wednesday December 2, Demo household, Boston conditions/hour values, three named agenda rows, due/store totals and two abbreviation-only matchups are retained. Above-fold copy diff has only the intentional additions listed below. |
| Layout | Same wide weather band, open agenda on the left, grouped chores/shopping on the right, shared separators and bottom sports strip. Preview controls were moved below the composition instead of pushing it down. |
| Typography | Existing local Lora headings and Inter controls, forest ink, 34px date/42px major headings at native size, large temperature and time-aligned agenda rows. Personal-layout person labels were reduced to prevent mid-word wrapping. |
| Palette | Existing warm paper #f6f4ee, sky edge, forest text and terracotta counts/actions. Blue band uses the standalone generated backdrop without a color overlay. |
| Icons and asset treatment | Code-native 1.75px outline navigation/settings icons; partly-cloudy symbols and abbreviation marks. Standalone cloud texture is the only new raster; the concept bitmap is never served. No licensed team/provider logos. |
| Spacing and containers | Same open row/separator model, highlighted first agenda row and quiet person circles. No nested feature-card grid. Native preview heading/band alignment was tuned against the reference. |
| Responsive and interaction | Phone navigation becomes a 3×2 grid and summaries stack; frame uses compact type/rows and ordinary scrolling. Personal layout respects its capped shell on a wide viewport. All device layouts, module anchors/focus, Settings Escape dismissal, draft preservation and long names pass. |

Intentional copy/workflow extensions come from the existing account/device
requirements and the M1d contract: explicit account-aware attribution and Settings
utilities; source/timezone/as-of labels; `(demo)` provider marking; honest
not-connected/unavailable/confirmed-empty states; and optional explicit-submit
preview state controls. The reference Household control opens the established
attribution picker, while account sign-out and administrative destinations live
in Settings. Module links jump to actual summary anchors until M2–M4 supply full
screens. The fixed demo clock is labeled as page/sample time and never ticks.

The above-the-fold copy audit found no unexplained additions, omissions or
renaming. No material unexplained mismatch remains. The implementation was
faithfully verified against the accepted design with these explicit functional
extensions. Physical-frame readability/performance remains a pilot check.

## Weather implementation verification (M2)

Reference: `design/weather-concept-v1.png`, generated with built-in Image Gen on
2026-12-02 at **1505×1045**. This coordinated full-screen weather concept uses
the approved Today paper/sky system and fictional Boston data. The brief asked
for Weather selected in the established navigation; Demo weather; Boston,
Massachusetts; Wednesday, December 2, 9:40 AM EST; units, refresh and Weather
settings controls; a compact 42° partly-cloudy band with separate model/retrieval
times; a next-24-hour rail; five initial daily rows with ten-day expansion;
six model metrics; independent official alerts and modeled CAMS air quality;
explicit-load observed CONUS radar; and provider attribution. It excluded
marketing, new modules, provider logos, fake live claims and bitmap UI controls.

Compared the reference and latest Chromium screenshots using `view_image` in
the same QA pass at the native **1505×1045** viewport. Also checked 1280×900,
390×844 and 1024×600, plus automatic/personal/shared-display device layouts.
The Browser plugin was not available; existing Playwright and system Chromium
provided screenshots, DOM assertions, console checks and interaction evidence.

| Comparison | Reference evidence and rendered result |
| --- | --- |
| Copy/order | Weather, Boston, Demo weather, hourly, daily, current model metrics, official alerts, air quality, observed radar and sources retain their order. Above-fold differences are explicit functional extensions below. |
| Layout/density | Wide current band, horizontal hour rail, open daily/metrics columns, independent safety row and radar strip match. Initial native composition was about 250px too tall; compact wide-layout spacing now fits the primary composition and sources within the reference viewport. |
| Typography | Local Lora headings/temperatures and Inter UI, forest ink and readable explicit control scales. Phone labels stack; personal layout keeps its capped shell. |
| Palette/artwork | Same warm paper, blue sky margin, terracotta controls and generated cloudy blue band. Corrected the band crop to retain the subtle cloud texture at desktop height; no overlay or bitmap UI. |
| Icons/ranges | Consistent outline navigation, sun/cloud/rain/wind/solar glyphs and chevrons. Fixed missing daily colored ranges with a static SVG gradient using explicit user-space coordinates. |
| Containers/spacing | Thin row separators and open two-column composition, without extra nested cards. Native padding was tuned while keeping 44px controls and daily disclosures. |
| Responsive behavior | Phone sections stack; the rail scrolls horizontally inside its container. All three saved layouts stay inside the shell at phone/frame/native sizes; ordinary page scrolling exposes lower content. |

Intentional copy/workflow extensions required by the product contracts: explicit
**Use units** submission, automatic-unit labeling, account/device-aware header,
current/selected-hour context, full source-valid/retrieved timestamps and time
zones, `(demo)` marking, air-quality details, native daily disclosures and
optional preview state controls. **Refresh view** in the read-only preview
replaces a provider-refresh button. Model UV uses a numeric value; canonical WMO
condition labels and deterministic demo precipitation values take precedence
over illustrative concept values. The same established glyph family represents
precipitation as rain. These are deliberate data/interaction extensions, with
no unexplained above-fold copy or composition changes.

Verified city search/save, independent browser units, hour/day selections,
ten-day expansion, native detail state, focus/rail/page-scroll retention, real
Today data, member/device denial of administration, shared demand-loaded radar,
two-tab settings conflicts, cross-location fragment rejection, six fictional
states and independent stale/hard expiry without network traffic. Conservative
wall/monotonic clocks handle suspend, rollback and restored DOM. No JavaScript
links/forms also work. Page identity, nonblank content, no framework overlay,
console health and interaction checks pass. No material unexplained visual
mismatch remains; the implementation was faithfully verified against the
coordinated design. Physical-frame browser/readability/performance and a new
container build remain unclaimed.

Screenshots and temporary scripts/fixtures stay outside Git. The concept is a
design reference only, never a runtime asset or actual household data.

## Standalone weather artwork

Final runtime asset: `public/images/weather-sky-v1.webp` (14 KiB), generated using
the built-in Image Gen tool, then converted to WebP for local delivery. The
accepted concept was a style/palette reference only, never an edit target or
runtime asset. The original generated PNG remains in Codex's generated-images
directory; the project references only its own WebP. Responsive cropping keeps
the blue field readable and brings subtle clouds into the compact band.

Exact generation prompt:

> Create a standalone reusable background image asset for a compact weather summary band in the supplied Homebase UI reference. The reference image is STYLE/PALETTE ONLY, not an edit target and not runtime UI. Output just a clean wide landscape strip of calm muted slate-blue sky (#4b7b99 to #658fa5) with subtle soft low-contrast white-gray fair-weather clouds concentrated along the lower half, naturally softly blended, open blue negative space across the upper half. Flat frontal sky, no horizon, no ground, no sun disk, no glow, no dramatic weather, no landmarks, no icons. It must support white text across its entire surface, readable even without extra tint. NO TEXT, NO LETTERS, NO NUMBERS, NO UI, NO borders, NO mockup. Wide landscape banner aspect ratio about 6:1 if possible; otherwise wide landscape evenly covering crop for a 1500-by-125 weather band. Faithfully match the subdued cloudy blue band in the reference. Production background texture, soft photographic clouds, restrained lighting.

## Generation prompt

Create a high-fidelity complete desktop app screenshot design concept for
Homebase, the next version of a private household homepage, at approximately
1280x800 landscape aspect. The supplied screenshot is a REFERENCE ONLY showing
existing Home HQ information architecture, NOT an edit target and NOT a runtime
asset. Design a polished new interface suitable for a shared kitchen display and
personal computer, implemented with Go HTML templates, htmx, CSS and small
JavaScript modules. No React requirement. Preserve the reference's calm
practical household character: an atmospheric pale blue day sky showing through
a narrow outside margin; one lightly translucent warm-paper (#f6f4ee)
application shell; crisp dark forest/ink text, terracotta action accents,
Lora-like serif section headings and clean Inter-like sans-serif controls. No
backdrop blur needed. Refine hierarchy, whitespace, and organization without
giant clock/hero, nested card grids, analytics, marketing copy, invented metrics,
or unrelated product areas. All text and interactive controls will be code-native
in implementation, never a screenshot UI. No logo illustration needed.

Show the entire primary Today screen, not a cropped header. Header: left-aligned
accessible navigation for Today (selected), Calendar, Chores, Shopping, Weather,
Sports; right side household/person selector labelled Household, small 9:40 AM
clock, Settings control. Keep text and hit areas readable; use restrained
consistent 1.75px outline icons only where useful. Use a compact date line
'Wednesday, December 2' and clearly visible modest 'Demo household' indicator so
sample content is never mistaken for real household data.

Below header show a wide compact weather band with 'Boston', '42°', 'Partly
cloudy', 'Feels like 38°', 'High 46° · Low 34°', and a subtle next-hours forecast
'10 AM 42°', '11 AM 44°', '12 PM 46°', '1 PM 45°', plus 'Updated 9:35 AM' and
'Open-Meteo'. Weather band has a subtle slate-blue sky with light cloud motif but
stays compact, not a marketing hero. Next main region: generous left agenda under
'On the calendar' with '3 events', time-aligned rows '10:00 AM Morning walk'
with 'Community park' and Alex initials, '3:00 PM School pickup' with Jamie
initials, '6:30 PM Family dinner' with Household. Right side quieter grouped
'Chores' summary with '4 due today', rows 'Alex 2', 'Jamie 1', 'Household 1', and
'Shopping' summary with '6 needed', rows 'Market 4', 'Warehouse 2'. Prefer open
rows, thin separators, 48px targets and restrained purposeful framing, not many
small boxes.

At bottom a balanced 'Sports today' strip with two compact matchups using simple
abbreviation marks rather than fake licensed logos: 'BOS vs NYK' / '7:30 PM' /
'NBA', and 'BOS vs TOR' / '8:00 PM' / 'NHL'. No fake live status or score. All
these sample labels must be legible and spelled accurately; no filler text, no
arrows in action labels. Composition should fit one complete landscape screen
with deliberate margins, a stable shared layout, obvious navigation and
excellent readability. This is a UI concept for the household app itself, not a
landing page. Maintain coherent components and spacing that can later adapt to
1024x600 frame and 390px phone widths.

## Sports implementation verification (M3)

Reference: `design/sports-concept-v1.png`, built-in Image Gen, **1520×1034**.
The brief specified the approved paper/sky/Lora/Inter shell, Sports selected,
Demo sports, fixed Wednesday December2, eight league choices and Following,
date/All-Live-Favorites controls, grouped live/upcoming/completed open rows,
initial-only team marks, five fictional NBA/NHL/NFL/MLB games, Explore a league,
standings/team schedules and source attribution. It excluded marketing, new
modules, licensed logos, betting, tickets, notifications and bitmap controls.

Lead compared this concept and final Playwright/system Chromium screenshots
with `view_image` in the same QA pass at native **1520×1034**, plus desktop
1280×900, phone390×844 and frame1024×600. The Browser plugin was unavailable;
existing Playwright/system Chromium supplied DOM/console/interaction evidence.

| Comparison | Evidence and rendered result |
| --- | --- |
| Copy/hierarchy | Sports/Demo sports/date, Following/eightleagues, All games/Live/Favorites, group counts, five fictional matchups and Explore actions retain their order and meaning. Above-fold differences are the explicit functional extensions below. |
| Layout/density | Same open, aligned matchup rows and warm group strips; no nested card grid. Primary groups/exploration/source footer fit the native viewport; optional demo controls follow below. |
| Typography | Local Lora headings and Inter controls, bold aligned scores, explicit control/caption scales and readable wrapped team names. Detail dates and standings headings follow the same system. |
| Palette | Warm paper, sky margin, forest ink, terracotta actions, muted teal demo marker and quiet sage team initials match the coordinated sports concept. |
| Icons/assets | Existing outline navigation, real SVG chevrons/refresh/settings and restrained favorite stars. Text initials replace team logos; no remote image downloads or screenshot UI. |
| Spacing/containers | Thin separators, consistent row columns and 44px controls. Long schedule dates wrap and tables scroll within their own container on narrow screens. |
| Responsive behavior | Phone matchups become readable two-team rows; league navigation wraps. Automatic/personal/shared-display layouts keep content inside the shell at native, phone and frame sizes. |

Intentional extensions: retain the established global account/device navigation
rather than adding the concept's extra Homebase wordmark; explicit **Go** date
submission, **Load data** job demand, independent **Saved source status**, full
household time zones/retrieval/event dates, MLB attribution and optional preview
controls. Native date input formatting follows the browser locale. These are
required workflow/data contracts, with no unexplained above-fold copy changes.

Functional proof includes saved following/favorites, local catalog filtering,
ordinary date/filter/league navigation, six supported standings, partial listed
schedules, actual-date details, newest-source selection, context-preserving back,
CAS drafts, account/device authority, dirty-form htmx update, independent source
failure/expiry and no browser polling. Local game-group labels/counts retire
with stale/expired payloads. Ordinary no-JavaScript controls remain usable. The
page-identity/nonblank/overlay/console/screenshot/interaction checks pass. No
material unexplained visual mismatch remains; the implementation was faithfully
verified against the coordinated concept. Actual physical-frame/browser and
container-rebuild evidence remain later pilot work.

Final screenshots and disposable fixtures stay outside Git. The concept is a
reference only, never actual household data or a runtime UI bitmap.

## Calendar, Chores and Shopping concepts

`calendar-concept-v1.png` (1528×1029), `chores-concept-v1.png` (1528×1029) and
`shopping-concept-v1.png` (1532×1027) were generated with Image Gen for this app.
They extend the accepted cream paper/sky, Lora/Inter and forest/clay direction
into one desktop screen per module, using only fictional Alex/Jamie/Household
records and stores. Calendar/Shopping references use the prior generated app
concept, not household screenshots. An initial multi-panel Chores draft was
rejected; only the single horizontal-navigation concept is retained.

Implementation keeps the established shell/icons/fonts and readable native HTML
controls. Preview mutations are disabled or omitted, Any store consistently
means unassigned, and actual creator/picker/unknown-time metadata is explicit.
Phone/frame layouts and scrollable dense calendars/charts extend the desktop
concepts. Runtime evidence screenshots remain outside Git.
