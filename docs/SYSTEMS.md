# Systems, Apps and the supervisor: manifest and registry design

Status: draft for review, 2026-12-12. The vision is in `notes/agentic-home-lab-vision.md`. This document is how to build it.

## Summary

Each thing in the lab is a Unit, declared in a YAML manifest that lives in git next to its code. A Unit is a System (it does work on its own and keeps promises), an App (a UI that people and agents open) or a Resource (something others depend on that does not run, such as a knowledge base). Bench indexes every manifest into a registry. On each machine, a supervisor keeps what runs in line with what is declared. Each change, start, failure, approval and agent action is written to one durable event log. Clients, operators and notifications all read from that log.

Git holds what should be true, Bench's database holds what is true now, and the event log holds what happened. Nothing else is a source of truth.

## 1. Design goals

1. It must survive growth without a rewrite: from 9 Units to hundreds, from one machine to many, and from two kinds of part to many.
2. Agents and the person use the same objects through the same API. A UI action that has no tool does not exist, and the reverse is also true.
3. Each change can be reviewed and undone. Declared state changes only through a manifest diff.
4. It is safe with money. A part that can spend money cannot get more freedom by accident, and every action passes one gate.
5. Nothing in Bench code is specific to this lab. Trading exists only in manifests and checks.

## 2. Objects

```
Type ──instantiates──▶ Unit ◀──uses── Unit
                        │
           ┌────────────┼─────────────┬───────────┐
         Parts       Promises       Policy      Links (Apps it opens)
           │            │
        Runner        Check
           │
        Machine
```

| Object | What it is | Where it lives |
|---|---|---|
| Unit | A System, App or Resource with a stable ID | Manifest in git; indexed in `units` |
| Type | A template for Units of one kind: shared parts layout, promise kinds, runbook outline, inputs | Manifest in git (a type library), versioned |
| Part | One runnable thing in a Unit: a service, a schedule, a job, an agent run | Inside the Unit manifest |
| Promise | A written health promise with a check | Inside the Unit manifest |
| Policy | What actors may do to this Unit without asking | Inside the Unit manifest |
| Machine | The server, a worker, the Mac. Each has labels and capabilities | `workers` table (exists today) |
| Event | One thing that happened, append-only | `events` table |
| Goal | An outcome that can span Units or have none (later) | Out of scope for phase 1 |

Kind and stage are two different fields. Kind is what a Unit is: `system`, `app` or `resource`. Stage is where a Unit is in its life: `draft`, `live` or `archived`. A draft System and a live App are both valid, so the lifecycle works the same for every kind.

## 3. The manifest

### Where it lives

Each repository has a `.bench/units/` folder with one file per Unit, for example `.bench/units/hyperliquid-trader.yaml`. A Unit's `root` is a path relative to the repository. This is how several Units share one folder: the trader, the meme hunter and both FX nodes all live in `research/trading`.

A file per Unit keeps diffs small and avoids merge conflicts when two agents change two Units. A single file per repository would conflict all the time.

Types live in a type library: `.bench/types/<name>.yaml` in any repository, or in Bench's own library at `~/.bench/types/` for types that span projects. A Unit names its type with a version, `type: fx-liquidity-node@1`, so changing a type never silently changes the Units that already use it.

### Identity

`id` is a ULID that Bench writes when it creates the Unit and that never changes. `name` is what you say out loud, and you can change it freely. Links, events and history all point at the `id`, so a renamed or moved Unit keeps everything. Renaming FX ops to HyperFX Simplex node is a one-line change.

### Example: a System with a type

