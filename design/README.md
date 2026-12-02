# Homebase interface concepts

`today-concept-v1.png` is a proposed Today screen generated with the built-in
Image Gen tool on 2026-12-02. The user approved this direction. It is a design reference,
not an application asset or a representation of live household information.

Reference: Home HQ's `docs/screenshots/today.jpg`. The concept preserves its
household agenda and weather/paper character while adding the planned richer
weather and sports summaries. It contains fictional demo content.

`setup-concept-v1.png` extends that approved system to first-run setup. The
implementation uses real HTML controls and locally served Inter/Lora fonts;
neither concept image is served as application UI. Today composition is a later
M1 slice; the current home state is intentionally empty after setup.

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
