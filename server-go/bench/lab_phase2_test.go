package bench

// Phase 2: the supervisor, the gate, approvals, manifests written through the gate, and
// takeover. These tests drive the real reconcile and control paths with a fake runner, and the
// real crontab path against a fake `crontab` command, so no test starts a process on the box.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	idFarm  = "01JQZ8V0M3X9K7C4T2R6B8N2FA"
	idMeter = "01JQZ8V0M3X9K7C4T2R6B8N2FB"
	idPanel = "01JQZ8V0M3X9K7C4T2R6B8N2FC"
	idWatch = "01JQZ8V0M3X9K7C4T2R6B8N2FD"
)

func liveUnit(id, slug, name, extra string) string {
	return "schema: bench/unit@1\nid: " + id + "\nkind: system\nstage: live\nname: " + name +
		"\nroot: " + slug + "\n" + extra
}

func supervisedState(t *testing.T, svc *Service, slug, part string) *Obj {
	t.Helper()
	u := unitBySlug(t, svc, slug)
	for _, p := range objs(u.Get("parts")) {
		if p.Str("name") == part {
			return p.ObjAt("state")
		}
	}
	t.Fatalf("no part %s in %s", part, slug)
	return nil
}

func supervisedCount(svc *Service) int {
	row := svc.Store.one("SELECT COUNT(*) AS n FROM supervised")
	if row == nil {
		return 0
	}
	return int(row.Num("n"))
}

func unitEvents(t *testing.T, svc *Service, id, kind string) []*Obj {
	t.Helper()
	return objs(svc.Lab.Events(LabEventQuery{Unit: id, Kind: kind, Limit: 100}).Get("events"))
}

// --- the supervisor ---------------------------------------------------------------------------

func TestSupervisorStartsLivePartAndKeepsIt(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    says: One long-running farmer.
    run: node farm.mjs
    restart: always
`),
	})
	svc.Lab.Supervise()

	spec := fr.applied["bench-farm-worker"]
	if spec == nil {
		t.Fatalf("the supervisor did not apply the service part; applied=%v", fr.count)
	}
	if spec.Run != "node farm.mjs" || spec.Kind != "service" {
		t.Fatalf("wrong spec: %+v", spec)
	}
	if got := supervisedState(t, svc, "farm", "worker").Str("status"); got != "up" {
		t.Fatalf("part state is %q, want up", got)
	}
	if supervisedCount(svc) != 1 {
		t.Fatalf("supervised rows = %d, want 1", supervisedCount(svc))
	}
	if n := len(unitEvents(t, svc, idFarm, "part.started")); n != 1 {
		t.Fatalf("part.started events = %d, want 1", n)
	}

	// A second round with nothing changed must not start it again.
	svc.Lab.Supervise()
	if fr.count["bench-farm-worker"] != 1 {
		t.Fatalf("the part was applied again with no change: %d times", fr.count["bench-farm-worker"])
	}
	if n := len(unitEvents(t, svc, idFarm, "part.started")); n != 1 {
		t.Fatalf("part.started events = %d after a quiet round, want 1", n)
	}
}

func TestSupervisorRestartsChangedPart(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node one.mjs
`),
	})
	svc.Lab.Supervise()
	writeAndCommit(t, dir, map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node two.mjs
`),
	}, "change the run")
	svc.Lab.IndexAll()
	svc.Lab.Supervise()

	if fr.count["bench-farm-worker"] != 2 {
		t.Fatalf("apply count = %d, want 2", fr.count["bench-farm-worker"])
	}
	if got := fr.applied["bench-farm-worker"].Run; got != "node two.mjs" {
		t.Fatalf("the supervisor runs %q, want the new command", got)
	}
	if n := len(unitEvents(t, svc, idFarm, "part.started")); n != 2 {
		t.Fatalf("part.started events = %d, want 2", n)
	}
}

func TestSupervisorStopsPartOfADraftUnit(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node farm.mjs
`),
	})
	svc.Lab.Supervise()
	if fr.applied["bench-farm-worker"] == nil {
		t.Fatal("the part was not started")
	}
	writeAndCommit(t, dir, map[string]string{
		".bench/units/farm.yaml": "schema: bench/unit@1\nid: " + idFarm + "\nkind: system\nstage: draft\nname: Farm\nroot: farm\nparts:\n  worker:\n    kind: service\n    run: node farm.mjs\n",
	}, "back to draft")
	svc.Lab.IndexAll()
	svc.Lab.Supervise()

	if !fr.stopped["bench-farm-worker"] {
		t.Fatal("a draft unit's part was not stopped")
	}
	if supervisedCount(svc) != 0 {
		t.Fatalf("supervised rows = %d after the unit left live, want 0", supervisedCount(svc))
	}
	if n := len(unitEvents(t, svc, idFarm, "part.stopped")); n != 1 {
		t.Fatalf("part.stopped events = %d, want 1", n)
	}
}

