package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bench/server-go/partrun"
	bworker "bench/server-go/worker"
)

// Manifest writes only through the gate, and undoing a takeover (docs/SYSTEMS.md section 14b).

func hookDecision(svc *Service, sid, tool string, input *Obj) (string, string) {
	out := svc.Runtime.beforeTool(sid, O("tool_name", tool, "tool_input", input))
	h := out.ObjAt("hookSpecificOutput")
	if h == nil {
		return "", ""
	}
	return h.Str("permissionDecision"), h.Str("permissionDecisionReason")
}

func TestManifestWritesAreDeniedByTheToolHook(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": commentedManifest})
	s := svc.Store.AddSession(O("title", "s", "cwd", dir, "provider_id", "claude", "permission_mode", "bypassPermissions"))
	sid := s.Str("id")
	unitFile := filepath.Join(dir, ".bench/units/farm.yaml")

	denied := []struct {
		tool  string
		input *Obj
	}{
		{"Write", O("file_path", unitFile, "content", "x")},
		{"Edit", O("file_path", unitFile, "old_string", "a", "new_string", "b")},
		{"MultiEdit", O("file_path", ".bench/units/farm.yaml", "edits", []any{})},
		{"Write", O("file_path", filepath.Join(dir, ".bench/types/fx-node.yaml"), "content", "x")},
		{"Bash", O("command", "echo 'stage: live' >> .bench/units/farm.yaml")},
		{"Bash", O("command", "cat > "+unitFile+" <<EOF\nx\nEOF")},
		{"Bash", O("command", "sed -i 's/live/draft/' .bench/units/farm.yaml")},
		{"Bash", O("command", "cd repo && perl -pi -e 's/a/b/' .bench/units/farm.yaml")},
		{"Bash", O("command", "printf 'x' | tee .bench/units/farm.yaml >/dev/null")},
		{"Bash", O("command", "cp /tmp/new.yaml .bench/units/farm.yaml")},
		{"Bash", O("command", "mv .bench/units/farm.yaml /tmp/")},
		{"Bash", O("command", "rm -f .bench/types/fx-node.yaml")},
		{"Bash", O("command", `python3 -c "open('.bench/units/farm.yaml','w').write('x')"`)},
	}
	for _, c := range denied {
		decision, reason := hookDecision(svc, sid, c.tool, c.input)
		if decision != "deny" || !strings.Contains(reason, "unit_apply") {
			t.Fatalf("%s %s: decision %q reason %q, want deny pointing to unit_apply", c.tool, ToJSON(c.input), decision, reason)
		}
	}

	allowed := []struct {
		tool  string
		input *Obj
	}{
		{"Write", O("file_path", filepath.Join(dir, "README.md"), "content", "x")},
		{"Edit", O("file_path", filepath.Join(dir, ".bench/runbooks/farm.md"), "old_string", "a", "new_string", "b")},
		{"Write", O("file_path", filepath.Join(dir, "notes/units/farm.yaml"), "content", "x")},
		{"Write", O("file_path", filepath.Join(dir, ".bench/units/farm.yaml.bak/x.txt"), "content", "x")},
		{"Read", O("file_path", unitFile)},
		{"Bash", O("command", "cat .bench/units/farm.yaml")},
		{"Bash", O("command", "grep -n stage .bench/units/*.yaml 2>/dev/null > /tmp/stages.txt")},
		{"Bash", O("command", "cp .bench/units/farm.yaml /tmp/farm.yaml")},
		{"Bash", O("command", "sed -n '1,5p' .bench/units/farm.yaml")},
		{"Bash", O("command", "echo hi > notes.txt")},
		{"Bash", O("command", "git diff -- .bench/units/farm.yaml")},
	}
	for _, c := range allowed {
		if decision, reason := hookDecision(svc, sid, c.tool, c.input); decision == "deny" {
			t.Fatalf("%s %s was denied: %s", c.tool, ToJSON(c.input), reason)
		}
	}
}

const takeoverCronLine = "41 */3 * * * cd /x/farm && node farm.mjs >> cron.log 2>&1"
const otherCronLine = "*/2 * * * * curl -sf http://127.0.0.1:8765/healthz >/dev/null || true"

