package bench

// Agent parts (docs/SYSTEMS.md sections 5 and 14b): a Claude run owned by a Unit. It runs on
// `every` or `cron`, or on an event (`wake: <wake name>`, the names operator.wake uses). Each run
// is a session linked to the Unit (`unitId`, started_by `schedule`), so it starts from the
// Unit's runbook, promises and events, with the part's prompt as its first message, the part's
// model when it names one, and the Unit's budget as its cap. A run never overlaps the last one.
//
// Agent parts run inside bench-go, not through a machine's runner: a run is a session, and
// sessions live here. Everything a round decides from is in the database (part_runs: when the
// part runs next, its last run and how it ended), so a restart neither loses a schedule nor
// starts a run early.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"bench/server-go/partrun"
)

// agentTick is how often the agent parts are looked at. A run is due at most this late.
var agentTick = 5 * time.Second

type agentParts struct {
	r       *Registry
	mu      sync.Mutex // one round or one start at a time
	written map[string]string
	stop    chan struct{}
	stopSub func()
	offTurn func()
}

// StartAgents runs the agent parts: a round every agentTick, an event loop for parts that run
// on an event, and a look as soon as a run's session goes idle. It is safe to call more than
// once; StopAgents ends it.
func (r *Registry) StartAgents() {
	r.mu.Lock()
	if r.agents != nil {
		r.mu.Unlock()
		return
	}
	a := &agentParts{r: r, written: map[string]string{}, stop: make(chan struct{})}
	r.agents = a
	r.mu.Unlock()

	ch, stopSub := r.Subscribe()
	a.stopSub = stopSub
	a.offTurn = r.svc.Runtime.On("turn-done", func(x any) {
		td, ok := x.(TurnDone)
		if !ok || td.Session == nil || td.Session.Str("purpose") != "agent" {
			return
		}
		go a.round(time.Now())
	})
	r.wg.Add(2)
	go func() {
		defer r.wg.Done()
		for ev := range ch {
			a.handle(ev)
		}
	}()
	go func() {
		defer r.wg.Done()
		a.round(time.Now())
		t := time.NewTicker(agentTick)
		defer t.Stop()
		for {
			select {
			case <-a.stop:
				return
			case now := <-t.C:
				a.round(now)
			}
		}
	}()
}

// StopAgents ends the agent loop. A run in progress goes on: it is a session.
func (r *Registry) StopAgents() {
	r.mu.Lock()
	a := r.agents
	r.agents = nil
	r.mu.Unlock()
	if a == nil {
		return
	}
	close(a.stop)
	a.offTurn()
	a.stopSub()
}

// agentRunner is the registry's agent loop, or a stand-in that does the same work for a
// caller (a test, or a part_control start) when the loop is not running.
func (r *Registry) agentRunner() *agentParts {
	r.mu.Lock()
	a := r.agents
	r.mu.Unlock()
	if a != nil {
		return a
	}
	return &agentParts{r: r, written: map[string]string{}}
}

// AgentRound looks at every agent part once, now.
func (r *Registry) AgentRound() { r.agentRunner().round(time.Now()) }

func agentFingerprint(slug string, p *UnitPart) string {
	return Hash(strings.Join([]string{slug, p.Name, "agent", p.Prompt, p.Model, p.Every, p.Cron, p.Wake}, "\x00"))
}

// agentNext is when a timed agent part runs after `from`. An event-driven part has no time.
func agentNext(p *UnitPart, from time.Time) time.Time {
	if p.Cron != "" {
		if c, err := partrun.ParseCron(p.Cron); err == nil {
			return c.Next(from)
		}
		return time.Time{}
	}
	if d, ok := parseUnitDuration(p.Every); ok && d > 0 {
		return from.Add(d)
	}
	return time.Time{}
}

