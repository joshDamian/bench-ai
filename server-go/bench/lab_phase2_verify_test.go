package bench

// Independent verification of phase 2 (docs/SYSTEMS.md section 14): the gate's layer
// algebra, the supervisor's steady-state invariants over changing manifests, approval
// deduplication, and takeover rollback. These tests do not repeat the implementation's table
// of decisions; they check properties that must hold for every combination, and they compare
// the stored state to an outside model built from the files the tests wrote.

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- the gate: exhaustive layer properties -----------------------------------------------------

// wantDefault is the requirement table from docs/SYSTEMS.md section 8, written independently
// of gateDefault. It is the rule Bench promises before any unit says anything.
func wantDefault(kind, action string, spends bool) string {
	person := kind == "person"
	switch action {
	case "start", "restart", "stop":
		if spends && !person {
			return "ask"
		}
		return "allow"
	case "manifest_change", "unit_create", "takeover", "secret_read", "spend":
		if person {
			return "allow"
		}
		return "ask"
	case "send":
		return "ask"
	case "delete":
		if person {
			return "ask"
		}
		return "deny"
	}
	return "ask"
}

func TestGateExhaustiveLayerProperties(t *testing.T) {
	svc := labService(t)
	actions := []string{"start", "restart", "stop", "manifest_change", "unit_create", "takeover",
		"secret_read", "spend", "send", "delete", "not_an_action"}
	actors := []string{"person", "agent", "supervisor", "worker"}
	policies := []string{"", "allow", "ask", "deny"}
	overrides := []string{"", "allow", "ask", "deny"}

	// One unit for each policy value, so a policy layer is really read from a manifest.
	units := map[string]string{"": "pnone", "allow": "pallow", "ask": "pask", "deny": "pdeny"}
	files := map[string]string{}
	ids := map[string]string{}
	for i, pol := range []string{"", "allow", "ask", "deny"} {
		id := fmt.Sprintf("01JQZ8V0M3X9K7C4T2R6B8N3%02X", i)
		ids[pol] = id
		slug := units[pol]
		policy := "policy:\n"
		for _, a := range actions {
			if pol != "" {
				policy += "  " + a + ": " + pol + "\n"
			} else {
				policy += "  " + a + ": {}\n"
			}
		}
		files[".bench/units/"+slug+".yaml"] = liveUnit(id, slug, "Unit "+slug, policy+
			"parts:\n  worker:\n    kind: service\n    run: /bin/true\n")
	}
	labProject(t, svc, "lab", files)

	approvalsBefore := countRows(svc, "approvals")
	eventsBefore := countRows(svc, "events")
	overridesBefore := countRows(svc, "policy_overrides")

	rank := func(d string) int { return gateRank(d) }
	for _, pol := range policies {
		slug := units[pol]
		for _, action := range actions {
			for _, actor := range actors {
				for _, spends := range []bool{false, true} {
					target := gateTarget{UnitID: ids[pol], UnitKey: slug, UnitName: "Unit " + slug,
						Slug: slug, Part: "worker", Spends: spends}
					for _, over := range overrides {
						svc.Store.exec("DELETE FROM policy_overrides WHERE unit_id=?", target.UnitID)
						if over != "" {
							svc.Store.exec(`INSERT INTO policy_overrides(unit_id,action,decision,scope,at,by)
								VALUES(?,?,?,?,?,?)`, target.UnitID, action, over, "", isoNow(), "person")
						}
						act := gateActor{Kind: actor, ID: "x"}
						decision, reason := svc.Lab.gate(act, target, action)
						again, _ := svc.Lab.gate(act, target, action)
						if decision != "allow" && decision != "ask" && decision != "deny" {
							t.Fatalf("%s/%s/%s/spends=%v/over=%q: decision %q is not one of the three", pol, actor, action, spends, over, decision)
						}
						if decision != again {
							t.Fatalf("%s/%s/%s: gate is not deterministic", pol, actor, action)
						}
						if decision == "allow" && reason != "" {
							t.Fatalf("%s/%s/%s/over=%q: allow carries a reason %q", pol, actor, action, over, reason)
						}
						if over == "allow" && decision != "allow" {
							t.Fatalf("%s/%s/%s/spends=%v: a person's allow override was made %q", pol, actor, action, spends, decision)
						}
						if over == "deny" && decision != "deny" {
							t.Fatalf("%s/%s/%s/spends=%v: a person's deny override was made %q", pol, actor, action, spends, decision)
						}
						if over == "ask" {
							want := "ask"
							if actor == "person" {
								want = "allow"
							}
							if decision != want {
								t.Fatalf("%s/%s/%s: an ask override gave %q, want %q", pol, actor, action, decision, want)
							}
						}
						if over == "" {
							// The person acting is the answer to an ask.
							if actor == "person" && decision == "ask" {
								t.Fatalf("%s/%s/spends=%v: the gate asked the person", pol, action, spends)
							}
							// A spending part never starts, restarts or stops without an answer.
							if actor != "person" && controlAction(action) && spends && rank(decision) < rank("ask") {
								t.Fatalf("%s/%s/spends: the spending floor was bypassed: %q", pol, action, decision)
							}
							// An agent never deletes.
							if actor != "person" && action == "delete" && decision != "deny" {
								t.Fatalf("%s: a %s delete was %q, want deny", pol, actor, decision)
							}
							// The manifest may only tighten what Bench allows.
							want := wantDefault(actor, action, spends)
							if pol != "" {
								want = stricter(want, pol)
							}
							if actor != "person" && rank(decision) < rank(want) {
								t.Fatalf("%s/%s/%s/spends=%v: decision %q is weaker than default+policy %q", pol, actor, action, spends, decision, want)
							}
						}
					}
				}
			}
		}
	}
	// The gate reads and writes nothing.
	svc.Store.exec("DELETE FROM policy_overrides")
	if n := countRows(svc, "approvals"); n != approvalsBefore {
		t.Fatalf("the gate wrote %d approvals", n-approvalsBefore)
	}
	if n := countRows(svc, "events"); n != eventsBefore {
		t.Fatalf("the gate wrote %d events", n-eventsBefore)
	}
	_ = overridesBefore
}

