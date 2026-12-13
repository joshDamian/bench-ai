package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Operators (lab_operator.go, lab_runbook.go; docs/SYSTEMS.md section 14a). Every session here
// runs the fake Claude, which reads its input and never answers, so a session stays open.

const (
	idOpA = "01JQZ8V0M3X9K7C4T2R6B8N3AA"
	idOpB = "01JQZ8V0M3X9K7C4T2R6B8N3AB"
	idOpC = "01JQZ8V0M3X9K7C4T2R6B8N3AC"
	idOpD = "01JQZ8V0M3X9K7C4T2R6B8N3AD"
	idOpE = "01JQZ8V0M3X9K7C4T2R6B8N3AE"
)

// operatorService is a lab with the waker running, a short grouping window, and the fake Claude.
func operatorService(t *testing.T, files map[string]string) (*Service, string) {
	t.Helper()
	svc := labService(t)
	t.Setenv("BENCH_CLAUDE_BIN", fakeClaude(t))
	was := operatorWindow
	operatorWindow = 300 * time.Millisecond
	t.Cleanup(func() { operatorWindow = was })
	dir := labProject(t, svc, "lab", files)
	svc.Lab.StartOperators()
	t.Cleanup(func() {
		svc.Lab.StopOperators()
		for _, s := range svc.Store.all("SELECT id FROM sessions") {
			svc.Runtime.Close(s.Str("id"))
		}
	})
	return svc, dir
}

func operatorOn(id, slug, name, extra string) string {
	return manifest(id, slug, "system", "live", name) + "operator:\n  on: true\n" + extra
}

// fire writes an event and sends it to the live stream, as the checker and supervisor do.
func fire(svc *Service, unitID, kind, actorKind, summary string) *Obj {
	ev := newEvent(unitID, "", kind, actorKind, "test", summary, O())
	id, err := insertEvent(svc.Store.DB, nil, ev)
	if err != nil {
		panic(err)
	}
	ev.Set("id", float64(id))
	svc.Lab.publish(ev)
	return ev
}

// operatorSessions lists the operator sessions the waker has finished starting: its row is
// written after the first message is sent.
func operatorSessions(svc *Service) []*Obj {
	return svc.Store.all(`SELECT s.* FROM sessions s JOIN operator_sessions o ON o.session_id=s.id
		WHERE s.purpose='operator' ORDER BY s.created_at, s.rowid`)
}

func userMessages(svc *Service, sid string) []string {
	var out []string
	for _, e := range svc.Store.ListEvents(sid, EventQuery{Limit: 200}) {
		if e.Str("kind") == "user" {
			out = append(out, e.ObjAt("data").Str("text"))
		}
	}
	return out
}

func labEventsOf(svc *Service, kind string) []*Obj {
	out := []*Obj{}
	for _, row := range svc.Store.all("SELECT * FROM events WHERE kind=? ORDER BY id", kind) {
		out = append(out, eventOut(row))
	}
	return out
}

// settle waits long enough for the waker to have acted on what was fired, window included.
func settle() { time.Sleep(operatorWindow*2 + 200*time.Millisecond) }