// agentFirst is when a part runs first after it is declared or changed. An `every` part runs
// at once, as a schedule does, unless its last run is less than one interval ago; a cron part
// waits for its next time.
func agentFirst(p *UnitPart, now time.Time, lastStart string) time.Time {
	if p.Wake != "" {
		return time.Time{}
	}
	if p.Cron != "" {
		return agentNext(p, now)
	}
	if t, ok := parseISO(lastStart); ok {
		if next := agentNext(p, t); next.After(now) {
			return next
		}
	}
	if agentNext(p, now).IsZero() {
		return time.Time{}
	}
	return now
}

func isoOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return isoTime(t)
}

// round finishes runs whose session ended, starts the timed runs that are due, and writes each
// part's state.
func (a *agentParts) round(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.r
	seen := map[string]bool{}
	var states []partStateWrite
	for _, v := range r.views() {
		if v.Stage != "live" {
			continue
		}
		u := unitFrom(v.Declared, v.Slug)
		for _, p := range u.Parts {
			if p.Kind != "agent" {
				continue
			}
			key := v.Key + "\x1f" + p.Name
			seen[key] = true
			pr := a.sync(v, p, now)
			switch {
			case v.Paused != nil, pr.hold:
			case p.Wake == "":
				if next, ok := parseISO(pr.nextRun); ok && !now.Before(next) {
					pr.nextRun = isoOrEmpty(agentNext(p, now))
					a.trigger(v, u, p, pr, "", nil)
				}
			}
			states = append(states, partStateWrite{key: v.Key, unitID: v.ID, unitName: v.Name, part: p.Name,
				state: agentState(v, p, pr)})
		}
	}
	// A part no longer declared live forgets its schedule; one declared again starts afresh.
	for _, row := range r.svc.Store.all("SELECT key FROM part_runs WHERE kind='agent'") {
		if !seen[row.Str("key")] {
			r.svc.Store.exec("DELETE FROM part_runs WHERE key=?", row.Str("key"))
			delete(a.written, row.Str("key"))
		}
	}
	a.write(states)
}

// write stores the states that changed since this loop last wrote them.
func (a *agentParts) write(states []partStateWrite) {
	var changed []partStateWrite
	for _, s := range states {
		c := s.state.Clone()
		c.Delete("checked_at")
		sig := string(ToJSON(c))
		k := s.key + "\x1f" + s.part
		if a.written[k] != sig {
			a.written[k] = sig
			changed = append(changed, s)
		}
	}
	a.r.writePartStates(changed)
}

// sync loads a part's run row, follows a changed manifest, and finishes a run whose session
// has ended.
func (a *agentParts) sync(v *unitView, p *UnitPart, now time.Time) *partRun {
	r := a.r
	key := v.Key + "\x1f" + p.Name
	fp := agentFingerprint(v.Slug, p)
	pr := r.partRun(key)
	switch {
	case pr == nil:
		pr = &partRun{key: key, unitKey: v.Key, unitID: operatorUnitID(v), part: p.Name, kind: "agent",
			fingerprint: fp, nextRun: isoOrEmpty(agentFirst(p, now, ""))}
		r.savePartRun(pr)
	case pr.fingerprint != fp:
		pr.fingerprint = fp
		pr.nextRun = isoOrEmpty(agentFirst(p, now, pr.startedAt))
		r.savePartRun(pr)
	}
	if pr.status == "running" {
		a.finish(v, p, pr)
	}
	return pr
}

// finish ends the record of a run whose session went idle, ended in error, or is gone.
func (a *agentParts) finish(v *unitView, p *UnitPart, pr *partRun) {
	r := a.r
	s := r.svc.Store.GetSession(pr.sessionID)
	status, detail := "", ""
	switch {
	case s == nil:
		status, detail = "failed", "Its session is gone."
	case truthy(s.Get("archived_at")):
		status, detail = "failed", "Its session was archived before it finished."
	case s.Str("status") == "error":
		status, detail = "failed", "Its session ended in an error: "+firstNonEmpty(s.Str("error"), "no message")+"."
	case s.Str("status") == "idle" && truthy(s.Get("capped")):
		status, detail = "failed", fmt.Sprintf("It stopped at its $%s cap.", jsNum(s.Num("budget")))
	case s.Str("status") == "idle":
		status, detail = "ok", "It ended well."
	default:
		return // running, or waiting for the person
	}
	pr.status, pr.detail, pr.endedAt = status, detail, isoNow()
	r.savePartRun(pr)
	data := O("session", pr.sessionID, "started_at", pr.startedAt, "detail", detail)
	if s != nil {
		data.Set("cost", s.Num("cost"))
	}
	kind, summary := "part.done", "The run of "+p.Name+" ended well."
	if status == "failed" {
		kind, summary = "part.failed", "The run of "+p.Name+" failed: "+strings.TrimSuffix(detail, ".")+"."
	}
	r.publishNow(newEvent(operatorUnitID(v), p.Name, kind, "schedule", operatorUnitID(v), summary, data))
}

