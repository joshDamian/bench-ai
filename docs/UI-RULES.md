# UI rules

Status: in force from 2026-12-13. Every rule here is a mistake Joshua corrected in the Lab redesign (session 12fd90fb). Each one names the check that catches it. `sh .bench/ui-check.sh` runs every check and answers 0 (passed), 1 (a defect it names) or 2 (it could not look). A UI change is not done until it passes, on every client it touches.

The approved design lives in `Design-brief.md` (Home, a System, Conversations, the composer) and in the mocks in the session reports (`home-options-v2.html`, `system-page-v2.html`, `home-options.html` for the composer states). This file is the part of it a machine can hold.

## 1. Words a person reads

**R1. No Bench term on screen.** The API's words stay in the API, the manifests and the code. The screen uses words a newcomer knows:

| Never on screen | Say instead |
|---|---|
| Lab (as a place name) | Home |
| System (as a label on Home or a page) | no word: the area headings and rows show it; "automation" where a noun is needed |
| Unit, Resource | no word; "knowledge" for a resource |
| Promise, kept, broken, at risk | Check, passing, failing |
| Part, observed | Job; "runs outside Bench" |
| Operator, "Ask the operator" | "Ask <name>" (a live System); "manager" only where a noun is needed |
| Draft | Not live yet |
| Project (on Home), Ships | Code; "runs from this code" |
| Runbook | Notes |
| Manifest | "its file" |
| Inbox | none: "Needs you" on Home is the inbox |

*Check:* `ui-lint` scans every string literal that reaches the screen in Swift, Kotlin and the web views for these terms (`.bench/ui-terms.json`). A literal that must keep a term (a debug link, an accessibility id) carries `ui-lint: allow <term> <why>` on its line.

**R2. The screen is not a mirror of the API.** No file path, check summary, raw count ("780 of 780"), part key, id, commit, branch, pid or JSON key in screen text. Every line is a product decision written in the person's words. When the words need a fact the API lacks, the API changes (as `pulse` did).