func TestSupervisorLeavesAPartThePersonStopped(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node farm.mjs
`),
	})
	svc.Lab.Supervise()
	res, err := svc.Lab.Control("farm", "", "worker", "stop", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("state") != "down" {
		t.Fatalf("stop state = %q", res.Str("state"))
	}
	before := fr.count["bench-farm-worker"]
	svc.Lab.Supervise()
	if fr.count["bench-farm-worker"] != before {
		t.Fatal("the supervisor started a part the person stopped")
	}
	// The person's own start lifts the hold.
	if _, err := svc.Lab.Control("farm", "", "worker", "start", personActor()); err != nil {
		t.Fatal(err)
	}
	if fr.count["bench-farm-worker"] != before+1 {
		t.Fatal("the start after the stop did not run")
	}
	svc.Lab.Supervise()
	if fr.count["bench-farm-worker"] != before+1 {
		t.Fatal("the supervisor started the part a second time after the person started it")
	}
}

func TestSupervisorWaitsForThePersonOnASpendingPart(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node farm.mjs
    spends: money
`),
	})
	svc.Lab.Supervise()
	svc.Lab.Supervise()
	if fr.count["bench-farm-worker"] != 0 {
		t.Fatal("the supervisor started a spending part without the person")
	}
	appr := svc.Lab.Approvals("pending")
	if n := int(appr.Num("pending")); n != 1 {
		t.Fatalf("pending approvals = %d after two rounds, want 1", n)
	}
	// The person answers; the passed request is the supervisor's start.
	id := int64(objs(appr.Get("approvals"))[0].Num("id"))
	if _, err := svc.Lab.AnswerApproval(id, "allow", "person", false); err != nil {
		t.Fatal(err)
	}
	if fr.count["bench-farm-worker"] != 1 {
		t.Fatalf("after the answer the apply count = %d, want 1", fr.count["bench-farm-worker"])
	}
}

// --- the gate ---------------------------------------------------------------------------------