func TestOperatorWakesOnABrokenPromiseWithOneSession(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
	})
	ev := fire(svc, idVault, "promise.broken", "supervisor", "The ledger was not written in the last 15 minutes.")
	// A second event inside the window does not start a second session.
	second := fire(svc, idVault, "part.crashed", "supervisor", "signer stopped")
	waitFor(t, func() bool { return len(labEventsOf(svc, "operator.woke")) == 1 })

	s := svc.Store.GetSession(operatorSessions(svc)[0].Str("id"))
	sid := s.Str("id")
	if s.Str("started_by_session") != "operator" || s.Str("purpose") != "operator" || s.Str("unit_id") != idVault {
		t.Fatalf("session started_by %q purpose %q unit %q", s.Str("started_by_session"), s.Str("purpose"), s.Str("unit_id"))
	}
	if !strings.HasPrefix(s.Str("title"), "Operator: The ledger was not written") {
		t.Fatalf("title %q", s.Str("title"))
	}
	msgs := userMessages(svc, sid)
	if len(msgs) == 0 {
		t.Fatal("the operator was given no first message")
	}
	first := msgs[0]
	for _, want := range []string{"operator of Vault", "a promise broke", "The ledger was not written",
		"event #" + jsNum(ev.Num("id")), "Read the runbook first", "Act only through the Bench tools", "runbook_note"} {
		if !strings.Contains(first, want) {
			t.Fatalf("the first message lacks %q:\n%s", want, first)
		}
	}
	// The Unit's context comes from the server, as for any session linked to a Unit.
	for _, e := range svc.Store.ListEvents(sid, EventQuery{Limit: 5}) {
		if e.Str("kind") == "user" && !strings.Contains(e.ObjAt("data").Str("context"), `"Vault"`) {
			t.Fatalf("the first message has no Unit context: %s", e.ObjAt("data").Str("context"))
		}
	}
	woke := labEventsOf(svc, "operator.woke")
	if len(woke) != 1 || woke[0].Num("caused_by") != ev.Num("id") || woke[0].ObjAt("data").Str("session") != sid ||
		woke[0].Str("actor_kind") != "operator" || woke[0].Str("actor_id") != idVault {
		t.Fatalf("operator.woke %s", ToJSON(woke))
	}

	// The event inside the window reaches the open session as one more message, at the window's end.
	waitFor(t, func() bool { return len(userMessages(svc, sid)) == 2 })
	if m := userMessages(svc, sid)[1]; !strings.Contains(m, "More happened to Vault") || !strings.Contains(m, "event #"+jsNum(second.Num("id"))) {
		t.Fatalf("the grouped event's message: %s", m)
	}
	settle()
	if n := len(operatorSessions(svc)); n != 1 {
		t.Fatalf("%d operator sessions, want 1", n)
	}
	if n := len(labEventsOf(svc, "operator.woke")); n != 1 {
		t.Fatalf("%d wakes, want 1", n)
	}

	// The session's tools act as the operator of the Unit, and each gated action is recorded.
	if a := sessionActor(svc, sid); a.Kind != "operator" || a.ID != idVault {
		t.Fatalf("actor %+v", a)
	}
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, sid)
	out := toolText(tools["unit_apply"](context.Background(), O("unit", "vault", "patch", "purpose: Holds the keys.\n")))
	if !strings.Contains(out, "Waiting for the person") {
		t.Fatalf("unit_apply said: %s", out)
	}
	ap := svc.Lab.Approvals("pending")
	list := objs(ap.Get("approvals"))
	if len(list) != 1 || list[0].Str("actor_kind") != "operator" || list[0].Str("actor_id") != idVault {
		t.Fatalf("approvals %s", ToJSON(ap))
	}
	acted := labEventsOf(svc, "operator.acted")
	if len(acted) != 1 || acted[0].ObjAt("data").Str("decision") != "ask" || acted[0].ObjAt("data").Str("session") != sid ||
		acted[0].Num("caused_by") != woke[0].Num("id") {
		t.Fatalf("operator.acted %s", ToJSON(acted))
	}
	// An operator's own Bench tools need no card from the person: the gate is the authority.
	for _, name := range []string{"part_control", "unit_apply", "runbook_note"} {
		if a := BenchApproval(toolPrefix+name, O(), s, svc.Store.GetTask); a == nil || !a.Allow {
			t.Fatalf("%s asks for a card in an operator session", name)
		}
	}
	if a := BenchApproval(toolPrefix+"part_control", O(), O("permission_mode", "default"), svc.Store.GetTask); a == nil || a.Allow {
		t.Fatal("part_control in an ordinary session lost its card")
	}
}

