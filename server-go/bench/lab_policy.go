package bench

// The gate (docs/SYSTEMS.md section 8): every action on a Unit passes one function and gets
// allow, ask or deny. Policy has three layers. Bench's defaults come first, the Unit's own
// `policy` asks for more or less, and a decision the person stored for this Unit and action
// replaces both. Between the first two the strictest wins, because a manifest must not be able
// to loosen a rule the lab set for it.
//
// An ask writes an approval row, an approval.asked event, and a notification. Only the person
// answers an approval; an agent cannot.

import (
	"fmt"
	"sort"
	"strings"
)

// gateActor is who asks. A person acts through the UI; an agent through a tool; the supervisor
// on its own; a worker on another machine.
type gateActor struct{ Kind, ID string }

func personActor() gateActor { return gateActor{Kind: "person", ID: "person"} }

// gateTarget is what an action is about. A manifest change names no part.
type gateTarget struct {
	UnitID, UnitName, UnitKey, Part, Slug string
	Spends                                bool
}

func (lp *livePart) target(spends bool) gateTarget {
	return gateTarget{UnitID: lp.unitID, UnitName: lp.unitName, UnitKey: lp.key, Part: lp.partName,
		Slug: lp.slug, Spends: spends}
}

var gateDecisions = []string{"allow", "ask", "deny"}

func gateRank(d string) int {
	switch d {
	case "allow":
		return 0
	case "ask":
		return 1
	case "deny":
		return 2
	}
	return 1
}

func stricter(a, b string) string {
	if gateRank(b) > gateRank(a) {
		return b
	}
	return a
}

func controlAction(action string) bool {
	return action == "start" || action == "restart" || action == "stop"
}

// gateDefault is Bench's own rule for an action, before the Unit says anything.
func gateDefault(action string, spends bool, actorKind string) (string, string) {
	person := actorKind == "person"
	switch action {
	case "start", "restart", "stop":
		if spends && !person {
			return "ask", "This part can spend, so the person approves each start, restart and stop."
		}
		return "allow", ""
	case "manifest_change", "unit_create", "takeover":
		if person {
			return "allow", ""
		}
		return "ask", "A change to what a unit runs needs the person's answer."
	case "secret_read":
		if person {
			return "allow", ""
		}
		return "ask", "Reading a secret needs the person's answer."
	case "spend":
		if person {
			return "allow", ""
		}
		return "ask", "Spending needs the person's answer."
	case "send":
		return "ask", "Sending on the person's behalf needs their answer."
	case "delete":
		if person {
			return "ask", "Deleting a unit is not undone by answer; confirm it."
		}
		return "deny", "An agent may not delete a unit."
	}
	return "ask", "Bench has no rule for " + action + ", so it asks."
}

// policyWants reads one action from a unit's own policy. The value is a decision, or an object
// with `decision`, or for `spend` an object with `ask_above`.
func policyWants(policy *Obj, action string) (string, float64, bool) {
	if policy == nil || !policy.Has(action) {
		return "", 0, false
	}
	switch v := policy.Get(action).(type) {
	case string:
		if contains(gateDecisions, v) {
			return v, 0, true
		}
	case *Obj:
		if d := v.Str("decision"); contains(gateDecisions, d) {
			return d, 0, true
		}
		if action == "spend" {
			if n := v.Num("ask_above"); n > 0 {
				return "ask", n, true
			}
		}
		if b, ok := v.Get("allow").(bool); ok && b {
			return "allow", 0, true
		}
	}
	return "", 0, false
}

// overrideFor is the person's stored decision for a unit and action, if there is one.
func (r *Registry) overrideFor(target gateTarget, action string) (string, bool) {
	row := r.svc.Store.one("SELECT decision FROM policy_overrides WHERE unit_id=? AND action=?", target.UnitID, action)
	if row == nil || !contains(gateDecisions, row.Str("decision")) {
		return "", false
	}
	return row.Str("decision"), true
}

