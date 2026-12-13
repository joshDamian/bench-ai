package bench

// Job parts (docs/SYSTEMS.md section 14b): a one-off command, such as the 7-day Polymarket
// recorder, that ends on its own. It runs once for each applied fingerprint, to the end, with
// the part's timeout, through the machine's runner (or the worker's, when it is placed on
// one). Its state is done (exit 0) or failed, with the exit code and the last 50 lines of its
// output. It runs again only when its fingerprint changes or a person asks (part_control
// start).
//
// How each run ended is kept in part_runs, so a restart of Bench, or a runner that forgot the
// unit, never makes a job run twice. Agent parts keep their runs in the same table
// (lab_agents.go).

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const partRunSchema = `
  -- The runs of job and agent parts: the last run of each, how it ended, and for an agent when
  -- it runs next. applied is the supervised row's applied time the run belongs to, so a start
  -- the person asks for is a new run of the same fingerprint.
  CREATE TABLE IF NOT EXISTS part_runs(key TEXT PRIMARY KEY,unit_key TEXT NOT NULL DEFAULT '',
    unit_id TEXT NOT NULL DEFAULT '',part TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',applied TEXT NOT NULL DEFAULT '',status TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',exit_code INTEGER NULL,tail TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT '',ended_at TEXT NOT NULL DEFAULT '',next_run TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',runs INTEGER NOT NULL DEFAULT 0,skipped INTEGER NOT NULL DEFAULT 0,
    hold INTEGER NOT NULL DEFAULT 0,updated_at TEXT NOT NULL DEFAULT '');
`

// jobTailLines is how much of a failed job's output its state and event keep.
const jobTailLines = 50

// partRun is one row of part_runs.
type partRun struct {
	key, unitKey, unitID, part, kind, fingerprint, applied, status, detail, tail string
	startedAt, endedAt, nextRun, sessionID                                       string
	exitCode                                                                     *int
	runs, skipped                                                                int
	hold                                                                         bool
}

func (r *Registry) partRun(key string) *partRun {
	row := r.svc.Store.one("SELECT * FROM part_runs WHERE key=?", key)
	if row == nil {
		return nil
	}
	pr := &partRun{key: key, unitKey: row.Str("unit_key"), unitID: row.Str("unit_id"), part: row.Str("part"),
		kind: row.Str("kind"), fingerprint: row.Str("fingerprint"), applied: row.Str("applied"),
		status: row.Str("status"), detail: row.Str("detail"), tail: row.Str("tail"),
		startedAt: row.Str("started_at"), endedAt: row.Str("ended_at"), nextRun: row.Str("next_run"),
		sessionID: row.Str("session_id"), runs: int(row.Num("runs")), skipped: int(row.Num("skipped")),
		hold: row.Num("hold") > 0}
	if row.Get("exit_code") != nil {
		c := int(row.Num("exit_code"))
		pr.exitCode = &c
	}
	return pr
}

func (r *Registry) savePartRun(pr *partRun) {
	var code any
	if pr.exitCode != nil {
		code = *pr.exitCode
	}
	hold := 0
	if pr.hold {
		hold = 1
	}
	r.svc.Store.exec(`INSERT INTO part_runs(key,unit_key,unit_id,part,kind,fingerprint,applied,status,detail,
		exit_code,tail,started_at,ended_at,next_run,session_id,runs,skipped,hold,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET unit_key=excluded.unit_key,unit_id=excluded.unit_id,part=excluded.part,
		kind=excluded.kind,fingerprint=excluded.fingerprint,applied=excluded.applied,status=excluded.status,
		detail=excluded.detail,exit_code=excluded.exit_code,tail=excluded.tail,started_at=excluded.started_at,
		ended_at=excluded.ended_at,next_run=excluded.next_run,session_id=excluded.session_id,runs=excluded.runs,
		skipped=excluded.skipped,hold=excluded.hold,updated_at=excluded.updated_at`,
		pr.key, pr.unitKey, pr.unitID, pr.part, pr.kind, pr.fingerprint, pr.applied, pr.status, pr.detail,
		code, pr.tail, pr.startedAt, pr.endedAt, pr.nextRun, pr.sessionID, pr.runs, pr.skipped, hold, isoNow())
}

// supervisedApplied is the applied time of a part's supervised row.
func (r *Registry) supervisedApplied(key string) string {
	if row := r.svc.Store.one("SELECT applied_at FROM supervised WHERE key=?", key); row != nil {
		return row.Str("applied_at")
	}
	return ""
}

// jobStateObj is a job's state as every part's state is shaped, with how the run ended.
func (pr *partRun) jobStateObj() *Obj {
	st := partState(pr.status, pr.detail, nil)
	if pr.exitCode != nil {
		st.Set("last_exit", float64(*pr.exitCode))
	}
	if pr.startedAt != "" {
		st.Set("started_at", pr.startedAt)
	}
	if pr.endedAt != "" {
		st.Set("ended_at", pr.endedAt)
	}
	if pr.tail != "" {
		st.Set("tail", pr.tail)
	}
	return st
}