```yaml
# .bench/units/hyperfx-simplex-node.yaml
schema: bench/unit@1
id: 01JF3Q8T6M2W1N0Y7R5K4C9D2E
kind: system
stage: live
name: HyperFX Simplex node
purpose: Agent-managed FX liquidity on HyperFX and Simplex. Prices quotes and keeps cNGN and dollar inventory in its band.
type: fx-liquidity-node@1
root: trading
area: Money

inputs:               # what the type asks each instance for
  venue: hyperfx
  pair: cNGN/USD
  band: [0.2, 0.8]

parts:
  portal:
    kind: service
    run: .venv/bin/python fxops/serve.py
    listen: 127.0.0.1:8770
    restart: always
  collect:
    kind: schedule
    every: 5m
    run: .venv/bin/python fxops/collect.py
  price:
    kind: schedule
    every: 15m
    run: .venv/bin/python hyperfx/price.py --apply
  topup:
    kind: schedule
    cron: "5,20,35,50 * * * *"
    run: .venv/bin/python hyperfx/topup.py --go
    spends: money       # marks the part for the policy gate
  review:
    kind: agent         # a Claude run, as today's schedules start
    cron: "40 6 * * 1"
    prompt: Write the weekly fxops review from fxops/review.py's output.

promises:
  rates-fresh:
    says: FX rates are less than 10 minutes old
    check: { fresh: { file: fxops/state/rates.json, within: 10m } }
  portal-answers:
    says: The portal answers
    check: { http: { part: portal, path: /healthz } }
  inventory-in-band:
    says: cNGN share stays between 20% and 80%
    check: { script: manager/checks/hyperfx_band.py, every: 5m }
    severity: high

uses: [vault, trading-kb]
apps: [hyperfx-portal]

policy:
  restart: auto
  manifest_change: ask
  spend: { ask_above: 200 USD, daily_cap: 500 USD }

secret_files: [trading/keys/hyperfx-agent.json]   # paths only, never values
runbook: trading/fxops/README.md
operator: { on: true, wake: [promise_broken, part_crashed] }
```

### Example: an App that a System owns

```yaml
# .bench/units/trader-dashboard.yaml
schema: bench/unit@1
id: 01JF3Q9A1B2C3D4E5F6G7H8J9K
kind: app
stage: live
name: Trader dashboard
owner: hyperliquid-trader        # archived with it; shown on its page
root: trading
parts:
  web:
    kind: service
    run: .venv/bin/python -m harness.serve --host 127.0.0.1 --port 8765
    listen: 127.0.0.1:8765
    restart: always
open: { mode: embed, part: web, path: / }
promises:
  opens: { says: The dashboard opens, check: { http: { part: web, path: /healthz } } }
```

### Example: a standalone App

```yaml
# .bench/units/vault.yaml
schema: bench/unit@1
id: 01JF3QA7Z9Y8X7W6V5T4S3R2Q1
kind: app
stage: live
name: Vault
purpose: One place for every wallet on the lab. Balances, swaps, bridges, sends.
root: trading
parts:
  web:
    kind: service
    run: .venv/bin/python -m vault.serve
    listen: tailnet:8899
    needs: [tailnet]
    restart: always
open: { mode: embed, part: web, isolate: strict }
policy: { spend: { ask_above: 0 USD } }   # an agent always asks before the Vault sends anything
```

### Schema rules

- `schema: bench/unit@1` is required. Bench reads every older version it has ever shipped and writes only the newest. This is the main protection for long life.
- Unknown keys are kept and reported, not dropped, so a newer manifest read by an older Bench does not lose data.
- Bench publishes the schema as JSON Schema at `/api/schema/unit`. Agents validate before they write, and the UI builds its forms from it.

## 4. The registry

### What is stored where

| Store | Holds | Who writes it |
|---|---|---|
| Git (manifests) | Declared state: parts, promises, policy, links | Bench only, as a commit on behalf of the person or an agent |
| `units` table | An index of manifests: id, name, kind, stage, repo, path, git hash, parsed JSON | The indexer |
| `unit_state` table | Observed state: each part's status, PID or unit, machine, last start, last exit; each promise's state | Supervisors |
| `events` table | Everything that happened | Everyone, append-only |
| `approvals` table | Asks that wait for the person, with their answer | The gate |
| Secret store | Secret values, encrypted at rest | The person, through the UI |

The index is rebuilt from git at any time, so it can never become the source of truth by accident.

### How a change happens

1. An actor (the person in the UI, an agent through a tool, or an operator) proposes a change as a patch to a manifest.
2. Bench validates it against the schema, then runs it through the gate (section 8). The answer is allow, ask or deny.
3. Once allowed, Bench writes the file and commits it with the actor as author: `Bench (operator: hyperfx-simplex-node)` or `Joshua Avoaja`. The commit message says why.
4. The indexer sees the new hash, updates `units`, and writes a `unit.changed` event.
5. Each supervisor reconciles the parts it runs.

Agents never edit `.bench/units/*.yaml` with a plain file write. The tool rejects it and points to `unit_apply`. Without this rule, changes would skip the gate.