// gate decides one action. It is pure: it reads policy and writes nothing. reason explains an
// ask or a deny, and is empty for an allow.
func (r *Registry) gate(act gateActor, target gateTarget, action string) (string, string) {
	decision, reason := gateDefault(action, target.Spends, act.Kind)
	if action == "spend" {
		// Bench's default for spending is the lab-wide unattended caps (lab_spend.go). A spend
		// with an amount goes through gateSpend, which also counts the Unit's daily cap.
		decision, reason, _ = r.labSpendLayer(act, 0)
	}
	// The unit's own policy, when it says anything about this action.
	if u := r.declaredUnit(target.UnitKey, target.UnitID); u != nil {
		if policy := u.Raw.ObjAt("policy"); policy != nil {
			if want, limit, ok := policyWants(policy, action); ok {
				decision = stricter(decision, want)
				if act.Kind != "person" && want != "allow" {
					reason = "The unit's policy says " + want + " for " + action + "."
				}
				_ = limit
			}
		}
	}
	// The person's stored decision replaces both layers.
	overridden := false
	if over, ok := r.overrideFor(target, action); ok {
		decision, reason, overridden = over, "", true
		if over != "allow" {
			reason = "You set " + over + " for " + action + " on this unit."
		}
	}
	// A person who acts in the UI is answering the question by acting.
	if act.Kind == "person" && decision == "ask" {
		return "allow", ""
	}
	// A part that can spend gets at least an ask from anyone but the person, even when the
	// manifest tried to say allow. A decision the person stored replaces every layer, the
	// spending floor included, or "always allow" would not mean what the person answered.
	if !overridden && controlAction(action) && target.Spends && act.Kind != "person" && gateRank(decision) < gateRank("ask") {
		decision, reason = "ask", "This part can spend, so the person approves each start, restart and stop."
	}
	if decision == "allow" {
		reason = ""
	}
	if reason == "" {
		switch decision {
		case "ask":
			reason = "The person must answer " + action + " for this unit."
		case "deny":
			reason = "Bench does not allow " + action + " here."
		}
	}
	return decision, reason
}

// declaredUnit finds the manifest behind a target, when the index still has it.
func (r *Registry) declaredUnit(key, id string) *Unit {
	row := r.svc.Store.one("SELECT key,project_id,slug,declared FROM units WHERE key=? OR id=?", key, id)
	if row == nil {
		return nil
	}
	declared, _ := jsonCol(row.Get("declared")).(*Obj)
	if declared == nil {
		return nil
	}
	u := unitFrom(declared, row.Str("slug"))
	u.ProjectID = row.Str("project_id")
	return u
}

// --- approvals ----------------------------------------------------------------------------------

// askApproval writes an approval and wakes the person, unless the same question is already
// waiting. It reports the approval and whether this call made it.
func (r *Registry) askApproval(act gateActor, target gateTarget, action, reason string) (*Obj, bool) {
	return r.askApprovalWith(act, target, action, reason, "{}")
}

// askApprovalWith is askApproval with the request the action will run, so an approval can carry
// a manifest patch or the details of a takeover.
func (r *Registry) askApprovalWith(act gateActor, target gateTarget, action, reason, request string) (*Obj, bool) {
	pending := r.svc.Store.one(`SELECT id,at,unit_id,unit_name,part,action,actor_kind,actor_id,reason,status
		FROM approvals WHERE unit_id=? AND part=? AND action=? AND actor_kind=? AND actor_id=? AND status='pending'`,
		target.UnitID, target.Part, action, act.Kind, act.ID)
	if pending != nil {
		return pending, false
	}
	if strings.TrimSpace(request) == "" {
		request = "{}"
	}
	at := isoNow()
	res := r.svc.Store.exec(`INSERT INTO approvals(at,unit_id,unit_name,part,action,actor_kind,actor_id,reason,status,request)
		VALUES(?,?,?,?,?,?,?,?, 'pending', ?)`,
		at, target.UnitID, target.UnitName, target.Part, action, act.Kind, act.ID, reason, request)
	id, _ := res.LastInsertId()
	approval := O("id", float64(id), "at", at, "unit_id", target.UnitID, "unit_name", target.UnitName,
		"part", target.Part, "action", action, "actor_kind", act.Kind, "actor_id", act.ID,
		"reason", reason, "status", "pending", "decision", "", "answered_at", "", "answered_by", "", "result", "")

	summary := "The " + act.Kind + " asks to " + action
	if target.Part != "" {
		summary += " " + target.Part
	}
	if target.UnitName != "" {
		summary += " in " + target.UnitName
	}
	summary += "."
	ev := newEvent(target.UnitID, target.Part, "approval.asked", act.Kind, act.ID, summary,
		O("approval", float64(id), "action", action, "reason", reason, "unit", target.UnitName))
	if eid, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(eid))
		r.publish(ev)
	}
	if r.svc.Notifier != nil {
		body := summary
		if reason != "" {
			body += " " + reason
		}
		r.svc.Notifier(O("title", "Bench needs your answer", "body", body,
			"url", "/lab/units/"+target.Slug, "tag", fmt.Sprintf("approval-%d", id)))
	}
	return approval, true
}

