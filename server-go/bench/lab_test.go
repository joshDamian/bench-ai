package bench

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// --- a project with manifests ---------------------------------------------------------------

// labService is a Service whose HOME is empty, so the person's own type folder on the machine
// running the tests cannot change what a test sees.
func labService(t *testing.T) *Service {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	claudeLogin(t, home, ".claude")
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Scheduler.Stop)
	return svc
}

// labProject writes the files, commits them, and adds the folder as a project. The index runs
// as part of AddProject.
func labProject(t *testing.T, svc *Service, name string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Git(dir, []string{"init", "-q"}); err != nil {
		t.Fatal(err)
	}
	// A manifest Bench writes is committed as the actor; a repository needs an identity for
	// that even when a test is the one changing it.
	Git(dir, []string{"config", "user.email", "bench@localhost"})
	Git(dir, []string{"config", "user.name", "Bench"})
	for p, text := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCommitAll(t, dir, "manifests")
	if _, err := svc.AddProject(O("name", name, "path", dir)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func gitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	if _, err := Git(dir, []string{"add", "-A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Git(dir, []string{"-c", "user.email=bench@localhost", "-c", "user.name=Bench",
		"commit", "-q", "--allow-empty", "-m", msg}); err != nil {
		t.Fatal(err)
	}
}

func writeAndCommit(t *testing.T, dir string, files map[string]string, msg string) {
	t.Helper()
	for p, text := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCommitAll(t, dir, msg)
}

func manifest(id, slug, kind, stage, name string) string {
	return fmt.Sprintf("schema: bench/unit@1\nid: %s\nkind: %s\nstage: %s\nname: %s\n", id, kind, stage, name)
}

const (
	idTrader = "01JQZ8V0M3X9K7C4T2R6B8N1DA"
	idVault  = "01JQZ8V0M3X9K7C4T2R6B8N1DB"
	idDesk   = "01JQZ8V0M3X9K7C4T2R6B8N1DC"
	idApp    = "01JQZ8V0M3X9K7C4T2R6B8N2AA"
)

func unitList(t *testing.T, svc *Service, q UnitQuery) []*Obj {
	t.Helper()
	return objs(svc.Lab.Units(q, false).Get("units"))
}

func unitBySlug(t *testing.T, svc *Service, slug string) *Obj {
	t.Helper()
	u, err := svc.Lab.Unit(slug, "")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func unitProblems(t *testing.T, svc *Service, slug string) []string {
	t.Helper()
	var out []string
	for _, p := range objs(unitBySlug(t, svc, slug).Get("problems")) {
		out = append(out, p.Str("level")+" "+p.Str("path")+": "+p.Str("message"))
	}
	return out
}

func hasProblem(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

// --- indexing -------------------------------------------------------------------------------

// The index is git at HEAD: what a project has committed, with its observed state unknown until
// a check runs.
func TestIndexReadsManifestsFromGit(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/hyperliquid-trader.yaml": manifest(idTrader, "hyperliquid-trader", "system", "live", "Hyperliquid trader"),
		".bench/units/vault.yaml":              manifest(idVault, "vault", "system", "live", "Vault"),
		".bench/units/monitor.yaml":            "schema: bench/unit@1\nid: " + idApp + "\nkind: app\nstage: draft\nname: Monitor\n",
		".bench/types/fx-liquidity-node.yaml":  "schema: bench/type@1\nname: fx-liquidity-node\nversion: 1\nkind: system\npurpose: A node that watches liquidity.\n",
		"README.md":                            "not a manifest",
	})

	units := unitList(t, svc, UnitQuery{})
	if len(units) != 3 {
		t.Fatalf("%d units, want 3: %s", len(units), ToJSON(units))
	}
	u := unitBySlug(t, svc, "hyperliquid-trader")
	if u.Str("id") != idTrader || u.Str("kind") != "system" || u.Str("name") != "Hyperliquid trader" {
		t.Fatalf("unit %s", ToJSON(u))
	}
	if p := u.ObjAt("project"); p == nil || p.Str("name") != "desk" {
		t.Fatalf("project %s", ToJSON(u))
	}
	if u.Str("state") != "unknown" {
		t.Fatalf("state %q, want unknown before the first check", u.Str("state"))
	}
	if m := u.Get("problems"); len(arr(m)) != 0 {
		t.Fatalf("problems %s", ToJSON(m))
	}
	types := objs(svc.Lab.Types("").Get("types"))
	if len(types) != 1 || types[0].Str("ref") != "fx-liquidity-node@1" {
		t.Fatalf("types %s", ToJSON(types))
	}
	// The manifest's root and the README are not manifests: only the two folders are read.
	all := svc.Store.all("SELECT path FROM units ORDER BY path")
	if len(all) != 3 || all[0].Str("path") != ".bench/units/hyperliquid-trader.yaml" {
		t.Fatalf("rows %s", ToJSON(all))
	}
}

// A unit that has never been checked still shows its declared parts and promises as unknown,
// and reading the list does not fail on it.
func TestUncheckedUnitShowsItsPartsAsUnknown(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/worker.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Worker
parts:
  worker:
    kind: observed
    match:
      process: nothing-matches-this
promises:
  running:
    says: It runs.
    check:
      up: worker
`,
	})
	units := unitList(t, svc, UnitQuery{})
	if len(units) != 1 || int(units[0].ObjAt("counts").Num("parts")) != 1 {
		t.Fatalf("units %s", ToJSON(units))
	}
	u := unitBySlug(t, svc, "worker")
	part := objs(u.Get("parts"))[0]
	if st := part.ObjAt("state"); st.Str("status") != "unknown" || st.Str("detail") != "Not checked yet." {
		t.Fatalf("part state %s", ToJSON(st))
	}
	p := objs(u.Get("promises"))[0]
	if st := p.ObjAt("state"); st.Str("state") != "unknown" {
		t.Fatalf("promise state %s", ToJSON(st))
	}
}

// A manifest in a task worktree is a proposal. Only HEAD of the project counts.
func TestIndexReadsHeadNotWorkingTree(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	// A file on disk that is not committed must not appear.
	if err := os.WriteFile(filepath.Join(dir, ".bench/units/draft.yaml"),
		[]byte(manifest(idDesk, "draft", "system", "draft", "Draft")), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.Lab.IndexAll()
	if got := unitList(t, svc, UnitQuery{}); len(got) != 1 {
		t.Fatalf("%d units, want 1: %s", len(got), ToJSON(got))
	}
}

func TestIndexEventsOnNewChangeAndRemove(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})

	first := objs(svc.Lab.Events(LabEventQuery{Kind: "unit.indexed", Limit: 20}).Get("events"))
	if len(first) != 1 || first[0].Str("unit_id") != idVault {
		t.Fatalf("events %s", ToJSON(first))
	}
	// Nothing changed: a second run adds no event.
	svc.Lab.IndexAll()
	if n := len(objs(svc.Lab.Events(LabEventQuery{Kind: "unit.", Limit: 20}).Get("events"))); n != 1 {
		t.Fatalf("%d unit events after an unchanged run, want 1", n)
	}
	firstCommit := unitBySlug(t, svc, "vault").Str("commit")

	// A new commit that leaves the manifest alone updates the commit, not the history.
	writeAndCommit(t, dir, map[string]string{"README.md": "hello"}, "unrelated")
	svc.Lab.IndexAll()
	u := unitBySlug(t, svc, "vault")
	if u.Str("commit") == firstCommit {
		t.Fatalf("commit did not move: %s", ToJSON(u))
	}
	beforeChange := u.Str("commit")
	if n := len(objs(svc.Lab.Events(LabEventQuery{Kind: "unit.changed", Limit: 20}).Get("events"))); n != 0 {
		t.Fatalf("%d changed events after an unrelated commit", n)
	}

	// A real change is one event, with the commit it came from.
	writeAndCommit(t, dir, map[string]string{".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "The Vault")}, "rename")
	svc.Lab.IndexAll()
	changed := objs(svc.Lab.Events(LabEventQuery{Kind: "unit.changed", Limit: 20}).Get("events"))
	if len(changed) != 1 {
		t.Fatalf("changed events %s", ToJSON(changed))
	}
	d := changed[0].ObjAt("data")
	if d.Str("previous_commit") != beforeChange || d.Str("commit") == beforeChange {
		t.Fatalf("change data %s", ToJSON(d))
	}
	if unitBySlug(t, svc, "vault").Str("name") != "The Vault" {
		t.Fatal("the new name was not indexed")
	}

	// Removing the file removes the row and writes one event.
	if _, err := Git(dir, []string{"rm", "-q", ".bench/units/vault.yaml"}); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, dir, "archive the vault")
	svc.Lab.IndexAll()
	if n := len(unitList(t, svc, UnitQuery{})); n != 0 {
		t.Fatalf("%d units after removal", n)
	}
	removed := objs(svc.Lab.Events(LabEventQuery{Kind: "unit.removed", Limit: 20}).Get("events"))
	if len(removed) != 1 || removed[0].Str("unit_id") != idVault {
		t.Fatalf("removed events %s", ToJSON(removed))
	}
}

// A project that cannot be read keeps its rows: a broken checkout must not erase the lab.
func TestIndexKeepsRowsWhenProjectCannotBeRead(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	// Break the repository: move .git away.
	if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, ".git-gone")); err != nil {
		t.Fatal(err)
	}
	svc.Lab.IndexAll()
	if n := len(unitList(t, svc, UnitQuery{})); n != 1 {
		t.Fatalf("%d units after a failed read, want 1", n)
	}
	if meta := svc.Lab.Meta(); meta.Str("error") == "" {
		t.Fatalf("meta says no error: %s", ToJSON(meta))
	}
}

// --- manifest rules ---------------------------------------------------------------------------

func TestManifestProblemsAreShownNotHidden(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		// No kind, no stage, no name: three required fields.
		".bench/units/broken.yaml": "schema: bench/unit@1\nid: " + idDesk + "\npurpose: Not finished.\n",
		// Not a mapping at all.
		".bench/units/not-yaml.yaml": "- just\n- a list\n",
	})
	if got := len(unitList(t, svc, UnitQuery{})); got != 2 {
		t.Fatalf("%d units, want 2 (a broken manifest is still shown)", got)
	}
	probs := unitProblems(t, svc, "broken")
	for _, field := range []string{"kind", "stage", "name"} {
		if !hasProblem(probs, field+": required") {
			t.Fatalf("no problem for %s: %v", field, probs)
		}
	}
	u := unitBySlug(t, svc, "broken")
	if u.Get("valid") != false {
		t.Fatalf("valid=%v", u.Get("valid"))
	}
	// The list puts an invalid unit first: attention before health.
	if first := unitList(t, svc, UnitQuery{})[0]; first.Str("slug") != "broken" {
		t.Fatalf("first is %s, want the broken one", first.Str("slug"))
	}
	if probs := unitProblems(t, svc, "not-yaml"); !hasProblem(probs, "not a YAML mapping") {
		t.Fatalf("not-yaml problems %v", probs)
	}
}

func TestDuplicateIdsAndSlugs(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/one.yaml": manifest(idDesk, "one", "system", "live", "One"),
		".bench/units/two.yaml": manifest(idDesk, "two", "system", "live", "Two"),
	})
	if probs := unitProblems(t, svc, "two"); !hasProblem(probs, "the id is also used by") {
		t.Fatalf("two's problems %v", probs)
	}
	// The same id is an error on both rows, not only the later one.
	if probs := unitProblems(t, svc, "one"); !hasProblem(probs, "the id is also used by") {
		t.Fatalf("one's problems %v", probs)
	}

	// A slug used in two projects is a warning on each, and get by slug refuses to guess.
	other := labService(t)
	labProject(t, other, "a", map[string]string{".bench/units/desk.yaml": manifest(idDesk, "desk", "system", "live", "Desk")})
	labProject(t, other, "b", map[string]string{".bench/units/desk.yaml": manifest(idVault, "desk", "system", "live", "Other desk")})
	if _, err := other.Lab.Unit("desk", ""); err == nil || !strings.Contains(err.Error(), "more than one project") {
		t.Fatalf("err %v", err)
	}
	u, err := other.Lab.Unit("desk", "b")
	if err != nil || u.Str("id") != idVault {
		t.Fatalf("by project: %v %s", err, ToJSON(u))
	}
}

func TestReferencesResolveAcrossProjects(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "money", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	labProject(t, svc, "desk", map[string]string{
		".bench/units/hyperliquid-trader.yaml": "schema: bench/unit@1\nid: " + idTrader + "\nkind: system\nstage: live\n" +
			"name: Hyperliquid trader\nuses:\n  - vault\n  - missing-thing\n",
	})
	probs := unitProblems(t, svc, "hyperliquid-trader")
	if !hasProblem(probs, "no unit is named missing-thing") {
		t.Fatalf("problems %v", probs)
	}
	if hasProblem(probs, "vault") {
		t.Fatalf("a vault in another project did not resolve: %v", probs)
	}
	links := unitBySlug(t, svc, "hyperliquid-trader").ObjAt("links")
	uses := objs(links.Get("uses"))
	if len(uses) != 2 || uses[0].Get("found") != true || uses[0].Str("slug") != "vault" {
		t.Fatalf("links %s", ToJSON(links))
	}
}

func TestAppsMustBeAppsAndCyclesWarn(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/a.yaml": "schema: bench/unit@1\nid: " + idDesk + "\nkind: system\nstage: live\nname: A\n" +
			"uses:\n  - b\n",
		".bench/units/b.yaml": "schema: bench/unit@1\nid: " + idVault + "\nkind: system\nstage: live\nname: B\n" +
			"uses:\n  - a\n",
		".bench/units/app.yaml": "schema: bench/unit@1\nid: " + idApp + "\nkind: app\nstage: draft\nname: App\n" +
			"apps:\n  - a\nopen:\n  mode: tab\n",
	})
	if probs := unitProblems(t, svc, "a"); !hasProblem(probs, "dependency cycle") {
		t.Fatalf("cycle not reported: %v", probs)
	}
	if probs := unitProblems(t, svc, "app"); !hasProblem(probs, "not an app") {
		t.Fatalf("apps check: %v", probs)
	}
}

func TestTypeResolutionOrder(t *testing.T) {
	svc := labService(t)
	typ := func(name string, version string, kind string) string {
		return "schema: bench/type@1\nname: " + name + "\nversion: " + version + "\nkind: " + kind + "\npurpose: Test.\n" +
			"inputs:\n  pair:\n    says: A pair.\n    required: true\n"
	}
	labProject(t, svc, "desk", map[string]string{
		".bench/types/fx.yaml": typ("fx", "1", "system"),
		".bench/units/node.yaml": "schema: bench/unit@1\nid: " + idDesk + "\nkind: system\nstage: draft\nname: Node\n" +
			"type: fx@1\n",
	})
	if probs := unitProblems(t, svc, "node"); !hasProblem(probs, "inputs.pair: required by fx@1") {
		t.Fatalf("required input not reported: %v", probs)
	}
	// Two projects with the same type name and version: a unit that is in neither cannot use it.
	labProject(t, svc, "a", map[string]string{".bench/types/fx.yaml": typ("fx", "1", "system")})
	svc.Lab.IndexAll()
	// The project's own fx@1 still wins: no ambiguity is reported.
	if probs := unitProblems(t, svc, "node"); hasProblem(probs, "defined in more than one") {
		t.Fatalf("the project's own type should win: %v", probs)
	}

	other := labService(t)
	labProject(t, other, "a", map[string]string{".bench/types/fx.yaml": typ("fx", "1", "system")})
	labProject(t, other, "b", map[string]string{".bench/types/fx.yaml": typ("fx", "1", "system")})
	labProject(t, other, "c", map[string]string{
		".bench/units/node.yaml": "schema: bench/unit@1\nid: " + idDesk + "\nkind: system\nstage: draft\nname: Node\ntype: fx@1\n",
	})
	if probs := unitProblems(t, other, "node"); !hasProblem(probs, "defined in more than one project") {
		t.Fatalf("ambiguous type not reported: %v", probs)
	}
}

// --- observed checks --------------------------------------------------------------------------

func observedUnit(id, slug string, process string, failAfter int) string {
	return fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: %s
parts:
  worker:
    kind: observed
    says: The worker process.
    match:
      process: %q
promises:
  running:
    says: The worker is running.
    fail_after: %d
    recover_after: 1
    check:
      up: worker
`, id, slug, process, failAfter)
}