### Indexing

The indexer reads `.bench/units/` and `.bench/types/` from each project's main checkout at HEAD. A Unit in a task worktree is a proposal, not a live Unit, until it is merged. This gives Units the same review path as code.

## 5. The supervisor

### One brain, local hands

The registry decides what should run where. On each machine, a local supervisor makes it run. On the server, the supervisor is inside bench-go. On a worker or the Mac, it is inside the worker process, which already holds sticky services (`serviceInfo` in `workers.go`).

A local supervisor does not start processes itself. It hands them to the machine's own init system, through the runner for that machine:

| Runner | Machine | How | Why |
|---|---|---|---|
| `systemd` | Linux with a user systemd | `systemd-run --user --unit=bench-<unit>-<part>` and transient timers | Parts survive a Bench restart or upgrade, get a cgroup for CPU and memory limits, and log to journald. This box already runs `stream-trader` this way. |
| `launchd` | macOS | A generated plist in `~/Library/LaunchAgents/bench.*` | The same reasons, on the Mac |
| `native` | Containers and anything without an init system | A built-in supervisor with restart backoff and log files | The fallback that works everywhere |

This choice matters for long life. A trading service must not stop because Bench was redeployed. Process supervision is a solved problem, and Bench should use what the OS already does well.

### Part kinds

Each kind is a runner plugin with one contract: `apply(spec)`, `stop()`, `status()`, `logs(since)`. Adding a kind adds a plugin, not a new model.

| Kind | What it is |
|---|---|
| `service` | Runs all the time. `restart: always`, `on-failure` or `never`. It can declare `listen`. |
| `schedule` | A command on `every` or `cron`, with a timeout and no overlap by default |
| `job` | A one-off command, such as the 7-day Polymarket recorder, that ends on its own |
| `agent` | A Claude run on a schedule, an event or a page watch. This is today's `schedules` table, now owned by a Unit. |
| `observed` | A process that Bench watches but does not run. Used only during migration (section 11). |

### Placement

A part says what it needs: `needs: [tailnet, browser-session:melee, gpu]`. Machines advertise labels, which already exist in the workers table. The registry places each part on a machine that has all its needs, and keeps it there. It moves a part only when the machine is gone for longer than the part's `move_after`, which is off by default for anything that holds state. The person can pin a part with `on: mac`.

### Logs

Each part's output goes to the init system's log (journald, the unified log, or a file). Bench reads it on demand, through the runner, and does not copy it into SQLite. Events keep only the lines that matter: the last 50 lines on a crash.

## 6. Promises

A promise is a sentence plus a check. Built-in check kinds are shortcuts. Every one of them compiles to the same result shape, which is the research manager's existing contract:

```json
{"status": "ok|warn|fail", "summary": "...", "facts": {}, "action": "..."}
```

| Check | Measures |
|---|---|
| `up` | The part is running |
| `http` | A URL answers 2xx within a time |
| `fresh` | A file, a log or a table changed within a time |
| `silence` | A log had no line matching a pattern for a time (alerts on errors) |
| `metric` | A number from a command or URL is within limits |
| `script` | Any script that prints the contract. The manager's checks move here unchanged. |

The check kinds take these options:

| Check | Options |
|---|---|
| `up` | `part` (default: the only part) |
| `http` | `part` and `path`, or `url`; `expect` status, `within` time |
| `fresh` | `file`, repo-relative; a folder means its newest file; `within` |
| `silence` | `file`, `pattern` (regular expression), `within` (the time with no match) |
| `metric` | exactly one of `run` and `url`; `min` and/or `max`; `within` |
| `script` | `run` or `path`; `within` |

`script` and `metric` run commands in the Unit's repository, with `BENCH_CHECK` and `BENCH_REPO` set. A `.py` path runs as `python3 -I <path>`; a `.sh` path runs as `/bin/sh <path>`; any other path runs directly. The first number in a metric's output is the measurement. `script` reads the last line of output as the contract. A last line that is not a JSON object, or holds no usable status, is a `fail`; a command that could not run at all is a `warn`.

`silence` keeps a cursor per promise, so each log byte is read once. It matches whole lines only and reads only new bytes. A match inside the window is a `fail`; an older match is `ok`; a missing log or unreadable file is a `warn`. `fresh` fails when the file was never written, and warns when its clock is in the future or the file cannot be read.