func countRows(svc *Service, table string) int {
	row := svc.Store.one("SELECT COUNT(*) AS n FROM " + table)
	if row == nil {
		return 0
	}
	return int(row.Num("n"))
}

// --- approvals: one question, one row ----------------------------------------------------------

func TestApprovalDeduplicationInvariant(t *testing.T) {
	svc := labService(t)
	target := gateTarget{UnitID: idMeter, UnitName: "Meter", UnitKey: "meter", Slug: "meter", Part: "worker"}
	agent := gateActor{Kind: "agent", ID: "s1"}

	for i := 0; i < 5; i++ {
		appr, made := svc.Lab.askApproval(agent, target, "restart", "A restart needs an answer.")
		if appr == nil {
			t.Fatal("no approval")
		}
		if made != (i == 0) {
			t.Fatalf("round %d made=%v, want %v", i, made, i == 0)
		}
	}
	if n := countRows(svc, "approvals"); n != 1 {
		t.Fatalf("approvals = %d after five identical asks, want 1", n)
	}
	if n := len(unitEvents(t, svc, idMeter, "approval.asked")); n != 1 {
		t.Fatalf("approval.asked events = %d, want 1", n)
	}
	// A different actor is a different question.
	other := gateActor{Kind: "agent", ID: "s2"}
	if _, made := svc.Lab.askApproval(other, target, "restart", "A restart needs an answer."); !made {
		t.Fatal("a second actor's ask was swallowed")
	}
	// A different action is a different question.
	if _, made := svc.Lab.askApproval(agent, target, "stop", "A stop needs an answer."); !made {
		t.Fatal("a different action's ask was swallowed")
	}
	// Once answered, the same question may be asked again.
	row := svc.Store.one("SELECT id FROM approvals ORDER BY id LIMIT 1")
	if _, err := svc.Lab.AnswerApproval(int64(row.Num("id")), "deny", "person", false); err != nil {
		t.Fatal(err)
	}
	if _, made := svc.Lab.askApproval(agent, target, "restart", "A restart needs an answer."); !made {
		t.Fatal("the question did not come back after it was answered")
	}
}

// --- the supervisor: steady state over a changing set of manifests -----------------------------

