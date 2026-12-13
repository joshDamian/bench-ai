package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fxType is a small type with inputs (two required, two with defaults), a part, two promise
// templates and a runbook outline. It is the fixture every types test uses.
const fxType = `schema: bench/type@1
name: fx-liquidity-node
version: 1
kind: system
purpose: Agent-managed FX liquidity on one venue.
inputs:
  venue: { says: The venue it quotes on., required: true }
  pair: { says: The pair it quotes., required: true }
  rates-within: { says: How old the rates may be., default: 10m }
  port: { says: The portal's port., default: 8770 }
parts:
  portal:
    kind: observed
    run: python serve.py --venue ${venue}
    listen: 127.0.0.1:${port}
    match: { process: "serve.py --venue ${venue}" }
promises:
  rates-fresh:
    says: ${pair} rates on ${venue} are fresh
    check:
      fresh:
        file: state/${venue}.json
        within: ${rates-within}
  portal-answers:
    says: The portal answers
    severity: high
    check: { http: { part: portal, path: /healthz } }
runbook_outline: [What it does, How to restart it]
`

// fxTypeV2 is the next version of the same type, with a different promise, so a test can prove a
// Unit pinned to version 1 does not see it.
const fxTypeV2 = `schema: bench/type@1
name: fx-liquidity-node
version: 2
kind: system
purpose: Agent-managed FX liquidity, second version.
inputs:
  venue: { says: The venue., required: true }
promises:
  quotes-live:
    says: Quotes on ${venue} are live
    check:
      fresh:
        file: quotes/${venue}.json
        within: 5m
`

const idFxNode = "01JQZ8V0M3X9K7C4T2R6B8N3FX"

func fxUnit(id, extra string) string {
	return "schema: bench/unit@1\nid: " + id + "\nkind: system\nstage: live\nname: HyperFX node\ntype: fx-liquidity-node@1\n" + extra
}

func promiseNamed(t *testing.T, u *Obj, name string) *Obj {
	t.Helper()
	for _, p := range objs(u.Get("promises")) {
		if p.Str("name") == name {
			return p
		}
	}
	t.Fatalf("no promise %s in %s", name, ToJSON(u.Get("promises")))
	return nil
}

func partNamed(t *testing.T, u *Obj, name string) *Obj {
	t.Helper()
	for _, p := range objs(u.Get("parts")) {
		if p.Str("name") == name {
			return p
		}
	}
	t.Fatalf("no part %s in %s", name, ToJSON(u.Get("parts")))
	return nil
}

func errorProblems(list []string) []string {
	var out []string
	for _, s := range list {
		if strings.HasPrefix(s, "error ") {
			out = append(out, s)
		}
	}
	return out
}

// --- inheriting -------------------------------------------------------------------------------

// A Unit with a type has the type's promises and parts, with ${input} filled from its inputs and
// the type's defaults, each marked as the type's; the manifest file is left as written.
func TestTypeInheritanceFillsInputsAndDefaults(t *testing.T) {
	svc := labService(t)
	text := fxUnit(idFxNode, "inputs:\n  venue: hyperfx\n  pair: cNGN/USD\n")
	labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/hyperfx-node.yaml":      text,
	})
	u := unitBySlug(t, svc, "hyperfx-node")
	if errs := errorProblems(unitProblems(t, svc, "hyperfx-node")); len(errs) > 0 {
		t.Fatalf("a filled-in typed unit has errors: %v", errs)
	}
	rf := promiseNamed(t, u, "rates-fresh")
	if rf.Str("says") != "cNGN/USD rates on hyperfx are fresh" || rf.Str("from_type") != "fx-liquidity-node@1" {
		t.Fatalf("rates-fresh = %s", ToJSON(rf))
	}
	fresh := rf.ObjAt("check").ObjAt("fresh")
	if fresh.Str("file") != "state/hyperfx.json" || fresh.Str("within") != "10m" {
		t.Fatalf("the default and the input were not filled in: %s", ToJSON(fresh))
	}
	pa := promiseNamed(t, u, "portal-answers")
	if pa.Str("severity") != "high" || pa.Str("from_type") != "fx-liquidity-node@1" {
		t.Fatalf("portal-answers = %s", ToJSON(pa))
	}
	portal := partNamed(t, u, "portal")
	// A number default inside longer text is written as the number.
	if portal.Str("listen") != "127.0.0.1:8770" || portal.Str("run") != "python serve.py --venue hyperfx" ||
		portal.Str("from_type") != "fx-liquidity-node@1" {
		t.Fatalf("portal = %s", ToJSON(portal))
	}
	if u.Str("manifest") != strings.TrimSpace(text) {
		t.Fatalf("the manifest text changed:\n%s", u.Str("manifest"))
	}
	if u.ObjAt("declared").Str("type") != "fx-liquidity-node@1" {
		t.Fatalf("declared lost the type: %s", ToJSON(u.Get("declared")))
	}
}

