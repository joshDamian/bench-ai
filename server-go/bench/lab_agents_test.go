package bench

import (
	"strings"
	"testing"
	"time"
)

// Agent parts (lab_agents.go; docs/SYSTEMS.md section 14b). Every run is a session on the fake
// Claude, which reads its input and never answers, so a run stays open until the test ends it
// by setting its session idle, as the runtime does when a turn ends.

const (
	idAgentA = "01JQZ8V0M3X9K7C4T2R6B8N4AA"
	idAgentB = "01JQZ8V0M3X9K7C4T2R6B8N4AB"
)

func agentService(t *testing.T, files map[string]string) (*Service, string) {
	t.Helper()
	svc := labService(t)
	t.Setenv("BENCH_CLAUDE_BIN", fakeClaude(t))
	dir := labProject(t, svc, "lab", files)
	t.Cleanup(func() {
		svc.Lab.StopAgents()
		for _, s := range svc.Store.all("SELECT id FROM sessions") {
			svc.Runtime.Close(s.Str("id"))
		}
		// Close does not wait for the fake model to exit; one still writing would make the
		// test's temporary folder fail to delete.
		time.Sleep(300 * time.Millisecond)
	})
	return svc, dir
}

func agentSessions(svc *Service) []*Obj {
	return svc.Store.all("SELECT * FROM sessions WHERE purpose='agent' ORDER BY created_at, rowid")
}

func agentRow(svc *Service, slug, part string) *Obj {
	return svc.Store.one("SELECT r.* FROM part_runs r JOIN units u ON u.key=r.unit_key WHERE u.slug=? AND r.part=?", slug, part)
}

