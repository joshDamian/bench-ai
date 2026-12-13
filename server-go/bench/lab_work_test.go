package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The work around a Unit: its sessions, its runbook and its spend (lab_work.go).

func workProject(t *testing.T, svc *Service, extra string) string {
	t.Helper()
	return labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault") + extra,
		"ops/vault-runbook.md":    "# Vault runbook\n\nRestart the signer if the health check fails twice.\n",
		"outside.md":              "not a runbook",
	})
}

func TestUnitWorkSessionsAreLinkedAndListed(t *testing.T) {
	svc := labService(t)
	workProject(t, svc, "")
	ts := labServer(t, svc)

	// A work session started on the Unit runs in the Unit's project and remembers the Unit.
	s, err := svc.CreateSession(O("unitId", "vault", "title", "Why is the signer slow?"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Str("unit_id") != idVault {
		t.Fatalf("unit_id = %q, want the Unit's stable id", s.Str("unit_id"))
	}
	if s.Str("project_id") == "" {
		t.Fatal("a work session on a Unit must run in the Unit's project")
	}
	// A session on no Unit is not listed.
	if _, err := svc.CreateSession(O("projectId", s.Str("project_id"), "title", "Unrelated")); err != nil {
		t.Fatal(err)
	}

	code, page := getJSON(t, ts, "/api/v1/units/vault/sessions")
	list := objs(page.Get("sessions"))
	if code != 200 || len(list) != 1 || list[0].Str("id") != s.Str("id") {
		t.Fatalf("sessions %d %s", code, ToJSON(page))
	}
	// The same list by id, so a client may use either.
	if _, byID := getJSON(t, ts, "/api/v1/units/"+idVault+"/sessions"); len(objs(byID.Get("sessions"))) != 1 {
		t.Fatalf("by id %s", ToJSON(byID))
	}
	// An unknown Unit is refused, not silently given a session with no home.
	if _, err := svc.CreateSession(O("unitId", "nope", "title", "x")); err == nil {
		t.Fatal("a session on an unknown Unit must fail")
	}
	if code, _ := getJSON(t, ts, "/api/v1/units/nope/sessions"); code != 404 {
		t.Fatalf("unknown unit sessions: %d", code)
	}
}

func TestUnitRunbookIsReadFromItsRepository(t *testing.T) {
	svc := labService(t)
	workProject(t, svc, "runbook: ops/vault-runbook.md\n")
	ts := labServer(t, svc)

	code, rb := getJSON(t, ts, "/api/v1/units/vault/runbook")
	if code != 200 || !rb.Bool("found") || !strings.Contains(rb.Str("text"), "Restart the signer") || rb.Str("path") != "ops/vault-runbook.md" {
		t.Fatalf("runbook %d %s", code, ToJSON(rb))
	}
}

func TestUnitRunbookMissingOrEscapingIsNotRead(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "desk", map[string]string{
		".bench/units/vault.yaml": manifest(idVault, "vault", "system", "live", "Vault"),
		".bench/units/desk.yaml": manifest(idDesk, "desk", "system", "live", "Desk") + "runbook: ops/missing.md\n",
		".bench/units/trader.yaml": manifest(idTrader, "trader", "system", "live", "Trader") + "runbook: ../../etc/passwd\n",
	})
	ts := labServer(t, svc)

	if _, rb := getJSON(t, ts, "/api/v1/units/vault/runbook"); rb.Bool("found") || rb.Str("path") != "" {
		t.Fatalf("no runbook declared: %s", ToJSON(rb))
	}
	if _, rb := getJSON(t, ts, "/api/v1/units/desk/runbook"); rb.Bool("found") || rb.Str("path") != "ops/missing.md" {
		t.Fatalf("missing file: %s", ToJSON(rb))
	}
	_, rb := getJSON(t, ts, "/api/v1/units/trader/runbook")
	if rb.Bool("found") || rb.Str("text") != "" {
		t.Fatalf("a runbook path outside the repository must not be read: %s", ToJSON(rb))
	}
}

func TestUnitBudgetCountsItsSessions(t *testing.T) {
	svc := labService(t)
	workProject(t, svc, "budget:\n  money_per_day: 2\n  tokens_per_day: 50000\n")
	ts := labServer(t, svc)

	a, err := svc.CreateSession(O("unitId", "vault", "title", "a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateSession(O("unitId", "vault", "title", "b"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateSession(O("projectId", a.Str("project_id"), "title", "other"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Store.exec("UPDATE sessions SET cost=?, input_tokens=?, output_tokens=? WHERE id=?", 0.25, 1000, 500, a.Str("id"))
	svc.Store.exec("UPDATE sessions SET cost=?, input_tokens=?, output_tokens=? WHERE id=?", 0.5, 2000, 0, b.Str("id"))
	svc.Store.exec("UPDATE sessions SET cost=? WHERE id=?", 9.0, other.Str("id"))

	code, bud := getJSON(t, ts, "/api/v1/units/vault/budget")
	if code != 200 {
		t.Fatalf("budget %d %s", code, ToJSON(bud))
	}
	d := bud.ObjAt("declared")
	if d == nil || d.Num("money_per_day") != 2 || d.Num("tokens_per_day") != 50000 {
		t.Fatalf("declared %s", ToJSON(bud))
	}
	today := bud.ObjAt("spent").ObjAt("today")
	if today.Num("cost") != 0.75 || today.Num("tokens") != 3500 || today.Num("sessions") != 2 {
		t.Fatalf("today %s", ToJSON(bud))
	}
	// The whole lab's spend counts every session, the unrelated one too.
	_, list := getJSON(t, ts, "/api/v1/units")
	if got := list.ObjAt("spend").Num("today"); got != 9.75 {
		t.Fatalf("lab spend today = %v, want 9.75: %s", got, ToJSON(list.ObjAt("spend")))
	}
}

func TestBudgetIsAValidManifestField(t *testing.T) {
	svc := labService(t)
	workProject(t, svc, "budget:\n  money_per_day: lots\n")
	if !hasProblem(unitProblems(t, svc, "vault"), "budget.money_per_day") {
		t.Fatalf("a budget that is not a number must be a manifest problem: %v", unitProblems(t, svc, "vault"))
	}
}

// A usage limit on a session from Home (no project) hands the work to the fallback provider
// as it does for project work, and a work session on a System stays on that System.
func TestALimitHandsHomeAndSystemWorkToTheFallback(t *testing.T) {
	home := t.TempDir()
	svc := labService(t)
	t.Setenv("HOME", home)
	claudeLogin(t, home, ".claude")
	t.Setenv("BENCH_CLAUDE_BIN", fakeClaude(t))
	if err := os.MkdirAll(filepath.Join(home, ".claude-2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude-2", ".credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	workProject(t, svc, "")
	if _, err := svc.SetDefaults(O("limits", O("fallback", O("providerId", "anthropic-claude-code-2")))); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name string
		make *Obj
		unit string
	}{
		{"a question from Home", O("title", "What broke overnight?"), ""},
		{"a work session on a System", O("unitId", "vault", "title", "Why is the signer slow?"), idVault},
	} {
		s, err := svc.CreateSession(c.make)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		svc.Resumer.limitHit(LimitEvent{SessionID: s.Str("id"), Message: "You've hit your session limit"})
		next := svc.Store.GetSession(s.Str("id")).ObjAt("pause").Str("handed_to")
		if next == "" {
			t.Fatalf("%s was not handed over: %s", c.name, ToJSON(svc.Store.GetSession(s.Str("id")).Get("pause")))
		}
		t.Cleanup(func() { svc.Runtime.Close(next) })
		n := svc.Store.GetSession(next)
		if n.Str("provider_id") != "anthropic-claude-code-2" {
			t.Fatalf("%s went to %s", c.name, n.Str("provider_id"))
		}
		if n.Str("project_id") != s.Str("project_id") || n.Str("unit_id") != c.unit {
			t.Fatalf("%s continued in the wrong place: project %q unit %q", c.name, n.Str("project_id"), n.Str("unit_id"))
		}
	}
}

// The default provider not being ready does not stop a session that named none: it starts on
// the next ready provider and says so. One the caller chose is never swapped, and with none
// ready the answer says what to do.
func TestASessionStartsOnTheNextReadyProvider(t *testing.T) {
	home := t.TempDir()
	svc := labService(t)
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".claude-2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude-2", ".credentials.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	def := svc.Defaults().Str("providerId")
	if _, err := svc.Store.UpdateProvider(def, O("enabled", false)); err != nil {
		t.Fatal(err)
	}

	s, err := svc.CreateSession(O("title", "What broke overnight?"))
	if err != nil {
		t.Fatalf("a session that named no provider must start on a ready one: %v", err)
	}
	if s.Str("provider_id") == def {
		t.Fatal("it started on the provider that is not ready")
	}
	if ok, _ := ProviderReady(svc.Store.GetProvider(s.Str("provider_id"))); !ok {
		t.Fatalf("it started on %s, which is not ready either", s.Str("provider_id"))
	}
	said := false
	for _, e := range svc.Store.ListEvents(s.Str("id"), EventQuery{Limit: 20}) {
		if e.Str("kind") == "notice" && strings.Contains(e.ObjAt("data").Str("text"), "is not ready") {
			said = true
		}
	}
	if !said {
		t.Fatal("the session does not say why it started on another provider")
	}

	if _, err := svc.CreateSession(O("title", "x", "providerId", def)); err == nil {
		t.Fatal("a provider the caller chose was swapped instead of refused")
	}

	for _, p := range svc.Store.ListProviders() {
		if _, err := svc.Store.UpdateProvider(p.Str("id"), O("enabled", false)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateSession(O("title", "x")); err == nil || !strings.Contains(err.Error(), "No provider is ready") || strings.Contains(err.Error(), "..") {
		t.Fatalf("with none ready the error must say so, once: %v", err)
	}
}
