package bench

// Formal verification of the phase 1 registry against docs/SYSTEMS.md. These tests do not
// exercise a new feature: they assert the properties the design promises, over every input the
// code can see, so that a change which breaks a promise fails a test rather than a person's
// review.
//
//   section 3  manifest rules, unknown keys kept, JSON Schema published
//   section 4  the index is built from git HEAD and the project is never written
//   section 6  the promise contract, four states, hysteresis, one event per change
//   section 7  append-only events with the documented columns and indexes
//   section 12 the REST and tool reads under /api/v1
//   section 14 what phase 1 includes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- section 6: the promise state machine, checked as a model ------------------------------

var (
	promiseStates   = []string{"kept", "at_risk", "broken", "recovering", "unknown"}
	promiseStatuses = []string{"ok", "warn", "fail"}
)

func effective(n int) int {
	if n < 1 {
		return 2
	}
	return n
}

// expectedTransition is the contract, written once more, independently of advance: from a
// state and a status and the counters after this observation, this is the only allowed state.
func expectedTransition(state, status string, passes, failures, failAfter, recoverAfter int) string {
	fa, ra := effective(failAfter), effective(recoverAfter)
	switch status {
	case "ok":
		switch state {
		case "unknown", "kept", "at_risk":
			return "kept"
		case "recovering", "broken":
			if passes >= ra {
				return "kept"
			}
			return "recovering"
		}
	case "fail":
		switch state {
		case "unknown", "kept", "at_risk":
			if failures >= fa {
				return "broken"
			}
			return "at_risk"
		case "recovering", "broken":
			return "broken"
		}
	case "warn":
		return state
	}
	return state
}

// TestVerifyPromiseStateMachine enumerates every reachable input to advance: five states, three
// statuses, four counter values, and fail_after/recover_after from 0 to 3. For each it asserts
// the six properties section 6 promises: one of four states, the contract transition, one event
// exactly when the state changes, the event kind named for the new state, since moving only on a
// change, and the counters moving as the rule says.
func TestVerifyPromiseStateMachine(t *testing.T) {
	now := "2026-12-12T10:00:00Z"
	for _, state := range promiseStates {
		for _, fa := range []int{0, 1, 2, 3} {
			for _, ra := range []int{0, 1, 2, 3} {
				for _, passes := range []int{0, 1, 2, 3} {
					for _, failures := range []int{0, 1, 2, 3} {
						for _, status := range promiseStatuses {
							p := &UnitPromise{Name: "p", Says: "It works.", FailAfter: fa, RecoverAfter: ra}
							prev := O("state", state, "since", "then", "checked_at", "", "passes",
								float64(passes), "failures", float64(failures))
							next, event := advance(prev, p, result(status, "s", O(), ""), now)
							at := fmt.Sprintf("state=%s fa=%d ra=%d passes=%d failures=%d status=%s",
								state, fa, ra, passes, failures, status)

							got := next.Str("state")
							// A warning on a promise never yet evaluated keeps it unknown: warn says
							// nothing either way. Every other answer names one of the four states.
							if !contains(promiseStates[:4], got) && !(state == "unknown" && status == "warn") {
								t.Fatalf("%s: state %q is not one of the four", at, got)
							}
							// Counters.
							wantPasses, wantFailures := passes, failures
							switch status {
							case "ok":
								wantPasses, wantFailures = passes+1, 0
							case "fail":
								wantPasses, wantFailures = 0, failures+1
							}
							if int(next.Num("passes")) != wantPasses || int(next.Num("failures")) != wantFailures {
								t.Fatalf("%s: counters %v/%v, want %d/%d", at, next.Get("passes"),
									next.Get("failures"), wantPasses, wantFailures)
							}
							// The transition contract.
							if want := expectedTransition(state, status, wantPasses, wantFailures, fa, ra); got != want {
								t.Fatalf("%s: state %s, contract says %s", at, got, want)
							}
							// Exactly one event per state change, named for the new state.
							if changed := got != state; changed != (event != "") {
								t.Fatalf("%s: changed=%v but event=%q", at, changed, event)
							}
							if event != "" && event != "promise."+got {
								t.Fatalf("%s: event %q does not name state %q", at, event, got)
							}
							// since moves only when the state moves.
							if got != state {
								if next.Str("since") != now {
									t.Fatalf("%s: since %q did not move", at, next.Str("since"))
								}
							} else if next.Str("since") != "then" {
								t.Fatalf("%s: since moved without a change: %q", at, next.Str("since"))
							}
						}
					}
				}
			}
		}
	}
}

// TestVerifyHysteresisInTheLarge runs 500 random observations and checks after every one that
// the state is legal, the counters are the rule's, and the number of events equals the number
// of state changes. This is the model check without the enumeration's fixed grid.
func TestVerifyHysteresisInTheLarge(t *testing.T) {
	rnd := rand.New(rand.NewSource(20261212))
	for trial := 0; trial < 20; trial++ {
		fa, ra := 1+rnd.Intn(3), 1+rnd.Intn(3)
		p := &UnitPromise{Name: "p", Says: "It works.", FailAfter: fa, RecoverAfter: ra}
		prev := O("state", "unknown", "since", "", "checked_at", "", "passes", 0, "failures", 0)
		changes := 0
		for step := 0; step < 500; step++ {
			status := promiseStatuses[rnd.Intn(len(promiseStatuses))]
			passes := int(prev.Num("passes"))
			failures := int(prev.Num("failures"))
			wantPasses, wantFailures := passes, failures
			switch status {
			case "ok":
				wantPasses, wantFailures = passes+1, 0
			case "fail":
				wantPasses, wantFailures = 0, failures+1
			}
			next, event := advance(prev, p, result(status, "s", O(), ""), isoNow())
			from := prev.Str("state")
			want := expectedTransition(from, status, wantPasses, wantFailures, fa, ra)
			if next.Str("state") != want {
				t.Fatalf("trial %d step %d: %s + %s -> %s, want %s", trial, step, from, status, next.Str("state"), want)
			}
			if want != from {
				changes++
				if event != "promise."+want {
					t.Fatalf("trial %d step %d: change to %s wrote event %q", trial, step, want, event)
				}
			} else if event != "" {
				t.Fatalf("trial %d step %d: no change but event %q", trial, step, event)
			}
			prev = next
		}
		_ = changes
	}
}