// A process that is there reads as running, and one that goes reads as broken after the exit.
func TestObservedProcessMovesThroughStates(t *testing.T) {
	svc := labService(t)
	secs := 600000 + int(time.Now().UnixNano()%100000)
	marker := fmt.Sprintf("sleep %d", secs)
	cmd := exec.Command("sleep", fmt.Sprint(secs))
	if err := cmd.Start(); err != nil {
		t.Skip("sleep is not available:", err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()

	labProject(t, svc, "desk", map[string]string{
		".bench/units/worker.yaml": observedUnit(idDesk, "worker", marker, 1),
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "worker")
	if u.Str("state") != "kept" {
		t.Fatalf("state %q, want kept: %s", u.Str("state"), ToJSON(u))
	}
	part := objs(u.Get("parts"))[0]
	if st := part.ObjAt("state"); st.Str("status") != "up" || st.Get("pid") == nil {
		t.Fatalf("part state %s", ToJSON(st))
	}
	kept := objs(svc.Lab.Events(LabEventQuery{Kind: "promise.kept", Limit: 10}).Get("events"))
	if len(kept) != 1 {
		t.Fatalf("kept events %s", ToJSON(kept))
	}

	// Kill it, and clear the check clock so the next round is due.
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
	expireChecks(t, svc)
	svc.Lab.CheckDue()
	u = unitBySlug(t, svc, "worker")
	if u.Str("state") != "broken" {
		t.Fatalf("state %q, want broken: %s", u.Str("state"), ToJSON(u))
	}
	broken := objs(svc.Lab.Events(LabEventQuery{Kind: "promise.broken", Limit: 10}).Get("events"))
	if len(broken) != 1 {
		t.Fatalf("broken events %s", ToJSON(broken))
	}
	if s := broken[0].Str("summary"); !strings.HasPrefix(s, "Broken: The worker is running.") {
		t.Fatalf("summary %q", s)
	}
	// The process going is also a part event, from up to down.
	crash := objs(svc.Lab.Events(LabEventQuery{Kind: "part.crashed", Limit: 10}).Get("events"))
	if len(crash) != 1 || crash[0].Str("part") != "worker" {
		t.Fatalf("part events %s", ToJSON(crash))
	}
}

// An observed part is looked at even when no promise rests on it: the lab sees what runs, and
// a promise only adds a written word to that.
func TestObservedPartIsCheckedWithNoPromise(t *testing.T) {
	svc := labService(t)
	secs := 700000 + int(time.Now().UnixNano()%100000)
	marker := fmt.Sprintf("sleep %d", secs)
	cmd := exec.Command("sleep", fmt.Sprint(secs))
	if err := cmd.Start(); err != nil {
		t.Skip("sleep is not available:", err)
	}
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()

	labProject(t, svc, "desk", map[string]string{
		".bench/units/plain.yaml": manifest(idDesk, "plain", "system", "live", "Plain") +
			"parts:\n  worker:\n    kind: observed\n    match: { process: \"" + marker + "\" }\n",
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "plain")
	parts := objs(u.Get("parts"))
	if len(parts) != 1 {
		t.Fatalf("parts %s", ToJSON(parts))
	}
	st := parts[0].ObjAt("state")
	if st.Str("status") != "up" || st.Get("pid") == nil {
		t.Fatalf("part state %s", ToJSON(st))
	}
	// No promise, so the unit itself has nothing to keep or break.
	if u.Str("state") != "unknown" {
		t.Fatalf("state %q, want unknown: %s", u.Str("state"), ToJSON(u))
	}
	if evs := objs(svc.Lab.Events(LabEventQuery{Limit: 10}).Get("events")); len(evs) != 1 {
		t.Fatalf("a first look at a part is not an event: %s", ToJSON(evs))
	}
}

func TestHttpCheckReadsTheAddress(t *testing.T) {
	svc := labService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	}))
	addr := strings.TrimPrefix(srv.URL, "http://")
	labProject(t, svc, "desk", map[string]string{
		".bench/units/api.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: API
parts:
  server:
    kind: observed
    match:
      process: does-not-exist-%s
promises:
  answers:
    says: The API answers.
    fail_after: 1
    check:
      http:
        url: http://%s/health
        within: 2s
`, idDesk, idDesk, addr),
	})
	svc.Lab.CheckDue()
	if u := unitBySlug(t, svc, "api"); u.Str("state") != "kept" {
		t.Fatalf("state %q: %s", u.Str("state"), ToJSON(u))
	}
	srv.Close()
	expireChecks(t, svc)
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "api")
	if u.Str("state") != "broken" {
		t.Fatalf("state %q after the server closed: %s", u.Str("state"), ToJSON(u))
	}
	res := objs(u.Get("promises"))[0].ObjAt("state").ObjAt("result")
	if res.Str("status") != "fail" || !strings.Contains(res.Str("summary"), "No answer") {
		t.Fatalf("result %s", ToJSON(res))
	}
}

// A fresh check is evaluated now: a file that was never written fails, and does not affect a
// promise on another check.
func TestFreshCheckFailsWhenTheFileWasNeverWritten(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/files.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Files
promises:
  fresh:
    says: The report is fresh.
    check:
      fresh:
        file: report.json
        within: 24h
  watching:
    says: The worker is running.
    check:
      up: no-such-part
`,
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "files")
	byName := map[string]*Obj{}
	for _, p := range objs(u.Get("promises")) {
		byName[p.Str("name")] = p
	}
	res := byName["fresh"].ObjAt("state").ObjAt("result")
	if byName["fresh"].ObjAt("state").Str("state") != "at_risk" ||
		res.Str("status") != "fail" || !strings.Contains(res.Str("summary"), "never been written") {
		t.Fatalf("fresh %s", ToJSON(byName["fresh"]))
	}
	if byName["watching"].ObjAt("state").Str("state") != "unknown" {
		t.Fatalf("the supported promise was marked by the unsupported one: %s", ToJSON(byName["watching"]))
	}
}

// expireChecks makes every promise due again without losing what it knows: the state and the
// observation stay, only the clock is cleared.
func expireChecks(t *testing.T, svc *Service) {
	t.Helper()
	row := svc.Store.one("SELECT promises FROM unit_state")
	if row == nil {
		t.Fatal("no checked state to expire")
	}
	pr, _ := jsonCol(row.Get("promises")).(*Obj)
	if pr == nil {
		t.Fatal("state is not an object")
	}
	for _, k := range pr.Keys() {
		if o := pr.ObjAt(k); o != nil {
			o.Set("checked_at", "")
		}
	}
	svc.Store.exec("UPDATE unit_state SET promises=?", string(ToJSON(pr)))
}

func TestAdvanceHysteresis(t *testing.T) {
	p := &UnitPromise{Name: "p", Says: "It works.", FailAfter: 2, RecoverAfter: 2}
	prev := O("state", "unknown", "since", "", "checked_at", "", "passes", 0, "failures", 0)
	steps := []struct {
		status string
		want   string
		event  string
	}{
		{"ok", "kept", "promise.kept"},
		{"fail", "at_risk", "promise.at_risk"},
		{"fail", "broken", "promise.broken"},
		{"fail", "broken", ""},
		{"ok", "recovering", "promise.recovering"},
		{"ok", "kept", "promise.kept"},
		{"warn", "kept", ""},
	}
	now := isoNow()
	for i, s := range steps {
		next, ev := advance(prev, p, result(s.status, "x", O(), ""), now)
		if next.Str("state") != s.want || ev != s.event {
			t.Fatalf("step %d (%s): state %s event %q, want %s %q", i, s.status, next.Str("state"), ev, s.want, s.event)
		}
		prev = next
	}
}

// --- reads -------------------------------------------------------------------------------------

func labServer(t *testing.T, svc *Service) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(NewServer(svc, AppRoot))
	t.Cleanup(ts.Close)
	return ts
}

func getJSON(t *testing.T, ts *httptest.Server, path string) (int, *Obj) {
	t.Helper()
	resp, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v any
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	o, _ := v.(map[string]any)
	return resp.StatusCode, ParseJSON(string(ToJSON(o))).(*Obj)
}

func TestLabRoutes(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	ts := labServer(t, svc)

	code, page := getJSON(t, ts, "/api/v1/units")
	if code != 200 || int(page.Num("count")) != 1 {
		t.Fatalf("list %d %s", code, ToJSON(page))
	}
	code, u := getJSON(t, ts, "/api/v1/units/vault")
	if code != 200 || u.Str("id") != idVault || u.ObjAt("declared") == nil {
		t.Fatalf("get %d %s", code, ToJSON(u))
	}
	code, _ = getJSON(t, ts, "/api/v1/units/nope")
	if code != 404 {
		t.Fatalf("unknown unit: %d", code)
	}
	code, types := getJSON(t, ts, "/api/v1/types")
	if code != 200 || types.Get("types") == nil {
		t.Fatalf("types %d %s", code, ToJSON(types))
	}
	code, evs := getJSON(t, ts, "/api/v1/events")
	if code != 200 || len(objs(evs.Get("events"))) == 0 {
		t.Fatalf("events %d %s", code, ToJSON(evs))
	}
	code, schema := getJSON(t, ts, "/api/v1/schema/unit")
	if code != 200 || schema.Str("$id") != "bench/unit@1" {
		t.Fatalf("schema %d %s", code, ToJSON(schema))
	}
	code, tschema := getJSON(t, ts, "/api/schema/type")
	if code != 200 || tschema.Str("$id") != "bench/type@1" {
		t.Fatalf("type schema %d %s", code, ToJSON(tschema))
	}
	// Filters cut the list.
	code, empty := getJSON(t, ts, "/api/v1/units?kind=app")
	if code != 200 || int(empty.Num("count")) != 0 {
		t.Fatalf("filter %d %s", code, ToJSON(empty))
	}
	// A bad number is a plain 400, not a silent zero.
	code, _ = getJSON(t, ts, "/api/v1/events?limit=-2")
	if code != 400 {
		t.Fatalf("bad limit: %d", code)
	}
}

func TestEventsFilters(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	labProject(t, svc, "apps", map[string]string{
		".bench/units/monitor.yaml": manifest(idApp, "monitor", "app", "draft", "Monitor"),
	})
	all := objs(svc.Lab.Events(LabEventQuery{Limit: 10}).Get("events"))
	if len(all) != 2 {
		t.Fatalf("events %s", ToJSON(all))
	}
	// Newest first. Ask for what came after the older one.
	since := fmt.Sprint(all[len(all)-1].Get("id"))
	after := objs(svc.Lab.Events(LabEventQuery{Since: since, Limit: 10}).Get("events"))
	if len(after) != 1 || after[0].Str("unit_id") != all[0].Str("unit_id") {
		t.Fatalf("since %s: %s", since, ToJSON(after))
	}
	one := objs(svc.Lab.Events(LabEventQuery{Unit: "vault", Limit: 10}).Get("events"))
	if len(one) != 1 || one[0].Str("unit_id") != idVault {
		t.Fatalf("unit filter %s", ToJSON(one))
	}
	// A prefix matches every kind under it.
	pref := objs(svc.Lab.Events(LabEventQuery{Kind: "unit.*", Limit: 10}).Get("events"))
	if len(pref) != 2 {
		t.Fatalf("prefix %s", ToJSON(pref))
	}
	page := svc.Lab.Events(LabEventQuery{Limit: 1})
	if int(page.Num("count")) != 1 || page.Get("next_before") == nil {
		t.Fatalf("page %s", ToJSON(page))
	}
	if older := objs(svc.Lab.Events(LabEventQuery{Limit: 1, Before: int64(page.Num("next_before"))}).Get("events")); len(older) != 1 {
		t.Fatalf("older %s", ToJSON(older))
	}
	// The last page must not offer a page that does not exist.
	if last := svc.Lab.Events(LabEventQuery{Limit: 10}); last.Get("next_before") != nil {
		t.Fatalf("a last page offered another: %s", ToJSON(last))
	}
	// until stops at an event id, the mirror of since.
	if upTo := objs(svc.Lab.Events(LabEventQuery{Until: since, Limit: 10}).Get("events")); len(upTo) != 1 || fmt.Sprint(upTo[0].Get("id")) != since {
		t.Fatalf("until %s: %s", since, ToJSON(upTo))
	}
}

// --- the live stream ---------------------------------------------------------------------------

func TestEventStreamReplaysAndStreams(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	ts := labServer(t, svc)
	old := objs(svc.Lab.Events(LabEventQuery{Limit: 1}).Get("events"))[0]

	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/events/stream", nil)
	req.Header.Set("Last-Event-ID", fmt.Sprint(old.Get("id")))
	// The stream is open-ended; a client timeout is what ends this test's read.
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type %q", ct)
	}
	reader := bufio.NewReader(resp.Body)
	// The opening line and a replay of what came after the old event: nothing, so far.
	deadline := time.Now().Add(5 * time.Second)
	_ = deadline

	// A check that changes state writes a live event with an id line.
	sent := make(chan error, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		dir := t.TempDir()
		_, _ = Git(dir, []string{"init", "-q"})
		full := filepath.Join(dir, ".bench/units/other.yaml")
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte(manifest(idDesk, "other", "system", "draft", "Other")), 0o644)
		_, _ = Git(dir, []string{"add", "-A"})
		_, _ = Git(dir, []string{"-c", "user.email=bench@localhost", "-c", "user.name=Bench", "commit", "-q", "-m", "m"})
		_, err := svc.AddProject(O("name", "second", "path", dir))
		sent <- err
	}()
	gotID, gotKind := "", ""
	for gotKind == "" {
		line, err := reader.ReadString('\n')
		if err != nil {
			select {
			case e := <-sent:
				t.Fatalf("stream ended: %v (index error: %v)", err, e)
			default:
			}
			t.Fatalf("stream ended: %v", err)
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "id: ") {
			gotID = strings.TrimPrefix(line, "id: ")
		}
		if strings.HasPrefix(line, "data: ") {
			ev := ParseJSON(strings.TrimPrefix(line, "data: ")).(*Obj)
			gotKind = ev.Str("kind")
			if gotID == "" {
				t.Fatalf("event without an id line: %s", ToJSON(ev))
			}
		}
	}
	if gotKind != "unit.indexed" {
		t.Fatalf("kind %q", gotKind)
	}
}