func TestOperatorSendsLaterEventsIntoTheOpenSession(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
	})
	fire(svc, idVault, "promise.broken", "supervisor", "first break")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
	sid := operatorSessions(svc)[0].Str("id")
	settle()
	later := fire(svc, idVault, "part.crashed", "supervisor", "signer stopped again")
	waitFor(t, func() bool { return len(userMessages(svc, sid)) == 2 })
	if m := userMessages(svc, sid)[1]; !strings.Contains(m, "signer stopped again") || !strings.Contains(m, "event #"+jsNum(later.Num("id"))) {
		t.Fatalf("delivered %q", m)
	}
	// What the operator caused itself is not sent back in: the tool already told it.
	fire(svc, idVault, "part.crashed", "operator", "signer stopped after the operator's restart")
	settle()
	if n := len(userMessages(svc, sid)); n != 2 {
		t.Fatalf("%d messages: an operator's own event was sent back into its session", n)
	}
	if n := len(operatorSessions(svc)); n != 1 {
		t.Fatalf("%d sessions", n)
	}
	// Once the session is archived, the operator's own failure may wake it again, but only
	// within the rate: it woke minutes ago, so this is skipped and says why.
	if _, err := svc.ArchiveSession(sid, true); err != nil {
		t.Fatal(err)
	}
	fire(svc, idVault, "part.crashed", "operator", "signer stopped after the operator's restart")
	waitFor(t, func() bool { return len(labEventsOf(svc, "operator.skipped")) == 1 })
	if why := labEventsOf(svc, "operator.skipped")[0].ObjAt("data").Str("reason"); !strings.Contains(why, "once in 30 minutes") {
		t.Fatalf("reason %q", why)
	}
	if n := len(operatorSessions(svc)); n != 1 {
		t.Fatalf("%d sessions after an operator's own event", n)
	}
}

func TestOperatorWakesForADependency(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml":  manifest(idVault, "vault", "system", "live", "Vault"),
		".bench/units/trader.yaml": operatorOn(idTrader, "trader", "Trader", "  wake: [dependency_broken]\nuses:\n  - vault\n"),
	})
	fire(svc, idVault, "promise.broken", "supervisor", "The vault stopped answering.")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
	s := operatorSessions(svc)[0]
	if s.Str("unit_id") != idTrader || !strings.Contains(userMessages(svc, s.Str("id"))[0], "a Unit it uses broke a promise") {
		t.Fatalf("session %s: %v", ToJSON(s), userMessages(svc, s.Str("id")))
	}
}

func TestOperatorDoesNotWakeOutsideItsRules(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/paused-one.yaml":   operatorOn(idOpA, "paused-one", "Paused one", ""),
		".bench/units/archived-one.yaml": manifest(idOpB, "archived-one", "system", "archived", "Archived one") + "operator:\n  on: true\n",
		".bench/units/off-one.yaml":      manifest(idOpC, "off-one", "system", "live", "Off one") + "operator:\n  on: false\n",
		".bench/units/picky-one.yaml":    operatorOn(idOpD, "picky-one", "Picky one", "  wake: [part_crashed]\n"),
		".bench/units/draft-one.yaml":    manifest(idOpE, "draft-one", "system", "draft", "Draft one") + "operator:\n  on: true\n",
	})
	if _, err := svc.Lab.Pause("paused-one", "testing", "", personActor()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{idOpA, idOpB, idOpC, idOpD, idOpE} {
		fire(svc, id, "promise.broken", "supervisor", "broken")
	}
	// An event that is no wake at all.
	fire(svc, idOpD, "unit.changed", "person", "renamed")
	settle()
	if n := len(operatorSessions(svc)); n != 0 {
		t.Fatalf("%d operator sessions started outside the rules", n)
	}
	if n := len(labEventsOf(svc, "operator.woke")) + len(labEventsOf(svc, "operator.skipped")); n != 0 {
		t.Fatalf("%d operator events for units it must not wake for", n)
	}
	// The picky one does wake on what it lists.
	fire(svc, idOpD, "part.crashed", "supervisor", "stopped")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
}