func TestGateLayersAndPersonOverride(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/meter.yaml": liveUnit(idMeter, "meter", "Meter", `policy:
  restart: deny
parts:
  worker:
    kind: service
    run: node meter.mjs
`),
	})
	target := gateTarget{UnitID: idMeter, UnitName: "Meter", Slug: "meter", Part: "worker"}
	agent := gateActor{Kind: "agent", ID: "s1"}

	// The manifest makes restart stricter than the default allow.
	if d, _ := svc.Lab.gate(agent, target, "restart"); d != "deny" {
		t.Fatalf("agent restart with policy deny = %q, want deny", d)
	}
	// The person acting in the UI replaces the manifest's deny only with a stored override.
	if d, _ := svc.Lab.gate(personActor(), target, "restart"); d != "deny" {
		t.Fatalf("person restart with policy deny = %q, want deny", d)
	}
	// A person's ask from the defaults is an answer by acting; an agent still waits. This
	// part has no unit of its own, so the meter's policy does not reach it.
	askTarget := gateTarget{UnitID: idFarm, UnitKey: "alpha", UnitName: "Alpha", Slug: "alpha", Part: "worker", Spends: true}
	if d, _ := svc.Lab.gate(personActor(), askTarget, "restart"); d != "allow" {
		t.Fatalf("person restart of a spending part = %q, want allow", d)
	}
	if d, _ := svc.Lab.gate(agent, askTarget, "restart"); d != "ask" {
		t.Fatalf("agent restart of a spending part = %q, want ask", d)
	}
	// A part may not loosen the spending rule for an agent.
	if d, _ := svc.Lab.gate(agent, askTarget, "stop"); d != "ask" {
		t.Fatalf("agent stop of a spending part = %q, want ask", d)
	}
	// Deleting is not an agent's to do.
	if d, _ := svc.Lab.gate(agent, target, "delete"); d != "deny" {
		t.Fatalf("agent delete = %q, want deny", d)
	}
	// The person's stored decision replaces both layers. An "always allow" must mean allow,
	// or the question the person answered would come back; and it clears the spending floor.
	svc.Store.exec("INSERT INTO policy_overrides(unit_id,action,decision,scope,at,by) VALUES(?,?,?,?,?,?)",
		idMeter, "restart", "allow", "", isoNow(), "person")
	if d, _ := svc.Lab.gate(personActor(), target, "restart"); d != "allow" {
		t.Fatalf("person restart with an override = %q, want allow", d)
	}
	if d, _ := svc.Lab.gate(agent, askTarget, "restart"); d != "ask" {
		t.Fatalf("agent restart of a spending part with no override = %q, want ask", d)
	}
	svc.Store.exec("INSERT INTO policy_overrides(unit_id,action,decision,scope,at,by) VALUES(?,?,?,?,?,?)",
		idFarm, "restart", "allow", "", isoNow(), "person")
	if d, _ := svc.Lab.gate(agent, askTarget, "restart"); d != "allow" {
		t.Fatalf("agent restart with the person's override = %q, want allow", d)
	}
}

func TestApprovalAlwaysStoresAnOverrideAndRuns(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/meter.yaml": liveUnit(idMeter, "meter", "Meter", `parts:
  worker:
    kind: service
    run: node meter.mjs
    spends: money
`),
	})
	agent := gateActor{Kind: "agent", ID: "s1"}
	res, err := svc.Lab.Control("meter", "", "worker", "start", agent)
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("decision") != "ask" {
		t.Fatalf("decision = %q, want ask", res.Str("decision"))
	}
	if fr.count["bench-meter-worker"] != 0 {
		t.Fatal("an ask ran the action")
	}
	appr := res.ObjAt("approval")
	id := int64(appr.Num("id"))
	if _, err := svc.Lab.AnswerApproval(id, "allow", "person", true); err != nil {
		t.Fatal(err)
	}
	if fr.count["bench-meter-worker"] != 1 {
		t.Fatalf("the allowed action ran %d times, want 1", fr.count["bench-meter-worker"])
	}
	if over := svc.Lab.StoredOverrides(idMeter); len(over) != 1 || over[0].Str("action") != "start" {
		t.Fatalf("stored overrides = %v, want one start", over)
	}
	// With the override a later start needs no new approval.
	again, err := svc.Lab.Control("meter", "", "worker", "start", agent)
	if err != nil {
		t.Fatal(err)
	}
	if again.Str("decision") != "allow" {
		t.Fatalf("second start decision = %q, want allow from the override", again.Str("decision"))
	}
	// The same question is never asked twice.
	if n := int(svc.Lab.Approvals("pending").Num("pending")); n != 0 {
		t.Fatalf("pending approvals = %d, want 0", n)
	}
}

// --- manifests written through the gate ---------------------------------------------------------

const commentedManifest = `# The farm system.
schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N2FA
kind: system
stage: live
name: Farm
root: farm  # where the code lives
parts:
  worker:
    kind: service
    run: node farm.mjs  # the command
`

func TestApplyPatchKeepsCommentsAndCommitsAsTheActor(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": commentedManifest})

	res, err := svc.Lab.applyPatch("farm", "parts:\n  worker:\n    run: node farm2.mjs\n", gateActor{Kind: "agent", ID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	// An agent's manifest change asks the person.
	if res.Str("decision") != "ask" {
		t.Fatalf("agent apply decision = %q, want ask", res.Str("decision"))
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	if strings.Contains(string(text), "node farm2.mjs") {
		t.Fatal("an ask wrote the manifest")
	}

	// The person applies it; the comments survive and only the file is committed.
	res, err = svc.Lab.applyPatch("farm", "parts:\n  worker:\n    run: node farm2.mjs\n", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("commit") == "" {
		t.Fatalf("no commit: %v", res)
	}
	text, _ = os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	s := string(text)
	for _, want := range []string{"# The farm system.", "# where the code lives", "node farm2.mjs", "# the command"} {
		if !strings.Contains(s, want) {
			t.Fatalf("the manifest lost %q:\n%s", want, s)
		}
	}
	if n := len(unitEvents(t, svc, idFarm, "unit.applied")); n != 1 {
		t.Fatalf("unit.applied events = %d, want 1", n)
	}
	// The index sees the new command.
	u := unitBySlug(t, svc, "farm")
	p := objs(u.Get("parts"))[0]
	if p.Str("run") != "node farm2.mjs" {
		t.Fatalf("the index still says run %q", p.Str("run"))
	}
}

func TestApplyPatchRejectsBadManifests(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": commentedManifest})
	if _, err := svc.Lab.applyPatch("farm", "kind: notakind\n", personActor()); err == nil {
		t.Fatal("a patch with an unknown kind was accepted")
	}
	if _, err := svc.Lab.applyPatch("farm", "id: 01JQZ8V0M3X9K7C4T2R6B8N2ZZ\n", personActor()); err == nil {
		t.Fatal("a patch that changes the id was accepted")
	}
	if _, err := svc.Lab.applyPatch("farm", "schema: [\n", personActor()); err == nil {
		t.Fatal("a patch that is not YAML was accepted")
	}
}

func TestApplyPatchCanDeleteAKey(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": commentedManifest})
	patch := string(ToJSON(O("parts", O("worker", O("kind", "service", "run", "node farm.mjs", "timeout", "10m")))))
	if _, err := svc.Lab.applyPatch("farm", patch, personActor()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lab.applyPatch("farm", `{"parts":{"worker":{"timeout":null}}}`, personActor()); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	if strings.Contains(string(text), "timeout") {
		t.Fatalf("the deleted key is still there:\n%s", text)
	}
}

// --- takeover -----------------------------------------------------------------------------------

// fakeCrontab puts a `crontab` command first in PATH that keeps its lines in a file, so the
// takeover path runs unchanged without touching the person's real crontab.
func fakeCrontab(t *testing.T, lines []string) string {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "crontab.txt")
	if err := os.WriteFile(state, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$1\" = \"-l\" ]; then cat " + state + "; exit 0; fi\n" +
		"if [ \"$1\" = \"-\" ]; then cat > " + state + "; exit 0; fi\nexit 2\n"
	if err := os.WriteFile(filepath.Join(dir, "crontab"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return state
}

const observedFarm = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N2FA
kind: system
stage: live
name: Farm
root: farm
parts:
  farm:
    kind: observed
    says: One farming round every three hours.
    cron: "41 */3 * * *"
    match: { cron: "farm.mjs" }
promises:
  ran:
    says: A round ran recently
    check: { up: farm }
`

func TestTakeoverNeedsHeldPromisesUnlessForcedByThePerson(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	state := fakeCrontab(t, []string{
		"41 */3 * * * cd /x/farm && node farm.mjs >> cron.log 2>&1",
		"*/2 * * * * curl -sf http://127.0.0.1:8765/healthz >/dev/null || true",
	})
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()

	become := O("kind", "schedule", "run", "cd /x/farm && node farm.mjs >> cron.log 2>&1",
		"cron", "41 */3 * * *", "restart", "on-failure")
	// The promise just became kept, so the 7 days have not run.
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become}, gateActor{Kind: "agent", ID: "s1"}); err == nil {
		t.Fatal("a takeover with fresh promises was accepted")
	}
	// An agent cannot force it.
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, gateActor{Kind: "agent", ID: "s1"}); err == nil {
		t.Fatal("an agent forced a takeover")
	}

	res, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("state") != "up" {
		t.Fatalf("takeover state = %q, detail %q", res.Str("state"), res.Str("detail"))
	}
	if fr.applied["bench-farm-farm"] == nil {
		t.Fatal("the part was not started through the runner")
	}
	cron, _ := os.ReadFile(state)
	if strings.Contains(string(cron), "farm.mjs") {
		t.Fatalf("the cron line is still there:\n%s", cron)
	}
	if !strings.Contains(string(cron), "healthz") {
		t.Fatalf("the takeover removed a line that was not the part's:\n%s", cron)
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	if strings.Contains(string(text), "match:") || !strings.Contains(string(text), "kind: schedule") {
		t.Fatalf("the manifest was not changed:\n%s", text)
	}
	if n := len(unitEvents(t, svc, idFarm, "unit.takeover")); n != 1 {
		t.Fatalf("unit.takeover events = %d, want 1", n)
	}
	ev := unitEvents(t, svc, idFarm, "unit.takeover")[0]
	if got := ev.ObjAt("data"); got == nil || len(arr(got.Get("removed_cron"))) != 1 {
		t.Fatalf("the event does not keep the removed line: %v", ev)
	}
	if supervisedCount(svc) != 1 {
		t.Fatalf("supervised rows = %d after takeover, want 1", supervisedCount(svc))
	}
}

