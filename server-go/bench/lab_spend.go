package bench

// The gate's spending rule (docs/SYSTEMS.md sections 8 and 14b).
//
// Spending has two caps, and both are rules of the gate, not systems of their own:
//
//   - The lab-wide unattended caps the person sets in Settings (spending.go) are the gate's
//     default `spend` layer. While unattended runs are paused, or today's unattended spending
//     has reached the daily cap, a spend by anyone but the person is denied. A scheduled run
//     asks this layer before it starts.
//   - A Unit's `policy.spend.daily_cap` is counted against what the Unit spent today: the cost
//     of its sessions, plus the amounts its parts reported through the spend action. A spend
//     that would pass it is denied for every actor except the person, whatever else was stored.
//
// The person is never stopped by a cap: acting is their answer.

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Rules a spend decision can come from, so a caller can tell a pause (wait) from a cap (skip).
const (
	spendRulePaused       = "paused"
	spendRuleLabDailyCap  = "lab_daily_cap"
	spendRuleUnitDailyCap = "unit_daily_cap"
)

// overCap says whether spending amount on top of spent passes cap. With no amount (a run whose
// cost is not known before it starts) the cap is passed once spent has reached it.
func overCap(spent, amount, cap float64) bool {
	if amount > 0 {
		return spent+amount > cap+1e-9
	}
	return spent >= cap
}

// unattendedSpentToday is what unattended work cost today: the sessions schedules started,
// plus the spends reported by anyone but the person. Settings shows this same number.
func (s *Service) unattendedSpentToday() (float64, int) {
	since := StartOfDay(time.Now())
	spent, runs := s.Store.UnattendedSince(since)
	for _, row := range s.Store.all("SELECT data FROM events WHERE kind='unit.spent' AND actor_kind<>'person' AND at >= ?", since) {
		if d, _ := jsonCol(row.Get("data")).(*Obj); d != nil {
			spent += d.Num("amount")
		}
	}
	return spent, runs
}

// labSpendLayer is the gate's default for `spend`: the lab-wide unattended caps.
func (r *Registry) labSpendLayer(act gateActor, amount float64) (decision, reason, rule string) {
	if act.Kind == "person" {
		return "allow", "", ""
	}
	st := r.svc.Spending().Settings()
	if truthy(st.Get("paused")) {
		return "deny", "Unattended runs are paused", spendRulePaused
	}
	cap := st.Num("daily_cap")
	if spent, _ := r.svc.unattendedSpentToday(); overCap(spent, amount, cap) {
		return "deny", "Today's $" + jsNum(cap) + " cap is reached", spendRuleLabDailyCap
	}
	if act.Kind == "schedule" {
		// A schedule the person made runs within the caps they set; that is its approval.
		return "allow", "", ""
	}
	return "ask", "Spending needs the person's answer.", ""
}

// unitDailyCap reads policy.spend.daily_cap, or 0 when the Unit sets none.
func unitDailyCap(u *Unit) float64 {
	if u == nil || u.Raw == nil {
		return 0
	}
	policy := u.Raw.ObjAt("policy")
	if policy == nil {
		return 0
	}
	spend := policy.ObjAt("spend")
	if spend == nil {
		return 0
	}
	n, ok := capValue(spend.Get("daily_cap"))
	if !ok || math.IsNaN(n) || n <= 0 {
		return 0
	}
	return n
}

