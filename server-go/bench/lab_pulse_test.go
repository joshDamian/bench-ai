package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The pulse and the session context (lab_pulse.go).

func TestPulseHeadlineIsTheSentenceWithoutItsWindow(t *testing.T) {
	cases := map[string]string{
		"The book was reconciled in the last 15 minutes":  "Book reconciled",
		"The scanner ran in the last 10 minutes":          "Scanner ran",
		"Quotes were priced in the last 30 minutes":       "Quotes priced",
		"A round ran in the last 4 hours":                 "Round ran",
		"Venue state was collected within the past hour":  "Venue state collected",
		"FX rates are less than 10 minutes old":           "",
		"The caller watcher is running":                   "",
		"":                                                "",
	}
	for in, want := range cases {
		if got := pulseHeadline(in); got != want {
			t.Errorf("pulseHeadline(%q) = %q, want %q", in, got, want)
		}
	}
}

func pulseProject(t *testing.T, svc *Service) string {
	t.Helper()
	return labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault") +
			"runbook: ops/notes.md\nparts:\n  tick:\n    kind: observed\n    title: Scanner\n    match: { process: \"no-such-process-xyz\" }\n" +
			"promises:\n  ledger:\n    says: The ledger was written in the last 15 minutes\n    check: { fresh: { file: state/ledger.json, within: 15m } }\n",
		"ops/notes.md":      "# Notes\n\nRestart the signer when the ledger stops.\n",
		"state/ledger.json": "{}",
	})
}

func TestPulseSaysTheLatestSignOfWorkOrWhatIsWrong(t *testing.T) {
	svc := labService(t)
	root := pulseProject(t, svc)
	svc.Lab.CheckDue()
	u, err := svc.Lab.Unit("vault", "")
	if err != nil {
		t.Fatal(err)
	}
	p := u.ObjAt("pulse")
	if p == nil || p.Str("state") != "ok" || p.Str("text") != "Ledger written" || p.Str("at") == "" {
		t.Fatalf("pulse of a kept promise: %s", ToJSON(p))
	}
	for _, s := range []string{"state/", ".json", "changed"} {
		if strings.Contains(string(ToJSON(p)), s) {
			t.Fatalf("the pulse carries the check's raw words %q: %s", s, ToJSON(p))
		}
	}
	// The part's title reaches the client.
	if parts := objs(u.Get("parts")); len(parts) != 1 || parts[0].Str("title") != "Scanner" {
		t.Fatalf("parts %s", ToJSON(u.Get("parts")))
	}

	// A fresh lab where the file is old: one failing check puts the promise at risk, and the
	// pulse then says what is wrong.
	svc = labService(t)
	root = pulseProject(t, svc)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(root, "state/ledger.json"), old, old); err != nil {
		t.Fatal(err)
	}
	svc.Lab.CheckDue()
	u, _ = svc.Lab.Unit("vault", "")
	p = u.ObjAt("pulse")
	if p == nil || p.Str("state") != "failing" || p.Str("text") != "Nothing new" || p.Str("at") == "" ||
		p.Str("promise") != "The ledger was written in the last 15 minutes" {
		t.Fatalf("pulse of a failing promise: %s", ToJSON(p))
	}
	// The list carries it too, so Home needs no second read.
	for _, x := range unitList(t, svc, UnitQuery{}) {
		if x.Str("slug") == "vault" && x.ObjAt("pulse").Str("state") != "failing" {
			t.Fatalf("list pulse %s", ToJSON(x.Get("pulse")))
		}
	}
}

func TestASessionOnAUnitStartsFromWhatTheUnitKnows(t *testing.T) {
	svc := labService(t)
	pulseProject(t, svc)
	svc.Lab.CheckDue()
	t.Setenv("BENCH_CLAUDE_BIN", fakeClaude(t))
	// No context from the caller at all: the server gives it.
	s, err := svc.CreateSession(O("unitId", "vault", "title", "Why?", "prompt", "Why is the ledger late?"))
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
	if user == nil || user.Str("text") != "Why is the ledger late?" {
		t.Fatalf("user message %s", ToJSON(user))
	}
	ctx := user.Str("context")
	for _, want := range []string{"Vault", "Restart the signer when the ledger stops.", "The ledger was written in the last 15 minutes", "tick (observed)"} {
		if !strings.Contains(ctx, want) {
			t.Fatalf("the context lacks %q:\n%s", want, ctx)
		}
	}
	got := svc.Store.GetSession(s.Str("id")).ObjAt("unit_context")
	if got == nil || !got.Bool("notes") || got.Num("checks") != 1 {
		t.Fatalf("unit_context %s", ToJSON(got))
	}
	// A caller's own context still goes, after the Unit's.
	s2, err := svc.CreateSession(O("unitId", "vault", "title", "x", "prompt", "hi", "context", "EXTRA LINE"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { svc.Runtime.Close(s2.Str("id")) })
	for _, e := range svc.Store.ListEvents(s2.Str("id"), EventQuery{Limit: 20}) {
		if e.Str("kind") == "user" {
			c := e.ObjAt("data").Str("context")
			if !strings.Contains(c, "EXTRA LINE") || strings.Index(c, "Vault") > strings.Index(c, "EXTRA LINE") {
				t.Fatalf("caller context %q", c)
			}
		}
	}
	// A session on no Unit carries no Unit context.
	if s3, err := svc.CreateSession(O("projectId", s.Str("project_id"), "title", "plain")); err != nil || s3.Get("unit_context") != nil {
		t.Fatalf("plain session %v %s", err, ToJSON(s3))
	}
}