func TestTakeoverUndoRestoresTheCronLinesAndTheObservedManifestThroughTheGate(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	state := fakeCrontab(t, []string{"# m h dom mon dow command", otherCronLine, takeoverCronLine})
	cronBefore, _ := os.ReadFile(state)
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	manifestPath := filepath.Join(dir, ".bench/units/farm.yaml")
	manifestBefore, _ := os.ReadFile(manifestPath)
	svc.Lab.CheckDue()

	// Nothing to undo before a takeover.
	if _, err := svc.Lab.UndoTakeover("farm", "", "farm", personActor()); err == nil || !strings.Contains(err.Error(), "observed part already") {
		t.Fatalf("undo before a takeover: %v", err)
	}

	become := O("kind", "schedule", "run", "cd /x/farm && node farm.mjs >> cron.log 2>&1", "cron", "41 */3 * * *")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor()); err != nil {
		t.Fatal(err)
	}
	if cron, _ := os.ReadFile(state); strings.Contains(string(cron), "farm.mjs") {
		t.Fatalf("the takeover left the cron line:\n%s", cron)
	}

	// An agent asks; nothing changes until the person answers.
	agent := gateActor{Kind: "agent", ID: "s1"}
	res, err := svc.Lab.UndoTakeover("farm", "", "farm", agent)
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("decision") != "ask" || !strings.Contains(res.Str("reason"), "Undo the takeover of farm") {
		t.Fatalf("agent undo %s", ToJSON(res))
	}
	if cron, _ := os.ReadFile(state); strings.Contains(string(cron), "farm.mjs") {
		t.Fatal("an ask put the cron line back")
	}
	if fr.stopped["bench-farm-farm"] {
		t.Fatal("an ask stopped the part")
	}

	// The person allows it: everything goes back, in one step.
	appr := int64(res.ObjAt("approval").Num("id"))
	answered, err := svc.Lab.AnswerApproval(appr, "allow", "person", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(answered.Str("result"), "undone: ") {
		t.Fatalf("approval result %s", ToJSON(answered))
	}
	cronAfter, _ := os.ReadFile(state)
	if string(cronAfter) != string(cronBefore) {
		t.Fatalf("the crontab is not as it was:\nbefore:\n%s\nafter:\n%s", cronBefore, cronAfter)
	}
	manifestAfter, _ := os.ReadFile(manifestPath)
	if string(manifestAfter) != string(manifestBefore) {
		t.Fatalf("the manifest is not as it was:\nbefore:\n%s\nafter:\n%s", manifestBefore, manifestAfter)
	}
	if !fr.stopped["bench-farm-farm"] {
		t.Fatal("the part Bench started was not stopped")
	}
	if supervisedCount(svc) != 0 {
		t.Fatalf("supervised rows = %d after the undo, want 0", supervisedCount(svc))
	}
	if p := objs(unitBySlug(t, svc, "farm").Get("parts"))[0]; p.Str("kind") != "observed" {
		t.Fatalf("the index still has the part as %q", p.Str("kind"))
	}
	if log, _ := Git(dir, []string{"log", "-1", "--format=%s"}); log != "Undo the takeover of farm/farm" {
		t.Fatalf("last commit %q", log)
	}
	undone := unitEvents(t, svc, idFarm, "part.takeover_undone")
	took := unitEvents(t, svc, idFarm, "unit.takeover")
	if len(undone) != 1 || len(took) != 1 || undone[0].Num("caused_by") != took[0].Num("id") ||
		undone[0].Str("actor_kind") != "person" || !undone[0].ObjAt("data").Bool("crontab_exact") ||
		len(arr(undone[0].ObjAt("data").Get("restored_cron"))) != 1 {
		t.Fatalf("part.takeover_undone %s", ToJSON(undone))
	}
	// Once undone, there is nothing left to undo.
	if _, err := svc.Lab.UndoTakeover("farm", "", "farm", personActor()); err == nil {
		t.Fatal("a second undo was accepted")
	}
}

func TestTakeoverUndoAfterOtherChangesPutsBackOnlyWhatItTook(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	state := fakeCrontab(t, []string{otherCronLine, takeoverCronLine})
	dir := labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()
	become := O("kind", "schedule", "run", "cd /x/farm && node farm.mjs", "cron", "41 */3 * * *")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor()); err != nil {
		t.Fatal(err)
	}
	// Since the takeover: a new cron line, and another change to the manifest.
	cron, _ := os.ReadFile(state)
	os.WriteFile(state, append(cron, []byte("0 4 * * * /usr/bin/backup\n")...), 0o644)
	if _, err := svc.Lab.applyPatch("farm", "purpose: Farms melee.\n", personActor()); err != nil {
		t.Fatal(err)
	}

	// Through the HTTP route, as the person.
	ts := labServer(t, svc)
	code, resp := postJSON(t, ts, "/api/v1/units/farm/parts/farm/takeover/undo", "{}")
	if code != 200 || resp.Str("decision") != "allow" || resp.Str("manifest") != "part" {
		t.Fatalf("undo %d %s", code, ToJSON(resp))
	}
	after, _ := os.ReadFile(state)
	for _, want := range []string{otherCronLine, takeoverCronLine, "/usr/bin/backup"} {
		if !strings.Contains(string(after), want) {
			t.Fatalf("the crontab lost %q:\n%s", want, after)
		}
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	for _, want := range []string{"kind: observed", "purpose: Farms melee.", "match:", "cron: farm.mjs", "One farming round every three hours."} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("the manifest lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(string(text), "run:") {
		t.Fatalf("the manifest still has the run command Bench used:\n%s", text)
	}
}