func agentPartState(t *testing.T, svc *Service, slug, part string) *Obj {
	t.Helper()
	u, err := svc.Lab.Unit(slug, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range objs(u.Get("parts")) {
		if p.Str("name") == part {
			return p.ObjAt("state")
		}
	}
	t.Fatalf("no part %s in %s", part, slug)
	return nil
}

func makeDue(svc *Service, slug, part string) {
	svc.Store.exec("UPDATE part_runs SET next_run=? WHERE part=? AND unit_key=(SELECT key FROM units WHERE slug=?)",
		isoTime(time.Now().Add(-time.Second)), part, slug)
}

func endRun(svc *Service, sid string) {
	svc.Store.UpdateSession(sid, O("status", "idle"))
}

const digestUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N4AA
kind: system
stage: live
name: Ledger
parts:
  digest:
    kind: agent
    title: Morning digest
    every: 1h
    prompt: Read the ledger and write a three-line digest in the runbook.
`

func TestAgentPartOnEveryStartsAUnitSessionWithItsPromptAndNeverOverlaps(t *testing.T) {
	svc, _ := agentService(t, map[string]string{".bench/units/ledger.yaml": digestUnit})

	svc.Lab.AgentRound()
	runs := agentSessions(svc)
	if len(runs) != 1 {
		t.Fatalf("%d agent sessions after the first round, want 1", len(runs))
	}
	s := runs[0]
	sid := s.Str("id")
	if s.Str("started_by_session") != "schedule" || s.Str("unit_id") != idAgentA || s.Str("title") != "Ledger: Morning digest" {
		t.Fatalf("session started_by %q unit %q title %q", s.Str("started_by_session"), s.Str("unit_id"), s.Str("title"))
	}
	if s.Num("budget") != 2 {
		t.Fatalf("the run's cap is %v, want the unattended run cap of 2", s.Get("budget"))
	}
	msgs := userMessages(svc, sid)
	if len(msgs) != 1 || msgs[0] != "Read the ledger and write a three-line digest in the runbook." {
		t.Fatalf("the first message is not the part's prompt: %q", msgs)
	}
	for _, e := range svc.Store.ListEvents(sid, EventQuery{Limit: 5}) {
		if e.Str("kind") == "user" && !strings.Contains(e.ObjAt("data").Str("context"), `"Ledger"`) {
			t.Fatalf("the run has no Unit context: %s", e.ObjAt("data").Str("context"))
		}
	}
	started := unitEvents(t, svc, idAgentA, "part.started")
	if len(started) != 1 || started[0].Str("actor_kind") != "schedule" || started[0].ObjAt("data").Str("session") != sid {
		t.Fatalf("part.started %s", ToJSON(started))
	}
	st := agentPartState(t, svc, "ledger", "digest")
	if st.Str("status") != "up" || st.Str("session") != sid || !strings.Contains(st.Str("detail"), "A run is going") {
		t.Fatalf("state while running: %s", ToJSON(st))
	}
	if next, ok := parseISO(agentRow(svc, "ledger", "digest").Str("next_run")); !ok || time.Until(next) < 50*time.Minute {
		t.Fatalf("next run %q, want about an hour away", agentRow(svc, "ledger", "digest").Str("next_run"))
	}

	// Its time comes again while the run still goes: no second session, the skip is counted.
	makeDue(svc, "ledger", "digest")
	svc.Lab.AgentRound()
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("%d agent sessions while the first still runs, want 1", n)
	}
	if agentRow(svc, "ledger", "digest").Num("skipped") != 1 {
		t.Fatalf("the skipped run was not counted: %s", ToJSON(agentRow(svc, "ledger", "digest")))
	}
	// part_control start refuses to overlap too.
	if _, err := svc.Lab.Control("ledger", "", "digest", "start", personActor()); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a start during a run: %v", err)
	}

	// The run ends: recorded once, and the state says when it ran and how it ended.
	endRun(svc, sid)
	svc.Lab.AgentRound()
	svc.Lab.AgentRound()
	if done := unitEvents(t, svc, idAgentA, "part.done"); len(done) != 1 || done[0].ObjAt("data").Str("session") != sid {
		t.Fatalf("part.done %s", ToJSON(done))
	}
	st = agentPartState(t, svc, "ledger", "digest")
	if st.Str("status") != "idle" || st.Str("last_result") != "ok" || st.Str("last_run") == "" ||
		!strings.Contains(st.Str("detail"), "it ended well") || !strings.Contains(st.Str("detail"), "Next run at") {
		t.Fatalf("state after the run: %s", ToJSON(st))
	}

	// The next due time starts the next run.
	makeDue(svc, "ledger", "digest")
	svc.Lab.AgentRound()
	if n := len(agentSessions(svc)); n != 2 {
		t.Fatalf("%d agent sessions after the second due time, want 2", n)
	}
}

const watchUnits = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N4AA
kind: system
stage: live
name: Ledger
parts:
  triage:
    kind: agent
    wake: promise_broken
    prompt: A promise broke. Find out why and write it down.
`

const dependentUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N4AB
kind: system
stage: live
name: Reports
uses: [ledger]
parts:
  upstream:
    kind: agent
    wake: dependency_broken
    prompt: The ledger broke a promise. Hold the reports until it recovers.
`

func TestAgentPartRunsOnAnEventAndNotWhileARunGoes(t *testing.T) {
	svc, _ := agentService(t, map[string]string{
		".bench/units/ledger.yaml":  watchUnits,
		".bench/units/reports.yaml": dependentUnit,
	})
	svc.Lab.StartAgents()
	time.Sleep(100 * time.Millisecond)
	if n := len(agentSessions(svc)); n != 0 {
		t.Fatalf("an event-driven part ran with no event: %d sessions", n)
	}
	// An event of a kind the part does not run on starts nothing.
	fire(svc, idAgentA, "part.crashed", "supervisor", "signer stopped")
	time.Sleep(200 * time.Millisecond)
	if n := len(agentSessions(svc)); n != 0 {
		t.Fatalf("a part.crashed started %d runs of a part that runs on promise_broken", n)
	}

	ev := fire(svc, idAgentA, "promise.broken", "supervisor", "The ledger was not written in the last 15 minutes.")
	waitFor(t, func() bool { return len(agentSessions(svc)) == 2 })
	var triage, upstream *Obj
	for _, s := range agentSessions(svc) {
		switch s.Str("unit_id") {
		case idAgentA:
			triage = s
		case idAgentB:
			upstream = s
		}
	}
	if triage == nil || upstream == nil {
		t.Fatalf("want one run in each unit: %s", ToJSON(agentSessions(svc)))
	}
	// A run's row appears a moment before its first message is stored.
	waitFor(t, func() bool {
		return len(userMessages(svc, triage.Str("id"))) > 0 && len(userMessages(svc, upstream.Str("id"))) > 0
	})
	msg := userMessages(svc, triage.Str("id"))[0]
	if !strings.HasPrefix(msg, "A promise broke. Find out why and write it down.") || !strings.Contains(msg, "The ledger was not written") ||
		!strings.Contains(msg, "event #"+jsNum(ev.Num("id"))) {
		t.Fatalf("the event run's first message:\n%s", msg)
	}
	if m := userMessages(svc, upstream.Str("id"))[0]; !strings.Contains(m, "a Unit it uses broke a promise") {
		t.Fatalf("the dependency run's first message:\n%s", m)
	}
	started := unitEvents(t, svc, idAgentA, "part.started")
	if len(started) != 1 || started[0].Num("caused_by") != ev.Num("id") {
		t.Fatalf("part.started is not caused by the event: %s", ToJSON(started))
	}

	// Another broken promise while the run goes starts no second run.
	fire(svc, idAgentA, "promise.broken", "supervisor", "Still not written.")
	time.Sleep(200 * time.Millisecond)
	if n := len(agentSessions(svc)); n != 2 {
		t.Fatalf("%d sessions after a second event during the runs, want 2", n)
	}
	// What an agent run caused itself never starts a run.
	endRun(svc, triage.Str("id"))
	svc.Lab.AgentRound()
	fire(svc, idAgentA, "promise.broken", "schedule", "Caused by the run itself.")
	time.Sleep(200 * time.Millisecond)
	if n := len(agentSessions(svc)); n != 2 {
		t.Fatalf("an event the agent caused itself started a run: %d sessions", n)
	}
	// After the run ended, the next event starts the next run.
	fire(svc, idAgentA, "promise.broken", "supervisor", "Broke again.")
	waitFor(t, func() bool { return len(agentSessions(svc)) == 3 })
	st := agentPartState(t, svc, "ledger", "triage")
	// The fake model can end the run before this reads it, so the run may already be over.
	if (st.Str("status") != "up" && st.Str("status") != "idle") || !strings.Contains(st.Str("detail"), "It runs when a promise broke") {
		t.Fatalf("state of an event-driven part: %s", ToJSON(st))
	}
}

const budgetUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N4AA
kind: system
stage: live
name: Ledger
budget:
  money_per_day: 1
parts:
  digest:
    kind: agent
    every: 1h
    prompt: Write the digest.
`

func TestAgentPartIsRefusedWhenTheUnitsBudgetIsSpent(t *testing.T) {
	svc, _ := agentService(t, map[string]string{".bench/units/ledger.yaml": budgetUnit})
	// Earlier today the Unit's sessions spent $0.60: the run's cap is what is left, $0.40.
	earlier := svc.Store.AddSession(O("title", "earlier", "cwd", t.TempDir(), "provider_id", "claude", "permission_mode", "default", "unit_id", idAgentA))
	svc.Store.UpdateSession(earlier.Str("id"), O("cost", 0.6))

	svc.Lab.AgentRound()
	runs := agentSessions(svc)
	if len(runs) != 1 {
		t.Fatalf("%d runs with budget left, want 1", len(runs))
	}
	if b := runs[0].Num("budget"); b < 0.39 || b > 0.41 {
		t.Fatalf("the run's cap is %v, want what is left of the day's budget, 0.40", b)
	}
	endRun(svc, runs[0].Str("id"))
	svc.Store.UpdateSession(runs[0].Str("id"), O("cost", 0.5))
	svc.Lab.AgentRound()

	// $1.10 spent of $1 a day: the next due run is refused, with why.
	makeDue(svc, "ledger", "digest")
	svc.Lab.AgentRound()
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("%d runs after the budget was spent, want still 1", n)
	}
	skipped := unitEvents(t, svc, idAgentA, "part.skipped")
	if len(skipped) != 1 || !strings.Contains(skipped[0].Str("summary"), "budget is $1.00 a day") || skipped[0].Str("actor_kind") != "schedule" {
		t.Fatalf("part.skipped %s", ToJSON(skipped))
	}
	// A person's start passes the gate but not the budget.
	if _, err := svc.Lab.Control("ledger", "", "digest", "start", personActor()); err != nil {
		t.Fatal(err)
	}
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("a start over budget started a run: %d", n)
	}
	if n := len(unitEvents(t, svc, idAgentA, "part.skipped")); n != 2 {
		t.Fatalf("part.skipped events = %d, want 2", n)
	}
}

