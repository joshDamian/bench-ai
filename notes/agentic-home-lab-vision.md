# Bench as an agentic home lab

Agreed with Joshua on 2026-12-12. Moodboard: `bench-agentic-os-moodboard.html` in session 12fd90fb reports.

## The idea

Bench is a base layer for an agentic OS. It runs on top of a normal OS such as Ubuntu or macOS and does not replace it. Today's desktops are made for humans to drive. Bench is a desktop where agents run, repair and create things, and the person owns it and approves what matters.

The work is the Systems: FX ops, the Hyperliquid trader, the Amebo signal hunter. Conversations are not the work. They support it, and you can throw one away without losing context.

## Settled decisions

- The main object is a System. A System is what the person names out loud. The agent proposes how to split things into Systems, and the person corrects it. Several Systems can share one folder.
- Bench is the supervisor. Agents register services and schedules with Bench. Bench starts, restarts and schedules them, collects their logs and reports their health on any machine in the lab. Cron and `setsid nohup` go away. Existing processes come in through a one-time import.
- Folders, git, worktrees and branches stay hidden. Agents decide where things live. The person never has to know a path.
- State lives in the System, not in a chat: its runbook, decision history, configuration and parts. Agents must write back to the System, and Bench enforces this.

## Design rules

1. There are two kinds of user, the person and agents, and they work on the same objects. Each UI action is also a tool, and each tool action shows in the UI.
2. Health is a written promise ("rates under 10 min old"), not only a ping.
3. Each System can have an operator agent. It wakes on events, fixes what the runbook covers, and asks when it cannot or when a capability needs approval.
4. Capabilities and approvals work like permissions. Money, sending and deleting need approval above a set limit.
5. Budgets (money, tokens, machine time) are basic resources, and the supervisor enforces them.

## Lifecycle

Idea, then Draft (a one-off or an experiment), then System (supervised, with promises and an operator), then Archived (stopped, with its memory kept). The agent proposes each step, and the person says yes or no.

## The clients (Mac and Android)

- Home: Needs you first, then the System tiles sorted by what needs attention, then one "What do you want to do?" input. There is no chat list.
- System view: overview, parts, promises, runbook, history, work sessions and budget. The path appears as one small line.
- Phone: the same home as a list, with voice input and one-tap approvals.

## Build order

1. A System registry and supervisor in `server-go/`, with an import of the research project's processes and cron jobs.
2. Health promises and the event stream.
3. A rewritten `Design-brief.md`, then the new home and System views on Mac and Android.
4. Operator agents.

## Open questions

- How much may operators do without asking? The draft answer: restarts need no approval, config changes ask first, and money asks above the person's limit.

## Built to last (added 2026-12-12)

Joshua's standard: Bench is the daily driver, so the design must allow for long life, growth and scale. Patching pieces together is not acceptable.

1. Declared, then reconciled. Each System has a manifest next to its code. Bench keeps actual state in line with declared state.
2. Identity does not depend on place. A System has a stable ID that survives moves of folder or machine.
3. Events are the spine. Views, notifications, operator wake-ups and history all read one append-only event stream.
4. Part kinds are pluggable runners (start, stop, status, logs). Promises use the research manager's check contract: `{"status", "summary", "facts", "action"}`.
5. Dependencies are explicit (Systems, shared resources such as the vault, and later Goals).
6. Policy is data, and every agent action passes through one gate.
7. One versioned API. Clients are views and hold no logic.
8. Migrate by observing first. Bench takes over a part only after its promises have held, and each step can go back.
9. Nothing in Bench code is specific to this lab.

The proposed split of the research project into Systems is in `research-system-split.md` in the session 12fd90fb reports folder.

## Research split, settled with Joshua (2026-12-12)

- HyperFX Simplex node (was "FX ops") and Textile Stitch bot are separate Systems of the same type, an FX liquidity node.
- The stream trader is a part of the Hyperliquid trader.
- The Vault is a home lab application: it manages the wallets on the lab and you open it from the home screen.
- The other Systems as proposed: Meme hunter, Melee farm, and the Drafts Polymarket gap scanner, Polymarket rewards recorder and Delphi agent.

What this adds to the model:

- System types. A type holds the shared runbook, promise kinds and part layout. A new FX liquidity node starts from its type and does not start from nothing.
- Apps beside Systems. Both are built on the same base (manifest, parts, health, history). A System does work on its own and keeps promises. An App is a tool that the person and agents open when they need it, and its main promise is that it opens. Dashboards and portals are Apps too (settled 2026-12-12). A System references the Apps it uses. An App has an optional owner: a System's own dashboard is owned by it and is archived with it, while a standalone App such as the Vault has no owner. The home launcher shows standalone Apps and pinned ones. Owned Apps show on their System and in search. App health is separate from System health, so a dashboard that is down does not mean the System is down.