func TestTakeoverRollsBackWhenThePartFails(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	fr.applyState, fr.applyNote = "down", "the command exited at once"
	svc.Lab.SetRunner(fr)
	state := fakeCrontab(t, []string{"41 */3 * * * cd /x/farm && node farm.mjs"})
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()

	before, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	become := O("kind", "schedule", "run", "cd /x/farm && node farm.mjs", "cron", "41 */3 * * *")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor()); err == nil {
		t.Fatal("a takeover that did not start the part reported success")
	}
	cron, _ := os.ReadFile(state)
	if !strings.Contains(string(cron), "farm.mjs") {
		t.Fatalf("the cron line was not put back:\n%s", cron)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	if string(after) != string(before) {
		t.Fatalf("the manifest was not put back:\n%s", after)
	}
	if supervisedCount(svc) != 0 {
		t.Fatalf("supervised rows = %d after a failed takeover, want 0", supervisedCount(svc))
	}
}

// --- cron to a systemd calendar -------------------------------------------------------------------

func TestCalendarFromCron(t *testing.T) {
	cases := []struct{ cron, want string }{
		{"41 */3 * * *", "*-*-* 00/3:41:00"},
		{"*/5 * * * *", "*-*-* *:00/5:00"},
		{"0 9 * * 1-5", "Mon,Tue,Wed,Thu,Fri *-*-* 09:00:00"},
		{"30 2 1 * *", "*-*-01 02:30:00"},
		{"0 0 * * 0", "Sun *-*-* 00:00:00"},
		{"15 10 * * 7", "Sun *-*-* 10:15:00"},
		{"0 6,18 * * *", "*-*-* 06,18:00:00"},
		{"0 0 1 6 *", "*-06-01 00:00:00"},
	}
	for _, c := range cases {
		got, err := calendarFromCron(c.cron)
		if err != nil {
			t.Fatalf("%q: %v", c.cron, err)
		}
		if got != c.want {
			t.Fatalf("%q -> %q, want %q", c.cron, got, c.want)
		}
	}
	for _, bad := range []string{"", "* * * *", "61 * * * *", "0 0 32 * *", "0 0 * * 8", "x * * * *"} {
		if _, err := calendarFromCron(bad); err == nil {
			t.Fatalf("bad cron %q was accepted", bad)
		}
	}
}