const observedGpuFarm = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N2FA
kind: system
stage: live
name: Farm
parts:
  farm:
    kind: observed
    says: The farm, run from cron until Bench takes it over.
    needs: [gpu]
    match: { cron: "farm.mjs" }
promises:
  ran:
    says: A round ran recently
    check: { up: farm }
`

func TestTakeoverUndoTellsTheWorkerThePartRunsOnToStopIt(t *testing.T) {
	svc := labService(t)
	svc.Lab.SetRunner(newFakeRunner())
	ts := labServer(t, svc)
	state := fakeCrontab(t, []string{takeoverCronLine})
	labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedGpuFarm})

	enroled, token := enrolWorker(t, ts.URL, O("name", "Rig", "platform", "linux", "labels", []any{"gpu"}, "slots", 1))
	native := partrun.NewNative(t.TempDir())
	t.Cleanup(native.Close)
	parts := bworker.NewPartsWith(native)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn, err := bworker.DialWith(ctx, bworker.Config{Server: ts.URL, Token: token, Name: "Rig", Platform: "linux",
		Labels: []string{"gpu"}, Kinds: []string{"exec"}, Slots: 1}, parts)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() { conn.Serve(ctx); close(served) }()
	waitLong(t, "the worker to say hello", func() bool {
		w := svc.Workers().Worker(enroled.Str("id"))
		return w != nil && truthy(w.Get("online")) && w.Str("supervisor") == "native"
	})

	become := O("kind", "service", "run", "exec sleep 300", "restart", "always")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor()); err != nil {
		t.Fatal(err)
	}
	// The part needs gpu, so the supervisor moves it to Rig, which runs it as a real process.
	svc.Lab.Supervise()
	var pid int
	waitLong(t, "the part to run on the worker", func() bool {
		st := jobState(t, svc, "farm", "farm")
		pid = int(st.Num("pid"))
		return st.Str("status") == "up" && st.Str("machine") == "Rig" && pid > 0
	})
	if !processAlive(pid) {
		t.Fatalf("pid %d is not alive", pid)
	}

	res, err := svc.Lab.UndoTakeover("farm", "", "farm", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("decision") != "allow" {
		t.Fatalf("undo %s", ToJSON(res))
	}
	waitLong(t, "the worker to stop the part", func() bool { return !processAlive(pid) })
	if cron, _ := os.ReadFile(state); !strings.Contains(string(cron), "farm.mjs") {
		t.Fatalf("the cron line is not back:\n%s", cron)
	}
	if n := svc.Store.one("SELECT COUNT(*) AS n FROM placements").Num("n"); n != 0 {
		t.Fatalf("%v placements left after the undo", n)
	}
	cancel()
	<-served
}

const observedSystemdFarm = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N2FA
kind: system
stage: live
name: Farm
parts:
  farm:
    kind: observed
    says: The farm, run by an old user unit.
    match: { systemd: old-farm.service }
promises:
  ran:
    says: It runs
    check: { up: farm }
`

func TestTakeoverUndoStartsTheOldSystemdUnitAgain(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	bin := t.TempDir()
	calls := filepath.Join(bin, "calls.txt")
	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\ncase \"$*\" in *is-active*) echo active;; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedSystemdFarm})

	become := O("kind", "service", "run", "node farm.mjs")
	if _, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, StopSystemd: []string{"old-farm.service"}, Force: true}, personActor()); err != nil {
		t.Fatal(err)
	}
	took, _ := os.ReadFile(calls)
	if !strings.Contains(string(took), "--user stop old-farm.service") || !strings.Contains(string(took), "--user disable old-farm.service") {
		t.Fatalf("the takeover did not stop the old unit:\n%s", took)
	}
	os.WriteFile(calls, nil, 0o644)

	res, err := svc.Lab.UndoTakeover("farm", "", "farm", personActor())
	if err != nil {
		t.Fatal(err)
	}
	undoCalls, _ := os.ReadFile(calls)
	if !strings.Contains(string(undoCalls), "--user enable --now old-farm.service") {
		t.Fatalf("the undo did not start the old unit again:\n%s", undoCalls)
	}
	if got := arr(res.Get("started_systemd")); len(got) != 1 || got[0] != "old-farm.service" {
		t.Fatalf("undo %s", ToJSON(res))
	}
	if !fr.stopped["bench-farm-farm"] {
		t.Fatal("the part Bench started was not stopped")
	}
	ev := unitEvents(t, svc, idFarm, "part.takeover_undone")
	if len(ev) != 1 || !strings.Contains(ev[0].Str("summary"), "systemd units run again") {
		t.Fatalf("part.takeover_undone %s", ToJSON(ev))
	}
}
