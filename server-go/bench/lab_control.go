package bench

// Controlling a part: start, restart, stop, and read its log. Every action passes the gate;
// an ask comes back with an approval rather than doing anything. The supervisor's own round
// and a person's click end in the same runner calls, so there is one way a part changes state.

import (
	"context"
	"strings"
	"time"
)

// controlTarget resolves what an action names: the unit's row, its manifest and its folder.
func (r *Registry) controlTarget(ref, project string) (*unitView, *Unit, string, error) {
	all := r.views()
	var match *unitView
	for _, v := range all {
		if (v.ID != "" && v.ID == ref) || v.Slug == ref || v.Key == ref {
			if project != "" && v.ProjectID != project && !strings.EqualFold(v.ProjectName, project) {
				continue
			}
			if match != nil {
				return nil, nil, "", fail("That name is used more than once. Give ?project= to choose.", 409)
			}
			match = v
		}
	}
	if match == nil {
		return nil, nil, "", fail("No unit named "+ref, 404)
	}
	repo := ""
	for _, p := range r.svc.Store.ListProjects() {
		if p.Str("id") == match.ProjectID {
			repo = p.Str("path")
		}
	}
	u := unitFrom(match.Declared, match.Slug)
	u.ProjectID = match.ProjectID
	return match, u, repo, nil
}

// livePartOf builds the same live part the supervisor would, for one declared part.
func (r *Registry) livePartOf(v *unitView, u *Unit, repo string, p *UnitPart) *livePart {
	root := strings.TrimSuffix(repo, "/")
	if u.Root != "" && repo != "" {
		root = strings.TrimSuffix(repo+"/"+strings.TrimPrefix(u.Root, "/"), "/")
	}
	lp := &livePart{key: v.Key, unitID: v.ID, unitName: v.Name, slug: v.Slug, partName: p.Name, kind: p.Kind,
		run: p.Run, root: root, restart: p.Restart, every: p.Every, cron: p.Cron, project: v.ProjectID,
		spends: p.Spends != ""}
	lp.declare(p)
	lp.fingerprint = partFingerprint(lp)
	r.placementOf(lp)
	return lp
}

// Control runs start, restart or stop on one part, through the gate.
func (r *Registry) Control(ref, project, partName, action string, act gateActor) (*Obj, error) {
	if !controlAction(action) {
		return nil, fail("Action must be start, restart or stop.", 400)
	}
	v, u, repo, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	p := u.part(partName)
	if p == nil {
		return nil, fail("There is no part named "+partName+" in "+u.Name+".", 404)
	}
	if p.Kind == "observed" {
		return nil, failf(409, "%s is an observed part. Bench does not run it; it belongs to what already runs it.", partName)
	}
	if u.Stage != "live" && action != "stop" {
		return nil, failf(409, "%s is %s. Change the unit to live before any part can run.", u.Name, u.Stage)
	}
	if p.Kind == "agent" {
		return r.controlAgent(v, u, p, action, act)
	}
	return r.controlLive(r.livePartOf(v, u, repo, p), p.Spends != "", action, act)
}

// controlByID is Control for a unit id, used when an approval is answered and the caller only
// knows the id.
func (r *Registry) controlByID(unitID, partName, action string, act gateActor) (*Obj, error) {
	v, u, repo, err := r.controlTarget(unitID, "")
	if err != nil {
		return nil, err
	}
	p := u.part(partName)
	if p == nil {
		return nil, fail("There is no part named "+partName+" in "+u.Name+".", 404)
	}
	if p.Kind == "agent" {
		return r.controlAgent(v, u, p, action, act)
	}
	return r.controlLive(r.livePartOf(v, u, repo, p), p.Spends != "", action, act)
}