// liveManagedKeys reads the index as a person would and says which parts on this machine are
// live and of a kind Bench runs. It is the model the supervised table must match.
func liveManagedKeys(t *testing.T, svc *Service) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, row := range svc.Store.all("SELECT key,slug,declared FROM units") {
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil || declared.Str("stage") != "live" {
			continue
		}
		u := unitFrom(declared, row.Str("slug"))
		for _, p := range u.Parts {
			if p.Kind == "service" || p.Kind == "schedule" {
				out[row.Str("key")+"\x1f"+p.Name] = true
			}
		}
	}
	return out
}

func TestSupervisorInvariantsOverChangingManifests(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	dir := labProject(t, svc, "lab", map[string]string{})

	type unitModel struct {
		file string
		id   string
		name string
		part string
		kind string
		run  string
	}
	model := map[string]*unitModel{
		"alpha": {file: ".bench/units/alpha.yaml", id: idFarm, name: "Alpha", part: "one", kind: "service", run: "node a.mjs"},
		"beta":  {file: ".bench/units/beta.yaml", id: idMeter, name: "Beta", part: "two", kind: "schedule", run: "node b.mjs"},
	}
	runs := []string{"node a.mjs", "node b.mjs", "node c.mjs"}
	// expected is how many times each systemd unit name has been applied, built from the
	// history of changes, not from the runner.
	expected := map[string]int{}
	present := map[string]bool{}

	write := func(key string, exists bool) {
		m := model[key]
		if !present[key] && !exists {
			return
		}
		if !exists {
			if present[key] {
				os.Remove(filepath.Join(dir, m.file))
				gitCommitAll(t, dir, "remove "+key)
				present[key] = false
			}
			return
		}
		body := ""
		if m.kind == "schedule" {
			body = "    run: " + m.run + "\n    every: 1h\n"
		} else {
			body = "    run: " + m.run + "\n"
		}
		files := map[string]string{m.file: liveUnit(m.id, key, m.name,
			"parts:\n  "+m.part+":\n    kind: "+m.kind+"\n"+body)}
		writeAndCommit(t, dir, files, "set "+key+" to "+m.run)
		if !present[key] {
			expected["bench-"+key+"-"+m.part]++
		} else {
			expected["bench-"+key+"-"+m.part]++
		}
		present[key] = true
	}

	rng := rand.New(rand.NewSource(41))
	for step := 0; step < 40; step++ {
		switch rng.Intn(6) {
		case 0, 1:
			key := []string{"alpha", "beta"}[rng.Intn(2)]
			m := model[key]
			if !present[key] {
				continue
			}
			next := runs[rng.Intn(len(runs))]
			if next == m.run {
				continue
			}
			m.run = next
			write(key, true)
		case 2:
			key := []string{"alpha", "beta"}[rng.Intn(2)]
			write(key, !present[key])
		case 3, 4, 5:
			// A quiet round: no manifest changed.
		}
		svc.Lab.IndexAll()
		before := map[string]int{}
		for k, v := range fr.count {
			before[k] = v
		}
		svc.Lab.Supervise()

		// Invariant 1: the supervised table names exactly the live parts of this machine.
		live := liveManagedKeys(t, svc)
		rows := map[string]bool{}
		for _, row := range svc.Store.all("SELECT key FROM supervised") {
			rows[row.Str("key")] = true
		}
		if len(rows) != len(live) {
			t.Fatalf("step %d: supervised rows = %d, live managed parts = %d", step, len(rows), len(live))
		}
		for k := range live {
			if !rows[k] {
				t.Fatalf("step %d: live part %q has no supervised row", step, k)
			}
		}
		for k := range rows {
			if !live[k] {
				t.Fatalf("step %d: supervised row %q names a part the index does not declare", step, k)
			}
		}
		// Invariant 2: a part is applied exactly once per creation or change, never per round.
		for name, want := range expected {
			if fr.count[name] != want {
				t.Fatalf("step %d: %s was applied %d times, the manifest history says %d", step, name, fr.count[name], want)
			}
		}
		// Invariant 3: an honest up status changes nothing in a quiet round.
		for name, n := range before {
			if fr.count[name] != n && expected[name] == n {
				t.Fatalf("step %d: quiet round restarted %s", step, name)
			}
		}
		// Invariant 4: each successful apply leaves exactly one started event.
		started := 0
		for _, id := range []string{idFarm, idMeter} {
			started += len(unitEvents(t, svc, id, "part.started"))
		}
		total := 0
		for _, n := range expected {
			total += n
		}
		if started != total {
			t.Fatalf("step %d: part.started events = %d, applies = %d", step, started, total)
		}
		// Invariant 5: every live part has a state after the round.
		for k := range live {
			cut := strings.LastIndexByte(k, 0x1f)
			unitKey, part := k[:cut], k[cut+1:]
			row := svc.Store.one("SELECT parts FROM unit_state WHERE key=?", unitKey)
			if row == nil {
				t.Fatalf("step %d: no state row for %q", step, k)
			}
			state := ParseJSON(row.Str("parts")).(*Obj).ObjAt(part)
			if state == nil || state.Str("status") == "" || state.Str("checked_at") == "" {
				t.Fatalf("step %d: part %q has no state: %v", step, k, state)
			}
		}
	}
}