// --- the agent tools ---------------------------------------------------------------------------

func TestLabToolsAnswerInProse(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
		".bench/types/fx.yaml":    "schema: bench/type@1\nname: fx\nversion: 1\nkind: system\npurpose: A node.\n",
	})
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, "test-session")
	for _, name := range []string{"unit_list", "unit_get", "events_query", "type_list"} {
		if tools[name] == nil {
			t.Fatalf("no tool %s", name)
		}
	}
	call := func(name string, a *Obj) string {
		t.Helper()
		res := tools[name](context.Background(), a)
		if truthy(res.Get("isError")) {
			t.Fatalf("%s: %s", name, textOf(res))
		}
		return textOf(res)
	}

	list := call("unit_list", O())
	if !strings.Contains(list, "1 unit.") || !strings.Contains(list, "Vault (vault)") || !strings.Contains(list, "unknown") {
		t.Fatalf("unit_list:\n%s", list)
	}
	one := call("unit_get", O("unit", "vault"))
	for _, want := range []string{"Vault", "system, live, unknown", "slug vault", "project desk",
		".bench/units/vault.yaml", "Last events", "unit.indexed"} {
		if !strings.Contains(one, want) {
			t.Fatalf("unit_get is missing %q:\n%s", want, one)
		}
	}
	if res := tools["unit_get"](context.Background(), O("unit", "nope")); !truthy(res.Get("isError")) {
		t.Fatalf("an unknown unit is not an error: %s", ToJSON(res))
	}
	evs := call("events_query", O("kind", "unit.indexed"))
	if !strings.Contains(evs, "1 event,") || !strings.Contains(evs, "unit.indexed") {
		t.Fatalf("events_query:\n%s", evs)
	}
	types := call("type_list", O())
	if !strings.Contains(types, "fx@1") || !strings.Contains(types, "A node.") {
		t.Fatalf("type_list:\n%s", types)
	}
}

// textOf is the text of a tool result.
func textOf(res *Obj) string {
	if c := arr(res.Get("content")); len(c) > 0 {
		return c[0].(*Obj).Str("text")
	}
	return ""
}

// claudeLogin gives a test's home a Claude login in folder, as a real machine has after
// /login, so the default provider is ready (providers.go, claudeLoggedIn).
func claudeLogin(t *testing.T, home, folder string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, folder), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, folder, ".credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
}