*Check:* the spec tests assert that no text any state produces contains a form from `r2_runtime` in `.bench/ui-terms.json` (raw server text such as a provider's "run CLAUDE_CONFIG_DIR=… claude" reason, which no source scan can see). `ui-lint` flags screen text built from the raw fields in `.bench/ui-terms.json` (`result.summary`, `facts`, `path`, `key`, `passes`, `failures`, `commit`, `git_hash`, `pid`, `manifest`, part keys used as a title without `title`). The System page's "Show its file" and a job's sheet are the only places a path may appear, and only behind a tap.

**R3. Say it once.** A fact appears in one element of a screen. No summary sentence that counts the sections below it; no count badge on a list the person can see; no line under a title that repeats the title ("Running" under "The caller watcher is running"); no problem said in the state line, the card and the check at once.

*Check:* the screen spec (`HomeSpec`, `SystemSpec`, `ConversationsSpec`) lists every text element with the fact it carries; the exhaustive state test fails when two elements carry the same fact, and when a secondary line contains its title's words.

**R4. A newcomer understands it without help.** Icons are the standard ones (the gear is Settings, never a sun). An icon without a word has an accessibility label. The cold read (§5) is the check.

## 2. What each screen must hold

**R5. Every option, every state, the same essentials.** Home always offers: what needs you with its actions, the busiest automations with "All automations · N" (every one, by area, a tap away), Not live yet (a line when there are any), Apps with "All Apps · N", Code and knowledge with "All code · N", search, settings, and the composer (Design-brief.md, "One rule for every section"). A missing essential in one state is a defect even when another state has it.

*Check:* the exhaustive spec test asserts each screen's required elements in every state of its domain.

**R6. One primary action, with the right words.** A live System: "Ask <name>" (the composer set to it, nothing sent). A System that is not live: "Set it up". A conversation that waits for the person: its own Allow / Deny. Never "Fix with Bench", never "Ask the operator", never a button that sends words the person did not write.

*Check:* the spec test asserts exactly one primary action per state and its label.

**R7. Conversations are kept and closed, never lost.** An open conversation is the first thing on its System's page, with what it waits for and its last words; the composer replies to it and "+" starts a new one. Closing archives it; closed ones stay listed, quieter, with Reopen.

*Check:* spec test over conversation states (none, running, waiting for you, done, closed).

## 3. Each device is its own design

**R8. Design for the device, never rescale.** The phone visit is short: the first screen answers it whole and depth is one tap (sheets, tiles, the "…" menu). The Mac has width: two columns, a reading pane, hover. Same facts, different arrangement; neither is the other shrunk or stretched.

*Check:* the rendered layout check (§4) holds each device to its own first-screen list.

**R9. What needs the person is in the first screen.** On the phone (390 × 844 points) and the Mac window (1280 × 800), the needs card, the state line and the primary action sit above the fold and are not covered by the floating composer.

*Check:* (an element that is part of the composer, such as its Start button when Start is the page's primary, declares `part_of` the composer and must lie inside it; nothing else may touch the composer) the rendered layout check reads element bounds from the running app (Android: uiautomator; Mac: the accessibility tree via `bench://`; web: the design gate) and fails on an essential below the fold or overlapped.

*Check (sheets):* `ui-lint` flags an Android `ModalBottomSheet(` whose arguments have neither `Modifier.statusBarsPadding()` nor `windowInsets`/`contentWindowInsets` that include `statusBars` (rule `sheet-status-bar`). A full-height sheet otherwise draws its content under the status bar.

**R10. Nothing clipped, nothing wrapped that should not.** Button labels are one line. Names may truncate with an ellipsis, never mid-word without one.

*Check:* rendered check for text that overflows its bounds; source check that buttons set one line.

## 4. Visual quality

**R11. Tokens only.** Colour, size, space and radius come from the theme (`web/app.css`, `Theme.swift`, the Compose theme). No hex colour, no raw point size in a view.

*Check:* `ui-lint` flags hex colours and `Color(0x…)` / `Color(red:…)` / numeric `.font(.system(size:))` / `fontSize = N.sp` outside the theme files.

**R13. One token system, one look for controls.** Every screen uses the app's own theme (`ui/theme` on Android, `Theme.swift` on the Mac, `app.css` on the web); no screen brings a palette, radius or type scale of its own, and a mock's colours are never the source. The primary action is the theme's accent (blue) with the on-accent text, shaped as a capsule, the same as every existing primary in the app. Secondary actions, chips, pickers, segmented selectors, suggestion and filter pills are capsules in theme colours. Cards and groups use the theme's card radius. (Corrected 2026-12-13: new screens used a near-black, rectangular primary from the mock while the rest of the app is blue and rounded.)

*Check:* `ui-lint` flags a colour, radius or type object defined outside the theme folder, a near-black or text-coloured fill on a button, and a button, chip or picker drawn with a corner radius other than a capsule.

**R14. Same fact, same words, on every device.** Layouts differ by device (R8); the facts and their words do not. A check's sentence, a status word ("Answered"), a time ("today 13:25"), an App's colour (its tint from `appTints`, chosen by the App's position in the alphabetical list of all App slugs, so up to six Apps never share a colour), the notes' title and the composer's placeholder read the same on the phone and the Mac. (Corrected 2026-12-13: a cold read found different App colours, "Finished" against "Answered", and shortened check sentences on the phone.)

*Check:* the App tint function has the same unit test on both clients (the four real slugs give 0, 1, 2, 3; any six slugs give six tints); the cold read compares the two devices' screenshots and lists every fact worded differently.

**R15. Typography carries hierarchy by size, colour and space; weight is rare.** Only the token weights (regular 400, medium 600, bold 650 in `design-tokens.json`) and the token sizes (xs 11 to 2xl 28) are used, through the theme. Regular: all body text, sentences, values, secondary lines. Medium: an item's name (row, card, App) and button labels, and small muted section labels. Bold: the page title only, once per screen, in the theme's title face. Never bold a state line, a cause, a sentence or a number; a state is shown by colour and icon. At most two weights in one card or row. (Corrected 2026-12-13: new screens used bold or semibold about 95 times against 4 regular, SwiftUI `.bold` (700) instead of the token 650, and off-scale sizes 36, 22 and 16.5.)

*Check:* `ui-lint` flags any font weight or size that is not a theme token outside the theme files (`.bold`, `.semibold`, `.heavy`, `FontWeight.Bold`, `FontWeight.SemiBold`, numeric sizes). The spec tests give each text element a type role and fail a screen with more than one bold element, or a sentence/value/state role set heavier than regular.

**R12. Premium, not merely correct.** A screen with no defects is the floor. The design review (a model of another family judging the screenshots, then Joshua) is the bar; the mocks above are the reference.

## 5. The checks

| Check | Catches | How |
|---|---|---|
| `ui-lint` | R1, R2, R11, R13 | Source scan of Swift, Kotlin and web views; fast; runs on every change |
| Screen specs | R3, R5, R6, R7 | Each screen is a pure function from state to an ordered list of elements; the test walks the whole state domain (health × live/not × paused × conversation × empty/full), so it is exhaustive for that domain, not a sample |
| Rendered layout | R9, R10 | The running app at fixed sizes; element bounds asserted |
| Cold read | R4, R14 | A fresh agent sees only the screenshots and marks every word clear, guess or no idea |
| Design review | R12 | `bench:design-review`, then Joshua |

`.bench/ui-check.sh` runs `ui-lint`, the spec tests of each client and, when a device is reachable, the rendered checks.