// --- takeover: a failed step leaves no trace ----------------------------------------------------

func TestTakeoverFailureLeavesNoTrace(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	fr.applyState, fr.applyNote = "down", "it exited at once"
	svc.Lab.SetRunner(fr)
	cronState := fakeCrontab(t, []string{
		"41 */3 * * * cd /x/farm && node farm.mjs >> cron.log 2>&1",
		"*/2 * * * * curl -sf http://127.0.0.1:8765/healthz >/dev/null || true",
	})
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()

	headBefore, _ := Git(dir, []string{"rev-parse", "HEAD"})
	manifestBefore, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	cronBefore, _ := os.ReadFile(cronState)
	become := O("kind", "schedule", "run", "cd /x/farm && node farm.mjs >> cron.log 2>&1", "cron", "41 */3 * * *")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor()); err == nil {
		t.Fatal("a failed takeover reported success")
	}

	manifestAfter, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	cronAfter, _ := os.ReadFile(cronState)
	// The tree must say what it said before, even though a failed attempt can leave a revert
	// commit in the history for a person to read.
	if _, err := Git(dir, []string{"diff", "--quiet", headBefore, "HEAD", "--", ".bench/units/farm.yaml"}); err != nil {
		t.Fatalf("a failed takeover left the manifest different from %s: %v", headBefore, err)
	}
	if string(manifestBefore) != string(manifestAfter) {
		t.Fatalf("a failed takeover left the manifest changed")
	}
	if string(cronBefore) != string(cronAfter) {
		t.Fatalf("a failed takeover left the crontab changed:\n%s", cronAfter)
	}
	if supervisedCount(svc) != 0 {
		t.Fatalf("a failed takeover left %d supervised rows", supervisedCount(svc))
	}
	if n := len(unitEvents(t, svc, idFarm, "unit.takeover")); n != 0 {
		t.Fatalf("a failed takeover wrote %d unit.takeover events", n)
	}
	if n := len(unitEvents(t, svc, idFarm, "unit.takeover_failed")); n != 1 {
		t.Fatalf("unit.takeover_failed events = %d, want 1", n)
	}
	if n := len(unitEvents(t, svc, idFarm, "part.started")); n != 0 {
		t.Fatalf("a failed takeover left %d part.started events", n)
	}
	// The supervisor must not try to start a part that was never taken over. The attempt
	// itself is the only apply the runner saw.
	applied := fr.count["bench-farm-farm"]
	svc.Lab.Supervise()
	if fr.count["bench-farm-farm"] != applied {
		t.Fatalf("a later round started the part: applies %d -> %d", applied, fr.count["bench-farm-farm"])
	}
}

// TestSupervisorOffStartsNothing proves the test hook the rest of the suite relies on.
func TestSupervisorOffStartsNothing(t *testing.T) {
	t.Setenv("BENCH_NO_SUPERVISOR", "1")
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", "parts:\n  worker:\n    kind: service\n    run: /bin/true\n"),
	})
	svc.Lab.Supervise()
	if len(fr.count) != 0 {
		t.Fatalf("the supervisor applied %v while off", fr.count)
	}
	if svc.Lab.Meta().Str("supervise_error") == "" {
		t.Fatal("the off state is not reported")
	}
}