Each promise moves through `kept`, `at_risk`, `broken` and `recovering`. It needs `fail_after` failures in a row to break (default 2) and `recover_after` passes to recover (default 2), so one slow answer does not page anyone. `warn` never moves the state. Each change of state is an event, and only events wake operators and send notifications.

Checks run where the part runs, so a check on a worker does not need network access from the server.

## 7. Events

One table, append-only:

```
events(id INTEGER PK, at TEXT, unit_id TEXT, part TEXT, kind TEXT,
       actor_kind TEXT, actor_id TEXT, summary TEXT, data JSON, caused_by INTEGER)
index (unit_id, at), (kind, at), (actor_id, at)
```

- `kind` uses dotted names: `part.started`, `part.crashed`, `promise.broken`, `unit.changed`, `approval.asked`, `approval.answered`, `operator.acted`, `app.opened`.
- `actor_kind` is `person`, `agent` (with the session ID), `operator`, `supervisor` or `schedule`. Every change has an author.
- `caused_by` links a fix to the failure that started it, so the history reads as a story: broken, then the operator woke, then the fix was proposed, approved and applied, and then the promise recovered.
- The in-memory `Emitter` (`events.go`) stays for live fan-out to clients. It is fed from the table, so what clients see and what is stored are the same.

Notifications come from events, not from checks: `promise.broken` at any severity, `promise.at_risk` at high or critical severity, `part.crashed` and `unit.takeover_failed`. Each one sends one push, tagged by kind, Unit and part. `approval.asked` sends no push from here because the gate already notifies for it.

Retention: raw events are kept for 180 days, then compacted into one daily summary per Unit. The operator also writes what matters into the runbook. At an estimate of a million events a month, SQLite in WAL mode with these indexes is enough. The table keeps `unit_id` and `at` on every row so that it can later be split by time without a schema change.

Today's `activity` and `task_log` tables become views over `events` in a later phase, so there is one history and not three.

## 8. Policy and the gate

Every action on a Unit, from any actor, passes one function:

```
Gate(actor, unit, action, amount?) → allow | ask(reason) | deny(reason)
```

Policy comes from three layers. Between Bench's defaults and the Unit's `policy` the strictest wins, so a manifest cannot loosen a rule the lab set for it. A decision the person stores for one Unit and action replaces both layers, or "always allow fixes like this" would not mean what the person answered. The stored decisions are shown on the Unit's page and can be revoked. Actions include `restart`, `stop`, `manifest_change`, `secret_read`, `spend`, `send` and `delete`.

A part that can spend gets at least an ask from any actor other than the person, even when the manifest says `allow`. Only the person's own stored allow, made for that Unit and action, clears this floor.

`ask` writes an approval and an `approval.asked` event, and notifies the person's devices. The action waits for the answer. "Always allow fixes like this" is a person override that the gate records with its scope, so it is visible and can be revoked.

Today's unattended spending caps (`spending.go`) become one rule in the gate. They are not a separate system.

The gate controls what goes through Bench. A part that holds a private key can still spend directly in its own code, as the harness does today. For those parts, the gate only controls who may start them, change them or raise their limits. Their own limits, such as `harness/core.py`'s risk engine, stay in their code. This is stated here so that nobody believes the gate covers more than it does.

## 9. Dependencies

`uses` lists other Units. It has three effects:

1. Impact. If the Vault breaks a promise, every System that uses it shows as degraded with the reason, and their operators get one shared event, not many alarms.
2. Order. The supervisor starts the parts a Unit depends on first.
3. Safety. Bench refuses to archive a Unit while live Units still use it, and names them.

## 10. Opening Apps

An App's `open` says how it opens:

| Mode | How |
|---|---|
| `embed` | Inside the Bench client, through the App proxy |
| `browser` | In a browser tab that Bench controls, for sites that refuse to be framed |
| `native` | A Mac app, through `mac_open` |

### The App proxy

Today's preview proxy (`proxyPreview`, `server-go/bench/server.go`) is the starting point, but I read it and found four gaps that must be fixed for daily use:

1. It has a 30-second client timeout and copies the body without flushing. Server-sent events and long responses stall or are cut off.
2. WebSocket upgrades are taken by Bench's own socket handler before the proxy route, so a live App cannot hold a socket through it.
3. It removes every `Cookie` header in both directions. This protects Bench's token, but it breaks any App that has its own login.
4. The App's pages share Bench's origin. In the web client, an App's script could call `/api/...`, and the browser would attach the person's Bench cookie.

The design that fixes all four: each embedded App gets its own origin. In the native clients this is a loopback gateway: a private HTTP origin on `127.0.0.1` with a random port and a random nonce in the path, served by the client and forwarded to the App proxy with the ticket. A custom scheme (`bench-app://<id>/`) was the first plan and cannot carry a POST body, so an App's forms and uploads would fail. In the web client it is a subdomain per App (`<id>.apps.<bench-host>`). On a tailnet a subdomain cannot work: MagicDNS answers machine names only and Tailscale's certificate covers only the machine name, so `<slug>.apps.<machine>.ts.net` never resolves. There each App gets its own HTTPS port on the machine name instead (`https://<machine>.ts.net:9441/`, then 9442, …; a different port is a different origin): Bench serves the App on a loopback port and adds one tailnet-only `tailscale serve --bg --https=<port>` entry for it (never Funnel). Cookies ignore the port, so on a tailnet each App's ticket cookie has its own name (`bench_app_ticket_<slug>`) and the proxy strips Bench's own cookies (`bench`, `aic`, every ticket) before a request reaches an App; an App's own cookies are visible to the other Apps on the same machine name, which a port cannot prevent (2026-12-14). The proxy for that origin authenticates the person with a short-lived, App-scoped ticket, not the Bench token. It passes through the App's own cookies, streams bodies with flushing and no total timeout, and proxies WebSockets. With `isolate: strict`, which the Vault uses, the App gets no Bench bridge at all.

The ticket is 32 random bytes, made by `POST /units/{id}/open` or the `app_open` tool. It names one App, lives 12 hours, and lives in Bench's memory only, so a restart revokes every ticket. A browser can start with `?bench_app_ticket=`; the proxy moves it into the HttpOnly cookie `bench_app_ticket` and takes it out of the URL. A native client may send `X-Bench-App-Ticket` instead. The proxy forwards the ticket to no App and removes it from every request it proxies; every other cookie passes both ways.

The proxy reaches a part on the Bench host directly, and a part placed on a worker through the worker link's byte tunnel (section 14b). The worker opens a tunnel only to the listen address of a part placed on it, on its own machine. When that worker is not linked, the App shows a page that names the machine. A part pinned to a machine that is not an enrolled worker is refused with a message that names the machine. The native clients carry the HTTP proxy and the App's WebSockets through their loopback gateway.

## 11. Lifecycle and migration

### Lifecycle

`draft`, then `live`, then `archived`, for every kind. A draft has a manifest from day one, so nothing runs without one. Moving from draft to live is a manifest change that also adds promises and an operator. The operator proposes it, and the gate asks the person. Archiving stops all parts, keeps the manifest, events and runbook, and archives the Apps the Unit owns.

### Bringing in what runs today

Each running process is adopted in three steps, one part at a time:

1. Observe. Bench writes the manifest with the part as `kind: observed` and a matcher (the command pattern, the cron line, or the systemd unit). Bench checks promises against it but does not touch it. Cron still runs it.
2. Take over. After the part's promises have held for a set time (7 days by default), the person approves the takeover. Bench removes the cron line or stops the old unit, and starts the part through its runner in the same step. The old line is kept in the event, so the step can be undone.
3. Clean up. Home-made watchdogs, such as the `harness.serve` health check, are deleted, because `restart: always` and promises replace them.

The `harness.serve` restart loop is fixed by step 3 at no extra cost. Its manifest says `listen: 127.0.0.1:8765`, and the supervisor checks that address.

## 12. API and tools

All of it goes under `/api/v1/`, so the API can change later without breaking clients that already exist.