// TestSupervisorInvariantNoStaleRows is the level-triggered promise: after a round, every
// supervised row names a part the index still declares live here.
func TestSupervisorInvariantNoStaleRows(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/a.yaml": liveUnit(idFarm, "alpha", "Alpha", "parts:\n  one:\n    kind: service\n    run: /bin/true\n"),
		".bench/units/b.yaml": liveUnit(idMeter, "beta", "Beta", "parts:\n  two:\n    kind: service\n    run: /bin/true\n"),
	})
	svc.Lab.Supervise()
	if supervisedCount(svc) != 2 {
		t.Fatalf("supervised rows = %d, want 2", supervisedCount(svc))
	}
	// Remove beta entirely.
	if err := os.Remove(filepath.Join(dir, ".bench/units/b.yaml")); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, dir, "remove beta")
	svc.Lab.IndexAll()
	svc.Lab.Supervise()
	if supervisedCount(svc) != 1 {
		t.Fatalf("supervised rows = %d after removing a unit, want 1", supervisedCount(svc))
	}
	if !fr.stopped["bench-b-two"] {
		t.Fatal("the removed unit's part was not stopped")
	}
}

// --- tools --------------------------------------------------------------------------------------

func toolText(res *Obj) string {
	list := arr(res.Get("content"))
	if len(list) == 0 {
		return ""
	}
	if o, ok := list[0].(*Obj); ok {
		return o.Str("text")
	}
	return ""
}