func TestAgentPartKeepsItsNextRunAcrossARestart(t *testing.T) {
	svc, _ := agentService(t, map[string]string{".bench/units/ledger.yaml": digestUnit})
	svc.Lab.AgentRound()
	runs := agentSessions(svc)
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1", len(runs))
	}
	endRun(svc, runs[0].Str("id"))
	svc.Lab.AgentRound()
	before := agentRow(svc, "ledger", "digest")
	if before.Str("status") != "ok" || before.Str("next_run") == "" {
		t.Fatalf("row before the restart: %s", ToJSON(before))
	}

	// A new registry over the same database is what a restart of Bench is: nothing in memory.
	restarted := NewRegistry(svc)
	restarted.AgentRound()
	restarted.AgentRound()
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("the restart started a run early: %d sessions", n)
	}
	after := agentRow(svc, "ledger", "digest")
	if after.Str("next_run") != before.Str("next_run") || after.Str("started_at") != before.Str("started_at") || after.Str("status") != "ok" {
		t.Fatalf("the restart lost the schedule or the last run:\nbefore %s\nafter  %s", ToJSON(before), ToJSON(after))
	}
	// And when the time comes, the restarted registry runs it.
	makeDue(svc, "ledger", "digest")
	restarted.AgentRound()
	if n := len(agentSessions(svc)); n != 2 {
		t.Fatalf("the restarted registry did not run the due part: %d sessions", n)
	}
}