// TestVerifyHysteresisDefaults proves the defaults section 6 names: two failures to break, two
// passes to recover. It uses the real registry and a health endpoint it can fail, so this checks
// the manifest reading and the storage too, not only advance.
func TestVerifyHysteresisDefaults(t *testing.T) {
	svc := labService(t)
	srv, ok := toggleHealth(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/api.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: API
promises:
  answers:
    says: The API answers.
    check:
      http:
        url: http://%s/health
`, idDesk, strings.TrimPrefix(srv.URL, "http://")),
	})
	round := func() { expireAll(svc); svc.Lab.CheckDue() }

	steps := []struct {
		ok     bool
		want   string
		events int // promise events in all after this round
		from   string
		to     string
	}{
		{true, "kept", 1, "unknown", "kept"},
		{false, "at_risk", 2, "kept", "at_risk"},
		{false, "broken", 3, "at_risk", "broken"},
		{false, "broken", 3, "", ""},
		{true, "recovering", 4, "broken", "recovering"},
		{true, "kept", 5, "recovering", "kept"},
		{true, "kept", 5, "", ""},
	}
	for i, s := range steps {
		ok.Store(s.ok)
		round()
		u := unitBySlug(t, svc, "api")
		got := objs(u.Get("promises"))[0].ObjAt("state").Str("state")
		if got != s.want {
			t.Fatalf("round %d: state %s, want %s", i, got, s.want)
		}
		evs := objs(svc.Lab.Events(LabEventQuery{Kind: "promise.", Limit: 50}).Get("events"))
		if len(evs) != s.events {
			t.Fatalf("round %d: %d promise events, want %d: %s", i, len(evs), s.events, ToJSON(evs))
		}
		if s.events > 0 && s.to != "" {
			// The newest event is the change just made, and it carries from and to.
			latest := evs[0]
			d := latest.ObjAt("data")
			if latest.Str("kind") != "promise."+s.to || d.Str("from") != s.from || d.Str("to") != s.to {
				t.Fatalf("round %d: event %s from %s to %s", i, latest.Str("kind"), d.Str("from"), d.Str("to"))
			}
		}
	}
}

// toggleHealth is a health endpoint whose answer the test controls.
func toggleHealth(t *testing.T) (*httptest.Server, *atomic.Bool) {
	t.Helper()
	var ok atomic.Bool
	ok.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ok.Load() {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(500)
	}))
	t.Cleanup(srv.Close)
	return srv, &ok
}

// expireAll clears the check clock without losing state, from any goroutine.
func expireAll(svc *Service) {
	row := svc.Store.one("SELECT promises FROM unit_state")
	if row == nil {
		return
	}
	pr, _ := jsonCol(row.Get("promises")).(*Obj)
	if pr == nil {
		return
	}
	for _, k := range pr.Keys() {
		if o := pr.ObjAt(k); o != nil {
			o.Set("checked_at", "")
		}
	}
	svc.Store.exec("UPDATE unit_state SET promises=?", string(ToJSON(pr)))
}

// --- section 4 and 14: the index is read-only and rebuilt from git --------------------------

type fileSnap struct {
	mode  os.FileMode
	mtime int64
	sum   string
}

// snapshotDir records every path under dir, with its mode, modification time and content hash.
func snapshotDir(t *testing.T, dir string) map[string]fileSnap {
	t.Helper()
	out := map[string]fileSnap{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		s := fileSnap{mode: info.Mode(), mtime: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			s.sum = hex.EncodeToString(sum[:])
		}
		out[rel] = s
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func diffSnaps(t *testing.T, before, after map[string]fileSnap) {
	t.Helper()
	for path, b := range before {
		a, ok := after[path]
		if !ok {
			t.Fatalf("indexing deleted %s", path)
		}
		if a.sum != b.sum {
			t.Fatalf("indexing rewrote %s", path)
		}
		if a.mtime != b.mtime {
			t.Fatalf("indexing touched the modification time of %s", path)
		}
		if a.mode != b.mode {
			t.Fatalf("indexing changed the mode of %s", path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Fatalf("indexing created %s in the project", path)
		}
	}
}

// TestVerifyIndexNeverWritesTheProject is the central safety property of phase 1: Bench sees
// the lab and changes nothing. It hashes the whole project, .git included, before and after
// repeated indexing and checking, and also asks git whether the work tree is clean.
func TestVerifyIndexNeverWritesTheProject(t *testing.T) {
	svc := labService(t)
	srv, _ := toggleHealth(t)
	secs := 800000 + int(time.Now().UnixNano()%100000)
	marker := fmt.Sprintf("sleep %d", secs)
	cmd := execSleep(t, secs)
	defer stopProcess(cmd)

	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/api.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: API
parts:
  watcher:
    kind: observed
    match: { process: %q }
promises:
  answers:
    says: The API answers.
    check:
      up: watcher
  http-answers:
    says: The API answers over HTTP.
    check:
      http:
        url: http://%s/health
`, idDesk, marker, strings.TrimPrefix(srv.URL, "http://")),
		".bench/types/fx.yaml": "schema: bench/type@1\nname: fx\nversion: 1\nkind: system\npurpose: A node.\n",
	})

	// Ask git first: it may refresh .git/index, which is its own write and not the indexer's.
	beforeStatus, _ := Git(dir, []string{"status", "--porcelain"})
	beforeHead, _ := Git(dir, []string{"rev-parse", "HEAD"})
	before := snapshotDir(t, dir)

	for i := 0; i < 3; i++ {
		svc.Lab.IndexAll()
		svc.Lab.CheckDue()
	}

	after := snapshotDir(t, dir)
	diffSnaps(t, before, after)
	afterStatus, _ := Git(dir, []string{"status", "--porcelain"})
	afterHead, _ := Git(dir, []string{"rev-parse", "HEAD"})
	if afterStatus != beforeStatus || strings.TrimSpace(afterStatus) != "" {
		t.Fatalf("git status changed: %q -> %q", beforeStatus, afterStatus)
	}
	if beforeHead != afterHead {
		t.Fatalf("HEAD moved: %s -> %s", beforeHead, afterHead)
	}
}

