# Design brief

**For:** the one person who runs Bench on their own machine or VPS and drives it from a laptop or a phone. They arrive in Settings to change one thing and leave: the model new sessions start on, a provider to switch on or test, a phone to pair, notifications for this device, a restart after an update. **Core action:** run Claude sessions in tasks and land their work - Settings exists to shape how those sessions start. **Vibe:** quiet, dense, trustworthy - a tool, not a showroom (from `Design.md` and the themes' own descriptions).
**Shell:** the lab shell (below): a top bar over one full-width page - Back, Forward and where you are on the left; Search, Inbox and Settings on the right. No sidebar and no tabs. On a phone, a bottom bar - **Home · Inbox · Search · Settings**. Changed 2026-12-12 from the sidebar shell: the work is the Systems, and the agreed journey has no sidebar, no project rail and no chat list. The page-shell section that follows describes the old web shell until the web client moves to this one.

## View: the shell (every route)

**Job:** hold every view - the way between projects, tasks and sessions, and the frame each page's title and its one action sit in.
**Pattern:** `page-shell`. The shape is Bench's own and stays as it is; this brief only fixes the parts of it the other sections depend on.
**Primary action:** the shell has none of its own. It carries whichever view's one action is in the page-header's right corner, and the only action it owns is **Add project** in the sidebar's footer, which is a destination rather than a page's primary. That is why it is a quiet row and not a filled button: a filled button in the furniture would compete with the real one on every screen at once.
**Hierarchy:**
1. The page title (20px `--text-xl`, 650, the theme's `--font-title`) in `.page-header`, with at most one muted line under it - a path, a hostname, a "from *branch*".
2. The view's content, left-aligned to the title.
3. The sidebar: the product mark and `Bench` (16px, 700) with the theme pill in the same row, the "N waiting on you" link when there is anything, then one row per project with its active tasks and checkout sessions nested under it.
4. The sidebar's footer - Ask Bench, Dashboard, Add project, Settings - in `--muted`, marked with `--accent` and a `--surface-2` fill when current.

**The shell owns, and the views may rely on:** the 260px sidebar on `--surface-rail`; the bottom tab bar under 860px; the mobile topbar with its menu and back controls; the toast stack; the confirm dialog and the generic `Dialog`; the theme picker; and the `.page` column - `max-width:1100px`, padding `24px 32px 32px` on desktop and 16px on the phone.
**States:**
- **Loading:** the shell renders at once, with its real navigation, and only the content area is briefly empty while the store hydrates. A `Connecting…` gate covers the whole app only before the first paint of the shell, as `page-shell` asks.
- **Offline:** the connection is the shell's business, so the shell says so - a `--warn` `offline` badge beside the mark in the sidebar, between it and the theme pill. A view does not repeat it. The badge is for a line that has dropped, not for one still being dialled: a socket is closed until it opens, and on every load the shell paints before the first handshake answers, so the badge waits for a socket that was open and closed (or that closed after an attempt). Reading those few hundred milliseconds as `offline` is telling the person the server is gone when the server is the thing still being dialled - and it was, on any view whose own data took long enough to paint the shell first. The badge is the third thing in a header row that is 219px for 89 + 66 + 145, so in this state, and only in it, the theme pill gives up its name and becomes its colour dots - which still open the picker. A pill squeezed to "Q…" reads as a fault; a swatch reads as an icon, and the theme is not what a person needs to read while the socket is down.
- **Store error:** one `.notice-bad` above the view, inside the content area, so the navigation stays usable.
- **Happy path:** three or four projects, one with active tasks and a checkout session, a session running, one item waiting.

**Layout - desktop (1280):** `.shell` is a two-column grid, `260px minmax(0,1fr)`, full height. Sidebar `--surface-rail` with a `--line` right border, padding 16px/12px; it scrolls on its own. The content column is `--bg`; a project's folded head shows a status dot summarising its sessions, and every nested row is a link that ellipsises rather than wraps.
**Layout - phone (390):** under 860px the sidebar becomes a `min(300px,85vw)` drawer over a `--scrim`, opened from the topbar's menu button; the topbar is sticky, `--surface-rail`, with the current view's name and a back control on any screen that is not top-level. A bottom tab bar - Lab · Inbox · Sessions · Projects · Settings, icon over an 11px label, with a `9+`-capped badge - is pinned below, padded for the safe area, and shown **only on the five top-level screens**: a task or a conversation keeps the whole height and leaves by the topbar's back control. The scroller is padded so nothing ends under the bar.
**Avoid:** a second navigation on the phone that does the same job as the drawer; a filled button in the furniture; the tab bar on a conversation, where it would take a row from the transcript to say what the back button already says; a shell that is the same colour as the content with a border between them.
**Chosen, not asked:**
- *The tab bar is for destinations, not for tasks.* Five top-level screens is what fits a thumb; anything deeper is a place you were sent to, and a back control is the honest way out of it. This also keeps the composer off the bottom edge, where the keyboard arrives.
- *The sidebar footer holds Ask Bench, Dashboard, Add project and Settings rather than the top.* `page-shell` puts account and settings at the bottom of the sidebar; Bench's same four every time are what a person reaches for after the projects list, not before it. Ask Bench is not a sixth tab on the phone: five is what fits a thumb, and it is a place a person goes on purpose, which the drawer serves.
- *Emphasis in the sidebar is a fill plus an accent rule, never bold alone.* A folded project still reports on its sessions through a status dot, so folding is not the same as forgetting.
- *A button's label is one line.* A button is a thing you aim at, and one whose label wraps changes height as the text around it changes width, so the same control is 29px tall where the heading is short and 48px where it is long - which is how **New session** came to sit two lines tall on a phone with its plus stranded beside the lone word "New". Which element gives when two will not fit is settled by the box the button is in, never by the label.
- *The sidebar's theme pill names the theme; it does not preview it.* The header row is 219px of room for an 89px mark and this pill, and the longest theme Bench ships asks the pill for 145px. The name is what the pill is for, so it stays whole and the three colour dots stand down there - the sidebar they would sit on is already painted in the theme. Cut instead, `Quiet Temple`, the light default, read "Quiet T…" on every screen. Settings' own pill has the room and keeps its dots.
- *The picker's open panel follows its pill through a resize; it is not dismissed by one.* A window changing shape is not the person closing the picker. The panel is anchored to a pill that is still there, and it re-reads that pill's rectangle on render, so it is put back under it - on a rotation, on a dragged window edge, and when the browser grows the page to photograph it, which is what was losing it. A destination change is different: that moves the page out from under the panel and closes it.

## The lab shell (every client, changed 2026-12-13)

Approved in session 12fd90fb (`home-options-v2.html`, `system-page-v2.html`, and the composer states in `home-options.html`). The rules a machine checks are in `docs/UI-RULES.md`; read them before any UI work. Each device is designed for itself: the same facts, arranged for the screen, never one layout shrunk to fit another.

**Words:** the screen never says Lab, System (as a label), Unit, promise, part, operator, Draft, runbook, manifest or Inbox. It says Home, Check (passing, failing), Job, Notes, Not live yet, Code and knowledge, "its file", and "Ask <name>". The full table is `docs/UI-RULES.md` R1.
**Mac:** a top bar over one full-width page: Back and Forward, the crumb ("Home", "Home › Meme hunter", "Home › Meme hunter › Conversations"), Search (⌘K) and the Settings gear on the right. Nothing else. No sidebar, no tabs, no Inbox button.
**Phone (Android):** no bottom bar. Home's header holds Search and the Settings gear (the standard gear icon). Deeper screens have Back and their own "…" menu.
**Where the old places went:** the Inbox is gone (Home's Needs you holds everything that needs the person, in full); sessions belong to the System or Project they worked on, and search finds the rest; Schedules, Activity and the Dashboard are reached from Settings and search.

## View: Home (`#/`)

**Job:** in seconds: does anything need me, and act on it; open an automation or an App in one tap; tell Bench what to do next.
**Primary action:** the composer. Each Needs-you card carries its own action ("Ask <name>" and Details).
**Content, every state (R5):** Needs you (when anything does), Apps, every live automation grouped by area, Not live yet, Code and knowledge, search, settings, the composer. No summary sentence, no counts on visible lists, no machine chip (machines appear only when there are workers, by their real names).
**An automation's row or card:** the health glyph (a filled circle with a check, a filled circle with a cross, a dashed circle for not live), the name, and its pulse from the API (`pulse`): "Book reconciled 3m ago" when well, "Nothing new for 13 days" in the failing colour when not. Nothing else: no area on a row inside its area group, no part counts.
**A Needs-you card:** the problem as a headline ("Launch stream is silent"), "<name> · since <time>", one line per fact in plain words, then **Ask <name>** (primary) and **Details**. Two problems with one cause are one card.
**One rule for every section (2026-12-13, limits changed 2026-12-13):** Home shows what needs the person, then a short, busiest-first selection of each kind; each section ends with an entry that opens the full view of that kind. Search (⌘K, the search button) still reaches anything. The limits are the same on both devices: Apps at most 4, automations at most 5, code and knowledge at most 5, each then its "All … · N" entry (5, 6 and 6 in all). Pinned items come first in their section but count against its limit: with more pins than the limit, the first pins (oldest pin first) show and the rest are reached through "All … · N".
- **Needs you:** everything that needs the person: failing automations, questions from the gate, conversations waiting, and an automation that is not live yet but waits for the person's approval ("<name> is ready to go live", "Waiting for your approval", action **Set it up**; it is no longer listed under Not live yet). Order: problems, questions, waiting conversations, ready to go live. More than 3: the first 3, then "2 more need you" ("1 more needs you"), which opens **Needs you** (every card).
- **Apps:** pinned first, then the most recently opened on this device (a local time per App), then by name. An App that is paused (open while its automation is paused, stopped with it, or paused on its own) is not in that selection unless it is pinned. At most 4 (Mac four cards in one row, phone four rows). Then "All Apps · N" (N is every App), which opens **Apps** (every App, by name). The All Apps entry says once which Apps are paused, in place of a line on each: "Meme dashboard is paused", "Meme dashboard and Stitch board are paused", "4 Apps are paused" for three or more (names in alphabetical order). With no App paused it has no second line.
- **Automations:** pinned first, then failing, then waiting on a failing one, then the most recently active (the pulse's time), then paused. At most 5, pinned ones included (Mac cards, phone rows). Then "All automations · N" (N is every live automation), which opens **Automations**: every automation grouped by area, with capsule filter chips for the area ("All areas", Money, Work, ...) and the state ("Any state", Failing, Waiting, Passing, Paused, Not live yet).
- **Not live yet:** one quiet line, "3 not live yet", which opens Automations filtered to Not live yet. No dashed cards on Home. None: no line.
- **Code and knowledge:** at most 5 cards in all, code and knowledge together: the pinned projects first, then only the projects doing something (a change that fails its checks, waits for review or is in progress, Bench working in it now, or worked on in the last 7 days), busiest first, then the knowledge, each saying what uses it. A code card's line says what runs from it ("Runs Meme hunter"), or nothing; its footer says its activity ("1 change waits for your review", "Worked on 3h ago"). No sentence is the same on every card. Then "All code · N" (N is every project), which opens the all-code list. When no project is doing anything, only that entry shows (with the knowledge).
- **The "All" entries** show whenever their kind has at least one item, even when nothing is hidden, so the full view is always one tap away.
- **Pinning:** an App, an automation or a code project can be pinned to Home from its menu: "Pin to Home" / "Unpin from Home". A pinned item comes first in its section and counts against its limit (the rule above). Pins are kept on the server (`GET /api/v1/pins`, `POST /api/v1/pins` with `{kind: "unit"|"project", id, pinned}`), so the phone and the Mac show the same; a server without pins (404) has none.
**An App whose automation is paused (2026-12-13, Home changed 2026-12-13):** on Home a paused App is said once, in the All Apps entry (above), on both devices. A paused App that is pinned still shows on Home, with the small pause mark on its icon and its usual line (what it belongs to); it is not faded. In the **Apps** view each App keeps its own words: kept open, a small pause mark on its icon and the line "Meme hunter is paused" (in place of what it belongs to), and it opens as usual; stopped with its automation, the tile is quieter (icon and name faded), carries the same pause mark and says "Paused with Meme hunter". The words are the same on both devices.

**Phone (390 × 844): Pulse.**
1. Header: the date in small muted text over the greeting ("Good morning", 30pt bold); Search and Settings as 38pt round icon buttons on the right.
2. The Needs-you card(s), full width.
3. **Apps** (option D in `mobile-app-cards.html`, 2026-12-13): one inset group of full-width rows, like the automation rows: a 32pt App icon (its colour and initial), the name (medium, one line), one regular muted line under it with what it belongs to ("Hyperliquid trader", "On its own"), a pin mark when it is pinned, and a chevron. Names and lines read whole; only a long one ends in "…". At most 4 rows, then the "All Apps · N" row, whose second line names the paused Apps (the rule above).
4. One inset group per area (heading in small muted text, rows 62pt with a chevron), then **Not live yet**, then **Code and knowledge** (the rule above: at most 5 rows, code and knowledge together, then "All code · N"). The full views (Needs you, Apps, Automations, All code) are pages pushed from Home, with Back.
5. The composer is a floating pill above the content (56pt, "Tell Bench what you need…", a microphone at its right end while empty). Tapping it raises the composer sheet (below). Content scrolls under it with a fade.

**Mac (1280 × 800): Gallery.**
1. Centred: the date, "Good morning" (36pt bold), the composer (720pt wide, multi-line, "+", "/ for commands", the model chip, **Start ⌘↵**), and three suggestion chips drawn from the lab's state (the first names the problem when there is one; "Set up something new" otherwise).
2. **Needs you**: one wide card per problem, the actions on the right.
3. **Apps**: at most four cards in one row (the rule above), each a 48pt icon, the name and what it belongs to (a paused one keeps its pause mark on the icon, no pause line); then the "All Apps · N" card, with the same paused line as the phone.
4. **Automations**: one grid of three columns, at most five cards (the rule above), then the "All automations · N" card. A card: the glyph (and **Ask** on hover), the name (16.5pt semibold), its purpose in two muted lines, and a footer with the pulse on the left and the area on the right. Hover lifts the card.
5. The quiet "N not live yet" line, then **Code and knowledge** (at most 5 cards, code and knowledge together, then the "All code · N" card), in the same grid. The full views open in place of Home, with Back.
6. Dropping files anywhere on Home attaches them to the composer ("Drop to start a request with 2 files").

**States:** loading paints the last snapshot; empty lab says so and fills the composer with "Find what already runs on this machine and add it"; all well removes Needs you and changes the suggestions; a failed read keeps the snapshot with a notice.

## The composer (Home, a System, a conversation)

**Phone:** the pill opens a sheet with the keyboard: the text, attached files as thumbnails or file cards with their size and a remove button, then the tools: **+** (Photos, Camera, Files, Paste), **/** (commands), the microphone (Talk), the model chip, and send. Set to a System, its name is a chip at the top ("Meme hunter ×") and three suggestions sit under the text; a suggestion fills the text and sends nothing.
**Mac:** one box that grows with the text. Files sit above the text as chips (from **+**, a drop, or ⌘V of a picture). **/** opens the command list, filtered as you type, ↑↓ and ↵. The model menu groups models by provider, the default marked; a provider that is not ready stays listed with why and its fix.
**Commands on Home:** /ask (talk to one of your automations), /fix (names what is failing), /new (set up something that runs on its own), /code (change code in a project, on its own branch), /pause, /open (an App), /search. Inside a session, "/" keeps the agent's own commands.
**Model fallback:** when the default cannot run, the chip shows the model that will, in the accent colour, and one line under the box says why ("Claude is not signed in on this server, so this runs on DeepSeek."). When nothing can run, Start is off and the line says how to fix it; the words stay.

## View: a System (`#/u/:id`)

**Job:** is it all right and if not why; talk to it; what it is made of; what happened and what it knows; the rare actions.
**Primary action:** "Ask <name>" for a live System (the composer set to it); "Set it up" for one not live; when a conversation is open, that conversation.
**Words:** checks say their own sentence and what was seen ("No new activity for 13 days" on the failing one, "Passing for 16 hours" on the others); jobs use their `title` from the manifest (falling back to the key, capitalised), how often they run ("Every 2 minutes", "Always on") and Running or Stopped; a job that spends money is marked "Spends money". The problem is said once: the state line says what and since when, the failing check holds the evidence, and the cause card gives only the cause and what Bench can do ("Its stream job has stopped. The job runs outside Bench, so Bench cannot restart it.").

**Phone: one screen.**
1. Back ("Home") and the "…" menu (Pause…, Resume, Show its file, Archive…, Restore).
2. The name (30pt bold); the state line in the problem's colour; the cause in one or two lines; then **Ask about this** (primary; fills the composer, sends nothing) and the App it owns as a tonal button with its icon.
3. An open conversation, when there is one: a card with its state ("Waiting for you"), its title and the agent's last words; tap to open. "Ask about this" goes away.
4. One health card: the checks as single lines with their glyphs (the failing one in the failing colour), then the jobs as chips (the stopped one red). Tapping a chip or a check opens a sheet with what it is, how it runs, its check and what Bench can do.
5. Four tiles in a 2 × 2 grid: **Conversations** (with a badge when one is open), **History**, **Notes**, **Cost and details**. Each opens its own screen.
6. The pill: "Ask <name>…" or, with a conversation open, "Reply to <name>…" with a "+" for a new conversation.
Everything in 1, 2, 4 and 5 fits above the pill without scrolling (R9).

**Mac: two columns.**
1. Header: the state line, the name (36pt bold), the purpose; on the right **Open <App>** and "…".
2. An open conversation as a slim strip ("Waiting for you", its title and last words, **Open**), then the composer set to the System (it starts another conversation when one is open) with suggestions.
3. Main column: the cause card, **Checks**, **Jobs** ("Run outside Bench. Bench watches them and tells you when one stops." when they are observed), **History** by day with who did it.
4. Side column: **Conversations** (open and done, then "N closed"), **Notes** (first lines, Open), **Cost** (today, this week, limit), **It uses**, **About** (area, code, restarts and changes "Ask you first") with Pause…, Show its file, Archive….

**Not live yet:** the state line "Not live yet", the purpose, a card "To go live, it needs": something to run, a check that it works, your yes; **Set it up** (header on Mac, in the card on the phone); the composer says "Tell Bench how it should work".
**Paused:** Resume is the primary; the person's reason is quoted; each check says "Not checked while paused".
**The pause sheet (Pause…):** "Pause <name>", what a pause does to it in one line, and the reason field ("Why, for its history (you can leave it empty)"). When the System has Apps, a choice follows, every time: the label "Its App" (or "Its Apps"), the App names ("Meme dashboard"), and two capsules, **Keep open** (the default, selected) and **Stop it too** ("Stop them too" for more than one). One muted line under it says what the chosen one does: "Meme dashboard stays open and says Meme hunter is paused." or "Meme dashboard stops too, and starts again when you resume Meme hunter." It sends `apps: keep` or `apps: stop`. A System with no Apps shows no choice. Pause is the one filled button; Cancel is tonal.

## View: Conversations (`#/u/:id/conversations`)

**A conversation is a session.** Opened, it is drawn by the session's own thread and composer on both devices, never a copy: streaming text, tool steps and the working strip, the request for a yes as any session asks it (Allow, Allow for this session, Deny), and the full composer (attach, @ files, / commands, model and effort, Stop while it works). What is its own: its state in the same words as its row (Working, Waiting for you, Answered, Stopped with an error, Closed), following the session live; "Reply to <System>" in the composer; **Close conversation** / **Reopen**; and a closed one read-only, with a note where the composer was.
**Phone:** a screen grouped Open, Done, Closed, newest first; swipe a row to close; a closed row is quieter and says where its result went; tap opens the session screen, whose header says the state and the System ("Working · Meme hunter") and whose menu has Close conversation or Reopen in place of Archive.
**Mac:** the list (search, Open, Done, Closed; Close on hover) on the left and the selected conversation on the right: its state and when it started, **Close conversation**, then the session view embedded under that header, in the session's own column; under the first message, "Started from its notes, 3 checks and 20 events" (from the session's `unit_context`). The model and effort are the composer's, not repeated in the header. A closed one is read-only with **Reopen**.
**Closing** archives the session (`POST /api/sessions/:id/archive`); Reopen un-archives it. Nothing is deleted.

## View: an App (`#/u/:id/open`)

**Job:** use an App without leaving Bench.
**Pattern:** the App full-bleed under the top bar. The top bar's crumb is the App's name with its health dot, and its right side gains **Reload** and **Open in browser** in place of Search, Inbox and Settings.
**States:** down - "The *Vault* is not answering", what its promise last said, **Try again** and **Open the Vault's page**. Loading - the name and `Opening…` until the first byte.
**Its automation paused (2026-12-13):** kept open - the App opens as usual, with a slim untoned note across the top of the frame: the pause mark and "Meme hunter is paused". Stopped with it - the frame does not try to open the App; it shows a calm paused state in the middle: the pause mark, "Paused with Meme hunter", "It stopped when you paused Meme hunter. It opens again when you resume it.", and **Resume Meme hunter** as the one primary (it resumes the automation, then opens the App). An App paused on its own says "Meme dashboard is paused", the reason or "It opens again when you resume it.", and **Resume Meme dashboard**. Never the down page: nothing is wrong. Spec: `AppFrameSpec` on both clients.
**Both native clients** request `POST /api/v1/units/:id/open` for the ticket, then serve the App from a loopback gateway (`127.0.0.1`, a random port, a 128-bit nonce in the path) that forwards each request to `/api/v1/units/:id/app/<path>` with the Bench token and `X-Bench-App-Ticket`. A custom scheme was rejected because it cannot carry a POST body. The native frame carries HTTP; a WebSocket inside it is a later step.

## View: a Project (`#/p/:pid`)

**Job:** a codebase the person changes: what is in flight in it, what needs them, and which Systems it ships.
**Pattern:** `list-detail`, the same shape as a System: a section list - **Tasks**, **Sessions**, **Notes**, **Files** - and the section on the right.
**Primary action:** **New task**. **Open in editor** is the quiet second.
**Hierarchy:** the name with a dot for its worst task state; the purpose or path as one muted line; **Ships**: chips for the Systems and Apps whose manifests live in it, with their dots. Then **Tasks**, needs-you first: what each task is for, its state in words ("Check failed", "Waits for your review", "Running", "Merged"), and its one action (**Watch the fix**, **See the proof**, **Merge**).
**Chosen, not asked:** a folder that holds no code (bounties, hackathons) is a Project with no tasks: a place for notes and files. One kind is easier to learn than two.

## View: All Projects (`#/projects`, formerly Home)

The former Home, kept as the full list of Projects that Home's Projects rows and search lead to. Read "Home" below as this screen.


**Job:** the projects on this machine, and what is waiting on you right now - the screen a phone opens to.
**Pattern:** `cards-grid` for the projects, with an `list-detail`-style attention list above them.
**Primary action:** **Add project** - the one filled button, in the page header's right corner, and repeated as the empty state's own button. Adding a project is the only thing this screen is for; everything else on it is a way in.
**Hierarchy:**
1. `Projects` (20px) with **Add project** on its right.
2. **Waiting on you** (16px `--text-lg`) with a `--warn` count badge, when anything is waiting - the only tinted content on the page.
3. The project cards: name (700) with a status dot, then the shortened path and the counts in `--muted` (path in `--font-mono`, 12.5px).
4. Nothing else. A card is a name, a place and a count.

**States:**
- **Loading:** the shell's own; the store paints from its cached snapshot, so the grid is normally there on a cold open. No skeleton, and deliberately so - see *Chosen, not asked*.
- **Empty:** centred in the content area - `No projects yet` (16px), "Add a git repository on this machine. Tasks you start in it each get their own branch and worktree.", and **Add project** below it. This is the first-run empty, and it is the one place the create action is allowed to repeat.
- **Error:** a failed git or GitHub read is a toast with the message, because the grid is already drawn and there is nothing in it to replace. A failure to add a project keeps the dialog open with what was typed and says what failed.
- **Happy path:** three or four projects, one with an active task and a checkout session, one item waiting.

**Layout - desktop (1280):** `.page` (1100px max) → header → the attention list as a `--surface-1` `.list` with hairline dividers (not cards) → a `.project-grid` of `minmax(220px,1fr)` columns, 12px apart. Cards sit on `--surface-1` with the small radius; the whole card is the link.
**Layout - phone (390):** padding 16px, the title 16px. The grid falls to one column by itself; the attention list rows stack their title over their where-and-when at 650px. Card meta ellipsises rather than wrapping to a second line.
**Avoid:** the create action as a "+" tile inside the grid; a card per project carrying its tasks, its sessions and its last commit; a "waiting" banner that repeats what the Inbox badge already says; counts styled as prominently as the names.
**Chosen, not asked:**
- *A project card is not a dashboard.* It shows a name, a directory and two counts and stops. The work in a project belongs to the project's own view, and a card that summarised it would have to be read rather than scanned.
- *Waiting stays on Home even though Inbox exists.* A phone opened to Bench should show what needs a person before it shows where things live; the list is capped and each row links into the same conversation the Inbox links to.
- *No skeleton for the grid.* The store paints from a cached snapshot before the socket answers, so a skeleton would replace real, slightly-stale content with a placeholder - worse than the staleness it hides.
- *The grid's floor is 220px, not 240.* A card is a name, a place and a count, and 220px holds all three. The narrower floor is what lets the four projects a full screen usually has sit across the content rather than leaving the fourth alone under three: at 1280 the content is 956px wide inside the rail, and four 240px columns need 996. A fifth card wraps, which is what a grid does; three across is what four cards looked like before.

## View: Inbox (`#/inbox`)

Removed 2026-12-13: Home's Needs you holds everything that needs the person. The route redirects to Home.

## View: Sessions (`#/sessions`)

**Job:** every session on this machine in one flat, newest-activity-first list, filtered to what needs a person - the list a phone actually drives from.
**Pattern:** `table` collapsed to a list for the phone, with its filter as a segmented control above.
**Primary action:** **Open** - the first segment of the filter. There is no filled button on this screen on purpose: its job is choosing which session to read, and the reading happens one tap away. The segments (Open · Needs you · All) are the only controls, and each shows its count only when it is not zero.
**Hierarchy:**
1. `Sessions` (20px).
2. The filter segments (12.5px, the current one in `--text` on a `--surface-3` fill edged with a `--line-strong` hairline).
3. Each row: a status dot, the session's title (550), an optional one-line error in `--bad` at 11px, then the status badge and the relative time in `--muted` with tabular figures.
4. The status badge is the row's emphasis - Working, Needs you, Error, Paused, Idle - and it is a word as well as a colour. A paused row adds its reset time ("until 17:00") in `--muted` between the badge and the relative time, because when it starts again is the one thing a paused row is for.

**States:**
- **Loading:** none of its own.
- **Empty:** `No sessions here` (16px) and "Start one from a project, or from one of a task's tabs." This covers both the first-run case and a filter that matches nothing, because the way out is the same in both - and the filter is directly above it, saying which one you are looking at.
- **Error:** a session that failed says so in its own row, one line, ellipsised, in `--bad` - the list is not replaced by an error page because the other sessions are fine.
- **Paused:** a session the Claude login's usage limit stopped. Its status is idle, but it is not done: it shows a hollow dot - a `--muted` ring, not a fill - and a **Paused** badge in the same ring style, with the reset time beside it. It counts as **Open**, and sorts after Working and before Error: it is work in flight that is waiting on a clock, not on a person.
- **Happy path:** one Working, one Needs you, one Paused with its reset time, one Error with its message, and three Idle - with the counts on the segments matching.

**Layout - desktop (1280):** `.page` → header → a segmented control on `--surface-0`, as wide as its three segments and no wider → a `.list` on `--surface-1` with hairline dividers. One row per session, 16px between the title block and the badge-and-time block.
**Layout - phone (390):** under 650px the segments stretch to the full width and ellipsise their labels rather than scrolling. Under 650px a row becomes two lines - the title with its error on the first, the badge and the time on the second - so a long title is never clipped by its own row.
**Avoid:** a card per session; a filled "New session" button competing with the list; showing the project path on every row when the project is one tap away; a colour-only status.
**Chosen, not asked:**
- *Sort is waiting, then working, then the rest, each newest first.* The order a phone should be read in is "what needs me", and a pure timestamp sort buries a decision under an idle session that happened to update later.
- *Paused is a ring, not a tone.* The four tones are taken: `--warn` waits on a person, `--info` is working, `--bad` failed, `--good` is landed. A paused session waits on neither the person nor the machine, and borrowing any of them would say something false - amber would put it in "Needs you", blue would say it is spending. A hollow ring in `--muted` reads as "stopped, coming back", is distinct from Idle (which has no dot at all in a badge), and is a shape as well as a word, so it survives a theme where `--muted` and `--line-strong` are close.
- *One empty state for both the filter and the first run.* With the filter always visible above it, the person can see which they are in; a second, differently-worded empty for the filtered case would be a distinction the screen already makes.
- *No filled action.* The pattern wants one primary action per view; this view's is choosing, and manufacturing a button here would compete with the rows, which are the actions.
- *The filter is a control, not a toolbar.* On a desk it is the width of its three segments and sits under the title like the control it is; stretched across 956px it reads as furniture, and three 315px segments for two-word labels is a lot of empty pill for the words it holds. Only a phone spans the width, where sharing it is what makes each segment a full thumb's target.
- *The current segment carries a hairline, not just its fill.* `--surface-3` is the most raised surface and the strip is `--surface-0`, and in the light themes those two are near enough that the selected segment's fill is a couple of steps off its ground - visible as a shape in the dark themes, invisible where it matters most. The fill stays; the `--line-strong` edge is what says which one is current, which is the same hairline a dialog or a menu uses to say "this is raised".

## View: Dashboard (`#/dashboard`)

**Job:** what Bench is costing the machine - the memory and disk its own processes hold - and which conversation is holding them.
**Pattern:** `dashboard`, with the honesty of a `table` about units.
**Primary action:** **none, and that is the decision.** This is an observe-only screen: nothing here kills, cleans or stops anything. Every row that belongs to a session is a link to that session, which is where stopping it lives. A dashboard action that acted on what it was showing would make the reading and the acting the same gesture.
**Hierarchy:**
1. `Dashboard` (20px) with one muted line of host - hostname, uptime, cores - and the time of the reading on the right, marked as refreshing every 4s.
2. Four tiles: **Bench memory**, **Bench processes**, **Disk free**, **Load average**. Each is a label (12.5px, `--muted`, 600), a figure (28px `--text-2xl`, 650), and the context it is read against - "of 8.0 GB", "3 sessions · 1 terminal". A figure is never alone, and the four bottom out together: every tile carries a third line - the memory and disk tiles a meter, the processes tile the CPU its processes are using, the load tile the other two averages - so no tile is a line shorter than the three beside it. Memory, CPU, disk and load are the four axes, and each tile answers for its own.
3. **Memory & CPU by process** (16px) with a neutral count badge, then one row per process: name, kind chip, and right-aligned mono figures for memory, CPU and elapsed time.
4. **Storage** - a bar for the machine's disk and one row per storage area, each with its path in mono under its name.

**States:**
- **Loading:** `Reading the machine…` in a card, as words rather than a skeleton - the first reading takes one poll and a skeleton that resolves in under a second flashes more than it explains.
- **Empty:** there is no empty dashboard. With no data it is the loading line; a machine always has memory and disk, so a first-run empty would be a fiction.
- **Error:** the message in a `.notice-bad` above the body. A reading that fails after good readings keeps the last one on screen under the notice, because a stale figure with its timestamp is more use than a blank page.
- **Happy path:** four tiles with real figures, one with its meter into `--warn`, five process rows of which two link to sessions, and three storage rows.

**Layout - desktop (1280):** `.page` → header → four tiles across one row, 12px apart, on a grid that counts its own columns (`1fr` to 650px, `repeat(2,1fr)` from 650px, `repeat(4,1fr)` from 1100px - the width the page itself is built to) → the two sections, 20px apart, each a `.list` on `--surface-1`. The memory and disk tiles carry an 8px meter whose fill and track are the same tone, so the severity reads across the whole bar; the tone is `--good`, `--warn` or `--bad` at 75% and 90%, and it is never the only signal - the number is always beside it.
**Layout - phone (390):** the tiles fall to one column; the process rows drop the "open" link, because the whole row is the link at that width, and their figures drop to 11px so all three still fit on one line. Under about 560px the title and the reading's stamp stop sharing a row and the stamp drops under the title, held right - the stamp carries the time *and* the cadence, and the time is never the part that splits. The host line keeps a width of its own there instead of being folded into what the stamp leaves.
**Avoid:** a wall of equal stat cards; a chart of four points; colour alone saying a resource is in trouble; a figure with no period or comparison; a dashboard that acts on what it shows; polling when nobody is looking.
**Chosen, not asked:**
- *The four tiles are a fixed set, so the grid counts its own columns.* Home's project grid fills whatever it is given, because the number of projects is the person's and its rows are meant to wrap. These four are always four, and an auto-filled 240px grid of a fixed four puts **Load average** alone on a second row wherever the columns fall below four - which at 1280 they do, three 310px columns and no fourth. A counted grid cannot orphan anything and says the same thing at every width: a row of four, a block of two, or one column on a phone.
- *Polled, not pushed.* The server samples nothing while this page is closed, so opening it is what turns the measurement on. On a small machine, looking at the dashboard should not itself be the load - and a phone that wakes refreshes at once rather than waiting out the interval.
- *No primary action.* The pattern asks what the person does next and warns against inventing an "Export". Here the answer is genuinely "go and look at the conversation", and that is the row's link, not a button.
- *The two footnotes under the process list are kept.* Whether the memory figure comes from the service's cgroup or from summing the process tree changes what the number means, and a number whose meaning is unstated is worse than no number.

## View: Project (`#/p/:pid`)

"View: a Project" above sets its shape in the lab shell (the section list and **Ships**); what follows still holds for the tasks, sessions and their states.

**Job:** a project - its checkout's git state, a new task, and the work already in flight.
**Pattern:** `page-shell` plus `list-detail`'s list, with `form` for the new task and `dialog` for the git and project actions.
**Primary action:** **Start task** - the one filled button on the page, at the foot of the new-task card, reached with `⌘↵`. The git bar's **Commit** is a `secondary` button, not a filled one: committing is what happens to work that already exists, and the page's job is starting new work. The header's `⋯` holds the occasional and the destructive - terminal, rename, default check, subagent models, remove - so a click aimed at the main action cannot land on Remove.
**Hierarchy:**
1. The project's name (20px) with its shortened path in mono under it, and the `⋯` on the right.
2. The git bar: the branch button (mono, 12.5px, `▾`), then the working state - "N changed" as a link or a muted "clean", the ahead/behind drift, a `--bad` conflicted badge - then Fetch, Pull, Push and Commit.
3. **Tasks** (16px) with an active count badge, then one row per active task: a status dot and the title, "from *base*" in mono on a wide screen, and on the right a status badge with the time it last moved - but only when the task is not idle. A badge reading Idle on every quiet row is a badge that says nothing; the dot already carries the state.
4. **Sessions in the checkout** (16px) with its one-line hint, then its rows. **Merged and closed** stays folded below with its count, so the page shows the work in flight.

**States:**
- **Loading:** the git bar alone says `Reading the repository…` in `--muted`; the project's name, its tasks and its sessions are already there from the store, so only the part that is late says it is late.
- **Empty:** two, and they are drawn differently because they are different things. **Tasks** with nothing active says "No active tasks. Start one above; each gets its own branch and worktree." - which points at the action directly above it. **Sessions in the checkout** keeps its heading, its hint and its **New session** button and simply has no rows under them: that button is the section's own, and it is the only way into a session that works in the checkout, so the section is a door rather than a subsection and is drawn whether or not there is anything behind it. A project with neither draws both sections and no rows, which is the honest picture of a project with nothing in flight.
- **Error:** a git read that fails replaces the bar with a `.notice-bad` carrying the message - the bar's controls are unusable without the state they read, so showing them beside stale data would be a lie. A failed commit, push or checkout is a toast, and the bar keeps its last true reading.
- **Happy path:** a checkout two files dirty and three ahead with a remote, three active tasks, one checkout session, and two merged tasks folded away.

**Layout - desktop (1280):** `.page` → header → the git bar as a `--surface-1` card, wrapping, with the branch and status left and the actions right → the new-task card → the sections, 20px apart, each a `.list` of rows. The new-task card's options are a `minmax(220px,1fr)` grid, and Title, Done means and Check each span the full width because they are sentences, not fields.
**Layout - phone (390):** padding 16px. The header keeps the name on one line and drops the `⋯`'s neighbouring controls rather than wrapping them; "from *base*" is hidden, because the branch a task was cut from is the thing a phone reader is least often checking; the task rows stack title over status at 650px; the new-task options become one column.
**Avoid:** the new-task box as a modal - it is the page's main action and belongs on the page; a filled Commit beside a filled Start task; the project's whole tree of tasks and sessions repeated from the sidebar; a git bar that shows Push when there is no remote.
**Chosen, not asked:**
- *One filled button: Start task.* The git bar's Commit was filled, which put two primaries on the page and made committing - a thing the person does to work that already exists - look like the page's purpose.
- *The new-task card opens as one box, and Start task arrives with the options.* The placeholder is the page's entry point and says what a task is for; focusing it unfolds the options and the button together. The button is not drawn before them because its meaning is in them - the base branch it cuts from and the model it runs on - and because it is disabled until a base branch has been read, so a version of it on arrival would be a dead button standing where the action goes. The card is on the page, not behind a dialog, which is the part that matters: the page's main action is never a layer away.
- *A merged task folds rather than disappears.* It is still a place a person goes back to read, so it keeps its row and its count and gives up only the space.
- *The checkout sessions hint stays.* A session in the checkout has no worktree and no merge step, which is the one thing about it a person has to know before starting work there - so the section says it rather than relying on the row to imply it.
- *Browsing folders never picks one.* Moving through the folder browser only looks; choosing a destination is a deliberate act, so an accidental click mid-navigation cannot set where a repository lands.

## View: Task (`#/p/:pid/t/:tid`)

**Job:** one task's whole workspace - its sessions, what it changed against its base, a shell in its worktree, and the way back into the base branch.
**Pattern:** `list-detail` in its tab form: the task's tabs are the detail's sections, and each tab is a pane that scrolls on its own.
**Primary action:** **Merge into *base*** - the one filled button in the task's head, and the "way back into the base branch" this view exists for. The three other filled buttons each belong to a state in which the head's is out of play: **Start a session**, in the pane that is empty because the task has nothing to merge; **Ask Claude to resolve them**, in the conflict notice, which only appears when the merge cannot proceed; and the ship sheet's **Commit**, which exists on the phone, where the head's Merge is folded behind **Ship…** itself. One live filled button, always.
**Hierarchy:**
1. The task's title as a rename button (20px, 700, `--accent` on hover) with its Active/Merged/Closed badge, and under it the meta line: branch → base in mono, with counts as `--good` and `--bad`.
2. The tab strip: one tab per session, then **Changes**, **Log**, and **Terminal** on an active task. The current tab is `--text` with a 2px `--accent` underline.
3. The task bar, when it has a check: the check state, the command in mono, and **Done means** with the prose in full ink.
4. The pane. In the transcript, prose is `--text-md` and the tool runs collapse to one muted line each.

**States:**
- **Loading:** the pane says it - `Loading…` for a diff or a log, and the pane is otherwise empty. The task's head, its tabs and its bar are already there.
- **Empty:** per pane, and each says something different. No sessions: "No sessions in this task." with **Start a session**. The changes against base: "No changes against *base* yet." The log: "No decisions logged yet. Sessions add them with the `log` tool, each with the evidence behind it. A loop writes here too: every attempt, and why it ended."
- **Error:** a merge that conflicts raises the `--warn` notice with the files and **Ask Claude to resolve them** / **Abort the merge**; a check that fails is the `--bad` check badge, whose dialog holds the output; anything transient is a toast.
- **Happy path:** three sessions with one running, a diff of five files against main, four log entries, and a check that last passed.

**Layout - desktop (1280):** `.task-view` is a full-height flex column: head, optional bar, the tab strip, then the pane, which is the only thing that scrolls. The head is a two-column grid with the title and meta in the first and the actions in the second. The diff pane gets a 240px file list beside it above 900px.
**Layout - phone (390):** the head becomes one column with the actions under the title and only the title in `.h1`; the tab strip keeps **Changes**, **Log** and **Terminal** whole at every width down to 280px - the narrowest the gate looks at, and narrower than any phone that has shipped - and lets the session tabs take what is left and ellipsise, each tab at least 38px tall. Keeping them whole takes two things: the destinations are not allowed to shrink at all, and only the session tab is allowed under its own content. An equal share of the strip cut Terminal to "Term"; a disproportionate share that still let every tab shrink took a *fraction* of a pixel off each destination, which is all a `text-overflow:ellipsis` needs to eat a whole letter ("Changes" asked for 54.4px and was handed 53.8, so it drew "Chang…"). At 280px the three no longer fit even so, and the strip pays for them in side padding - 4px instead of 8 - rather than in letters; below 300px the session tab keeps its status dot and gives up its name, because the five pixels that were left drew a lone "R". A destination you have to guess at is worse than a session name that is short. **Ship…** replaces Commit, Push and Merge, because three buttons do not fit a header. Swiping the body moves between sessions the way the strip does, and is ignored while a field has focus or the pane is not a session.
**Avoid:** a task view that is a conversation with tabs bolted on; Merge offered while it cannot succeed instead of disabled with a reason; the terminal tab on a task that is no longer active; tabs that scroll out of reach on a phone.
**Chosen, not asked:**
- *The tab strip is the task's navigation.* A task is one thing with several faces; making Changes and Log into separate routes with their own headers would make each face a place, and the person would lose the task they are working on.
- *Swiping changes session, not tab.* The sessions are a sequence a person moves through; Changes and Log are not, so a swipe that landed on them would be a misread of intent.
- *Ship… exists only on the phone.* The reason a phone cannot show three buttons is the reason to give it one that opens them, not to drop them.

## View: Session (`#/p/:pid/s/:sid`, `#/p/:pid/t/:tid/s/:sid`)

**Job:** one Claude session's conversation - its transcript, what it is waiting on, and the box to talk to it.
**Pattern:** `list-detail`'s detail pane at full width, with `form` for the composer and `dialog` for the terminal.
**Primary action:** **Send** - the filled, circular button at the composer's right. Typing and sending is what a session is for, so the composer is the one prominent control; the header deliberately holds no filled button at all. Model, effort, mode and the way out collapse into one chip on a phone, because four selects in a header are four targets a thumb cannot hit.
**Hierarchy:**
1. The session's title as a rename button (650, `--accent` on hover) with its status badge - Working, Needs you, Error, Paused, Idle - and the estimated spend in mono, which is the one piece of chrome a touch device drops from this line: it is a figure you read while working at a desk, not while holding the phone. The spend is a quiet button: once a session has used more than one model - its subagents' included - it opens **Spend by model**, a small dialog with one row per model (name, tokens in and out, cost), most expensive first. With one model it is plain text, because a breakdown of one is the figure again.
2. The transcript, capped at 900px and centred: the person's turns as `--surface-2` bubbles on the right, Claude's as plain prose on the page, subagent text at 12.5px behind a rule, tool runs collapsed to one line each, turn endings at 11px in `--muted`.
3. The pending bar, when something is waiting: a `--warn` dot, "N waiting on you", and - for a permission only - inline Allow and Deny.
3a. The pause bar, when the usage limit has the session stopped, in the same place and shape as the pending bar but on `--surface-rail` with a `--line` top border and no tone: the paused ring, then "Paused until 17:00 · resumes automatically" (or "· auto-resume is off", or "· Bench stopped trying", or "· handed to *title*" as a link to the session that took the work over), then an **Auto-resume** switch for this session and **Resume now** as a `secondary` button. Neither is filled - Send stays the one filled control, and typing a message takes a session off pause anyway.
4. The composer: above it the suggestion chips once the last turn has settled and the box is empty, and the slash menu when a `/` starts a line; below them the box, with Send as the view's one filled control.

**States:**
- **Loading:** the pane says `Loading…` before the transcript arrives, and "This session is gone." if it was deleted - two different truths that would be a lie to merge.
- **Empty:** "Say what you want done. Claude works in *cwd*." with the directory in mono. It names the actual directory because that is the thing a person has to be sure of before typing.
- **Error:** the session's own failure is a `.notice-bad` in the transcript with the message. A message typed while the socket is down is queued and the composer says how many are waiting, rather than being lost or refused.
- **Paused:** the pause bar above the composer (3a). The reset time is the session's own, read from the limit; with none Bench could read it says "Paused · Bench will try again at 17:30". The bar stays while the session is paused and goes the moment it is not - a message sent, a resume that went through. The transcript keeps its own `Paused: …` line, which is the record; the bar is the control.
- **Suggestions:** after a turn settles with an empty box, one row of chips above the composer - the model's own guess at the next prompt first when it sent one, then the four that are always sayable. On a phone the row ends in a dismiss; put away, the row stays away through the turns that follow and comes back for the next suggestion the model sends, which is the one thing on it the person could not have written themselves.
- **Happy path:** a twelve-turn conversation with two collapsed tool runs, one waiting permission with a diff preview, quick-reply chips after the last turn, and a cost figure in the header.

**Layout - desktop (1280):** `.session` is a flex row: the chat column, and - when the terminal is docked - a `--surface-rail` aside at least 320px wide with a draggable 1px split, clamped so the chat never goes under 420px. The transcript scrolls; the composer is a bordered box on `--surface-rail` whose border turns `--accent-dim` while it has focus.
**Layout - phone (390):** one column, the composer near edge-to-edge with safe-area padding, and the suggestion row - which wraps to three lines at this width - carrying its dismiss at the end of the last one. The header is two lines: the title on the first with its badge and spend, the settings chip across the second. The chip does not share the title's line even though it would fit at 62%, because its model name is unbreakable and took the room the session's own name needed - and the name is the one thing on that line the chip cannot show in full when it opens. The composer's input is 16px - the largest text on the screen - so the phone's keyboard does not zoom, and it grows to 240px rather than turning into a full-screen editor. Docking is unavailable below 1000px, where the terminal is always the modal.
**Avoid:** four selects in the header; a filled header button competing with Send; the transcript auto-scrolling while a person is reading back; a tool call drawn as loudly as the prose; an approval that is only answerable at the bottom of a long transcript.
**Chosen, not asked:**
- *The pause is a bar, not a notice in the transcript.* A notice scrolls away with the conversation, and the controls for a pause - the switch, Resume now - have to be where the person's thumb already is when they open a paused session: just above the box they would type in. It is untoned because nothing is wrong and nothing is asked: a tone here would make every paused session look like a fault or a question.
- *Auto-resume is a switch per session, defaulting to Settings.* The switch shows what Bench will actually do for this session - its own choice when it has one, the person's default otherwise - so it is never a third "follow the default" state the person has to decode. Setting it records the session's own choice.
- *Streaming text is drawn at most once a frame.* Per-few-characters re-rendering made a long reply crawl on a phone; the transcript is the one place in the app where the cost of redrawing is the person's own reading.
- *Auto-scroll follows the bottom only while the reader is there.* Otherwise it offers "New reply". Yanking a page out from under someone mid-sentence is the one thing a transcript must never do.
- *Tool runs collapse to a line, but a single call does not.* The prose is what a person reads and the steps are what they open - and collapsing one call hides a thing with nothing to gain.
- *A Thinking box's reasoning is fetched when the box is opened, not with the transcript.* The reasoning is the largest part of a session by a long way - in the longest transcripts here it is over half the bytes of a 400-event page - and it is left folded nearly every time. So the transcript carries a stub in its place and the summary shows how much is behind it ("Thinking · 4.2K characters"), which is what tells a person whether opening it is worth a read; opening it is what fetches the text and renders the Markdown, and a closed box renders none at all. What comes back is set inside a hairline rule and an indent, so the reasoning reads as a quotation of what Claude thought rather than as more of what it said to you.
- *Bench's own tools read as what they do.* "Bench: run check", not `mcp__bench__run_check`: the transcript is read by a person, not by a log parser.
- *The composer's keyboard hint is two clauses, and the second is the one that goes.* "Enter to send" is true of any keyboard; "· Shift+Enter new line · Esc to stop" is a desk's shorthand. The line asks for 198px and the bar has that for it from 520px up; squeezed below that the ellipsis landed on the separator itself - "Enter to send · …" - which reads as a fault. So the second clause is droppable and the first is not, and on a finger `hide-touch` drops the whole line.
- *The suggestion row can be put away, and only a phone can put it away.* At 390 the chips stand three lines deep between the transcript and the input, and the input is what the screen is for; at 1280 the same row is one line above a box with room around it, so there the control is written out of the layout rather than merely hidden and a desk keeps the row it has always had. Putting it away is not a setting: the next suggestion the model sends brings the row back and nothing else does. Had the four standing chips revived it, the row would have returned on the very next turn and the dismiss would have been a lie. It is not remembered across a reload either, because a preference that can only be set one way is a way to lose the shortcuts with nothing left to ask them from.
- *A chip takes the caret with it on a desk, and not on a finger.* The chip was the whole prompt, so the next press wanted is Enter - and after Send, this app already puts the caret back on a desk and leaves it alone on a phone. A finger gets no keyboard: it would rise over the row the tap just came from, and the chip had left nothing in the box to correct.

## View: Ask Bench (`#/ask`, `#/ask/:sid`)

**Job:** ask about the whole of Bench, or have it act, in words - "what's running and what has it cost today", "start a task in api to bump the SDK", "which provider is failing" - without first choosing a project, and without the conversation being a session that edits Bench's own code.
**Pattern:** `form` for the opening question above a `list-detail` list of past conversations; a conversation itself is the Session view's detail pane, unchanged.
**Primary action:** **Ask** - the filled button under the question box, reached with `⌘↵`. Asking starts a conversation and opens it; nothing else on the page is filled.
**Hierarchy:**
1. `Ask Bench` (20px) with one muted line: what it can reach - every project, task, session, provider and device - and that it asks before it changes anything.
2. The question box and **Ask**.
3. **Conversations** (16px), then one row per conversation: a status dot, the title, and on the right the status badge (only when not idle) and the time it last moved.

**States:**
- **Loading:** none of its own; conversations are sessions and come from the store.
- **Empty:** the question box is the empty state. **Conversations** is not drawn until there is one, because a heading over nothing would only repeat that this is the first visit.
- **Error:** a conversation that cannot start - no provider ready - is a toast, and the question stays in the box.
- **In a conversation:** the Session view as it is, with two differences. There is no permission mode to choose: a conversation here always asks before it acts, so the mode control is not drawn. And its empty line says what it reaches rather than naming a directory, because it has no project to work in.
- **Happy path:** three conversations, one waiting on an approval to start a task, and a question half typed.

**Layout - desktop (1280):** `.page` → header → the question box as a `--surface-1` card the width of the page, its textarea three lines tall, **Ask** at the card's foot on the right → **Conversations** as a `.list` with hairline dividers, 20px below the card.
**Layout - phone (390):** padding 16px. The card spans the width and **Ask** stays at its foot on the right. Rows stack the title over the badge and time at 650px, as the Sessions list does.
**Avoid:** a chat bubble floating over every screen; a second transcript component; a model or mode picker on the question card - it starts on the person's defaults, and the conversation's own chip changes the model; any tool here that merges, closes or deletes.
**Chosen, not asked:**
- *It acts through Bench's tools and nothing else.* No shell, no file edits, no files of its own to read: its working folder sits beside Bench's database and the file holding provider keys, and the tools are the boundary. Reading never asks; anything that changes something asks every time, with no "always allow".
- *Landing and deleting stay with the person.* Merging or closing a task, removing a project, revoking a device - the conversation can say what it would do, and the person does it, which is the rule every task session already lives under.
- *A conversation is a session with no project.* It is listed under Sessions, waits in the Inbox, and notifies like every other session, so a decision it needs is found where every other decision is.

## View: Pairing (`#/pair/:code`) and Not paired

**Job:** trade a one-time pairing code for this device's own access - and, for a device that has none and no code, say how to get one.
**Pattern:** `auth` - one narrow column, one button, the only place in Bench where a centred card is right.
**Primary action:** **Pair** - the single filled button, full width, disabled while the name is blank or the request is in flight, and reading **Pairing…** while it is. The name is pre-filled from the device, because the one field on the screen should already have an answer.
**Hierarchy:**
1. `Pair this device` (20px) and one muted line of consequence - that it will be able to run sessions on this server until unpaired in Settings.
2. The one field, **Name it**, above its input.
3. The error, when there is one, in a `--bad` notice directly above the button - not at the top of the screen away from the action.
4. The button.

**States:**
- **Loading:** none; the code is in the route and the screen is ready as it paints.
- **Empty:** not applicable - the screen has one field with a value already in it.
- **Error:** the pairing failed, in a `--bad` notice above the button: an expired code, a code already used, a server that did not answer. The name the person typed stays, so the fix is one press rather than a retype.
- **Happy path:** the code is valid, the name is the guessed device name, and Pair lands on Home as this device.

**Not paired** is the screen's other face and is not a second design: `This device is not paired` (20px) with the instruction - to open Settings on the machine running Bench and choose **Pair a device**, or run `bench pair`, then open the link it gives - with **no button at all**. It has no primary action, because every action it could offer is one the person can only take somewhere else.

**Layout - desktop (1280):** one 420px column, centred both ways in the viewport, on plain `--bg` with no shell around it - a pairing screen is a doorway, and the navigation behind it is the thing being asked for. The card is `--surface-1` with the small shadow. Centring is not the usual "dead centre" mistake here: there is nothing else on the screen to weigh against it, so the card sits where the eye already is and the button lands under the thumb that came to press it.
**Layout - phone (390):** the same column at full width inside 16px of padding, still centred. The one field is the last thing the keyboard can cover and the first thing that wants it, so the browser's own focus-scroll into view is what keeps it visible - a hand-tuned offset would fight it.
**Avoid:** two filled buttons; a sign-in form the person cannot use; leading the unpaired screen with anything but the two ways to get a code; the app shell visible around either screen.
**Chosen, not asked:**
- *The unpaired screen has no button.* It is a dead end by construction - the credential has to be made on the server - so a button here would either do nothing or pretend to. The two real actions are named in the sentence instead.
- *Pairing is not a settings page.* It is one decision with one field, and it is reached by a link that arrives out of band; `auth`'s narrow column is the right shape for it and `settings`' groups are not.
- *The name is guessed and editable.* The device usually knows what it is, and the person is the only one who can say what they want it called in the devices list - so the field is filled in, not asked for.

## View: Settings (`#/settings`)
**Job:** change how Bench runs here - what a new session starts with, which providers and devices it uses, and whether the server is healthy - one setting at a time.
**Pattern:** `settings` (and `states`). Adapted: there are ten groups, so the pattern's section nav is used on desktop; on the phone it is dropped rather than turned into a list screen of sub-routes (see *Chosen, not asked*).
**Primary action:** changing a default in **Defaults** - the first group. Per the pattern there is **no page-level filled button**: each row's control is its own action and saves the moment it changes. The only `--accent` on the page is a switch that is on, the current item in the section nav, and the focus ring. Every button in the groups is `secondary` or `ghost`; the destructive ones (Unpair) are `danger`.
**Hierarchy:**
1. The group headings - Defaults, Subagents, Usage limit, Providers, Notifications, Devices, Install, Spend, Diagnostics, Server (20px `--text-xl`, 650, `--font-title`).
2. Each row's label (14px `--text-md`, 600, `--text`) with its value or control on the right edge.
3. The consequence line under each label (12.5px `--text-sm`, `--muted`), and the group's one-line description under its heading.
4. Footnotes and machine detail - the server's pid and data folder, the diagnostics detail column - in `--muted`, mono where they are machine values.

**Group order** (by how often a person comes for it): Defaults · Subagents · Usage limit · Providers · Notifications · Devices · Workers · Install (only when not already running as an installed app) · Spend (only once there is spend) · Diagnostics · Server last, since its actions restart the process every session runs in.

**Rows.** A row is the full width of the content column: label and consequence on the left, the control on the right, aligned to one right edge (control column `min(280px, 100%)` for selects and fields; switches and buttons at their own width, pushed to the edge). Rows are separated by one `--line` divider; groups by `2 × --space-6` (48px) of space, never by a border or a card. A long value - the projects folder path, a pairing URL - takes the row's full width under its label.

**Subagents.** What the three subagent tiers every project session is offered run on. Rows: **Route subagents by tier** (a switch; off, sessions' subagents run as Claude Code decides); **Explorer**, **Implementer**, **Architect**, each a select of `Haiku` · `Sonnet` · `Opus` · `Session's model` (inherit) and then the Claude login's own model ids by name, with the tier's job as the consequence line; **All subagents**, a select whose first option is `Not set` - set, it outranks every tier and Claude Code's built-in subagents, on the Claude login only, and its consequence line says so. With routing off the three tier rows stay in place, disabled, so turning it back on does not move the page. A project's or a task's own models are set from its `⋯` menu (**Subagent models…**), not here; this group is the default they fall back to.

**Usage limit.** What happens when the Claude login's limit stops a session. Rows: **Resume automatically** (a switch, on by default; "Sends paused sessions \"Continue where you left off.\" when the limit resets"); **Instead, hand the work to**, a select whose first option is `Nobody - wait for the limit`, then each ready provider other than the one sessions run on - including a second Claude login, when its own login folder is set up - by itself (its default model) and then as `Provider · model` for each of its enabled models. With no other provider ready the select holds only the first option and the consequence line says "Turn on another provider in Providers to hand work to it."

**Workers.** The machines that run the pool's jobs - a Mac with an iOS simulator, a Linux box for checks - as against **Devices**, which are the screens a person reads Bench on. Rows: **one per worker**, the name with a status dot and an `online`/`offline` word, and its consequence line reading what it offers - platform, cores, slots, kinds - or, offline, when it was last seen. Its control is **Revoke** in `danger`, confirmed, because a token that is gone cannot be used again without a new one. Under a worker, one muted row per **service** it holds (a booted simulator, by its device name and udid), each with **Stop**, since a service outlives the job that started it. Then the group's one create row: **Enrol a worker**, with the name field and **Enrol**, which returns a command in a mono block with **Copy** - shown once, because the token in it is never readable again - and one line saying the machine runs it to join. An enrol that fails keeps the name typed and says why in the row.

**Saving.** Selects and switches save on change (as today). The projects folder is a text field that needs a commit: its Save button appears only while the field is edited, and Enter saves (as today). In Defaults, Subagents and Usage limit - all three are defaults - a save shows "Saved" beside the control for 2 seconds; a save that fails shows a one-line `--bad` message in that row with "Try again", and the control keeps its old value. Other groups keep their toasts for now.

**States:**
- **Loading:** the page header, the section nav and every group heading render at once. Groups whose data is still coming (Devices, Diagnostics, Server) show skeleton rows at the real row height on `--surface-2` with a slow shimmer that respects reduced motion, instead of "Checking…" or nothing.
- **Empty:** Devices with nothing paired says "No other devices yet. This browser needs no pairing." above the Pair row. Spend with no usage is hidden, as today - nothing to estimate. Spend lists projects first (Ask Bench as its own row), then a **By model** sub-heading (the app's `h3`: 14px `--text-md`, `--muted`, uppercase) and one row per model - the model's name, its tokens in and out as the consequence line, its cost in mono on the right - most expensive first. The model rows count every session, Ask Bench included, and subagents' models with them. Providers is never empty (the Claude login is always listed).
- **Error:** a failed load of Devices, Diagnostics or the server's status shows, in place of its rows, a row of its own - "Couldn't load diagnostics" (or devices, or the server's status) as the label, "Check that the server is running, then try again." as its consequence, and a "Try again" button on the right edge. No toast as well: the row already says which part failed, and a toast at the top covered the page header. A Defaults save error sits in its row (above). The server not being a service is a `notice-warn` in the Server group, as today.
- **Not available:** Notifications on a browser without push, or without HTTPS, shows its one muted line saying why and offers nothing to press - as today.
- **Happy path:** four providers (one on, eight models), routing on with Haiku · Sonnet · Session's model, auto-resume on with no fallback, one or two paired devices, five or six projects and three models in Spend, ten diagnostics rows, a supervised server with Update.

**Layout - desktop (1280):** sidebar 260px. Content area padding 32px (`--space-7`). Page header: "Settings" left (20px title), theme picker right. Below, two columns: a sticky **section nav** 200px wide - one 32px row per group, `--muted` text, the group in view marked with `--accent` text on a `--surface-2` fill (page-shell's current-destination rule) - and, 32px to its right, the **groups column, max 680px**. Each group: heading, one muted description line 4px under it, 16px to the first row, rows 16px padded top and bottom.
**Layout - phone (390):** content padding 16px. The section nav is dropped; the groups are one scrolling page with their headings as the landmarks. Rows whose control is a select or a text field stack the control under the label at full width; rows whose control is a switch or a button keep it on the right. The model picker's two selects stack, each at full width, so the provider's name is not cut off. Diagnostics keeps three columns (tick, name, detail) rather than stacking name over detail. Groups 48px apart, as on desktop.
**Avoid:** every group in its own bordered card (what it was); filled accent buttons competing in every group; a page-level Save; Unpair styled like the buttons around it; consequence lines in the same ink as labels.

**Chosen, not asked:**
- *No filled button on the page.* The pattern says so, and the old page had four (Install, Pair, Turn on, sometimes Update), each shouting equally. "Update Bench" when there are newer commits keeps its emphasis through the "N newer commits" line in `--text`, not a fill.
- *A section nav on desktop, none on phone.* Ten groups is past the pattern's "under five" for a plain page. On the phone the pattern's list-of-groups screen would turn one route into nine, with back-button and deep-link behaviour Bench does not have today; this is a restyle, so the phone keeps one scrolling page. The nav's items scroll the page; they are buttons, not `#` links, because the hash is the router's.
- *Defaults first, Install no longer first.* Install was first as a nudge; it is a one-time thing for a device, so it sits with the other device groups.
- *48px between groups* is `calc(var(--space-6) * 2)` - composed from the scale, which tops out at 32px.
- *Inline save feedback in Defaults, Subagents and Usage limit only.* They are the defaults a person makes and leaves; the other groups' toasts are unchanged so this stays a restyle.
- *Subagents and Usage limit sit right after Defaults, before Providers.* They are defaults too - what a session starts with and what happens when it stops - and a person who came for one is the one who came for Defaults. Providers is a different job (where calls go), and the fallback select names providers, so it reads naturally just above them.
- *A project's and a task's subagent models are a dialog, not a Settings group.* They belong to the project or the task; the dialog shows each field as `Default (Haiku)` - the value it would follow, named - so a person can see what "default" means at that level without opening Settings. Each field saves when the dialog's **Save** is pressed, the one filled button inside the dialog.
- *Workers sit beside Devices, not on the Dashboard.* A worker is a machine a person adds and removes, and revoking one is the same kind of decision as unpairing a device - which is why the two groups are neighbours and neither is filled. The Dashboard answers what the server is costing now; a worker pool is configured, not watched, and a group that ticks a status dot is enough to say a machine has gone.

## View: Android Research tab

**Mode:** Operate. Motion only answers an action.
**Job:** come back to something you asked Claude to find out or do, and read what it found.
**Unit:** one row is one question (one Research session), never one file. The files a question made are its answer and live inside it. A row is never a session in one place and a file in another.
**Pattern:** list-detail on phone (list, then a full-screen answer), with states and a filter-in-place search. Two lists, because there are two kinds of question:
- Following: questions a schedule answers again (boards, watched pages, repeat runs). Their answer changes, so what matters is "what is new since I last looked".
- Answers: questions asked once, newest first. What matters is "is it done, and what did it find".
**Primary action:** "What should Claude find out?" bar under the title. Exactly one.
**Hierarchy:** 1. what each question found (the answer's title); 2. whether it is new to you (a dot and a heavier title); 3. the question as you asked it; 4. when.
**Rows (both lists):** one strong line and one muted line, no cards, no buttons in rows, no middle-dot meta strings. A fixed 8dp slot on the left holds the accent dot when the row has something you have not seen.
- Answers, running: line 1 the question; line 2 the live step in accent; right "now". Tap opens the conversation.
- Answers, done with files: line 1 the main file's title (a report or page before drafts); line 2 the question; right the time. Unsent drafts make line 2 "2 emails to send" in accent, because that is something you owe. Tap opens the answer.
- Answers, done without a file: line 1 the question; line 2 "Answered in the conversation". Tap opens the conversation.
- Following: line 1 the schedule's name; line 2 its freshness ("4 new, updated 2 h ago", "Watching example.com, checked 9:00"). Tap opens its latest board or report; with none yet, the schedule.
**Answer (detail):** opens straight on the main file in the file viewer. When the question made more than one file, a row of chips under the viewer's title switches between them; drafts open the drafts screen and Back returns to the answer. The bottom bar holds "Open conversation" and, for a question asked once, "Follow". The run's "Then" steps stay above that bar.
**States:**
- Empty, first run: "No research yet", one line on what it does, and three example questions that start research.
- Loading: the lists keep their last data; pull to refresh.
- No search results: "Nothing matches 'x'." No examples.
- Following empty: the section is not shown. Answers empty while Following has rows: "Nothing asked yet." under the Answers label.
- Happy path: 1 to 5 followed questions, 20 to 60 answers with 0 to 12 unread.
- Worst case: a question that is a pasted URL or a 300-character prompt (two lines, then an ellipsis); 15 files from one question (chips scroll sideways); 100 answers (one lazy list, labels Today, This week, Earlier).
**Layout - phone (390):** title row with search; the ask bar; "Following" label with "All schedules" on its right and at most three rows; "Answers" under day labels. Bottom navigation unchanged.
**Avoid:** a section per status (it splits one question across the screen), cards with a Read button for every file, a middle screen between a tap and the answer, filter chips that hide most of the tab.
**Chosen, not asked:** unread is a row state, not a section, so the count of rows equals the count of questions; running is a row state for the same reason; the answer's title leads the row because it is what the person remembers finding, while the prompt (often a pasted link) is a poor name; the person confirmed every item in the tab comes from research sessions, so the scope stays.
