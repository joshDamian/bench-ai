package bench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Paused and Archived (lab_pause.go), and the lab context a session from Home carries without
// showing it as the person's words.

const pauseUnit = `parts:
  worker:
    kind: service
    says: One long-running farmer.
    run: node farm.mjs
promises:
  fresh:
    says: The farm wrote its report in the last 10 minutes.
    check: { fresh: { file: farm/report.json, within: 10m } }
`

func pausedLab(t *testing.T) (*Service, *fakeRunner, string) {
	t.Helper()
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	dir := labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", pauseUnit),
	})
	svc.Lab.Supervise()
	if fr.status["bench-farm-worker"] != "up" {
		t.Fatalf("the worker did not start: %v", fr.status)
	}
	return svc, fr, dir
}

func TestPauseHoldsPartsSkipsChecksAndSaysPaused(t *testing.T) {
	svc, fr, _ := pausedLab(t)
	// Control: without a pause the same two rounds do break it, so the test below measures
	// the pause and not a check that never runs.
	control, _, _ := pausedLab(t)
	for i := 0; i < 2; i++ {
		expireChecks(t, control)
		control.Lab.CheckDue()
	}
	if s := unitBySlug(t, control, "farm").Str("state"); s != "broken" && s != "at_risk" {
		t.Fatalf("the control System's promise did not fail (state %q); the test cannot tell a pause from no check", s)
	}

	u, err := svc.Lab.Pause("farm", "Moving it to the new box.", "", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if u.Str("state") != "paused" || u.ObjAt("paused") == nil || u.ObjAt("paused").Str("reason") != "Moving it to the new box." {
		t.Fatalf("a paused System must say so: state %q paused %s", u.Str("state"), ToJSON(u.Get("paused")))
	}
	if !fr.stopped["bench-farm-worker"] {
		t.Fatal("pausing did not stop the worker")
	}
	for _, p := range objs(u.Get("promises")) {
		if p.ObjAt("state").Str("state") != "paused" {
			t.Fatalf("a paused System's promise must say paused, not its last result: %s", ToJSON(p.Get("state")))
		}
	}
	if u.ObjAt("counts").Num("broken") != 0 {
		t.Fatalf("a paused System counts broken promises: %s", ToJSON(u.Get("counts")))
	}

	// The supervisor's next round must not start it again, and a check round must not break
	// its promise: the report going stale is the point of a pause.
	svc.Lab.Supervise()
	if fr.status["bench-farm-worker"] != "down" {
		t.Fatal("the supervisor restarted a paused System's part")
	}
	// Two rounds: a promise breaks after two failures in a row (fail_after 2), so one round
	// alone could not show that the check is skipped.
	for i := 0; i < 2; i++ {
		expireChecks(t, svc)
		svc.Lab.CheckDue()
	}
	u = unitBySlug(t, svc, "farm")
	if u.Str("state") != "paused" {
		t.Fatalf("after a check round the state is %q, want paused", u.Str("state"))
	}
	for _, p := range objs(u.Get("promises")) {
		if st := p.ObjAt("state"); st.Num("failures") > 0 || st.Str("state") == "broken" || st.Str("state") == "at_risk" {
			t.Fatalf("a paused System's promise was checked: %s", ToJSON(st))
		}
	}
	// Last in the lab's order, after everything that is running.
	if u.Num("attention") != 8 {
		t.Fatalf("attention %v, want 8", u.Num("attention"))
	}
	if len(unitEvents(t, svc, idFarm, "unit.paused")) != 1 {
		t.Fatal("no unit.paused event")
	}

	u, err = svc.Lab.Resume("farm", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if u.Get("paused") != nil || u.Str("state") == "paused" {
		t.Fatalf("resume left it paused: %s", ToJSON(u.Get("paused")))
	}
	if fr.status["bench-farm-worker"] != "up" {
		t.Fatal("resume did not start the worker again")
	}
	svc.Lab.Supervise()
	if fr.status["bench-farm-worker"] != "up" {
		t.Fatal("after resume the supervisor does not keep the worker running")
	}
	if len(unitEvents(t, svc, idFarm, "unit.resumed")) != 1 {
		t.Fatal("no unit.resumed event")
	}
}

func TestArchiveWritesTheManifestStopsPartsAndRestoreBringsItBack(t *testing.T) {
	svc, fr, dir := pausedLab(t)
	if _, err := svc.Lab.Pause("farm", "", "", personActor()); err != nil {
		t.Fatal(err)
	}

	u, err := svc.Lab.Archive("farm", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if u.Str("stage") != "archived" {
		t.Fatalf("stage %q, want archived", u.Str("stage"))
	}
	if u.Get("paused") != nil {
		t.Fatal("an archived System is still marked paused")
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/farm.yaml"))
	if !strings.Contains(string(text), "stage: archived") {
		t.Fatalf("the manifest does not say archived:\n%s", text)
	}
	if out, _ := Git(dir, []string{"log", "-1", "--format=%s"}); !strings.Contains(strings.ToLower(out), "farm") {
		t.Fatalf("the archive was not committed: %q", out)
	}
	svc.Lab.Supervise()
	if fr.status["bench-farm-worker"] != "down" {
		t.Fatal("an archived System's part is running")
	}
	if _, err := svc.Lab.Pause("farm", "", "", personActor()); err == nil {
		t.Fatal("an archived System was paused")
	}

	u, err = svc.Lab.Restore("farm", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if u.Str("stage") != "live" {
		t.Fatalf("restore left stage %q", u.Str("stage"))
	}
	svc.Lab.Supervise()
	if fr.status["bench-farm-worker"] != "up" {
		t.Fatal("after restore the supervisor did not start the worker")
	}
	if len(unitEvents(t, svc, idFarm, "unit.archived")) != 1 || len(unitEvents(t, svc, idFarm, "unit.restored")) != 1 {
		t.Fatal("archive and restore must each leave one event")
	}
}

func TestOnlyThePersonPausesOrArchives(t *testing.T) {
	svc, _, _ := pausedLab(t)
	ts := labServer(t, svc)
	// The test server answers on loopback, which is the person; a worker's token is not.
	code, u := postJSON(t, ts, "/api/v1/units/farm/pause", `{"reason":"test"}`)
	if code != 200 || u.Str("state") != "paused" {
		t.Fatalf("person pause %d %s", code, ToJSON(u))
	}
	code, _ = postJSONAs(t, ts, "/api/v1/units/farm/archive", "{}", "not-a-device-token")
	if code != 401 && code != 403 {
		t.Fatalf("a caller who is not the person archived a System: %d", code)
	}
}

func TestHomeContextGoesToTheAgentButNotIntoTheConversation(t *testing.T) {
	svc := labService(t)
	t.Setenv("BENCH_CLAUDE_BIN", fakeClaude(t))
	s, err := svc.CreateSession(O("title", "Which System needs me?", "prompt", "Which System needs me?",
		"context", "The lab as Bench knows it now (1 Unit):\n- Farm (system, live, broken)"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Runtime.Close(s.Str("id")) })
	var user *Obj
	for _, e := range svc.Store.ListEvents(s.Str("id"), EventQuery{Limit: 20}) {
		if e.Str("kind") == "user" {
			user = e.ObjAt("data")
		}
	}
	if user == nil {
		t.Fatal("no user message recorded")
	}
	if user.Str("text") != "Which System needs me?" {
		t.Fatalf("the conversation shows %q, not the person's words", user.Str("text"))
	}
	if !strings.Contains(user.Str("context"), "Farm (system, live, broken)") {
		t.Fatalf("the context the agent was given is not kept with the message: %s", ToJSON(user))
	}
	if got := svc.Store.GetSession(s.Str("id")).Str("title"); strings.Contains(got, "lab as Bench") {
		t.Fatalf("the title came from the context: %q", got)
	}
}

func postJSON(t *testing.T, ts *httptest.Server, path, body string) (int, *Obj) {
	return postJSONAs(t, ts, path, body, "")
}

// postJSONAs posts with a bearer token, so the call comes from a device rather than this machine.
// httptest serves on loopback, so a token is the only way to be someone other than the person.
func postJSONAs(t *testing.T, ts *httptest.Server, path, body, token string) (int, *Obj) {
	t.Helper()
	req, err := http.NewRequest("POST", ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		// A forwarded header makes the server treat the caller as remote, as a tailnet device is.
		req.Header.Set("X-Forwarded-For", "100.64.0.9")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v any
	_ = json.NewDecoder(resp.Body).Decode(&v)
	o, _ := v.(map[string]any)
	return resp.StatusCode, ParseJSON(string(ToJSON(o))).(*Obj)
}

// A job taken over while its System is paused stays stopped: the pause is the person's word
// for the whole System, and Resume starts the new job with the rest.
func TestTakeoverInAPausedSystemHoldsTheJobUntilResume(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	state := fakeCrontab(t, []string{"41 */3 * * * cd /x/farm && node farm.mjs >> cron.log 2>&1"})
	labProject(t, svc, "lab", map[string]string{".bench/units/farm.yaml": observedFarm})
	svc.Lab.CheckDue()
	if _, err := svc.Lab.Pause("farm", "Stopped farming for now.", "", personActor()); err != nil {
		t.Fatal(err)
	}

	become := O("kind", "schedule", "run", "node farm.mjs >> cron.log 2>&1", "cron", "41 */3 * * *")
	res, err := svc.Lab.Takeover("farm", "", "farm", TakeoverRequest{Become: become, Force: true}, personActor())
	if err != nil {
		t.Fatal(err)
	}
	if res.Str("state") != "down" || !strings.Contains(res.Str("detail"), "paused") {
		t.Fatalf("a takeover in a paused System must leave the job held: %s", ToJSON(res))
	}
	if fr.applied["bench-farm-farm"] != nil {
		t.Fatal("the job was started while its System is paused")
	}
	if cron, _ := os.ReadFile(state); strings.Contains(string(cron), "farm.mjs") {
		t.Fatalf("cron still runs the job, so the pause would not stop it:\n%s", cron)
	}
	// The supervisor keeps it held on its rounds.
	svc.Lab.Supervise()
	if fr.applied["bench-farm-farm"] != nil {
		t.Fatal("the supervisor started a job held by the pause")
	}
	if st := supervisedState(t, svc, "farm", "farm"); st.Str("status") != "down" {
		t.Fatalf("held job state = %s", ToJSON(st))
	}

	if _, err := svc.Lab.Resume("farm", personActor()); err != nil {
		t.Fatal(err)
	}
	if fr.applied["bench-farm-farm"] == nil {
		t.Fatal("Resume did not start the job taken over during the pause")
	}
}

const pauseAppUnit = `schema: bench/unit@1
id: 01JQZ8V0M3X9K7C4T2R6B8N2FB
kind: app
stage: live
name: Farm board
root: farm
parts:
  web:
    kind: service
    run: node board.mjs
    listen: 127.0.0.1:8899
open: { mode: embed, part: web, path: / }
`

func appPauseLab(t *testing.T) (*Service, *fakeRunner) {
	t.Helper()
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/farm.yaml":       liveUnit(idFarm, "farm", "Farm", pauseUnit+"apps: [farm-board]\n"),
		".bench/units/farm-board.yaml": pauseAppUnit,
	})
	svc.Lab.Supervise()
	if fr.status["bench-farm-board-web"] != "up" {
		t.Fatalf("the App did not start: %v", fr.status)
	}
	return svc, fr
}

// The person chooses what a pause does to the System's Apps. "stop" pauses them with it, and
// Resume of the System brings back exactly those.
func TestPauseWithAppsStopPausesTheAppsAndResumeBringsThemBack(t *testing.T) {
	svc, fr := appPauseLab(t)
	res, err := svc.Lab.Pause("farm", "Stopped farming.", "stop", personActor())
	if err != nil {
		t.Fatal(err)
	}
	if got := arr(res.Get("paused_apps")); len(got) != 1 || got[0] != "Farm board" {
		t.Fatalf("paused_apps = %v", got)
	}
	if !fr.stopped["bench-farm-board-web"] {
		t.Fatal("the App's web part was not stopped")
	}
	app := unitBySlug(t, svc, "farm-board")
	if app.Str("state") != "paused" || app.ObjAt("paused").ObjAt("with").Str("slug") != "farm" {
		t.Fatalf("the App must say it was paused with Farm: state %q paused %s", app.Str("state"), ToJSON(app.Get("paused")))
	}

	delete(fr.applied, "bench-farm-board-web")
	if _, err := svc.Lab.Resume("farm", personActor()); err != nil {
		t.Fatal(err)
	}
	if app := unitBySlug(t, svc, "farm-board"); app.Get("paused") != nil {
		t.Fatalf("the App is still paused after its System resumed: %s", ToJSON(app.Get("paused")))
	}
	if fr.applied["bench-farm-board-web"] == nil {
		t.Fatal("Resume did not start the App's web part again")
	}
}

// "keep" (and no choice) leaves the Apps open, and each says its System is paused.
func TestPauseWithAppsKeptLeavesThemOpenAndMarked(t *testing.T) {
	svc, fr := appPauseLab(t)
	if _, err := svc.Lab.Pause("farm", "Stopped farming.", "keep", personActor()); err != nil {
		t.Fatal(err)
	}
	if fr.stopped["bench-farm-board-web"] {
		t.Fatal("a kept App was stopped")
	}
	app := unitBySlug(t, svc, "farm-board")
	if app.Get("paused") != nil {
		t.Fatalf("a kept App is not paused itself: %s", ToJSON(app.Get("paused")))
	}
	sp := app.ObjAt("system_paused")
	if sp == nil || sp.Str("slug") != "farm" || sp.Str("reason") != "Stopped farming." {
		t.Fatalf("a kept App must name its paused System: %s", ToJSON(app.Get("system_paused")))
	}
	svc2, _ := appPauseLab(t)
	if _, err := svc2.Lab.Pause("farm", "", "sometimes", personActor()); err == nil {
		t.Fatal("an unknown apps choice was accepted")
	}
}