// A promise or part the Unit declares with the type's key replaces the type's, and is the
// Unit's own; the rest still come from the type. A promise of the Unit's own may rest on a part
// that only the type declares.
func TestTypeSameKeyReplacesInherited(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/hyperfx-node.yaml": fxUnit(idFxNode, `inputs: { venue: hyperfx, pair: cNGN/USD }
promises:
  rates-fresh:
    says: Rates are under five minutes old
    check: { fresh: { file: state/rates.json, within: 5m } }
  portal-up:
    says: The portal runs
    check: { up: { part: portal } }
`),
	})
	u := unitBySlug(t, svc, "hyperfx-node")
	rf := promiseNamed(t, u, "rates-fresh")
	if rf.Str("says") != "Rates are under five minutes old" || rf.Has("from_type") {
		t.Fatalf("the unit's own promise did not replace the type's: %s", ToJSON(rf))
	}
	if promiseNamed(t, u, "portal-answers").Str("from_type") != "fx-liquidity-node@1" {
		t.Fatal("the promise the unit did not replace is not inherited")
	}
	if n := len(objs(u.Get("promises"))); n != 3 {
		t.Fatalf("promises = %d, want the unit's two and one from the type", n)
	}
	if errs := errorProblems(unitProblems(t, svc, "hyperfx-node")); len(errs) > 0 {
		t.Fatalf("an own promise on an inherited part is an error: %v", errs)
	}
}

// A missing required input is a problem on the Unit, which still indexes and still shows its
// inherited promises; nothing crashes.
func TestTypeMissingRequiredInputIsAProblem(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/hyperfx-node.yaml":      fxUnit(idFxNode, "inputs: { pair: cNGN/USD }\n"),
	})
	probs := unitProblems(t, svc, "hyperfx-node")
	if !hasProblem(probs, "error inputs.venue: required by fx-liquidity-node@1") {
		t.Fatalf("problems: %v", probs)
	}
	if !hasProblem(probs, "error promises.rates-fresh: comes from fx-liquidity-node@1 and needs venue, which has no value") {
		t.Fatalf("problems: %v", probs)
	}
	u := unitBySlug(t, svc, "hyperfx-node")
	if u.Get("valid") != false {
		t.Fatalf("valid = %v", u.Get("valid"))
	}
	if promiseNamed(t, u, "rates-fresh").Str("from_type") == "" {
		t.Fatal("the unfilled promise is hidden; it must show, with its problem")
	}
	svc.Lab.CheckDue() // must not crash on a template that is not filled in
}

// Checks run on inherited promises, as on a Unit's own.
func TestTypeChecksRunOnInheritedPromises(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/hyperfx-node.yaml":      fxUnit(idFxNode, "inputs: { venue: hyperfx, pair: cNGN/USD }\n"),
		"state/hyperfx.json":                  "{}\n",
	})
	_ = dir
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "hyperfx-node")
	res := promiseNamed(t, u, "rates-fresh").ObjAt("state").ObjAt("result")
	if res.Str("status") != "ok" {
		t.Fatalf("the inherited fresh check did not run: %s", ToJSON(res))
	}
	if st := promiseNamed(t, u, "portal-answers").ObjAt("state"); st.Str("checked_at") == "" {
		t.Fatalf("the inherited http check did not run: %s", ToJSON(st))
	}
}

// A type version the Unit does not name never changes it.
func TestTypeVersionIsPinned(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/hyperfx-node.yaml":      fxUnit(idFxNode, "inputs: { venue: hyperfx, pair: cNGN/USD }\n"),
	})
	before := ToJSON(unitBySlug(t, svc, "hyperfx-node").Get("declared"))
	writeAndCommit(t, dir, map[string]string{".bench/types/fx-liquidity-node-2.yaml": fxTypeV2}, "type v2")
	svc.Lab.IndexAll()
	u := unitBySlug(t, svc, "hyperfx-node")
	if after := ToJSON(u.Get("declared")); string(after) != string(before) {
		t.Fatalf("a new version changed a unit pinned to version 1:\n%s\n%s", before, after)
	}
	for _, p := range objs(u.Get("promises")) {
		if p.Str("name") == "quotes-live" {
			t.Fatal("the unit took a promise from version 2")
		}
	}
	// A Unit that names version 2 gets version 2's promise.
	writeAndCommit(t, dir, map[string]string{".bench/units/other-node.yaml": "schema: bench/unit@1\nid: 01JQZ8V0M3X9K7C4T2R6B8N3FY\nkind: system\nstage: draft\nname: Other\ntype: fx-liquidity-node@2\ninputs: { venue: simplex }\n"}, "v2 unit")
	svc.Lab.IndexAll()
	if promiseNamed(t, unitBySlug(t, svc, "other-node"), "quotes-live").Str("says") != "Quotes on simplex are live" {
		t.Fatal("the version 2 unit did not inherit version 2")
	}
}

// Old types stay valid: a promise template with no check is a warning on the type, and is not
// given to Units.
func TestTypeTemplateWithoutCheckStaysValid(t *testing.T) {
	ty, problems := ParseUnitType([]byte("schema: bench/type@1\nname: fx\nversion: 1\nkind: system\npromises:\n  answers: { says: It answers., severity: high }\n"))
	if problemErrors(problems) != 0 || ty == nil {
		t.Fatalf("an old type is now invalid: %v", problems)
	}
	if !strings.Contains(string(ToJSON(problemObjs(problems))), "no check is not given") {
		t.Fatalf("no warning: %v", problems)
	}
}

// --- creating ---------------------------------------------------------------------------------

func createBody(extra string) string {
	return `{"project":"desk","slug":"simplex-node","name":"Simplex node","area":"Money",` + extra + `}`
}

// The person creates from a type over HTTP: both files are written with the right content and
// committed in one commit, the Unit is in the registry at once with its inherited promises, and
// unit.created is recorded.
func TestCreateUnitFromTypeWritesAndCommits(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{".bench/types/fx-liquidity-node.yaml": fxType})
	ts := labServer(t, svc)
	code, res := postJSON(t, ts, "/api/v1/units", createBody(`"type":"fx-liquidity-node@1","inputs":{"venue":"simplex","pair":"cNGN/USD"}`))
	if code != 200 || res.Str("decision") != "allow" {
		t.Fatalf("create: %d %s", code, ToJSON(res))
	}
	id := res.Str("id")
	if !ulidRe.MatchString(id) {
		t.Fatalf("id %q is not a ULID", id)
	}
	manifestText, err := os.ReadFile(filepath.Join(dir, ".bench/units/simplex-node.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := "schema: bench/unit@1\nid: " + id + "\nkind: system\nstage: draft\nname: Simplex node\ntype: fx-liquidity-node@1\n" +
		"area: Money\ninputs:\n  venue: simplex\n  pair: cNGN/USD\nrunbook: .bench/runbooks/simplex-node.md\n"
	if string(manifestText) != want {
		t.Fatalf("manifest:\n%s\nwant:\n%s", manifestText, want)
	}
	runbook, err := os.ReadFile(filepath.Join(dir, ".bench/runbooks/simplex-node.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(runbook) != "# Simplex node\n\n## What it does\n\n## How to restart it\n\n## Log\n" {
		t.Fatalf("runbook:\n%s", runbook)
	}
	// One commit holds both files, and the checkout is clean.
	files, _ := Git(dir, []string{"show", "--name-only", "--format=%s", "HEAD"})
	if !strings.Contains(files, "Create simplex-node from fx-liquidity-node@1") ||
		!strings.Contains(files, ".bench/units/simplex-node.yaml") || !strings.Contains(files, ".bench/runbooks/simplex-node.md") {
		t.Fatalf("commit:\n%s", files)
	}
	if st, _ := Git(dir, []string{"status", "--porcelain"}); strings.TrimSpace(st) != "" {
		t.Fatalf("the checkout is not clean:\n%s", st)
	}
	// In the registry at once, valid, with the type's promises.
	code, list := getJSON(t, ts, "/api/v1/units")
	found := false
	for _, u := range objs(list.Get("units")) {
		if u.Str("slug") == "simplex-node" {
			found = u.Str("stage") == "draft" && u.Get("valid") == true
		}
	}
	if code != 200 || !found {
		t.Fatalf("the new unit is not in GET /units at once: %s", ToJSON(list))
	}
	u := unitBySlug(t, svc, "simplex-node")
	if promiseNamed(t, u, "rates-fresh").Str("says") != "cNGN/USD rates on simplex are fresh" {
		t.Fatal("the created unit did not inherit")
	}
	if evs := unitEvents(t, svc, id, "unit.created"); len(evs) != 1 || evs[0].Str("actor_kind") != "person" {
		t.Fatalf("unit.created events: %s", ToJSON(evs))
	}
	// The runbook the Unit names is the one written.
	rb, err := svc.Lab.UnitRunbook("simplex-node", "")
	if err != nil || rb.Get("found") != true {
		t.Fatalf("runbook: %v %s", err, ToJSON(rb))
	}
}

// Without a type, a create makes a plain draft: name, kind and purpose, and no runbook.
func TestCreateUnitWithoutType(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{"README.md": "x\n"})
	res, err := svc.Lab.CreateUnit(UnitCreate{Project: "desk", Slug: "notes", Name: "Notes", Kind: "resource",
		Purpose: "Where notes live."}, personActor())
	if err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(dir, ".bench/units/notes.yaml"))
	want := "schema: bench/unit@1\nid: " + res.Str("id") + "\nkind: resource\nstage: draft\nname: Notes\npurpose: Where notes live.\n"
	if string(text) != want {
		t.Fatalf("manifest:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, ".bench/runbooks")); !os.IsNotExist(err) {
		t.Fatal("a plain draft wrote a runbook")
	}
	if u := unitBySlug(t, svc, "notes"); u.Str("stage") != "draft" {
		t.Fatalf("unit: %s", ToJSON(u))
	}
}

// Refusals are plain sentences, and leave the checkout as it was.
func TestCreateUnitRefusals(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/types/fx-liquidity-node.yaml": fxType,
		".bench/units/vault.yaml":             manifest(idVault, "vault", "system", "live", "Vault"),
	})
	head, _ := Git(dir, []string{"rev-parse", "HEAD"})
	ts := labServer(t, svc)
	cases := []struct {
		name, body string
		code       int
		says       string
	}{
		{"slug taken", `{"project":"desk","slug":"vault","name":"Vault 2","kind":"system"}`, 409,
			"The slug vault is taken: .bench/units/vault.yaml in desk already uses it. Choose another."},
		{"unknown type", createBody(`"type":"nope@1"`), 400, "Bench cannot make a unit of type nope@1: no type is named nope@1."},
		{"missing input", createBody(`"type":"fx-liquidity-node@1","inputs":{"pair":"cNGN/USD"}`), 400,
			"fx-liquidity-node@1 needs venue; give it in inputs."},
		{"unknown project", `{"project":"nowhere","slug":"x","name":"X","kind":"system"}`, 404, "No project is named nowhere."},
		{"bad slug", `{"project":"desk","slug":"Big Node","name":"X","kind":"system"}`, 400, "is not lower-case words"},
		{"kind against type", createBody(`"kind":"app","type":"fx-liquidity-node@1","inputs":{"venue":"a","pair":"b"}`), 400,
			"fx-liquidity-node@1 makes a system, not an app."},
		{"no kind", `{"project":"desk","slug":"x","name":"X"}`, 400, "Say what kind of unit it is"},
	}
	for _, c := range cases {
		code, res := postJSON(t, ts, "/api/v1/units", c.body)
		if code != c.code || !strings.Contains(res.Str("error"), c.says) {
			t.Fatalf("%s: %d %s", c.name, code, ToJSON(res))
		}
	}
	if after, _ := Git(dir, []string{"rev-parse", "HEAD"}); after != head {
		t.Fatal("a refused create committed")
	}
	if st, _ := Git(dir, []string{"status", "--porcelain"}); strings.TrimSpace(st) != "" {
		t.Fatalf("a refused create left files:\n%s", st)
	}
}

// An agent's create asks through the gate and writes nothing; the person's answer creates the
// Unit with the id the approval named. The person's own create is allowed at once (above).
func TestCreateUnitByAgentAsks(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{".bench/types/fx-liquidity-node.yaml": fxType})
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, "sess-1")
	out := toolText(tools["unit_create"](context.Background(), O("project", "desk", "slug", "simplex-node",
		"name", "Simplex node", "type", "fx-liquidity-node@1", "inputs", O("venue", "simplex", "pair", "cNGN/USD"))))
	if !strings.Contains(out, "Nothing is created yet") || !strings.Contains(out, "needs the person's answer") {
		t.Fatalf("unit_create said: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".bench/units/simplex-node.yaml")); !os.IsNotExist(err) {
		t.Fatal("an agent's create wrote the manifest before the person answered")
	}
	pending := objs(svc.Lab.Approvals("pending").Get("approvals"))
	if len(pending) != 1 || pending[0].Str("action") != "unit_create" || pending[0].Str("actor_kind") != "agent" {
		t.Fatalf("approvals: %s", ToJSON(pending))
	}
	id := pending[0].Str("unit_id")
	ans, err := svc.Lab.AnswerApproval(int64(pending[0].Num("id")), "allow", "person", false)
	if err != nil || !strings.HasPrefix(ans.Str("result"), "created: ") {
		t.Fatalf("answer: %v %s", err, ToJSON(ans))
	}
	u := unitBySlug(t, svc, "simplex-node")
	if u.Str("id") != id {
		t.Fatalf("the created unit's id %s is not the approval's %s", u.Str("id"), id)
	}
	if ReadOnlyTools["unit_create"] {
		t.Fatal("unit_create writes; it must not be in the read-only set")
	}
}

func TestNewUnitULID(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id := newUnitULID()
		if !ulidRe.MatchString(id) || seen[id] {
			t.Fatalf("bad or repeated ULID %q", id)
		}
		seen[id] = true
	}
}

// The supervisor runs a part the Unit takes from its type, with the inputs filled in.
func TestTypeSupervisorRunsInheritedPart(t *testing.T) {
	svc := labService(t)
	fr := newFakeRunner()
	svc.Lab.SetRunner(fr)
	labProject(t, svc, "lab", map[string]string{
		".bench/types/farm-node.yaml": `schema: bench/type@1
name: farm-node
version: 1
kind: system
inputs:
  crop: { says: What it farms., required: true }
parts:
  worker:
    kind: service
    run: node farm.mjs --crop ${crop}
    restart: always
`,
		".bench/units/farm.yaml": liveUnit(idFarm, "farm", "Farm", "type: farm-node@1\ninputs: { crop: wheat }\n"),
	})
	svc.Lab.Supervise()
	spec := fr.applied["bench-farm-worker"]
	if spec == nil || spec.Run != "node farm.mjs --crop wheat" {
		t.Fatalf("the supervisor did not run the inherited part: %+v", spec)
	}
}