func TestOperatorIsHeldToItsRateAndBudget(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/rated.yaml":    operatorOn(idOpA, "rated", "Rated", ""),
		".bench/units/budgeted.yaml": operatorOn(idOpB, "budgeted", "Budgeted", "budget:\n  money_per_day: 1\n"),
		".bench/units/busy.yaml":     operatorOn(idOpC, "busy", "Busy", ""),
	})
	// Rated woke ten minutes ago.
	past := newEvent(idOpA, "", "operator.woke", "operator", idOpA, "woke", O())
	past.Set("at", isoTime(time.Now().Add(-10*time.Minute)))
	insertEvent(svc.Store.DB, nil, past)
	fire(svc, idOpA, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(labEventsOf(svc, "operator.skipped")) == 1 })
	sk := labEventsOf(svc, "operator.skipped")[0]
	if !strings.Contains(sk.ObjAt("data").Str("reason"), "once in 30 minutes") || sk.Str("unit_id") != idOpA {
		t.Fatalf("rate skip %s", ToJSON(sk))
	}

	// Busy woke six times today, each long enough ago.
	midnight, _ := time.Parse("2006-01-02T15:04:05.000Z", StartOfDay(time.Now()))
	if time.Since(midnight) > 40*time.Minute {
		for i := 0; i < 6; i++ {
			e := newEvent(idOpC, "", "operator.woke", "operator", idOpC, "woke", O())
			e.Set("at", isoTime(midnight.Add(time.Duration(i+1)*time.Second)))
			insertEvent(svc.Store.DB, nil, e)
		}
		fire(svc, idOpC, "promise.broken", "supervisor", "broken")
		waitFor(t, func() bool { return len(labEventsOf(svc, "operator.skipped")) == 2 })
		if why := labEventsOf(svc, "operator.skipped")[1].ObjAt("data").Str("reason"); !strings.Contains(why, "6 times today") {
			t.Fatalf("day skip %q", why)
		}
	} else {
		t.Log("too close to midnight to test the daily limit apart from the 30-minute one")
	}

	// Budgeted has spent its dollar today. A budget replaces the rate, so only the budget speaks.
	spent, err := svc.CreateSession(O("unitId", "budgeted", "title", "earlier work"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Store.exec("UPDATE sessions SET cost=1.5 WHERE id=?", spent.Str("id"))
	fire(svc, idOpB, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool {
		for _, e := range labEventsOf(svc, "operator.skipped") {
			if e.Str("unit_id") == idOpB {
				return true
			}
		}
		return false
	})
	for _, e := range labEventsOf(svc, "operator.skipped") {
		if e.Str("unit_id") == idOpB && !strings.Contains(e.ObjAt("data").Str("reason"), "budget is $1.00 a day") {
			t.Fatalf("budget skip %s", ToJSON(e))
		}
	}
	if n := len(operatorSessions(svc)); n != 0 {
		t.Fatalf("%d sessions started past a limit", n)
	}
	// Under budget it wakes, even right after another wake: the budget is the cap, not the rate.
	svc.Store.exec("UPDATE sessions SET cost=0.1 WHERE id=?", spent.Str("id"))
	past = newEvent(idOpB, "", "operator.woke", "operator", idOpB, "woke", O())
	past.Set("at", isoTime(time.Now().Add(-time.Minute)))
	insertEvent(svc.Store.DB, nil, past)
	settle()
	fire(svc, idOpB, "promise.broken", "supervisor", "broken again")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
}

func TestOperatorSkipsWhenNoModelIsReady(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
	})
	// No login anywhere: the default Claude login and every other provider are not ready.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	for _, p := range svc.Store.ListProviders() {
		if ok, _ := ProviderReady(p); ok {
			t.Skipf("provider %s is ready on this machine; this test needs none", p.Str("name"))
		}
	}
	fire(svc, idVault, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(labEventsOf(svc, "operator.skipped")) == 1 })
	sk := labEventsOf(svc, "operator.skipped")[0]
	if !strings.HasPrefix(sk.ObjAt("data").Str("reason"), "No model is ready") {
		t.Fatalf("skip %s", ToJSON(sk))
	}
	if !strings.Contains(sk.Str("summary"), "The operator of Vault did not wake") {
		t.Fatalf("summary %q", sk.Str("summary"))
	}
	if n := len(operatorSessions(svc)); n != 0 {
		t.Fatalf("%d sessions", n)
	}
}

