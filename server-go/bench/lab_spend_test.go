package bench

// The gate's spending rule (lab_spend.go, docs/SYSTEMS.md 8 and 14b): a Unit's daily cap, and
// the lab-wide unattended caps from Settings as the gate's default spend layer.

import (
	"strings"
	"testing"
	"time"
)

const spendUnit = `policy:
  spend: { daily_cap: 10 }
parts:
  buyer:
    kind: observed
    says: Buys what the desk needs.
    spends: money
    match: { process: "no-such-process-buyer" }
`

func spendLab(t *testing.T) *Service {
	t.Helper()
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/desk.yaml": liveUnit(idDesk, "desk", "Desk", spendUnit),
	})
	// The lab's own cap is set out of the way, so these tests measure the Unit's cap.
	if _, err := svc.SetSpending(O("daily_cap", 1000.0)); err != nil {
		t.Fatal(err)
	}
	return svc
}

func isStatus(err error, status int) bool {
	he, ok := err.(*HTTPError)
	return ok && he.Status == status
}

func TestDailyCapDeniesAnAgentPastItAndAllowsThePerson(t *testing.T) {
	svc := spendLab(t)
	agent := gateActor{Kind: "agent", ID: "s1"}

	// Spending asks the person first. The person allows it always, which records the spend
	// and stores the decision.
	res, err := svc.Lab.Spend("desk", "", "buyer", 1, "test order", agent)
	if err != nil || res.Str("decision") != "ask" {
		t.Fatalf("first agent spend: %v %s", err, ToJSON(res))
	}
	ans, err := svc.Lab.AnswerApproval(int64(res.ObjAt("approval").Num("id")), "allow", "person", true)
	if err != nil || !strings.HasPrefix(ans.Str("result"), "spent: $1") {
		t.Fatalf("answer: %v %s", err, ToJSON(ans))
	}
	if n := len(unitEvents(t, svc, idDesk, "unit.spent")); n != 1 {
		t.Fatalf("an approved spend must be recorded once, got %d", n)
	}

	// With the stored allow, a spend inside the cap goes through: $1 + $3 = $4 of $10.
	res, err = svc.Lab.Spend("desk", "", "buyer", 3, "", agent)
	if err != nil || res.Str("decision") != "allow" || res.Num("spent_today") != 4 {
		t.Fatalf("agent spend inside the cap: %v %s", err, ToJSON(res))
	}
	// $4 + $7 would pass $10: denied, even though the person stored allow for spend.
	_, err = svc.Lab.Spend("desk", "", "buyer", 7, "", agent)
	if err == nil || !isStatus(err, 403) || !strings.Contains(err.Error(), "daily cap") {
		t.Fatalf("agent spend past the cap: %v", err)
	}
	if n := len(unitEvents(t, svc, idDesk, "unit.spend_denied")); n != 1 {
		t.Fatalf("a denied spend must be in the history, got %d", n)
	}
	// Exactly to the cap is not past it.
	if res, err := svc.Lab.Spend("desk", "", "buyer", 6, "", agent); err != nil || res.Str("decision") != "allow" {
		t.Fatalf("a spend to exactly the cap: %v %s", err, ToJSON(res))
	}
	// The person is never stopped by the cap.
	res, err = svc.Lab.Spend("desk", "", "", 7, "the person's own", personActor())
	if err != nil || res.Str("decision") != "allow" || res.Num("spent_today") != 17 {
		t.Fatalf("person spend past the cap: %v %s", err, ToJSON(res))
	}

	// Session cost counts: a fresh day's worth of spends is simulated by clearing them, and a
	// session on the Unit that cost $9.50 leaves $0.50.
	svc.Store.exec("DELETE FROM events WHERE kind='unit.spent'")
	s := svc.Store.AddSession(O("unit_id", idDesk, "title", "work on the desk"))
	svc.Store.UpdateSession(s.Str("id"), O("cost", 9.5))
	if res, err := svc.Lab.Spend("desk", "", "buyer", 0.5, "", agent); err != nil || res.Str("decision") != "allow" {
		t.Fatalf("$0.50 after $9.50 of sessions: %v %s", err, ToJSON(res))
	}
	if _, err := svc.Lab.Spend("desk", "", "buyer", 0.01, "", agent); err == nil || !strings.Contains(err.Error(), "$10 of its $10") {
		t.Fatalf("a cent past session cost and spends: %v", err)
	}
	// Yesterday's session does not count.
	svc.Store.exec("UPDATE sessions SET created_at=? WHERE id=?", isoTime(time.Now().AddDate(0, 0, -1)), s.Str("id"))
	if res, err := svc.Lab.Spend("desk", "", "buyer", 5, "", agent); err != nil || res.Str("decision") != "allow" {
		t.Fatalf("yesterday's cost must not count: %v %s", err, ToJSON(res))
	}

	// Through the API: a body that names a part reports as the part, not as the person, so the
	// cap holds even from this machine.
	ts := labServer(t, svc)
	code, body := postJSON(t, ts, "/api/v1/units/desk/spend", `{"amount":6,"part":"buyer"}`)
	if code != 403 {
		t.Fatalf("a part's spend past the cap over HTTP: %d %s", code, ToJSON(body))
	}
	code, body = postJSON(t, ts, "/api/v1/units/desk/spend", `{"amount":6}`)
	if code != 200 || body.Str("decision") != "allow" {
		t.Fatalf("the person's spend over HTTP: %d %s", code, ToJSON(body))
	}
	if code, _ := postJSON(t, ts, "/api/v1/units/desk/spend", `{"amount":-1}`); code != 400 {
		t.Fatalf("a negative amount: %d", code)
	}
	if code, _ := postJSON(t, ts, "/api/v1/units/desk/spend", `{"amount":1,"part":"nope"}`); code != 404 {
		t.Fatalf("an unknown part: %d", code)
	}
}