// Approvals lists the pending questions, oldest first, and recent answers.
func (r *Registry) Approvals(status string) *Obj {
	where, args := "", []any{}
	if status != "" {
		where, args = "WHERE status=?", []any{status}
	}
	rows := r.svc.Store.all(`SELECT id,at,unit_id,unit_name,part,action,actor_kind,actor_id,reason,
		status,decision,answered_at,answered_by,result FROM approvals `+where+` ORDER BY id DESC LIMIT 200`, args...)
	out := []any{}
	for _, row := range rows {
		out = append(out, approvalFrom(row))
	}
	pending := 0
	for _, row := range r.svc.Store.all("SELECT COUNT(*) AS n FROM approvals WHERE status='pending'") {
		pending = int(row.Num("n"))
	}
	return O("approvals", out, "pending", float64(pending), "at", isoNow())
}

func approvalFrom(row *Obj) *Obj {
	return O("id", row.Get("id"), "at", row.Str("at"), "unit_id", row.Str("unit_id"), "unit_name", row.Str("unit_name"),
		"part", row.Str("part"), "action", row.Str("action"), "actor_kind", row.Str("actor_kind"),
		"actor_id", row.Str("actor_id"), "reason", row.Str("reason"), "status", row.Str("status"),
		"decision", row.Str("decision"), "answered_at", row.Str("answered_at"),
		"answered_by", row.Str("answered_by"), "result", row.Str("result"))
}

// approvalRow reads one approval by id.
func (r *Registry) approvalRow(id int64) *Obj {
	return r.svc.Store.one(`SELECT id,at,unit_id,unit_name,part,action,actor_kind,actor_id,reason,
		status,decision,answered_at,answered_by,result,request FROM approvals WHERE id=?`, id)
}

// AnswerApproval records the person's answer, and runs the action when the answer is allow.
// always stores an override, so the same question does not come back for this unit and action.
func (r *Registry) AnswerApproval(id int64, decision, by string, always bool) (*Obj, error) {
	row := r.approvalRow(id)
	if row == nil {
		return nil, fail(fmt.Sprintf("No approval with id %d", id), 404)
	}
	if row.Str("status") != "pending" {
		return nil, fail("That approval was already answered.", 409)
	}
	if decision != "allow" && decision != "deny" {
		return nil, fail("Answer allow or deny.", 400)
	}
	if by == "" {
		by = "person"
	}
	at := isoNow()
	r.svc.Store.exec("UPDATE approvals SET status=?,decision=?,answered_at=?,answered_by=? WHERE id=?",
		map[string]string{"allow": "allowed", "deny": "denied"}[decision], decision, at, by, id)
	action := row.Str("action")
	if always && decision == "allow" && row.Str("unit_id") != "" {
		r.svc.Store.exec(`INSERT INTO policy_overrides(unit_id,action,decision,scope,at,by) VALUES(?,?,?,?,?,?)
			ON CONFLICT(unit_id,action) DO UPDATE SET decision=excluded.decision,scope=excluded.scope,
			at=excluded.at,by=excluded.by`, row.Str("unit_id"), action, "allow", row.Str("part"), at, by)
	}
	result, err := "", error(nil)
	if decision == "allow" {
		result, err = r.performApproved(row)
	}
	r.svc.Store.exec("UPDATE approvals SET result=? WHERE id=?", result, id)
	summary := "The person allowed " + action
	if decision == "deny" {
		summary = "The person denied " + action
	}
	if row.Str("part") != "" {
		summary += " " + row.Str("part")
	}
	data := O("approval", float64(id), "action", action, "decision", decision, "result", result)
	if always {
		data.Set("always", true)
	}
	if err != nil {
		data.Set("error", err.Error())
	}
	ev := newEvent(row.Str("unit_id"), row.Str("part"), "approval."+decision+"ed", "person", by, summary, data)
	if eid, e := insertEvent(r.svc.Store.DB, nil, ev); e == nil {
		ev.Set("id", float64(eid))
		r.publish(ev)
	}
	out := approvalFrom(r.approvalRow(id))
	if err != nil {
		out.Set("error", err.Error())
	}
	return out, nil
}