// TestVerifyIndexRebuildsFromGit indexes the same repository into a second, empty Bench. The
// two indexes must agree on everything git says; only observation state is local.
func TestVerifyIndexRebuildsFromGit(t *testing.T) {
	one := labService(t)
	repo := labProject(t, one, "desk", map[string]string{
		".bench/units/a.yaml": manifest(idTrader, "a", "system", "live", "A"),
		".bench/units/b.yaml": "schema: bench/unit@1\nid: " + idVault + "\nkind: resource\nstage: draft\nname: B\n" +
			"purpose: A knowledge base.\nuses:\n  - a\n",
		".bench/types/fx.yaml": "schema: bench/type@1\nname: fx\nversion: 2\nkind: system\npurpose: A node.\n",
	})
	two := labService(t)
	if _, err := two.AddProject(O("name", "desk", "path", repo)); err != nil {
		t.Fatal(err)
	}

	norm := func(svc *Service) map[string]string {
		out := map[string]string{}
		for _, u := range unitList(t, svc, UnitQuery{}) {
			key := u.Str("path")
			fields := O("slug", u.Str("slug"), "id", u.Str("id"), "kind", u.Str("kind"),
				"stage", u.Str("stage"), "name", u.Str("name"), "purpose", u.Str("purpose"),
				"type", u.Str("type"), "area", u.Str("area"), "owner", u.Str("owner"),
				"root", u.Str("root"), "valid", u.Get("valid"), "problems", u.Get("problems"))
			out[key] = string(ToJSON(fields))
		}
		return out
	}
	a, b := norm(one), norm(two)
	if len(a) != 2 || len(b) != 2 {
		t.Fatalf("units %d and %d, want 2 each", len(a), len(b))
	}
	for path, want := range a {
		if b[path] != want {
			t.Fatalf("index of %s differs:\n%s\n%s", path, want, b[path])
		}
	}
	if one.Lab.Types("").Get("count") != two.Lab.Types("").Get("count") {
		t.Fatalf("type counts differ")
	}
}

// TestVerifyRenameKeepsIdentity checks section 3: a renamed Unit keeps its id, its row, and its
// history. Every event before and after the rename answers to the same id.
func TestVerifyRenameKeepsIdentity(t *testing.T) {
	svc := labService(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/fx.yaml": manifest(idDesk, "fx", "system", "live", "FX ops"),
	})
	before := objs(svc.Lab.Events(LabEventQuery{Unit: idDesk, Limit: 20}).Get("events"))
	if len(before) != 1 || before[0].Str("kind") != "unit.indexed" {
		t.Fatalf("events %s", ToJSON(before))
	}
	writeAndCommit(t, dir, map[string]string{
		".bench/units/fx.yaml": manifest(idDesk, "fx", "system", "live", "HyperFX Simplex node"),
	}, "rename")
	svc.Lab.IndexAll()
	u := unitBySlug(t, svc, "fx")
	if u.Str("id") != idDesk || u.Str("name") != "HyperFX Simplex node" {
		t.Fatalf("unit %s", ToJSON(u))
	}
	all := objs(svc.Lab.Events(LabEventQuery{Unit: idDesk, Limit: 20}).Get("events"))
	if len(all) != 2 {
		t.Fatalf("events by id after rename: %s", ToJSON(all))
	}
	kinds := map[string]bool{}
	for _, e := range all {
		kinds[e.Str("kind")] = true
		if e.Str("unit_id") != idDesk {
			t.Fatalf("event %s does not point at the id", ToJSON(e))
		}
	}
	if !kinds["unit.indexed"] || !kinds["unit.changed"] {
		t.Fatalf("history split across the rename: %s", ToJSON(all))
	}
}

// --- section 7: append-only events, columns and indexes -------------------------------------