// handle starts the runs of the parts that run on this event. What an agent run caused itself
// never starts another run, so a run that fails cannot wake itself in a loop.
func (a *agentParts) handle(ev *Obj) {
	name := wakeNames[ev.Str("kind")]
	if name == "" || ev.Str("actor_kind") == "schedule" {
		return
	}
	r := a.r
	views := r.views()
	v := viewFor(views, ev.Str("unit_id"))
	if v == nil {
		return
	}
	type hit struct {
		v    *unitView
		wake string
	}
	hits := []hit{{v, name}}
	if ev.Str("kind") == "promise.broken" {
		for _, other := range views {
			if other != v && usesUnit(other, v) {
				hits = append(hits, hit{other, "dependency_broken"})
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, h := range hits {
		if h.v.Stage != "live" || h.v.Paused != nil {
			continue
		}
		u := unitFrom(h.v.Declared, h.v.Slug)
		for _, p := range u.Parts {
			if p.Kind != "agent" || p.Wake != h.wake || (h.v == v && p.Name == ev.Str("part")) {
				continue
			}
			pr := a.sync(h.v, p, time.Now())
			if pr.hold {
				continue
			}
			a.trigger(h.v, u, p, pr, h.wake, ev)
			a.write([]partStateWrite{{key: h.v.Key, unitID: h.v.ID, unitName: h.v.Name, part: p.Name, state: agentState(h.v, p, pr)}})
		}
	}
}

// trigger starts one run of an agent part, unless the last run is still going, the Unit's
// budget is spent, or no model is ready. Each refusal is recorded as part.skipped with why;
// a run skipped because the last one still runs is only counted.
func (a *agentParts) trigger(v *unitView, u *Unit, p *UnitPart, pr *partRun, wake string, ev *Obj) {
	r := a.r
	defer r.savePartRun(pr)
	if pr.status == "running" {
		pr.skipped++
		return
	}
	var cause int64
	if ev != nil {
		cause = int64(ev.Num("id"))
	}
	skip := func(why string) {
		pr.detail = "Did not run: " + why
		evt := newEvent(operatorUnitID(v), p.Name, "part.skipped", "schedule", operatorUnitID(v),
			fmt.Sprintf("Did not run %s. %s", p.Name, why), O("reason", why, "wake", wake))
		if cause > 0 {
			evt.Set("caused_by", float64(cause))
		}
		r.publishNow(evt)
	}
	w := &operatorWaker{r: r}
	if over, why := w.overBudget(v); over {
		skip(why)
		return
	}
	// The gate's spending rule: the lab's unattended caps, and the Unit's daily cap.
	if d, why, _ := r.labSpendLayer(gateActor{Kind: "schedule", ID: operatorUnitID(v)}, 0); d == "deny" {
		skip(strings.TrimSuffix(why, ".") + ".")
		return
	}
	if cap := unitDailyCap(u); cap > 0 {
		target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Part: p.Name, Slug: v.Slug}
		if spent := r.unitSpentToday(target); overCap(spent, 0, cap) {
			skip(fmt.Sprintf("%s has spent $%s of its $%s daily cap today.", v.Name, money(spent), jsNum(cap)))
			return
		}
	}
	if ready, why := w.modelReady(); !ready {
		skip(why)
		return
	}
	opts := O("unitId", operatorUnitID(v), "title", agentTitle(v, p), "prompt", agentPrompt(p, wake, ev),
		"startedBy", "schedule", "purpose", "agent", "mode", "default")
	if p.Model != "" {
		provider, model := r.agentModel(p.Model)
		if model == "" {
			skip("No model named " + p.Model + " is set up.")
			return
		}
		opts.Set("providerId", provider).Set("modelId", model)
	}
	if cap := a.runCap(v); cap > 0 {
		opts.Set("budget", cap)
	}
	s, err := r.svc.CreateSession(opts)
	if err != nil {
		pr.status, pr.detail, pr.endedAt = "failed", "Could not start its session: "+strings.TrimSuffix(err.Error(), ".")+".", isoNow()
		evt := newEvent(operatorUnitID(v), p.Name, "part.failed", "schedule", operatorUnitID(v),
			"Could not start a run of "+p.Name+": "+strings.TrimSuffix(err.Error(), ".")+".", O("error", err.Error(), "wake", wake))
		if cause > 0 {
			evt.Set("caused_by", float64(cause))
		}
		r.publishNow(evt)
		return
	}
	pr.sessionID, pr.status, pr.detail = s.Str("id"), "running", "Running."
	pr.startedAt, pr.endedAt = isoNow(), ""
	pr.runs++
	pr.skipped = 0 // the count is of runs skipped while this one goes
	why := "its time came"
	if wake != "" {
		why = wakeReasons[wake]
	}
	if wake == "start" {
		why = "it was asked to"
	}
	evt := newEvent(operatorUnitID(v), p.Name, "part.started", "schedule", operatorUnitID(v),
		fmt.Sprintf("Started a run of %s: %s.", p.Name, why), O("session", s.Str("id"), "wake", wake))
	if cause > 0 {
		evt.Set("caused_by", float64(cause))
	}
	r.publishNow(evt)
}

// runCap is the most one run may spend: the unattended run cap, and never more than what is
// left of the Unit's money budget today.
func (a *agentParts) runCap(v *unitView) float64 {
	r := a.r
	cap := r.svc.Spending().Settings().Num("run_cap")
	if b := v.Declared.ObjAt("budget"); b != nil && b.Num("money_per_day") > 0 {
		ids := []any{operatorUnitID(v)}
		if v.Key != ids[0] {
			ids = append(ids, v.Key)
		}
		left := b.Num("money_per_day") - r.unitSpend(ids).ObjAt("today").Num("cost")
		if left > 0 && (cap <= 0 || left < cap) {
			cap = left
		}
	}
	return cap
}

// agentModel finds the model a part names, by id, name or display name, preferring the
// default provider.
func (r *Registry) agentModel(name string) (string, string) {
	def := r.svc.Defaults().Str("providerId")
	provider, model := "", ""
	for _, m := range r.svc.Store.ListModels("") {
		if m.Str("id") != name && !strings.EqualFold(m.Str("name"), name) && !strings.EqualFold(m.Str("display_name"), name) &&
			m.Str("provider_model_id") != name {
			continue
		}
		if model == "" || m.Str("provider_id") == def {
			provider, model = m.Str("provider_id"), m.Str("id")
		}
	}
	return provider, model
}

func agentTitle(v *unitView, p *UnitPart) string {
	title := p.Name
	if t := v.Declared.ObjAt("parts").ObjAt(p.Name).Str("title"); t != "" {
		title = t
	}
	return v.Name + ": " + title
}

// agentPrompt is the run's first message: the part's prompt, and for a run an event started,
// one line on what happened.
func agentPrompt(p *UnitPart, wake string, ev *Obj) string {
	if ev == nil || wake == "" {
		return p.Prompt
	}
	return p.Prompt + "\n\nBench started this run because " + wakeReasons[wake] + ": " + eventLine(ev) + "."
}

// agentState is the part's state: up while a run goes, idle between runs, down while the
// person holds it or the Unit is paused. The detail says when it last ran and how it ended.
func agentState(v *unitView, p *UnitPart, pr *partRun) *Obj {
	var b strings.Builder
	status := "idle"
	switch {
	case pr.status == "running":
		status = "up"
		fmt.Fprintf(&b, "A run is going, since %s, in session %s.", localClock(pr.startedAt), pr.sessionID)
	case pr.startedAt != "":
		fmt.Fprintf(&b, "Last ran at %s; ", localClock(pr.startedAt))
		if pr.status == "ok" {
			b.WriteString("it ended well.")
		} else {
			b.WriteString("it failed: " + strings.TrimSuffix(pr.detail, ".") + ".")
		}
	default:
		b.WriteString("It has not run yet.")
		if strings.HasPrefix(pr.detail, "Did not run") {
			b.WriteString(" " + pr.detail)
		}
	}
	switch {
	case v.Paused != nil:
		status = map[bool]string{true: "up", false: "down"}[pr.status == "running"]
		b.WriteString(" The unit is paused, so no new run starts.")
	case pr.hold:
		status = map[bool]string{true: "up", false: "down"}[pr.status == "running"]
		b.WriteString(" Stopped by the person: no new run starts.")
	case p.Wake != "":
		b.WriteString(" It runs when " + wakeReasons[p.Wake] + ".")
	case pr.nextRun != "":
		b.WriteString(" Next run at " + localClock(pr.nextRun) + ".")
	}
	if pr.skipped > 0 {
		fmt.Fprintf(&b, " %d run(s) were skipped because the one before had not finished.", pr.skipped)
	}
	st := partState(status, b.String(), nil)
	st.Set("runner", "bench").Set("runs", float64(pr.runs))
	if pr.startedAt != "" {
		st.Set("last_run", pr.startedAt)
	}
	if pr.status == "ok" || pr.status == "failed" {
		st.Set("last_result", pr.status).Set("ended_at", pr.endedAt)
	}
	if pr.nextRun != "" {
		st.Set("next_run", pr.nextRun)
	}
	if pr.sessionID != "" {
		st.Set("session", pr.sessionID)
	}
	return st
}

// controlAgent is part_control on an agent part: start runs it now (never alongside a run that
// is going), stop holds it so no new run starts, restart is a start.
func (r *Registry) controlAgent(v *unitView, u *Unit, p *UnitPart, action string, act gateActor) (*Obj, error) {
	target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Part: p.Name, Slug: v.Slug, Spends: p.Spends != ""}
	decision, reason := r.gate(act, target, action)
	switch decision {
	case "deny":
		return nil, failf(403, "Bench does not allow %s: %s", action, reason)
	case "ask":
		approval, _ := r.askApproval(act, target, action, reason)
		return O("action", action, "part", p.Name, "unit", v.Name, "decision", "ask", "reason", reason, "approval", approval), nil
	}
	a := r.agentRunner()
	a.mu.Lock()
	pr := a.sync(v, p, time.Now())
	if action == "stop" {
		pr.hold = true
		r.savePartRun(pr)
		r.recordPartEvent(&livePart{key: v.Key, unitID: operatorUnitID(v), unitName: v.Name, partName: p.Name},
			"part.stopped", act, "Stopped "+p.Name+": no new run starts until it is started again.", O("runner", "bench"))
	} else {
		pr.hold = false
		if pr.status == "running" {
			r.savePartRun(pr)
			a.mu.Unlock()
			return nil, failf(409, "%s is already running, in session %s. A run never overlaps the last one.", p.Name, pr.sessionID)
		}
		a.trigger(v, u, p, pr, "start", nil)
	}
	a.mu.Unlock()
	st := agentState(v, p, pr)
	r.writePartStates([]partStateWrite{{key: v.Key, unitID: v.ID, unitName: v.Name, part: p.Name, state: st}})
	out := O("action", action, "part", p.Name, "unit", v.Name, "decision", "allow",
		"state", st.Str("status"), "detail", st.Str("detail"), "runner", "bench")
	if pr.sessionID != "" {
		out.Set("session", pr.sessionID)
	}
	return out, nil
}