// performApproved runs what an approval was about. A control action needs the unit still in the
// index; a manifest change carries its patch in the request.
func (r *Registry) performApproved(row *Obj) (string, error) {
	switch row.Str("action") {
	case "start", "restart", "stop":
		v, err := r.controlByID(row.Str("unit_id"), row.Str("part"), row.Str("action"), personActor())
		if err != nil {
			return "", err
		}
		return "done: " + v.Str("state"), nil
	case "manifest_change":
		patch, _ := ParseJSON(row.Str("request")).(*Obj)
		if patch == nil {
			return "", fmt.Errorf("the approval carries no manifest patch")
		}
		v, err := r.applyPatch(row.Str("unit_id"), patch.Str("patch"), personActor())
		if err != nil {
			return "", err
		}
		return "applied: " + v.Str("commit"), nil
	case "unit_create":
		request, _ := ParseJSON(row.Str("request")).(*Obj)
		if request == nil {
			return "", fmt.Errorf("the approval carries no unit to create")
		}
		c := unitCreateFrom(request)
		c.ID = row.Str("unit_id")
		v, err := r.CreateUnit(c, personActor())
		if err != nil {
			return "", err
		}
		return "created: " + v.Str("commit"), nil
	case "spend":
		return r.spendApproved(row)
	case "takeover":
		request, _ := ParseJSON(row.Str("request")).(*Obj)
		if request == nil {
			return "", fmt.Errorf("the approval carries no takeover request")
		}
		if request.Bool("undo") {
			v, err := r.UndoTakeover(row.Str("unit_id"), "", row.Str("part"), personActor())
			if err != nil {
				return "", err
			}
			return "undone: " + v.Str("commit"), nil
		}
		req := TakeoverRequest{Become: request.ObjAt("become"), Force: request.Bool("force")}
		for _, p := range arr(request.Get("remove_cron")) {
			if s, ok := p.(string); ok {
				req.RemoveCron = append(req.RemoveCron, s)
			}
		}
		for _, p := range arr(request.Get("stop_systemd")) {
			if s, ok := p.(string); ok {
				req.StopSystemd = append(req.StopSystemd, s)
			}
		}
		v, err := r.Takeover(row.Str("unit_id"), "", row.Str("part"), req, personActor())
		if err != nil {
			return "", err
		}
		return "took over: " + v.Str("state"), nil
	}
	return "allowed; the action is run by the caller", nil
}

// StoredOverrides lists what the person has decided, so the Unit page can show it and it can be
// revoked. Revoking deletes the row, and the layers answer again.
func (r *Registry) StoredOverrides(unitID string) []*Obj {
	out := []*Obj{}
	for _, row := range r.svc.Store.all(`SELECT unit_id,action,decision,scope,at,by FROM policy_overrides
		WHERE unit_id=? ORDER BY action`, unitID) {
		out = append(out, O("unit_id", row.Str("unit_id"), "action", row.Str("action"),
			"decision", row.Str("decision"), "scope", row.Str("scope"), "at", row.Str("at"), "by", row.Str("by")))
	}
	return out
}

// RevokeOverride forgets one decision of the person's.
func (r *Registry) RevokeOverride(unitID, action string) {
	r.svc.Store.exec("DELETE FROM policy_overrides WHERE unit_id=? AND action=?", unitID, action)
}

// ApprovalActions names the actions an approval may carry, for the API's error text.
func ApprovalActions() []string {
	out := []string{"start", "restart", "stop", "manifest_change", "unit_create", "takeover", "secret_read", "spend", "send", "delete"}
	sort.Strings(out)
	return out
}