func TestGateTreatsAnOperatorAsAnAgent(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault") + "policy:\n  restart: allow\n  stop: ask\n",
	})
	op := gateActor{Kind: "operator", ID: idVault}
	agent := gateActor{Kind: "agent", ID: "s1"}
	plain := gateTarget{UnitID: idVault, UnitName: "Vault", Part: "signer"}
	spends := plain
	spends.Spends = true
	cases := []struct {
		target gateTarget
		action string
		want   string
	}{
		{plain, "restart", "allow"},       // the Unit's policy allows it
		{plain, "stop", "ask"},            // the Unit's policy asks
		{spends, "restart", "ask"},        // the spending floor, whatever the policy says
		{plain, "manifest_change", "ask"}, // Bench's default
		{plain, "delete", "deny"},         // never for an agent
		{plain, "secret_read", "ask"},     //
		{gateTarget{UnitID: idVault}, "spend", "ask"},
	}
	for _, c := range cases {
		got, _ := svc.Lab.gate(op, c.target, c.action)
		same, _ := svc.Lab.gate(agent, c.target, c.action)
		if got != c.want || got != same {
			t.Fatalf("%s (spends %v): operator %s, agent %s, want %s", c.action, c.target.Spends, got, same, c.want)
		}
	}
	// Only the person's own stored allow clears the floor, for an operator as for an agent.
	svc.Store.exec("INSERT INTO policy_overrides(unit_id,action,decision,at,by) VALUES(?,?,?,?,?)", idVault, "restart", "allow", isoNow(), "person")
	if got, _ := svc.Lab.gate(op, spends, "restart"); got != "allow" {
		t.Fatalf("with the person's stored allow: %s", got)
	}
}