| REST | Agent tool | Does |
|---|---|---|
| `GET /units`, `GET /units/{id}` | `unit_list`, `unit_get` | The registry with observed state |
| `POST /units/{id}/apply` | `unit_apply` | Proposes a manifest patch through the gate |
| `POST /units` | `unit_create` | Creates a draft, optionally from a type, with its runbook from the type's outline; through the gate. With no project, Bench makes a repository for it under the projects folder and adds it as a project |
| `POST /units/{id}/spend` | none | A spend of `amount` dollars, gated against the Unit's daily cap and the lab's unattended caps; a body that names a `part` reports as that part. An allowed spend is a `unit.spent` event |
| `POST /units/{id}/parts/{p}/{restart,stop,start}` | `part_control` | Through the gate |
| `POST /units/{id}/parts/{p}/takeover/undo` | `takeover_undo` | Puts back the saved cron lines or systemd units, stops the part Bench started, sets it observed again; through the gate |
| `GET /units/{id}/parts/{p}/logs` | `part_logs` | From the runner |
| `GET /events?unit=&kind=&since=` and a live stream | `events_query` | History and live updates |
| `POST /check` | none | Runs the checks that are due now, without waiting for the loop |
| `GET /approvals`, `POST /approvals/{id}` | none | The person answers. Agents cannot. |
| `GET /types` | `type_list` | The type library |
| `POST /units/{id}/open` | `app_open` | Returns a ticket and the App's origin |
| `POST /units/{id}/runbook/notes` | `runbook_note` | Appends a dated entry to the runbook's Log and commits it; no approval needed |

A session that works on a Unit is linked to it (`sessions.unit_id`). It gets the Unit's runbook, recent events and promise states in its context when it starts. This is what makes conversations disposable.

## 13. What exists and what is new

| Exists today | Becomes |
|---|---|
| `workers` and their labels, the durable `job_queue` | Machines and placement |
| Worker sticky services (`serviceInfo`) | The local supervisor on workers and the Mac |
| `schedules` (agent runs, page watches) | The `agent` part kind, owned by a Unit |
| `Spending` caps | One rule in the gate |
| `activity`, `task_log` | Views over `events` |
| The preview proxy, boards | The App proxy |
| `Emitter` | Live fan-out, fed from `events` |
| The research manager's checks | `script` promises, unchanged |

| New | |
|---|---|
| The manifest schema, the indexer and the `units` table | |
| `unit_state`, `events`, `approvals` and the secret store | |
| The runners: systemd, launchd and native | |
| The gate | |
| The App proxy with per-App origins | |

## 14. Build phases

Each phase ships on its own and leaves the lab working.

1. Registry, read-only. The schema, the indexer, `units` and `events`, the REST and tool reads, and `observed` parts with `up` and `http` promises. Write the research manifests. Bench sees the whole lab and changes nothing. The conformance cases are written in this phase.
2. The supervisor on this server. The systemd runner, the `service` and `schedule` kinds, the gate with restart and manifest_change, and the takeover step. Move the Melee farm first, because it is the smallest and does not touch the money Systems, and then the dashboards.
3. Promises in full and the App proxy. All check kinds with hysteresis, the per-App origins and tickets, and notifications from events.
4. Clients. The new home and the Unit and App views on Mac and Android, after `Design-brief.md` is rewritten. A session linked to a Unit gets the Unit's runbook, recent events and promise states from the server when it starts (section 12), whoever starts it: a client, an agent or the API. Clients do not build this context themselves.
5. Operators, types and workers. Operator agents that wake on events and write what they learn back into the runbook, the type library, and the native and launchd runners for workers and the Mac.
6. Money Systems take-over. The Hyperliquid trader, the meme hunter and both FX nodes, each after its promises have held for 7 days under observation. (2026-12-13: Joshua chose to take all four over at once without the 7-day wait, with `force`, and to fix what breaks. Their Apps are taken over in the same step, so a pause can stop them.)

## 14a. Phase 5 design (2026-12-13)

Decisions that turn phase 5 into code. Three pieces, built separately: operators, types, and runners on workers.

### Operators