// jobBegan records that a new run of a job started (or was sent to its worker).
func (r *Registry) jobBegan(lp *livePart) {
	key := lp.key + "\x1f" + lp.partName
	pr := r.partRun(key)
	if pr == nil {
		pr = &partRun{key: key}
	}
	pr.unitKey, pr.unitID, pr.part, pr.kind = lp.key, firstNonEmpty(lp.unitID, lp.key), lp.partName, "job"
	pr.fingerprint, pr.applied = lp.fingerprint, r.supervisedApplied(key)
	pr.status, pr.detail, pr.exitCode, pr.tail = "running", "Running.", nil, ""
	pr.startedAt, pr.endedAt = isoNow(), ""
	pr.runs++
	r.savePartRun(pr)
}

// jobEnded records how a job's run ended, once, and writes part.done or part.failed. A state
// that repeats an end already recorded writes nothing new.
func (r *Registry) jobEnded(lp *livePart, status, detail string, exit *int, tail string, events *[]*Obj, actorID string) *Obj {
	key := lp.key + "\x1f" + lp.partName
	pr := r.partRun(key)
	if pr == nil {
		pr = &partRun{key: key, unitKey: lp.key, unitID: firstNonEmpty(lp.unitID, lp.key), part: lp.partName, kind: "job",
			fingerprint: lp.fingerprint, applied: r.supervisedApplied(key), startedAt: isoNow(), runs: 1}
	}
	if pr.status == "done" || pr.status == "failed" {
		return pr.jobStateObj()
	}
	pr.status, pr.detail, pr.exitCode, pr.endedAt = status, detail, exit, isoNow()
	pr.tail = ""
	if status == "failed" {
		pr.tail = lastLines(tail, jobTailLines)
	}
	r.savePartRun(pr)
	data := O("detail", detail, "started_at", pr.startedAt, "fingerprint", pr.fingerprint)
	if lp.workerName != "" {
		data.Set("worker", lp.workerName)
	}
	var ev *Obj
	if status == "done" {
		ev = newEvent(firstNonEmpty(lp.unitID, lp.key), lp.partName, "part.done", "supervisor", actorID,
			lp.partName+" ran to the end.", data.Set("exit_code", 0.0))
	} else {
		code := "an unknown code"
		if exit != nil {
			data.Set("exit_code", float64(*exit))
			code = fmt.Sprintf("code %d", *exit)
		}
		data.Set("log", pr.tail)
		ev = newEvent(firstNonEmpty(lp.unitID, lp.key), lp.partName, "part.failed", "supervisor", actorID,
			fmt.Sprintf("%s failed with %s: %s", lp.partName, code, strings.TrimSuffix(detail, ".")), data)
	}
	if events != nil {
		r.recordEvent(events, ev)
	} else {
		r.publishNow(ev)
	}
	return pr.jobStateObj()
}

// lastLines keeps the last n lines of a text.
func lastLines(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func stateExit(st *Obj) *int {
	if st == nil || st.Get("last_exit") == nil {
		return nil
	}
	c := int(st.Num("last_exit"))
	return &c
}

// jobTail reads the last lines of a job's output from its runner.
func (r *Registry) jobTail(runner PartRunner, spec *PartSpec) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	text, err := runner.Logs(ctx, spec, jobTailLines, "")
	if err != nil {
		return ""
	}
	return text
}

// reconcileJob runs a job on this server once for its fingerprint, and records how it ended.
func (r *Registry) reconcileJob(lp *livePart, sup *supervisedRow, runner PartRunner, events *[]*Obj) *Obj {
	spec := lp.spec(runner.Name())
	key := lp.key + "\x1f" + lp.partName
	first := sup == nil || sup.runner != runner.Name() || sup.fingerprint != lp.fingerprint
	if first {
		action := "start"
		if sup != nil {
			action = "restart"
		}
		if decision, reason := r.gate(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), action); decision != "allow" {
			return r.blockPart(lp, action, decision, reason)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		st := runner.Apply(ctx, spec)
		cancel()
		// Whatever happened, this fingerprint has had its run: a job is not tried again
		// every round.
		r.upsertSupervised(lp, runner.Name(), spec.unitName())
		r.jobBegan(lp)
		summary := "Started the job " + lp.partName + " through " + runner.Name() + "."
		if sup != nil {
			summary = "Started the job " + lp.partName + " again: its manifest changed."
		}
		switch st.Str("status") {
		case "up":
			r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.started", "supervisor", r.machine, summary,
				O("runner", runner.Name(), "unit", spec.unitName(), "fingerprint", lp.fingerprint)))
			return st
		case "done", "failed":
			r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.started", "supervisor", r.machine, summary,
				O("runner", runner.Name(), "unit", spec.unitName(), "fingerprint", lp.fingerprint)))
			return r.jobEnded(lp, st.Str("status"), st.Str("detail"), stateExit(st), r.jobTail(runner, spec), events, r.machine)
		}
		return r.jobEnded(lp, "failed", "Could not start: "+st.Str("detail"), nil, "", events, r.machine)
	}
	if pr := r.partRun(key); pr != nil && pr.fingerprint == lp.fingerprint && (pr.status == "done" || pr.status == "failed") {
		return pr.jobStateObj()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	st := runner.Status(ctx, spec)
	cancel()
	switch st.Str("status") {
	case "done", "failed":
		return r.jobEnded(lp, st.Str("status"), st.Str("detail"), stateExit(st), r.jobTail(runner, spec), events, r.machine)
	case "down":
		// The runner has no record of the run (a reboot, or a unit systemd let go of).
		return r.jobEnded(lp, "failed", "The runner has no record of how the run ended: "+st.Str("detail"), nil, "", events, r.machine)
	}
	return st
}