func TestRunbookNoteWritesCommitsAndReads(t *testing.T) {
	svc, dir := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
		".bench/units/desk.yaml":  manifest(idDesk, "desk", "system", "live", "Desk") + "runbook: ops/desk.md\n",
		"ops/desk.md":             "# Desk\n\n## Log\n\n### earlier\nold note\n\n## Contacts\nAsk Joshua.\n",
	})
	ts := labServer(t, svc)

	// No runbook named and none on disk: nothing to read yet.
	if _, rb := getJSON(t, ts, "/api/v1/units/vault/runbook"); rb.Bool("found") || rb.Str("path") != "" {
		t.Fatalf("before %s", ToJSON(rb))
	}
	code, res := postJSON(t, ts, "/api/v1/units/vault/runbook/notes", `{"text":"Restarted the signer by hand; it answers again."}`)
	if code != 200 || !res.Bool("created") || res.Str("path") != ".bench/runbooks/vault.md" || res.Str("author") != "Bench" {
		t.Fatalf("note %d %s", code, ToJSON(res))
	}
	b, err := os.ReadFile(filepath.Join(dir, ".bench/runbooks/vault.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.HasPrefix(text, "# Vault runbook\n") || !strings.Contains(text, "\n## Log\n\n### ") ||
		!strings.Contains(text, " — Bench\nRestarted the signer by hand; it answers again.\n") {
		t.Fatalf("the runbook is:\n%s", text)
	}
	// Committed by the person's git identity, and nothing left uncommitted.
	if who, _ := Git(dir, []string{"log", "-1", "--format=%an|%s"}); !strings.HasPrefix(strings.TrimSpace(who), "Bench|Runbook vault: a note from Bench") {
		t.Fatalf("last commit %q", who)
	}
	if st, _ := Git(dir, []string{"status", "--porcelain"}); strings.TrimSpace(st) != "" {
		t.Fatalf("uncommitted: %q", st)
	}
	// Reading falls back to the same file.
	code, rb := getJSON(t, ts, "/api/v1/units/vault/runbook")
	if code != 200 || !rb.Bool("found") || rb.Str("path") != ".bench/runbooks/vault.md" || !strings.Contains(rb.Str("text"), "it answers again") {
		t.Fatalf("after %d %s", code, ToJSON(rb))
	}
	noted := labEventsOf(svc, "operator.noted")
	if len(noted) != 1 || noted[0].Str("actor_kind") != "person" || noted[0].ObjAt("data").Str("commit") != res.Str("commit") {
		t.Fatalf("operator.noted %s", ToJSON(noted))
	}

	// An operator's note is signed and committed as the operator, under the same Log.
	fire(svc, idVault, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
	sid := operatorSessions(svc)[0].Str("id")
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, sid)
	out := toolText(tools["runbook_note"](context.Background(), O("text", "The ledger was late because the disk was full.")))
	if !strings.Contains(out, "Added to the runbook of Vault") {
		t.Fatalf("runbook_note said: %s", out)
	}
	if who, _ := Git(dir, []string{"log", "-1", "--format=%an <%ae>"}); strings.TrimSpace(who) != "Bench (operator: vault) <operator@bench.local>" {
		t.Fatalf("operator commit author %q", who)
	}
	b, _ = os.ReadFile(filepath.Join(dir, ".bench/runbooks/vault.md"))
	if strings.Count(string(b), "## Log") != 1 || !strings.Contains(string(b), " — Bench (operator: vault)\nThe ledger was late") ||
		strings.Index(string(b), "it answers again") > strings.Index(string(b), "disk was full") {
		t.Fatalf("the runbook is:\n%s", b)
	}
	noted = labEventsOf(svc, "operator.noted")
	if len(noted) != 2 || noted[1].Str("actor_kind") != "operator" || noted[1].ObjAt("data").Str("session") != sid || noted[1].Num("caused_by") == 0 {
		t.Fatalf("operator.noted %s", ToJSON(noted))
	}
	// An operator writes only in its own Unit's runbook.
	if out := toolText(tools["runbook_note"](context.Background(), O("unit", "desk", "text", "x"))); !strings.Contains(out, "only in its own") {
		t.Fatalf("an operator wrote elsewhere: %s", out)
	}

	// A named runbook gets the note at the end of its Log, before the next section.
	if code, res := postJSON(t, ts, "/api/v1/units/desk/runbook/notes", `{"text":"New note."}`); code != 200 || res.Bool("created") {
		t.Fatalf("desk note %d %s", code, ToJSON(res))
	}
	b, _ = os.ReadFile(filepath.Join(dir, "ops/desk.md"))
	d := string(b)
	if !(strings.Index(d, "old note") < strings.Index(d, "New note.") && strings.Index(d, "New note.") < strings.Index(d, "## Contacts")) {
		t.Fatalf("desk runbook:\n%s", d)
	}
	// Bad requests.
	if code, _ := postJSON(t, ts, "/api/v1/units/vault/runbook/notes", `{"text":"  "}`); code != 400 {
		t.Fatalf("empty note: %d", code)
	}
	if code, _ := postJSON(t, ts, "/api/v1/units/nope/runbook/notes", `{"text":"x"}`); code != 404 {
		t.Fatalf("unknown unit: %d", code)
	}
}

func TestOperatorIsAskedOnceForItsNoteThenRecorded(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
		".bench/units/desk.yaml":  operatorOn(idDesk, "desk", "Desk", ""),
	})
	var pushMu sync.Mutex
	var pushes []*Obj
	svc.Notifier = func(m *Obj) int {
		pushMu.Lock()
		pushes = append(pushes, m)
		pushMu.Unlock()
		return 1
	}
	svc.Lab.StartNotifications()

	fire(svc, idVault, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
	sid := operatorSessions(svc)[0].Str("id")
	done := func() { svc.Runtime.Emit("turn-done", TurnDone{Session: svc.Store.GetSession(sid), OK: true}) }

	done()
	waitFor(t, func() bool { return len(userMessages(svc, sid)) == 2 })
	if m := userMessages(svc, sid)[1]; m != operatorReminder {
		t.Fatalf("reminder %q", m)
	}
	done()
	waitFor(t, func() bool { return len(labEventsOf(svc, "operator.unrecorded")) == 1 })
	done()
	time.Sleep(300 * time.Millisecond)
	if n := len(userMessages(svc, sid)); n != 2 {
		t.Fatalf("%d messages: the reminder was sent more than once", n)
	}
	un := labEventsOf(svc, "operator.unrecorded")
	if len(un) != 1 || un[0].ObjAt("data").Str("session") != sid || !strings.Contains(un[0].Str("summary"), "Bench asked once") {
		t.Fatalf("operator.unrecorded %s", ToJSON(un))
	}
	waitFor(t, func() bool {
		pushMu.Lock()
		defer pushMu.Unlock()
		for _, p := range pushes {
			if p.Str("title") == "Operator left no note" {
				return true
			}
		}
		return false
	})

	// An operator that wrote its note is not asked.
	fire(svc, idDesk, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 2 })
	desk := operatorSessions(svc)[1].Str("id")
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, desk)
	toolText(tools["runbook_note"](context.Background(), O("text", "Looked; the check was wrong.")))
	svc.Runtime.Emit("turn-done", TurnDone{Session: svc.Store.GetSession(desk), OK: true})
	time.Sleep(300 * time.Millisecond)
	if n := len(userMessages(svc, desk)); n != 1 {
		t.Fatalf("an operator that wrote its note was asked again: %v", userMessages(svc, desk))
	}
}