func TestPartToolsAskAndRead(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	fr.logs = "2026-12-12 farm started\n"
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", `parts:
  worker:
    kind: service
    run: node farm.mjs
    spends: money
`),
	})
	svc.Lab.Supervise()
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, "sess-1")

	// An agent's control of a spending part is an ask, never an action.
	out := toolText(tools["part_control"](context.Background(), O("unit", "farm", "part", "worker", "action", "start")))
	if !strings.Contains(strings.ToLower(out), "waiting") {
		t.Fatalf("part_control said: %s", out)
	}
	if fr.count["bench-farm-worker"] != 0 {
		t.Fatalf("part_control ran the action: %d", fr.count["bench-farm-worker"])
	}
	if n := int(svc.Lab.Approvals("pending").Num("pending")); n != 2 {
		t.Fatalf("pending approvals = %d, want the supervisor's and the agent's", n)
	}
	// Logs come from the runner.
	out = toolText(tools["part_logs"](context.Background(), O("unit", "farm", "part", "worker", "lines", 20)))
	if !strings.Contains(out, "farm started") {
		t.Fatalf("part_logs said: %s", out)
	}
	// part_logs is read-only, so it needs no approval card; the control tools do.
	if !ReadOnlyTools["part_logs"] || ReadOnlyTools["part_control"] || ReadOnlyTools["unit_apply"] {
		t.Fatal("the read-only tool set is wrong")
	}
}

// A patch that adds a new key holding a mapping writes the mapping, not {}: an Obj has no
// YAML marshaller of its own, so the writer builds it node by node.
func TestApplyPatchWritesANewNestedMapping(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": commentedManifest})
	res, err := svc.Lab.applyPatch("farm", "operator:\n  on: true\n  wake: [promise_broken, part_crashed]\nbudget:\n  money_per_day: 5\n", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("commit") == "" {
		t.Fatalf("no commit: %v", res)
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	s := string(text)
	for _, want := range []string{"operator:", "on: true", "promise_broken", "part_crashed", "money_per_day: 5", "# The farm system."} {
		if !strings.Contains(s, want) {
			t.Fatalf("the manifest lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "operator: {}") || strings.Contains(s, "budget: {}") {
		t.Fatalf("a new mapping was written empty:\n%s", s)
	}
	d := unitBySlug(t, svc, "farm").ObjAt("declared")
	if !d.ObjAt("operator").Bool("on") || len(arr(d.ObjAt("operator").Get("wake"))) != 2 {
		t.Fatalf("the index reads operator %v", ToJSON(d.Get("operator")))
	}
}

// The takeover route answers over HTTP. It was registered after /parts/:name/:action, which
// matched first and refused "takeover" as an action, so the step was reachable only in Go.
func TestTakeoverRouteAnswersOverHTTP(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	fakeCrontab(t, []string{"41 */3 * * * cd /x/farm && node farm.mjs >> cron.log 2>&1"})
	labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()
	ts := httptest.NewServer(NewServer(svc, AppRoot))
	defer ts.Close()

	post := func(path, body string) (int, *Obj) {
		resp, err := http.Post(ts.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		o, _ := ParseJSON(string(b)).(*Obj)
		return resp.StatusCode, o
	}
	code, res := post("/api/v1/units/farm/parts/farm/takeover",
		`{"become":{"kind":"schedule","run":"node farm.mjs","cron":"41 */3 * * *"},"force":true}`)
	if code != 200 || res.Str("state") != "up" {
		t.Fatalf("takeover over HTTP: %d %s", code, ToJSON(res))
	}
	if fr.applied["bench-farm-farm"] == nil {
		t.Fatal("the part was not started")
	}
	// start, restart and stop still reach Control.
	if code, res := post("/api/v1/units/farm/parts/farm/stop", `{}`); code != 200 || res.Str("action") != "stop" {
		t.Fatalf("stop over HTTP: %d %s", code, ToJSON(res))
	}
}