// controlJob starts a job again, or stops it, for a person or an agent the gate allowed.
func (r *Registry) controlJob(lp *livePart, action string, act gateActor) (*Obj, error) {
	runner := r.runnerDo(context.Background())
	spec := lp.spec(runner.Name())
	if lp.workerID != "" {
		out, err := r.controlOnWorker(lp, action, act)
		if err == nil && action != "stop" {
			r.jobBegan(lp)
		}
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var state *Obj
	if action == "stop" {
		state = runner.Stop(ctx, spec)
		r.markHold(lp, spec.unitName(), true)
		r.recordPartEvent(lp, "part.stopped", act, "Stopped the job "+lp.partName+".", O("runner", runner.Name()))
	} else {
		state = runner.Apply(ctx, spec)
		r.upsertSupervised(lp, runner.Name(), spec.unitName())
		r.markHold(lp, spec.unitName(), false)
		r.jobBegan(lp)
		r.recordPartEvent(lp, "part.started", act, "Started the job "+lp.partName+" again, as asked.",
			O("runner", runner.Name(), "unit", spec.unitName()))
		switch state.Str("status") {
		case "done", "failed":
			state = r.jobEnded(lp, state.Str("status"), state.Str("detail"), stateExit(state), r.jobTail(runner, spec), nil, r.machine)
		case "up":
		default:
			state = r.jobEnded(lp, "failed", "Could not start: "+state.Str("detail"), nil, "", nil, r.machine)
		}
	}
	r.writePartStates([]partStateWrite{{key: lp.key, unitID: lp.unitID, unitName: lp.unitName, part: lp.partName, state: placedState(state, lp)}})
	out := O("action", action, "part", lp.partName, "unit", lp.unitName, "decision", "allow",
		"state", state.Str("status"), "detail", state.Str("detail"), "runner", runner.Name())
	if pid := state.Get("pid"); pid != nil {
		out.Set("pid", pid)
	}
	return out, nil
}

// workerJobReport records how a job on a worker ended, from the worker's report.
func (r *Registry) workerJobReport(unitKey, unitID, unitName, part, workerID, workerName string, st *Obj, logTail string) {
	key := unitKey + "\x1f" + part
	pr := r.partRun(key)
	if pr == nil || pr.status != "running" {
		return
	}
	lp := &livePart{key: unitKey, unitID: unitID, unitName: unitName, partName: part, fingerprint: pr.fingerprint,
		workerID: workerID, workerName: workerName}
	r.jobEnded(lp, st.Str("status"), st.Str("detail"), stateExit(st), logTail, nil, workerID)
}

// --- validation --------------------------------------------------------------------------------

// agentWakes are the events an agent part may run on: the names operator.wake uses.
var agentWakes = []string{"promise_broken", "promise_at_risk", "part_crashed", "part_failed", "takeover_failed", "dependency_broken"}

// validateAgentPart holds an agent part to one way of starting: every, cron, or an event
// (wake). on: only pins a part to a machine, so a wake name there is a mistake to name.
func validateAgentPart(pl *problemList, at string, p *UnitPart) {
	if contains(agentWakes, p.On) {
		pl.errorf(at+".on", "on: pins a part to a machine; to start an agent part on an event, write wake: %s", p.On)
	}
	ways := 0
	for _, v := range []string{p.Every, p.Cron, p.Wake} {
		if v != "" {
			ways++
		}
	}
	if ways != 1 {
		pl.errorf(at, "an agent part runs on exactly one of every, cron and wake")
	}
	if p.Wake != "" && !contains(agentWakes, p.Wake) {
		pl.errorf(at+".wake", "an agent part wakes on one of %s", strings.Join(agentWakes, ", "))
	}
}