func TestOperatorSkippedNotifiesOnceADay(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", "")})
	one := svc.Lab.recordOperatorEvent(idVault, "operator.skipped", "The operator of Vault did not wake.", O(), 0)
	two := svc.Lab.recordOperatorEvent(idVault, "operator.skipped", "The operator of Vault did not wake.", O(), 0)
	other := svc.Lab.recordOperatorEvent(idDesk, "operator.skipped", "The operator of Desk did not wake.", O(), 0)
	get := func(id int64) *Obj { return eventOut(svc.Store.one("SELECT * FROM events WHERE id=?", id)) }
	if m := svc.Lab.notificationFor(get(one)); m == nil || m.Str("title") != "Operator did not wake" {
		t.Fatalf("first skip push %s", ToJSON(m))
	}
	if m := svc.Lab.notificationFor(get(two)); m != nil {
		t.Fatalf("a second skip the same day pushed: %s", ToJSON(m))
	}
	if m := svc.Lab.notificationFor(get(other)); m == nil {
		t.Fatal("another Unit's first skip did not push")
	}
}

func TestOperatorRuleSurvivesARestart(t *testing.T) {
	svc, _ := operatorService(t, map[string]string{
		".bench/units/vault.yaml": operatorOn(idVault, "vault", "Vault", ""),
	})
	fire(svc, idVault, "promise.broken", "supervisor", "broken")
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 1 })
	sid := operatorSessions(svc)[0].Str("id")

	// A new registry knows nothing in memory; what it needs is in the database.
	svc.Lab.StopOperators()
	svc.Lab = NewRegistry(svc)
	svc.Lab.StartOperators()

	fire(svc, idVault, "promise.broken", "supervisor", "broken after the restart")
	waitFor(t, func() bool { return len(userMessages(svc, sid)) == 2 })
	settle()
	if n := len(operatorSessions(svc)); n != 1 {
		t.Fatalf("%d operator sessions after a restart, want 1", n)
	}
	if !strings.Contains(userMessages(svc, sid)[1], "broken after the restart") {
		t.Fatalf("delivered %q", userMessages(svc, sid)[1])
	}

	// Events that happened while the waker was down still count, once.
	svc.Lab.StopOperators()
	if _, err := svc.ArchiveSession(sid, true); err != nil {
		t.Fatal(err)
	}
	svc.Store.exec("DELETE FROM events WHERE kind='operator.woke'") // let the rate allow a new wake
	missed := newEvent(idVault, "", "promise.broken", "supervisor", "test", "broken while Bench was down", O())
	insertEvent(svc.Store.DB, nil, missed)
	svc.Lab = NewRegistry(svc)
	svc.Lab.StartOperators()
	waitFor(t, func() bool { return len(operatorSessions(svc)) == 2 })
	settle()
	if n := len(operatorSessions(svc)); n != 2 {
		t.Fatalf("%d sessions after catching up", n)
	}
}