// A Unit with no daily cap is not capped by this rule; its spends still ask.
func TestNoDailyCapMeansNoUnitCap(t *testing.T) {
	svc := labService(t)
	labProject(t, svc, "lab", map[string]string{
		".bench/units/desk.yaml": liveUnit(idDesk, "desk", "Desk", ""),
	})
	svc.SetSpending(O("daily_cap", 1000.0))
	d, _, rule := svc.Lab.gateSpend(gateActor{Kind: "agent", ID: "s1"}, gateTarget{UnitID: idDesk, UnitName: "Desk"}, 500)
	if d != "ask" || rule != "" {
		t.Fatalf("no cap: %s %s, want an ask", d, rule)
	}
}

// The old unattended caps (spending.go) are now the gate's default spend layer: the same
// settings, the same behaviour for scheduled runs, and they bind a Unit's spends too.
func TestUnattendedCapsAreTheGatesDefaultSpendLayer(t *testing.T) {
	svc := labService(t)
	proj, err := svc.AddProject(O("name", "p", "path", t.TempDir(), "init", true))
	if err != nil {
		t.Fatal(err)
	}
	sch := svc.Store.AddSchedule(O("title", "Nightly", "project_id", proj.Str("id"), "prompt", "hi",
		"days", "0,1,2,3,4,5,6", "time", "00:00", "tz", "UTC"))
	schedule := gateActor{Kind: "schedule", ID: sch.Str("id")}
	sessions := func() int { return int(svc.Store.one("SELECT COUNT(*) AS n FROM sessions").Num("n")) }

	// Within the default caps ($5 a day) a scheduled run may start.
	if d, why, _ := svc.Lab.gateSpend(schedule, gateTarget{}, 0); d != "allow" {
		t.Fatalf("a schedule within the caps: %s %s", d, why)
	}

	// Paused: the gate denies, and the run waits (last_run_at untouched, so it runs later today).
	if _, err := svc.SetSpending(O("paused", true)); err != nil {
		t.Fatal(err)
	}
	if d, why, rule := svc.Lab.gateSpend(schedule, gateTarget{}, 0); d != "deny" || rule != spendRulePaused || why != "Unattended runs are paused" {
		t.Fatalf("paused: %s %s %s", d, rule, why)
	}
	before := sessions()
	svc.Scheduler.Tick(time.Now())
	if got := svc.Store.GetSchedule(sch.Str("id")); got.Str("last_run_at") != "" || sessions() != before {
		t.Fatalf("a paused schedule ran or was marked: last_run_at %q, sessions %d -> %d", got.Str("last_run_at"), before, sessions())
	}
	// Paused binds a Unit's spends too, even with the person's stored allow; not the person.
	labProject(t, svc, "lab", map[string]string{".bench/units/desk.yaml": liveUnit(idDesk, "desk", "Desk", "")})
	svc.Store.exec("INSERT INTO policy_overrides(unit_id,action,decision,scope,at,by) VALUES(?,?,?,?,?,?)",
		idDesk, "spend", "allow", "", isoNow(), "person")
	if _, err := svc.Lab.Spend("desk", "", "", 1, "", gateActor{Kind: "agent", ID: "s1"}); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("an agent spend while unattended runs are paused: %v", err)
	}
	if res, err := svc.Lab.Spend("desk", "", "", 1, "", personActor()); err != nil || res.Str("decision") != "allow" {
		t.Fatalf("the person's spend while paused: %v", err)
	}
	svc.SetSpending(O("paused", false))

	// Over the day's cap: denied, and the run is skipped for today (last_run_at set, no session).
	run := svc.Store.AddSession(O("project_id", proj.Str("id"), "title", "an earlier run"))
	svc.Store.UpdateSession(run.Str("id"), O("schedule_id", sch.Str("id"), "cost", 5.0))
	if d, why, rule := svc.Lab.gateSpend(schedule, gateTarget{}, 0); d != "deny" || rule != spendRuleLabDailyCap || why != "Today's $5 cap is reached" {
		t.Fatalf("over the cap: %s %s %s", d, rule, why)
	}
	before = sessions()
	svc.Scheduler.Tick(time.Now())
	if got := svc.Store.GetSchedule(sch.Str("id")); got.Str("last_run_at") == "" || sessions() != before {
		t.Fatalf("a schedule over the cap must be skipped for today: last_run_at %q, sessions %d -> %d", got.Str("last_run_at"), before, sessions())
	}
	// The lab cap binds an agent's spend for a Unit (its stored allow notwithstanding).
	if _, err := svc.Lab.Spend("desk", "", "", 1, "", gateActor{Kind: "agent", ID: "s1"}); err == nil || !strings.Contains(err.Error(), "cap is reached") {
		t.Fatalf("an agent spend past the lab cap: %v", err)
	}

	// Settings reads as it did: the same keys, today's unattended cost, the runs.
	info := svc.SpendingInfo()
	for _, k := range []string{"daily_cap", "run_cap", "paused", "today", "runs_today"} {
		if !info.Has(k) {
			t.Fatalf("settings lost %s: %s", k, ToJSON(info))
		}
	}
	if info.Num("today") != 5 || info.Num("runs_today") != 1 || info.Num("daily_cap") != 5 {
		t.Fatalf("settings %s", ToJSON(info))
	}
	// Raising the cap in Settings lets the run start again: the setting is the gate's layer.
	svc.SetSpending(O("daily_cap", 20.0))
	if d, _, _ := svc.Lab.gateSpend(schedule, gateTarget{}, 0); d != "allow" {
		t.Fatalf("after raising the cap: %s", d)
	}
}