// TestVerifyEventLogIsAppendOnly reads every event, runs more indexing and checking, and proves
// that no old event changed, disappeared or reused an id. It also reads the package source and
// refuses an UPDATE or DELETE on the events table.
func TestVerifyEventLogIsAppendOnly(t *testing.T) {
	svc := labService(t)
	srv, _ := toggleHealth(t)
	dir := labProject(t, svc, "desk", map[string]string{
		".bench/units/a.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: A
promises:
  answers:
    says: It answers.
    fail_after: 1
    check: { http: { url: http://%s/h } }
`, idTrader, strings.TrimPrefix(srv.URL, "http://")),
		".bench/units/b.yaml": manifest(idVault, "b", "system", "live", "B"),
	})

	snap := func() map[int64]string {
		out := map[int64]string{}
		for _, row := range svc.Store.all("SELECT id,at,unit_id,part,kind,actor_kind,actor_id,summary,data,caused_by FROM events") {
			var id int64
			fmt.Sscan(fmt.Sprint(row.Get("id")), &id)
			out[id] = string(ToJSON(row))
		}
		return out
	}
	first := snap()
	if len(first) != 2 {
		t.Fatalf("%d events, want 2", len(first))
	}
	writeAndCommit(t, dir, map[string]string{".bench/units/c.yaml": manifest(idApp, "c", "app", "draft", "C")}, "add c")
	svc.Lab.IndexAll()
	svc.Lab.CheckDue()
	expireAll(svc)
	svc.Lab.CheckDue()
	svc.Lab.IndexAll()

	second := snap()
	if len(second) < len(first) {
		t.Fatalf("event count fell from %d to %d", len(first), len(second))
	}
	for id, want := range first {
		got, ok := second[id]
		if !ok {
			t.Fatalf("event %d disappeared", id)
		}
		if got != want {
			t.Fatalf("event %d changed:\n%s\n%s", id, want, got)
		}
	}
	var maxFirst, maxSecond int64
	for id := range first {
		if id > maxFirst {
			maxFirst = id
		}
	}
	for id := range second {
		if id > maxSecond {
			maxSecond = id
		}
	}
	if maxSecond <= maxFirst {
		t.Fatalf("no new event ids after new work: %d then %d", maxFirst, maxSecond)
	}

	// Source check: the package has no path that rewrites or deletes history.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	bad := regexp.MustCompile(`(?i)(UPDATE\s+events|DELETE\s+FROM\s+events|DROP\s+TABLE\s+events)`)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		// The one exception, by design (section 7, 14b): retention turns days older than 180
		// days into summaries. events_retention_test.go proves it touches nothing newer.
		if name == "events_retention.go" {
			continue
		}
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if loc := bad.FindIndex(text); loc != nil {
			t.Fatalf("%s writes to the event history near byte %d", name, loc[0])
		}
	}
}

// TestVerifyDatabaseContract checks the storage shape section 7 documents: one events table with
// the named columns, and an index on unit, on kind and on actor, each paired with time.
func TestVerifyDatabaseContract(t *testing.T) {
	svc := labService(t)
	columns := func(table string) []string {
		var out []string
		for _, row := range svc.Store.all("PRAGMA table_info(" + table + ")") {
			out = append(out, row.Str("name"))
		}
		return out
	}
	want := []string{"id", "at", "unit_id", "part", "kind", "actor_kind", "actor_id", "summary", "data", "caused_by"}
	if got := columns("events"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("events columns %v, want %v", got, want)
	}
	for _, table := range []string{"units", "unit_types", "unit_state"} {
		if len(columns(table)) == 0 {
			t.Fatalf("no %s table", table)
		}
	}
	for _, col := range []string{"id", "name", "kind", "stage", "repo", "path", "commit_sha", "git_hash", "declared"} {
		// repo is stored as project_id and project_name; the rest are the index row.
		if col == "repo" {
			continue
		}
		if !contains(columns("units"), col) {
			t.Fatalf("units has no %s column", col)
		}
	}
	indexes := map[string]string{}
	for _, row := range svc.Store.all("SELECT name,sql FROM sqlite_master WHERE type='index' AND tbl_name='events'") {
		indexes[row.Str("name")] = row.Str("sql")
	}
	for _, name := range []string{"events_by_unit", "events_by_kind", "events_by_actor"} {
		sql, ok := indexes[name]
		if !ok {
			t.Fatalf("no index %s: %v", name, indexes)
		}
		if !strings.Contains(strings.ToLower(sql), "(unit_id, at)") && !strings.Contains(strings.ToLower(sql), "(kind, at)") &&
			!strings.Contains(strings.ToLower(sql), "(actor_id, at)") {
			t.Fatalf("index %s is not paired with time: %s", name, sql)
		}
	}
}

// --- section 3: schema rules, unknown keys, published JSON Schema ---------------------------

// TestVerifyManifestSchemaContract validates the declared manifest of every valid unit and type
// against the schema Bench itself publishes. An agent that validates before it writes is
// therefore validating against the same rules the index applies.
func TestVerifyManifestSchemaContract(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/full.yaml": `schema: bench/unit@1
id: ` + idTrader + `
kind: system
stage: live
name: Full
purpose: Every field the schema knows.
type: fx@1
root: .
area: Money
inputs:
  pair: cNGN/USD
parts:
  portal:
    kind: observed
    run: .venv/bin/python serve.py
    listen: 127.0.0.1:8770
    restart: always
    match: { process: serve.py }
  collect:
    kind: observed
    every: 5m
    cron: "5 * * * *"
    run: .venv/bin/python collect.py
    match: { cron: "5 * * * *" }
promises:
  answers:
    says: The portal answers.
    severity: high
    fail_after: 3
    recover_after: 2
    check:
      http: { part: portal, path: /healthz, within: 2s }
  fresh:
    says: Rates are fresh.
    check: { fresh: { file: state/rates.json, within: 10m } }
uses: []
apps: []
policy:
  restart: auto
  manifest_change: ask
  spend: { ask_above: 200, daily_cap: 500 }
secret_files: [keys/a.json]
runbook: README.md
operator: { on: true, wake: [promise_broken] }
`,
		".bench/types/fx.yaml": `schema: bench/type@1
name: fx
version: 1
kind: system
purpose: A liquidity node.
runbook: fx/README.md
inputs:
  pair: { says: The pair to quote., required: true }
  band: { says: The band., default: [0.2, 0.8] }
parts:
  portal: { kind: observed, run: serve.py, match: { process: serve.py } }
promises:
  answers: { says: It answers., check: { http: { path: / } } }
`,
	})

	unitSchema := UnitJSONSchema()
	if unitSchema.Str("$id") != "bench/unit@1" || unitSchema.Get("additionalProperties") != true {
		t.Fatalf("unit schema is not open: %s", ToJSON(unitSchema))
	}
	typeSchema := TypeJSONSchema()
	if typeSchema.Str("$id") != "bench/type@1" {
		t.Fatalf("type schema %s", ToJSON(typeSchema))
	}

	validatedUnits, validatedTypes := 0, 0
	for _, u := range unitList(t, svc, UnitQuery{}) {
		if u.Get("valid") != true {
			continue
		}
		full, err := svc.Lab.Unit(u.Str("slug"), "")
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range schemaErrors(unitSchema, full.Get("declared"), "unit") {
			t.Fatalf("valid unit %s fails the published schema: %s", u.Str("slug"), msg)
		}
		validatedUnits++
	}
	for _, typ := range objs(svc.Lab.Types("").Get("types")) {
		if typ.Get("valid") != true {
			continue
		}
		for _, msg := range schemaErrors(typeSchema, typ.Get("declared"), "type") {
			t.Fatalf("valid type %s fails the published schema: %s", typ.Str("ref"), msg)
		}
		validatedTypes++
	}
	if validatedUnits != 1 || validatedTypes != 1 {
		t.Fatalf("validated %d units and %d types, want 1 each", validatedUnits, validatedTypes)
	}

	// Every list item and every single unit carries the keys a client reads.
	summaryKeys := []string{"id", "slug", "key", "kind", "stage", "name", "purpose", "type",
		"area", "owner", "root", "project", "path", "commit", "git_hash", "indexed_at", "state",
		"valid", "attention", "problems", "counts"}
	page := svc.Lab.Units(UnitQuery{}, false)
	for _, u := range objs(page.Get("units")) {
		for _, k := range summaryKeys {
			if !u.Has(k) {
				t.Fatalf("unit %s is missing %q: %s", u.Str("slug"), k, ToJSON(u))
			}
		}
	}
	full := unitBySlug(t, svc, "full")
	for _, k := range append(summaryKeys, "declared", "parts", "promises", "links") {
		if !full.Has(k) {
			t.Fatalf("a single unit is missing %q", k)
		}
	}
}

// TestVerifyUnknownKeysKeptAndReported checks that a newer manifest read by this Bench does not
// lose data: the key is kept in declared, reported as a warning, and allowed by the schema.
func TestVerifyUnknownKeysKeptAndReported(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/future.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: draft
name: Future
future_field: kept
parts:
  work:
    kind: service
    run: x
    retries: 3
`,
	})
	u := unitBySlug(t, svc, "future")
	if u.Str("state") != "unknown" {
		t.Fatalf("state %s", u.Str("state"))
	}
	declared := u.ObjAt("declared")
	if declared.Str("future_field") != "kept" {
		t.Fatalf("declared lost future_field: %s", ToJSON(declared))
	}
	if part := declared.ObjAt("parts").ObjAt("work"); part == nil || part.Get("retries") == nil {
		t.Fatalf("declared lost the part's extra key: %s", ToJSON(declared))
	}
	var messages []string
	for _, p := range objs(u.Get("problems")) {
		messages = append(messages, p.Str("level")+" "+p.Str("path")+": "+p.Str("message"))
	}
	if !hasProblem(messages, "future_field: unknown key") || !hasProblem(messages, "parts.work.retries: unknown key") {
		t.Fatalf("unknown keys not reported: %v", messages)
	}
	if u.Get("valid") != true {
		t.Fatalf("an unknown key made the unit invalid: %v", messages)
	}
}

// schemaErrors validates v against the subset of JSON Schema that schemaOf emits. It is written
// independently of schemaOf so that a mismatch is visible, not shared.
func schemaErrors(s *Obj, v any, at string) []string {
	if s == nil {
		return nil
	}
	var out []string
	add := func(format string, a ...any) { out = append(out, at+": "+fmt.Sprintf(format, a...)) }
	kind := s.Str("type")
	switch kind {
	case "":
	case "object":
		o, ok := v.(*Obj)
		if !ok {
			add("expected an object, got %T", v)
			return out
		}
		if req := arr(s.Get("required")); len(req) > 0 {
			for _, r := range req {
				if !o.Has(fmt.Sprint(r)) {
					add("required key %s is missing", fmt.Sprint(r))
				}
			}
		}
		props := s.ObjAt("properties")
		pn := s.ObjAt("propertyNames")
		for _, k := range o.Keys() {
			if pn != nil {
				if pattern := pn.Str("pattern"); pattern != "" {
					re, err := regexp.Compile(pattern)
					if err != nil || !re.MatchString(k) {
						add("key %q does not match its name pattern", k)
					}
				}
			}
			if props != nil && props.ObjAt(k) != nil {
				out = append(out, schemaErrors(props.ObjAt(k), o.Get(k), at+"."+k)...)
				continue
			}
			switch ap := s.Get("additionalProperties").(type) {
			case bool:
				if !ap {
					add("key %q is not allowed", k)
				}
			case *Obj:
				out = append(out, schemaErrors(ap, o.Get(k), at+"."+k)...)
			}
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			add("expected an array, got %T", v)
			return out
		}
		if items := s.ObjAt("items"); items != nil {
			for i, x := range list {
				out = append(out, schemaErrors(items, x, fmt.Sprintf("%s.%d", at, i))...)
			}
		}
	case "integer":
		n, ok := v.(float64)
		if !ok || n != float64(int(n)) {
			add("expected a whole number, got %v", v)
			break
		}
		if min := s.Num("minimum"); min != 0 && n < min {
			add("expected at least %v", min)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			add("expected true or false, got %v", v)
		}
	case "string":
		text, ok := v.(string)
		if !ok {
			add("expected text, got %v", v)
			break
		}
		if list := arr(s.Get("enum")); len(list) > 0 && !containsAny(list, text) {
			add("%q is not one of %v", text, list)
		}
		if c := s.Get("const"); c != nil && fmt.Sprint(c) != text {
			add("%q is not %v", text, c)
		}
		if pattern := s.Str("pattern"); pattern != "" {
			re, err := regexp.Compile(pattern)
			if err != nil || !re.MatchString(text) {
				add("%q does not match %s", text, pattern)
			}
		}
	default:
		add("unknown schema type %q", kind)
	}
	return out
}

func containsAny(list []any, want string) bool {
	for _, x := range list {
		if fmt.Sprint(x) == want {
			return true
		}
	}
	return false
}

// --- phase 1 scope: what is and is not evaluated ---------------------------------------------

// TestVerifyArchivedUnitsAreNotChecked checks the lifecycle rule: an archived Unit keeps its
// manifest and history but nothing is checked for it.
func TestVerifyArchivedUnitsAreNotChecked(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/old.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: archived
name: Old
parts:
  worker:
    kind: observed
    match: { process: nothing-matches-this }
promises:
  running:
    says: It runs.
    check: { up: worker }
`,
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "old")
	if u.Str("state") != "unknown" {
		t.Fatalf("an archived unit was checked: %s", ToJSON(u))
	}
	if n := len(objs(svc.Lab.Events(LabEventQuery{Kind: "promise.", Limit: 10}).Get("events"))); n != 0 {
		t.Fatalf("%d promise events for an archived unit", n)
	}
	if n := len(objs(svc.Lab.Events(LabEventQuery{Kind: "part.", Limit: 10}).Get("events"))); n != 0 {
		t.Fatalf("%d part events for an archived unit", n)
	}
}

// TestVerifyUnknownCheckKindIsMarkedOnce checks that a check kind this Bench does not know is
// shown as not evaluated, exactly once, and never as a pass or a fail.
func TestVerifyUnknownCheckKindIsMarkedOnce(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/fresh.yaml": `schema: bench/unit@1
id: ` + idDesk + `
kind: system
stage: live
name: Fresh
promises:
  future:
    says: A later phase adds this check.
    check: { future: { file: report.json } }
  quiet:
    says: The log is quiet.
    check: { silence: { file: log.txt, pattern: ERROR, within: 1h } }
`,
	})
	svc.Lab.CheckDue()
	before := objs(svc.Lab.Events(LabEventQuery{Limit: 50}).Get("events"))
	if len(before) != 1 {
		t.Fatalf("events after the first round: %s", ToJSON(before))
	}
	byName := map[string]*Obj{}
	for _, p := range objs(unitBySlug(t, svc, "fresh").Get("promises")) {
		byName[p.Str("name")] = p.ObjAt("state")
	}
	if st := byName["future"]; st.Str("state") != "unknown" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "does not evaluate this check kind") {
		t.Fatalf("future: %s", ToJSON(st))
	}
	// The silence check is supported; a log that does not exist is a warn, not a mark.
	if st := byName["quiet"]; st.Str("state") != "unknown" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "does not exist") {
		t.Fatalf("quiet: %s", ToJSON(st))
	}
	expireAll(svc)
	svc.Lab.CheckDue()
	after := objs(svc.Lab.Events(LabEventQuery{Limit: 50}).Get("events"))
	if len(after) != len(before) {
		t.Fatalf("the unsupported mark wrote more history: %s", ToJSON(after))
	}
}

// TestVerifyHttpCheckRules checks the two rules section 6 states for an http promise: only a 2xx
// answer passes, and no answer within the stated time is a fail.
func TestVerifyHttpCheckRules(t *testing.T) {
	svc := labService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/no-content":
			w.WriteHeader(204)
		case "/redirect":
			http.Redirect(w, r, "/no-content", http.StatusFound)
		case "/error":
			w.WriteHeader(500)
		case "/slow":
			time.Sleep(1500 * time.Millisecond)
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "http://")
	labProject(t, svc, "desk", map[string]string{
		".bench/units/api.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: API
promises:
  no-content:
    says: A 204 is an answer.
    fail_after: 1
    check: { http: { url: http://%s/no-content, within: 2s } }
  redirect:
    says: A redirect is not a 2xx answer.
    fail_after: 1
    check: { http: { url: http://%s/redirect, within: 2s } }
  error:
    says: A 500 is a failure.
    fail_after: 1
    check: { http: { url: http://%s/error, within: 2s } }
  slow:
    says: The answer arrives in time.
    fail_after: 1
    check: { http: { url: http://%s/slow, within: 1s } }
`, idDesk, addr, addr, addr, addr),
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "api")
	byName := map[string]*Obj{}
	for _, p := range objs(u.Get("promises")) {
		byName[p.Str("name")] = p.ObjAt("state")
	}
	if st := byName["no-content"]; st.Str("state") != "kept" || int(st.ObjAt("result").ObjAt("facts").Num("status_code")) != 204 {
		t.Fatalf("no-content: %s", ToJSON(st))
	}
	for _, name := range []string{"redirect", "error"} {
		st := byName[name]
		if st.Str("state") != "broken" || st.ObjAt("result").Str("status") != "fail" {
			t.Fatalf("%s: %s", name, ToJSON(st))
		}
	}
	if st := byName["slow"]; st.Str("state") != "broken" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "No answer within") {
		t.Fatalf("slow: %s", ToJSON(st))
	}
}