func TestAgentPartsAreValidated(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{"    every: 1h\n    wake: promise_broken\n", "exactly one of every, cron and wake"},
		{"", "exactly one of every, cron and wake"},
		{"    wake: lunch\n", "an agent part wakes on one of"},
		{"    on: promise_broken\n", "write wake: promise_broken"},
	} {
		text := manifest(idAgentA, "ledger", "system", "live", "Ledger") + "parts:\n  digest:\n    kind: agent\n    prompt: Do it.\n" + c.body
		_, problems := ParseUnit("ledger", []byte(text))
		found := false
		for _, p := range problems {
			if p.Level == "error" && strings.Contains(p.Message, c.want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q: problems %v, want one saying %q", c.body, problems, c.want)
		}
	}
	ok := manifest(idAgentA, "ledger", "system", "live", "Ledger") + "parts:\n  digest:\n    kind: agent\n    prompt: Do it.\n    cron: \"0 7 * * *\"\n    model: sonnet\n"
	if _, problems := ParseUnit("ledger", []byte(ok)); problemErrors(problems) != 0 {
		t.Fatalf("a valid agent part has problems: %v", problems)
	}
}

// An agent run is unattended spending: its cost counts toward the lab's unattended daily cap
// exactly as a scheduled run's does, and once the cap is reached the next run is skipped.
func TestAgentRunsCountTowardTheUnattendedCap(t *testing.T) {
	svc, _ := agentService(t, map[string]string{".bench/units/ledger.yaml": digestUnit})
	if _, err := svc.Spending().Set(O("daily_cap", 1.0)); err != nil {
		t.Fatal(err)
	}
	before, runsBefore := svc.unattendedSpentToday()
	svc.Lab.AgentRound()
	runs := agentSessions(svc)
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1", len(runs))
	}
	// A session the person started on the same Unit is not unattended.
	mine := svc.Store.AddSession(O("title", "mine", "cwd", t.TempDir(), "provider_id", "claude", "permission_mode", "default", "unit_id", idAgentA))
	svc.Store.UpdateSession(mine.Str("id"), O("cost", 5.0))

	svc.Store.UpdateSession(runs[0].Str("id"), O("cost", 1.25))
	endRun(svc, runs[0].Str("id"))
	svc.Lab.AgentRound()
	after, runsAfter := svc.unattendedSpentToday()
	if after-before < 1.249 || after-before > 1.251 || runsAfter != runsBefore+1 {
		t.Fatalf("unattended spend moved from $%v (%d runs) to $%v (%d runs), want +$1.25 and +1 run", before, runsBefore, after, runsAfter)
	}
	if ok, _, why := svc.unattendedAllowed(""); ok {
		t.Fatalf("the gate still allows unattended runs past the cap (%s)", why)
	}

	makeDue(svc, "ledger", "digest")
	svc.Lab.AgentRound()
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("%d runs past the unattended cap, want still 1", n)
	}
	skipped := unitEvents(t, svc, idAgentA, "part.skipped")
	if len(skipped) != 1 || !strings.Contains(skipped[0].Str("summary"), "Today's $1 cap is reached") {
		t.Fatalf("part.skipped %s", ToJSON(skipped))
	}
}

const unitCapUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N4AA
kind: system
stage: live
name: Ledger
policy:
  spend: { daily_cap: 1 }
parts:
  digest:
    kind: agent
    every: 1h
    prompt: Write the digest.
`

// The Unit's own policy.spend.daily_cap holds its agent runs too.
func TestAgentRunsAreHeldToTheUnitsDailyCap(t *testing.T) {
	svc, _ := agentService(t, map[string]string{".bench/units/ledger.yaml": unitCapUnit})
	svc.Lab.AgentRound()
	runs := agentSessions(svc)
	if len(runs) != 1 {
		t.Fatalf("%d runs, want 1", len(runs))
	}
	svc.Store.UpdateSession(runs[0].Str("id"), O("cost", 1.1))
	endRun(svc, runs[0].Str("id"))
	svc.Lab.AgentRound()
	makeDue(svc, "ledger", "digest")
	svc.Lab.AgentRound()
	if n := len(agentSessions(svc)); n != 1 {
		t.Fatalf("%d runs past the unit's daily cap, want 1", n)
	}
	skipped := unitEvents(t, svc, idAgentA, "part.skipped")
	if len(skipped) != 1 || !strings.Contains(skipped[0].Str("summary"), "of its $1 daily cap") {
		t.Fatalf("part.skipped %s", ToJSON(skipped))
	}
}