- **Waking.** An operator wakes on the events its manifest lists in `operator.wake`: `promise_broken`, `promise_at_risk`, `part_crashed`, `part_failed`, `takeover_failed` and `dependency_broken` (a Unit it `uses` broke a promise). With `operator.on: true` and no list, it wakes on `promise_broken` and `part_crashed`. It wakes only for a live Unit that is not paused or archived.
- **One at a time.** A Unit has at most one open operator session. An event that arrives while one is open is sent into it as a new message, not a new session. Events within 60 seconds of each other wake one session.
- **Limits.** The Unit's `budget` (money and tokens a day) is the hard cap. With no budget, an operator wakes at most once in 30 minutes and six times a day per Unit. A wake that is refused records `operator.skipped` with why, and so does a wake with no model ready.
- **The session.** It is a normal session linked to the Unit (`unitId`), so it starts from the Unit's runbook, promises and events (section 12), with `started_by` = `operator` and a title from what woke it. Its first message says what happened, links the event (`caused_by`), and gives the rules: read the runbook first, act through the tools, record what you learn.
- **Authority.** Tools in an operator session act as actor kind `operator`, id = the Unit's id. The gate treats an operator like an agent: restart and manifest changes follow the Unit's policy, and a part that spends always asks.
- **Writing back.** A tool, `runbook_note`, and `POST /api/v1/units/:id/runbook/notes` append a dated entry to the Unit's runbook under `## Log`, committed with the operator as author. A Unit whose manifest names no runbook uses `.bench/runbooks/<slug>.md` in its repository, and reading the runbook falls back to the same path. A note is not a manifest change, so it needs no approval.
- **Bench enforces it.** When an operator session stops working and it acted through the gate, or was woken by a broken promise, without writing a note, Bench sends it one more message asking for the note. If it still writes none, Bench records `operator.unrecorded`, which notifies the person.
- **Events.** `operator.woke` (caused by the waking event), `operator.acted`, `operator.noted`, `operator.skipped`, `operator.unrecorded`.

### Types

- **Creating from a type.** `POST /api/v1/units` and the `unit_create` tool take a project, a slug, a name, a kind, an area, a type (`name@version`) and its inputs. They write a draft manifest at `.bench/units/<slug>.yaml` with the type's promises and parts layout, the inputs filled in, and a runbook at `.bench/runbooks/<slug>.md` made from the type's outline. The write goes through the gate as `unit_create` and is committed.
- **Inheriting.** A Unit with a type has the type's promises unless it declares a promise with the same key, which replaces it. The type's version is pinned, so a new version changes nothing until a Unit names it.

### Runners on workers

- **Native runner.** A built-in supervisor for machines without an init system: it starts each part in its own process group, restarts it with backoff from 1 second to 60 seconds, writes its output to a log file, and keeps a pid file, so it takes the process back after a restart of Bench or the worker.
- **launchd runner.** On a Mac, a part is a generated plist in `~/Library/LaunchAgents/bench.<unit>.<part>.plist`, loaded with `launchctl bootstrap gui/<uid>`; schedules use `StartInterval` or `StartCalendarInterval`; logs go to `~/Library/Logs/Bench/`.
- **Placement.** A part pinned with `on:` runs on that machine; a part with `needs:` runs on a connected worker that has every label; anything else runs on the server. A placed part stays where it is; it moves only when `move_after` is set and the machine has been gone that long.
- **The worker's supervisor.** The server sends each worker the specs of the parts placed on it over the worker link; the worker reconciles them with its runner (launchd on a Mac, systemd where it has one, native otherwise) and reports each part's state back, which the server records as it does for its own parts. Checks of a placed part (`up`, `http`, `fresh`, `silence`, `metric`, `script`) run on that worker, and their results come back the same way.

## 14b. Completing the design (2026-12-13)

Everything the design names that phases 1 to 5 left out, decided so it can be built before any deploy.

### Agent and job parts
- **`agent`** is a Claude run owned by a Unit. It runs on `every` or `cron`, or on an event (`wake: <wake name>`, the same names as `operator.wake`; `on:` keeps its one meaning, pinning a part to a machine). Each run is a session linked to the Unit (`unitId`, `started_by` = `schedule`), so it starts from the Unit's context, with the part's `prompt` as its first message, the part's `model` when set, and the Unit's budget as its cap. A run never overlaps the last one. Its state is `up` while running, and the part's status says when it last ran and how it ended. Today's standalone `schedules` stay as they are; a schedule can be moved into a Unit by writing it as an agent part.
- **`job`** is a one-off command. It runs once for each applied fingerprint, to the end, with the part's `timeout`. Its state is `done` (exit 0) or `failed` (with the exit code and the last 50 lines). A job is run again only when its fingerprint changes or a person asks (`part_control start`).