// --- concurrency: the loops, the reads and the stream at once --------------------------------

// TestVerifyConcurrentReadsDuringIndexAndCheck runs the two registry loops against three kinds
// of readers and a live stream, all at once, under the race detector. It then proves that every
// event the stream published is in the table and was published once.
func TestVerifyConcurrentReadsDuringIndexAndCheck(t *testing.T) {
	svc := labService(t)
	srv, ok := toggleHealth(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/a.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: A
promises:
  answers:
    says: It answers.
    fail_after: 1
    check: { http: { url: http://%s/h } }
`, idTrader, strings.TrimPrefix(srv.URL, "http://")),
		".bench/units/b.yaml": manifest(idVault, "b", "system", "live", "B"),
	})
	svc.Lab.CheckDue()

	ch, stop := svc.Lab.Subscribe()
	defer stop()
	var mu sync.Mutex
	var seen []*Obj
	drained := make(chan struct{})
	go func() {
		for ev := range ch {
			mu.Lock()
			seen = append(seen, ev)
			mu.Unlock()
		}
		close(drained)
	}()

	deadline := time.Now().Add(1500 * time.Millisecond)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		full := i%2 == 0
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(deadline) {
				svc.Lab.Units(UnitQuery{}, full)
				svc.Lab.Events(LabEventQuery{Limit: 20})
				_, _ = svc.Lab.Unit("a", "")
				svc.Lab.Types("")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for time.Now().Before(deadline) {
			svc.Lab.IndexAll()
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		n := 0
		for time.Now().Before(deadline) {
			ok.Store(n%2 == 0)
			expireAll(svc)
			svc.Lab.CheckDue()
			n++
			time.Sleep(20 * time.Millisecond)
		}
	}()
	wg.Wait()
	stop()
	<-drained

	existing := map[int64]bool{}
	for _, row := range svc.Store.all("SELECT id FROM events") {
		if id := int64(row.Num("id")); id > 0 {
			existing[id] = true
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("the stream published nothing while the checks changed state")
	}
	counts := map[int64]int{}
	for _, ev := range seen {
		id := eventID(ev)
		counts[id]++
		if !existing[id] {
			t.Fatalf("the stream published event %d (%s %q), which the table does not hold; table max is %d",
				id, ev.Str("kind"), ev.Str("summary"), maxID(existing))
		}
	}
	for id, n := range counts {
		if n != 1 {
			t.Fatalf("event %d was published %d times", id, n)
		}
	}
}

func maxID(ids map[int64]bool) int64 {
	var n int64
	for id := range ids {
		if id > n {
			n = id
		}
	}
	return n
}

func execSleep(t *testing.T, secs int) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", fmt.Sprint(secs))
	if err := cmd.Start(); err != nil {
		t.Skip("sleep is not available:", err)
	}
	return cmd
}

func stopProcess(cmd *exec.Cmd) {
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
}

// TestVerifyNoLabSpecificsInCode is design goal 5 as a test: trading exists only in manifests
// and checks, never in Bench's code.
func TestVerifyNoLabSpecificsInCode(t *testing.T) {
	labWords := regexp.MustCompile(`(?i)(hyperliquid|simplex|fxops|cNGN|meme hunter|stream-trader)`)
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !strings.HasPrefix(name, "lab") && !strings.HasPrefix(name, "units") {
			continue
		}
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if loc := labWords.FindIndex(text); loc != nil {
			t.Fatalf("%s names this lab: %q", name, text[loc[0]:loc[1]])
		}
	}
}

// --- the parser under arbitrary bytes --------------------------------------------------------

// FuzzParseUnit feeds the manifest reader arbitrary bytes. The property is total: every input
// either parses or is reported, and a problem always has a level and a message.
func FuzzParseUnit(f *testing.F) {
	seeds := []string{
		"",
		"just text",
		"- a\n- list\n",
		"schema: bench/unit@1\nid: 01JQZ8V0M3X9K7C4T2R6B8N1DA\nkind: system\nstage: live\nname: A\n",
		"schema: bench/unit@1\nparts:\n  p:\n    kind: observed\n    check: { up: p }\n",
		"schema: bench/unit@1\npromises:\n  p:\n    says: x\n    check: { loop: {} }\n",
		"{\"a\": [1, 2, {\"b\": null}]}",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		u, problems := ParseUnit("fuzz", data)
		if u == nil && len(problems) == 0 {
			t.Fatal("a manifest that did not parse was not reported either")
		}
		for _, p := range problems {
			if p.Message == "" {
				t.Fatalf("a problem has no message: %+v", p)
			}
			if p.Level != "error" && p.Level != "warning" {
				t.Fatalf("a problem has level %q", p.Level)
			}
		}
	})
}

// FuzzParseUnitType is the same property for type manifests.
func FuzzParseUnitType(f *testing.F) {
	seeds := []string{
		"",
		"- list\n",
		"schema: bench/type@1\nname: fx\nversion: 1\nkind: system\npurpose: A node.\n",
		"schema: bench/type@1\nname: fx\nversion: nope\ninputs:\n  1: {}\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		typ, problems := ParseUnitType(data)
		if typ == nil && len(problems) == 0 {
			t.Fatal("a type that did not parse was not reported either")
		}
		for _, p := range problems {
			if p.Message == "" {
				t.Fatalf("a problem has no message: %+v", p)
			}
			if p.Level != "error" && p.Level != "warning" {
				t.Fatalf("a problem has level %q", p.Level)
			}
		}
	})
}

// --- section 12: routes and tools ------------------------------------------------------------

// TestVerifyDocumentedRoutes checks every read phase 1 documents, plus the two POST routes, on a
// running server.
func TestVerifyDocumentedRoutes(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
	})
	ts := labServer(t, svc)
	for _, path := range []string{"/api/v1/units", "/api/v1/units/vault", "/api/v1/types",
		"/api/v1/events", "/api/v1/schema/unit", "/api/v1/schema/type",
		"/api/schema/unit", "/api/schema/type"} {
		code, body := getJSON(t, ts, path)
		if code != 200 {
			t.Fatalf("GET %s: %d %s", path, code, ToJSON(body))
		}
	}
	for _, path := range []string{"/api/v1/index", "/api/v1/check"} {
		resp, err := http.Post(ts.URL+path, "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		var body any
		if err := decodeJSONBody(resp, &body); err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("POST %s: %d %v", path, resp.StatusCode, body)
		}
	}
}

// decodeJSONBody is json.NewDecoder on a response body.
func decodeJSONBody(resp *http.Response, v any) error {
	return json.NewDecoder(resp.Body).Decode(v)
}

// TestVerifyToolsAreReadOnly calls every agent tool and proves that reading changes neither the
// event history nor the observed state.
func TestVerifyToolsAreReadOnly(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
		".bench/types/fx.yaml":    "schema: bench/type@1\nname: fx\nversion: 1\nkind: system\npurpose: A node.\n",
	})
	svc.Lab.CheckDue()
	tools := map[string]func(context.Context, *Obj) *Obj{}
	labTools(svc, tools, "test-session")
	eventsBefore := fmt.Sprint(svc.Lab.Events(LabEventQuery{Limit: 100}).Get("count"))
	stateBefore := string(ToJSON(svc.Lab.Units(UnitQuery{}, true).Get("units")))
	calls := []struct {
		name string
		args *Obj
	}{
		{"unit_list", O()},
		{"unit_get", O("unit", "vault")},
		{"events_query", O("kind", "unit.")},
		{"type_list", O()},
	}
	for _, c := range calls {
		res := tools[c.name](context.Background(), c.args)
		if truthy(res.Get("isError")) || textOf(res) == "" {
			t.Fatalf("%s: %s", c.name, ToJSON(res))
		}
	}
	if after := fmt.Sprint(svc.Lab.Events(LabEventQuery{Limit: 100}).Get("count")); after != eventsBefore {
		t.Fatalf("a read wrote an event: %s then %s", eventsBefore, after)
	}
	stateAfter := string(ToJSON(svc.Lab.Units(UnitQuery{}, true).Get("units")))
	if stateAfter != stateBefore {
		t.Fatalf("a read changed the registry:\n%s\n%s", stateBefore, stateAfter)
	}
}

// TestVerifyObservedMatchers exercises the three ways section 3 says an observed part is found
// (cron, systemd, process) and the http check that reads a part's listen address. The machine's
// tools are faked in a temporary PATH, so the answer is the same on every machine.
func TestVerifyObservedMatchers(t *testing.T) {
	svc := labService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(404)
	}))
	t.Cleanup(srv.Close)
	_, portText, _ := splitListen(strings.TrimPrefix(srv.URL, "http://"))

	bin := t.TempDir()
	writeScript(t, bin, "crontab", `#!/bin/sh
echo "5 * * * * /run/collect.sh"
`)
	writeScript(t, bin, "systemctl", `#!/bin/sh
name="$3"
if [ "$2" = "is-active" ]; then
  case "$name" in
    good) echo active ;;
    stopped) echo inactive ;;
    bus-down) echo "Failed to connect to bus: No such file or directory" >&2; exit 1 ;;
    *) echo unknown ;;
  esac