// controlLive runs one action on a live part after the gate.
func (r *Registry) controlLive(lp *livePart, spends bool, action string, act gateActor) (*Obj, error) {
	target := lp.target(spends)
	decision, reason := r.gate(act, target, action)
	switch decision {
	case "deny":
		return nil, failf(403, "Bench does not allow %s: %s", action, reason)
	case "ask":
		approval, _ := r.askApproval(act, target, action, reason)
		return O("action", action, "part", lp.partName, "unit", lp.unitName, "decision", "ask",
			"reason", reason, "approval", approval), nil
	}
	if lp.pinned != "" {
		return nil, fail("No machine can run "+lp.partName+" now: "+lp.pinned, 409)
	}
	if lp.kind == "job" {
		return r.controlJob(lp, action, act)
	}
	if lp.workerID != "" {
		return r.controlOnWorker(lp, action, act)
	}
	spec := lp.spec(r.runnerName())
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var state *Obj
	switch action {
	case "stop":
		state = r.runnerDo(ctx).Stop(ctx, spec)
		r.markHold(lp, spec.unitName(), true)
		r.recordPartEvent(lp, "part.stopped", act, "Stopped "+lp.partName+".", O("runner", r.runnerName()))
	default:
		state = r.runnerDo(ctx).Apply(ctx, spec)
		if state.Str("status") == "up" {
			r.upsertSupervised(lp, r.runnerName(), spec.unitName())
			r.markHold(lp, spec.unitName(), false)
			kind, summary := "part.started", "Started "+lp.partName
			if action == "restart" {
				kind, summary = "part.restarted", "Restarted "+lp.partName
			}
			r.recordPartEvent(lp, kind, act, summary+" through "+r.runnerName()+".", O("runner", r.runnerName(), "unit", spec.unitName()))
		}
	}
	r.writePartStates([]partStateWrite{{key: lp.key, unitID: lp.unitID, unitName: lp.unitName, part: lp.partName, state: placedState(state, lp)}})
	out := O("action", action, "part", lp.partName, "unit", lp.unitName, "decision", "allow",
		"state", state.Str("status"), "detail", state.Str("detail"), "runner", r.runnerName())
	if pid := state.Get("pid"); pid != nil {
		out.Set("pid", pid)
	}
	return out, nil
}

// markHold says whether the person stopped this part on purpose.
func (r *Registry) markHold(lp *livePart, unitName string, hold bool) {
	flag := ""
	if hold {
		flag = "1"
	}
	r.svc.Store.exec(`INSERT INTO supervised(key,unit_id,unit_key,slug,part,kind,runner,unit_name,
		fingerprint,applied_at,hold) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET hold=excluded.hold`,
		lp.key+"\x1f"+lp.partName, lp.unitID, lp.key, lp.slug, lp.partName, lp.kind, r.runnerName(),
		unitName, lp.fingerprint, isoNow(), flag)
}

func (r *Registry) runnerDo(ctx context.Context) PartRunner {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runnerLocked()
}

func (r *Registry) runnerName() string { return r.runnerDo(context.Background()).Name() }

func (r *Registry) recordPartEvent(lp *livePart, kind string, act gateActor, summary string, data *Obj) {
	ev := newEvent(lp.unitID, lp.partName, kind, act.Kind, act.ID, summary, data)
	if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(id))
		r.publish(ev)
	}
}

// PartLogs reads the part's log from its runner. An observed part has no runner of ours, so it
// says where to look instead of pretending.
func (r *Registry) PartLogs(ref, project, partName string, lines int, since string) (*Obj, error) {
	v, u, repo, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	p := u.part(partName)
	if p == nil {
		return nil, fail("There is no part named "+partName+" in "+u.Name+".", 404)
	}
	if p.Kind == "agent" {
		hint := "An agent part's runs are sessions linked to the unit; it has not run yet."
		if pr := r.partRun(v.Key + "\x1f" + p.Name); pr != nil && pr.sessionID != "" {
			hint = "An agent part's runs are sessions linked to the unit. Its last run is session " + pr.sessionID + "."
		}
		return O("part", p.Name, "unit", u.Name, "logs", "", "hint", hint, "lines", 0), nil
	}
	if p.Kind != "service" && p.Kind != "schedule" && p.Kind != "job" {
		hint := "Bench does not run this part, so it has no log of it."
		switch {
		case p.Match != nil && p.Match.Cron != "":
			hint = "This part runs from cron; its output is in the unit's own log file."
		case p.Match != nil && p.Match.Systemd != "":
			hint = "Read it with journalctl --user -u " + p.Match.Systemd + "."
		}
		return O("part", p.Name, "unit", u.Name, "logs", "", "hint", hint, "lines", 0), nil
	}
	lp := r.livePartOf(v, u, repo, p)
	if lp.workerID != "" {
		return r.workerPartLogs(lp, u.Name, lines, since)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	text, err := r.runnerDo(ctx).Logs(ctx, lp.spec(r.runnerName()), lines, since)
	if err != nil {
		return nil, fail("Could not read the log: "+err.Error(), 502)
	}
	return O("part", p.Name, "unit", u.Name, "runner", r.runnerName(), "logs", text,
		"lines", float64(strings.Count(text, "\n")), "since", since), nil
}