### Dependencies
- **Impact.** A live Unit that `uses` a Unit whose state is broken shows `degraded`, with the name of the Unit it waits on. One `unit.degraded` event is written for each dependent when it happens, and one `unit.recovered` when it clears. A dependent's own broken promise always wins over degraded.
- **Order.** In each round, the supervisor applies the parts of the Units a Unit uses before its own. A cycle in `uses` is a problem on each Unit in it, and those parts are applied in name order.
- **Safety.** Archiving a Unit that a live Unit uses is refused with the names of the Units that use it. Archiving the dependents first, or removing the `uses`, lets it through.

### The gate's spending rule
- `policy.spend.daily_cap` is enforced. The gate counts a Unit's money spent today: its sessions' cost, plus amounts its parts report through the `spend` action. A spend that would pass the cap is denied for every actor except the person. The lab-wide unattended caps in `spending.go` become the gate's default `spend` layer, and the separate checks are removed.

### Units without code
- `unit_create` without a project creates a small git repository for the Unit under the projects folder, named after its slug, with its manifest and runbook in the first commit, and adds it as a project.

### Manifest writes only through the gate
- A session's `Write`, `Edit` or `MultiEdit` of a path that matches `.bench/units/*.yaml` or `.bench/types/*.yaml` is denied by the tool hook, with a message that points to `unit_apply`. A shell command that writes there is denied too, as far as a command line shows it.

### Pausing a System (2026-12-13)
A pause is the person's word for the whole System, so everything that belongs to it pauses with it.
- Every `service` and `schedule` part is held stopped, agent parts start no new run, and promises are not checked. Resume starts them as the manifest declares them.
- A part taken over while the System is paused is taken over (its cron line removed, its runner unit written) but held stopped, and Resume starts it with the rest. Bench never starts work in a paused System.
- A part that is still `observed` keeps running where it runs: Bench does not own it. This is why the money Systems are taken over (phase 6): only a part Bench runs can be paused.
- The person chooses, at each pause, what happens to the System's Apps (its `apps:`): `apps: keep` (the default) leaves them open and each one says its System is paused (`system_paused` on the App); `apps: stop` pauses each App with the System (`paused.with` names the System), and Resume of the System brings back exactly those Apps. `POST /api/v1/units/:id/pause` takes `{reason, apps}`.

### Pins on Home (2026-12-13)
Home shows a short, busiest-first selection of each kind, and each section ends with "All … · N" (Design-brief.md, Home). The person can pin an App, an automation or a code project so it always shows, first in its section. Pins are the server's, so every device shows the same Home: `GET /api/v1/pins` lists them, `POST /api/v1/pins` with `{kind: unit|project, id, pinned}` changes one and answers the list.

### Undoing a takeover
- `POST /api/v1/units/:id/parts/:p/takeover/undo` and the `takeover_undo` tool put the saved cron lines (or the old systemd unit) back, stop the part Bench started, and set the part back to `observed` in the manifest, in one step through the gate, with a `part.takeover_undone` event.

### Apps on workers
- The worker link carries a byte tunnel: the server asks a worker to open a TCP connection to an address on that machine, and bytes flow both ways over the link in binary frames until either side closes. The App proxy dials a part on a worker through this tunnel, so an App on a worker is opened exactly like one on the server: streaming, cookies and WebSockets included.
- The native clients' loopback gateways carry WebSockets as well as HTTP, so a live App works inside a native App frame.

### Events over time
- Raw events older than 180 days are deleted by the housekeeper, after a daily summary per Unit (counts by kind, the first and last time) is written for every day they cover, as an `events.summary` event.
- `activity` and `task_log` become views over `events`: their writers write events, the old tables are migrated into `events` once, and the views keep the old read shapes so existing readers and clients work unchanged.

## 15. Decisions on the open questions (Joshua, 2026-12-12)

1. Secrets: files now, a store later. Keys stay as files with mode 0600, and a manifest names them with `secret_files:`. An encrypted Bench store comes in a later phase. Services can start even when Bench is down.
2. The systemd runner works on this box: lingering is on for `dev` (`loginctl show-user dev` gives `Linger=yes`), and `stream-trader` is active as a user unit.
3. A Unit with no code gets a small git repository that Bench creates and manages, so every Unit has a history and the same review path.
4. Only Joshua approves for now. The schema keeps room for named approvers per Unit later.
5. All the remodelling work goes on one branch, `systems`. Bench splits and merges the work itself until the new model works end to end. It does not go through the usual PR review.