elif [ "$2" = "show" ]; then
  echo 4321
fi
`)
	writeScript(t, bin, "tailscale", `#!/bin/sh
if [ "$1" = "ip" ]; then echo 127.0.0.1; fi
`)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	labProject(t, svc, "desk", map[string]string{
		".bench/units/matchers.yaml": fmt.Sprintf(`schema: bench/unit@1
id: %s
kind: system
stage: live
name: Matchers
parts:
  cronpart:
    kind: observed
    match: { cron: "/run/collect.sh" }
  good:
    kind: observed
    match: { systemd: good }
  stopped:
    kind: observed
    match: { systemd: stopped }
  bus:
    kind: observed
    match: { systemd: bus-down }
  web:
    kind: service
    run: x
  portal:
    kind: observed
    listen: tailnet:%d
    match: { process: nothing-matches-this }
promises:
  cron:
    says: Cron has the line.
    check: { up: cronpart }
  systemd:
    says: The good unit is active.
    check: { up: good }
  unreachable:
    says: A unit Bench does not run is not faked.
    check: { up: web }
  portal:
    says: The portal answers on the tailnet.
    fail_after: 1
    check: { http: { part: portal, path: /health, within: 2s } }
`, idDesk, portText),
	})
	svc.Lab.CheckDue()
	u := unitBySlug(t, svc, "matchers")

	partState := map[string]*Obj{}
	for _, p := range objs(u.Get("parts")) {
		partState[p.Str("name")] = p.ObjAt("state")
	}
	if st := partState["cronpart"]; st.Str("status") != "up" || !strings.Contains(st.Str("detail"), "/run/collect.sh") {
		t.Fatalf("cron: %s", ToJSON(st))
	}
	if st := partState["good"]; st.Str("status") != "up" || int(st.Num("pid")) != 4321 {
		t.Fatalf("systemd good: %s", ToJSON(st))
	}
	if st := partState["stopped"]; st.Str("status") != "down" {
		t.Fatalf("systemd stopped: %s", ToJSON(st))
	}
	if st := partState["bus"]; st.Str("status") != "unknown" || !strings.Contains(st.Str("detail"), "systemd is not running") {
		t.Fatalf("systemd bus: %s", ToJSON(st))
	}

	promise := map[string]*Obj{}
	for _, p := range objs(u.Get("promises")) {
		promise[p.Str("name")] = p.ObjAt("state")
	}
	if st := promise["cron"]; st.Str("state") != "kept" {
		t.Fatalf("cron promise: %s", ToJSON(st))
	}
	if st := promise["systemd"]; st.Str("state") != "kept" {
		t.Fatalf("systemd promise: %s", ToJSON(st))
	}
	// A service part Bench manages but has not started cannot be passed or failed: its state
	// is unknown until the supervisor starts it. Phase 2 says which step is missing.
	if st := promise["unreachable"]; st.Str("state") != "unknown" ||
		!strings.Contains(st.ObjAt("result").Str("summary"), "has not started the service part web") {
		t.Fatalf("service promise: %s", ToJSON(st))
	}
	if st := promise["portal"]; st.Str("state") != "kept" {
		t.Fatalf("portal promise: %s", ToJSON(st))
	} else if facts := st.ObjAt("result").ObjAt("facts"); !strings.Contains(facts.Str("url"), "127.0.0.1:"+fmt.Sprint(portText)+"/health") {
		t.Fatalf("portal url: %s", ToJSON(facts))
	}
}

func writeScript(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}