// unitSpentToday is a Unit's money spent today: its sessions' cost, counted by the day a
// session started (the rule unitSpend uses), plus the amounts reported through spend.
func (r *Registry) unitSpentToday(target gateTarget) float64 {
	var ids []any
	for _, id := range []string{target.UnitID, target.UnitKey} {
		if id != "" && !containsID(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return 0
	}
	since := StartOfDay(time.Now())
	args := append(append([]any{}, ids...), since)
	spent := 0.0
	if row := r.svc.Store.one("SELECT COALESCE(SUM(cost),0) AS cost FROM sessions WHERE unit_id IN ("+placeholders(len(ids))+") AND created_at >= ?", args...); row != nil {
		spent += row.Num("cost")
	}
	for _, row := range r.svc.Store.all("SELECT data FROM events WHERE kind='unit.spent' AND unit_id IN ("+placeholders(len(ids))+") AND at >= ?", args...) {
		if d, _ := jsonCol(row.Get("data")).(*Obj); d != nil {
			spent += d.Num("amount")
		}
	}
	return spent
}

func containsID(list []any, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// gateSpend decides a spend of amount dollars (0 when the amount is not known yet). It is the
// gate with the two caps applied: a cap denies whatever a policy or a stored decision says,
// for every actor except the person.
func (r *Registry) gateSpend(act gateActor, target gateTarget, amount float64) (decision, reason, rule string) {
	if act.Kind == "person" {
		if target.UnitID == "" && target.UnitKey == "" {
			return "allow", "", ""
		}
		d, why := r.gate(act, target, "spend")
		return d, why, ""
	}
	if d, why, rl := r.labSpendLayer(act, amount); d == "deny" {
		return d, why, rl
	}
	if target.UnitID == "" && target.UnitKey == "" {
		// Not about a Unit (a standalone schedule): the lab layer is the whole answer.
		return r.labSpendLayer(act, amount)
	}
	if cap := unitDailyCap(r.declaredUnit(target.UnitKey, target.UnitID)); cap > 0 {
		if spent := r.unitSpentToday(target); overCap(spent, amount, cap) {
			name := firstNonEmpty(target.UnitName, "This unit")
			return "deny", fmt.Sprintf("%s has spent $%s of its $%s daily cap today, so it may not spend $%s more.",
				name, money(spent), jsNum(cap), money(amount)), spendRuleUnitDailyCap
		}
	}
	d, why := r.gate(act, target, "spend")
	return d, why, ""
}

func money(n float64) string {
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", n), "0"), ".0")
}

// unattendedAllowed is the gate's answer for an unattended run that is about to start: may it
// start, and if not, is it only waiting (paused) rather than skipped for the day.
func (s *Service) unattendedAllowed(scheduleID string) (ok, wait bool, reason string) {
	d, why, rule := s.Lab.gateSpend(gateActor{Kind: "schedule", ID: scheduleID}, gateTarget{}, 0)
	return d == "allow", rule == spendRulePaused, why
}

// --- the spend action ------------------------------------------------------------------------

// Spend is a part (or an agent, or the person) saying it is about to spend amount dollars for a
// Unit. The gate decides; an allowed spend is recorded as a unit.spent event, which the Unit's
// daily cap counts from then on.
func (r *Registry) Spend(ref, project, part string, amount float64, note string, act gateActor) (*Obj, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || amount > 1e6 {
		return nil, fail("Give the amount to spend in dollars: more than 0 and at most 1,000,000.", 400)
	}
	amount = math.Round(amount*100) / 100
	v, u, _, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	spends := false
	if part != "" {
		p := u.part(part)
		if p == nil {
			return nil, failf(404, "%s has no part named %s.", v.Name, part)
		}
		spends = p.Spends != ""
	}
	target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Part: part, Slug: v.Slug, Spends: spends}
	decision, reason, rule := r.gateSpend(act, target, amount)
	note = strings.TrimSpace(note)
	switch decision {
	case "deny":
		r.recordPartEvent(&livePart{unitID: firstNonEmpty(v.ID, v.Key), unitName: v.Name, slug: v.Slug, partName: part, key: v.Key},
			"unit.spend_denied", act, fmt.Sprintf("Bench denied a $%s spend in %s: %s", money(amount), v.Name, reason),
			O("amount", amount, "note", note, "rule", rule, "reason", reason))
		return nil, failf(403, "Bench does not allow this spend: %s", reason)
	case "ask":
		request := string(ToJSON(O("amount", amount, "note", note)))
		approval, _ := r.askApprovalWith(act, target, "spend", reason, request)
		return O("unit", v.Name, "slug", v.Slug, "amount", amount, "decision", "ask", "reason", reason, "approval", approval), nil
	}
	spent := r.recordSpend(target, act, amount, note, "")
	return O("unit", v.Name, "slug", v.Slug, "amount", amount, "decision", "allow", "spent_today", spent), nil
}

// recordSpend writes the unit.spent event and says what the Unit has spent today with it.
func (r *Registry) recordSpend(target gateTarget, act gateActor, amount float64, note, approvedBy string) float64 {
	data := O("amount", amount, "note", note)
	if approvedBy != "" {
		data.Set("approved_by", approvedBy)
	}
	summary := fmt.Sprintf("Spent $%s in %s", money(amount), firstNonEmpty(target.UnitName, target.Slug))
	if note != "" {
		summary += ": " + note
	}
	r.recordPartEvent(&livePart{unitID: firstNonEmpty(target.UnitID, target.UnitKey), unitName: target.UnitName,
		slug: target.Slug, partName: target.Part, key: target.UnitKey}, "unit.spent", act, summary+".", data)
	return math.Round(r.unitSpentToday(target)*100) / 100
}

// spendApproved records a spend the person allowed, as spent by the actor who asked.
func (r *Registry) spendApproved(row *Obj) (string, error) {
	request, _ := ParseJSON(row.Str("request")).(*Obj)
	if request == nil || request.Num("amount") <= 0 {
		return "", fmt.Errorf("the approval carries no amount")
	}
	target := gateTarget{UnitID: row.Str("unit_id"), UnitName: row.Str("unit_name"), Part: row.Str("part")}
	if u := r.declaredUnit("", row.Str("unit_id")); u != nil {
		target.Slug = u.Slug
		if k := r.svc.Store.one("SELECT key FROM units WHERE id=?", row.Str("unit_id")); k != nil {
			target.UnitKey = k.Str("key")
		}
	}
	act := gateActor{Kind: row.Str("actor_kind"), ID: row.Str("actor_id")}
	spent := r.recordSpend(target, act, request.Num("amount"), request.Str("note"), "person")
	return "spent: $" + money(request.Num("amount")) + ", $" + money(spent) + " today", nil
}
