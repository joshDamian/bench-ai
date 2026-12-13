package bench

// The supervisor makes what the registry says run where it says (docs/SYSTEMS.md section 5).
// It never starts a process itself: it builds a PartSpec and hands it to the machine's runner.
// Each round reads the index, then reconciles the parts this machine should run: a new live
// part starts, a changed one restarts, a part that stopped is started again, and a part that
// is no longer live here is stopped.
//
// The reconcile is level-triggered. It holds no plan and no queue between rounds, so a Bench
// restart, a manifest change or a machine reboot converges on the next round by itself.

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// livePart is one part this machine should run, as the index declares it this round.
type livePart struct {
	key         string // the unit's row key
	unitID      string
	unitName    string
	slug        string
	partName    string
	kind        string
	run         string
	root        string
	restart     string
	every       string
	cron        string
	fingerprint string
	pinned      string // why no machine can run this part now; empty when it is placed
	spends      bool
	project     string
	timeout     string

	// Placement (lab_workers.go): what the part asks for, and where it was placed this round.
	on         string
	needs      []string
	moveAfter  string
	listen     string
	workerID   string // the worker it runs on; empty for this server
	workerName string
	machine    string // the name of the machine it is placed on, for its state
	workerUp   bool   // the worker it is placed on holds a live link
}

func (lp *livePart) spec(runner string) *PartSpec {
	return &PartSpec{
		UnitKey: lp.key, UnitID: lp.unitID, Slug: lp.slug, Name: lp.partName, Kind: lp.kind,
		Run: lp.run, Root: lp.root, Restart: lp.restart, Every: lp.every, Cron: lp.cron,
		Timeout: lp.timeout, Fingerprint: lp.fingerprint,
	}
}

// partFingerprint says whether the manifest changed the way the part runs. A name change is in
// it as well: the systemd unit name is derived from the part name, so a rename must move it.
//
// The timeout is not in it: parts applied before timeouts were passed to the runner must not
// restart because Bench was upgraded. A changed timeout takes effect at the next apply.
func partFingerprint(lp *livePart) string {
	return Hash(strings.Join([]string{lp.slug, lp.partName, lp.kind, lp.run, lp.root, lp.restart,
		lp.every, lp.cron}, "\x00"))
}

// Supervise reconciles the parts on this machine one round. It is safe to call from several
// places; one round runs at a time.
func (r *Registry) Supervise() {
	if os.Getenv("BENCH_NO_SUPERVISOR") == "1" {
		r.mu.Lock()
		r.superviseErr = "The supervisor is off: BENCH_NO_SUPERVISOR=1."
		r.mu.Unlock()
		return
	}
	r.mu.Lock()
	if r.supervising {
		r.mu.Unlock()
		return
	}
	r.supervising = true
	runner := r.runnerLocked()
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.supervising = false
		r.mu.Unlock()
	}()
	defer func() {
		if v := recover(); v != nil {
			r.mu.Lock()
			r.superviseErr = "The supervisor stopped its round: " + str(v)
			r.mu.Unlock()
		}
	}()

	live, units := r.liveParts()
	r.placeParts(live)
	supervised := r.supervisedRows()
	r.wp.beginRound()
	var events []*Obj
	var states []partStateWrite

	// The parts of the Units a Unit uses are applied before its own (lab_deps.go); within a
	// Unit, parts go in name order.
	rank := unitApplyOrder(units)
	keys := make([]string, 0, len(live))
	for k := range live {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := live[keys[i]], live[keys[j]]
		if rank[a.key] != rank[b.key] {
			return rank[a.key] < rank[b.key]
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		lp := live[k]
		sup := supervised[k]
		st := r.reconcilePart(lp, sup, runner, &events)
		if st != nil {
			st = placedState(st, lp)
			states = append(states, partStateWrite{key: lp.key, unitID: lp.unitID, unitName: lp.unitName, part: lp.partName, state: st})
		}
	}

	// A part that is no longer declared live on this machine is stopped. This covers an
	// archived or draft unit, a removed part, a part that became observed, and a part pinned
	// to another machine.
	stale := make([]string, 0, len(supervised))
	for k := range supervised {
		if _, ok := live[k]; !ok {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		sup := supervised[k]
		if strings.HasPrefix(sup.runner, "worker:") {
			// Its worker stops it when the next list it is sent leaves it out.
			r.deleteSupervised(k)
			ev := newEvent(sup.unitID, sup.part, "part.stopped", "supervisor", r.machine,
				"Stopped "+sup.part+": it is no longer declared live.", O("unit", sup.unitName, "runner", sup.runner))
			r.recordEvent(&events, ev)
			states = append(states, partStateWrite{key: sup.unitKey, unitID: sup.unitID, unitName: sup.unitName,
				part: sup.part, state: partState("down", "Stopped: the part is no longer declared live.", nil)})
			continue
		}
		if sup.runner != runner.Name() {
			// Another machine's runner owns it; this one must not touch it.
			r.deleteSupervised(k)
			continue
		}
		if sup.unitName == "" {
			r.deleteSupervised(k)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		runner.Stop(ctx, &PartSpec{UnitKey: sup.unitKey, UnitID: sup.unitID, Slug: sup.slug, Name: sup.part, Kind: sup.kind})
		cancel()
		r.deleteSupervised(k)
		ev := newEvent(sup.unitID, sup.part, "part.stopped", "supervisor", r.machine,
			"Stopped "+sup.part+": it is no longer declared live here.", O("unit", sup.unitName, "runner", sup.runner))
		r.recordEvent(&events, ev)
		states = append(states, partStateWrite{key: sup.unitKey, unitID: sup.unitID, unitName: sup.unitName,
			part: sup.part, state: partState("down", "Stopped: the part is no longer declared live here.", nil)})
	}

	r.writePartStates(states)
	for _, ev := range events {
		r.publish(ev)
	}
	r.publishWorkerParts(live, units)
	r.mu.Lock()
	r.supervisedAt, r.superviseErr = isoNow(), ""
	r.mu.Unlock()
}

// reconcilePart brings one part to where the manifest says it should be. It returns the state
// to show, or nil when the status the runner gave is already written by someone else.
func (r *Registry) reconcilePart(lp *livePart, sup *supervisedRow, runner PartRunner, events *[]*Obj) *Obj {
	if lp.pinned != "" {
		// No machine can take it now. Say why, then leave it.
		return placedState(partState("unknown", lp.pinned, nil), lp)
	}
	if lp.run == "" {
		return partState("unknown", "The part declares no run command, so Bench cannot start it.", nil)
	}
	if sup != nil && sup.hold {
		// The person stopped this part on purpose. The manifest alone does not undo that.
		return placedState(partState("down", "Stopped by the person.", nil), lp)
	}
	if lp.workerID != "" {
		return r.reconcileWorkerPart(lp, sup, runner, events)
	}
	if lp.kind == "job" {
		return r.reconcileJob(lp, sup, runner, events)
	}
	spec := lp.spec(runner.Name())
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	first := sup == nil || sup.runner != runner.Name() || sup.fingerprint != lp.fingerprint
	action := "start"
	if sup != nil {
		action = "restart"
	}
	if first {
		if decision, reason := r.gate(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), action); decision != "allow" {
			return r.blockPart(lp, action, decision, reason)
		}
		st := runner.Apply(ctx, spec)
		if st.Str("status") == "up" {
			r.upsertSupervised(lp, runner.Name(), spec.unitName())
			summary := "Started " + lp.partName + " through " + runner.Name() + "."
			data := O("runner", runner.Name(), "unit", spec.unitName(), "root", lp.root, "fingerprint", lp.fingerprint)
			if sup != nil {
				summary = "Restarted " + lp.partName + ": its manifest changed."
				data.Set("from_fingerprint", sup.fingerprint)
			}
			r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.started", "supervisor", r.machine, summary, data))
		} else {
			r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.failed", "supervisor", r.machine,
				"Could not start "+lp.partName+": "+st.Str("detail"), O("runner", runner.Name(), "unit", spec.unitName())))
		}
		return st
	}

	// The part is already supervised as declared. Look at it, and start it again only when it
	// is gone and the last attempt is not too recent: systemd restarts a crashing service
	// itself, and a reconcile loop must not fight it.
	st := runner.Status(ctx, spec)
	if st.Str("status") != "down" {
		return st
	}
	if since, ok := parseISO(sup.appliedAt); ok && time.Since(since) < 2*time.Minute {
		return st
	}
	if decision, reason := r.gate(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), "restart"); decision != "allow" {
		return r.blockPart(lp, "restart", decision, reason)
	}
	again := runner.Apply(ctx, spec)
	if again.Str("status") == "up" {
		r.touchSupervised(lp.key)
		r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.restarted", "supervisor", r.machine,
			"Started "+lp.partName+" again: it was not running.", O("runner", runner.Name(), "unit", spec.unitName(),
				"detail", st.Str("detail"))))
	}
	return again
}

// blockPart records the gate's answer for a part the supervisor may not start. An ask also
// writes the approval and wakes the person; a deny only says why.
func (r *Registry) blockPart(lp *livePart, action, decision, reason string) *Obj {
	if decision == "deny" {
		return partState("unknown", "Bench may not "+action+" this part: "+reason, nil)
	}
	approval, made := r.askApproval(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), action, reason)
	detail := "Waiting for the person to approve this."
	if approval != nil && approval.Str("status") == "pending" {
		detail = "Waiting for the person to approve this request."
	}
	if made {
		r.mu.Lock()
		r.supervisedAt = isoNow()
		r.mu.Unlock()
	}
	return partState("unknown", detail, nil)
}

// liveParts reads the index and returns the parts this machine is responsible for, by key.
func (r *Registry) liveParts() (map[string]*livePart, map[string]*Unit) {
	out := map[string]*livePart{}
	units := map[string]*Unit{}
	repos := map[string]string{}
	for _, p := range r.svc.Store.ListProjects() {
		repos[p.Str("id")] = p.Str("path")
	}
	for _, row := range r.svc.Store.all("SELECT key,project_id,slug,declared FROM units") {
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil {
			continue
		}
		key := row.Str("key")
		u := unitFrom(declared, row.Str("slug"))
		u.ProjectID = row.Str("project_id")
		units[key] = u
		if u.Stage != "live" {
			continue
		}
		repo := repos[u.ProjectID]
		root := repo
		if u.Root != "" && repo != "" {
			root = filepath.Join(repo, filepath.FromSlash(u.Root))
		}
		root = strings.TrimSuffix(root, "/")
		for _, p := range u.Parts {
			if p.Kind != "service" && p.Kind != "schedule" && p.Kind != "job" {
				continue
			}
			lp := &livePart{key: key, unitID: u.ID, unitName: u.Name, slug: u.Slug, partName: p.Name,
				kind: p.Kind, run: p.Run, root: root, restart: p.Restart, every: p.Every, cron: p.Cron,
				project: u.ProjectID, spends: p.Spends != ""}
			lp.declare(p)
			lp.fingerprint = partFingerprint(lp)
			out[key+"\x1f"+p.Name] = lp
		}
	}
	return out, units
}

// --- the supervised table --------------------------------------------------------------------

type supervisedRow struct {
	unitKey, unitID, slug, part, kind, runner, unitName, fingerprint, appliedAt string
	hold                                                                        bool
}

func (r *Registry) supervisedRows() map[string]*supervisedRow {
	out := map[string]*supervisedRow{}
	for _, row := range r.svc.Store.all(`SELECT unit_key,unit_id,slug,part,kind,runner,unit_name,
		fingerprint,applied_at,hold FROM supervised`) {
		sup := &supervisedRow{
			unitKey: row.Str("unit_key"), unitID: row.Str("unit_id"), slug: row.Str("slug"),
			part: row.Str("part"), kind: row.Str("kind"), runner: row.Str("runner"),
			unitName: row.Str("unit_name"), fingerprint: row.Str("fingerprint"), appliedAt: row.Str("applied_at"),
			hold: row.Str("hold") == "1",
		}
		out[sup.unitKey+"\x1f"+sup.part] = sup
	}
	return out
}

func (r *Registry) upsertSupervised(lp *livePart, runner, unitName string) {
	r.svc.Store.exec(`INSERT INTO supervised(key,unit_id,unit_key,slug,part,kind,runner,unit_name,
		fingerprint,applied_at) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET unit_id=excluded.unit_id,unit_key=excluded.unit_key,
		slug=excluded.slug,part=excluded.part,kind=excluded.kind,runner=excluded.runner,
		unit_name=excluded.unit_name,fingerprint=excluded.fingerprint,applied_at=excluded.applied_at`,
		lp.key+"\x1f"+lp.partName, lp.unitID, lp.key, lp.slug, lp.partName, lp.kind, runner, unitName,
		lp.fingerprint, isoNow())
}

func (r *Registry) touchSupervised(key string) {
	r.svc.Store.exec("UPDATE supervised SET applied_at=? WHERE key=?", isoNow(), key)
}

func (r *Registry) deleteSupervised(key string) {
	r.svc.Store.exec("DELETE FROM supervised WHERE key=?", key)
}

// supervisedUnitName finds the systemd unit name a part was applied under, for control and logs
// when the part is declared managed.
func (r *Registry) supervisedUnitName(unitKey, part string) string {
	row := r.svc.Store.one("SELECT unit_name FROM supervised WHERE key=?", unitKey+"\x1f"+part)
	if row == nil {
		return ""
	}
	return row.Str("unit_name")
}

// --- state writes ------------------------------------------------------------------------------

// partStateWrite is one part's state to store.
type partStateWrite struct {
	key, unitID, unitName, part string
	state                       *Obj
}

// writePartStates merges part states into unit_state under one lock, so a supervisor round and
// a check round cannot lose each other's parts. The promise half of the row is untouched.
func (r *Registry) writePartStates(items []partStateWrite) {
	if len(items) == 0 {
		return
	}
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	now := isoNow()
	for _, it := range items {
		if it.state == nil {
			continue
		}
		row := r.svc.Store.one("SELECT health,parts,promises FROM unit_state WHERE key=?", it.key)
		health, partsJSON := "unknown", "{}"
		if row != nil {
			health = row.Str("health")
			if row.Str("parts") != "" {
				partsJSON = row.Str("parts")
			}
		}
		parts := ParseJSON(partsJSON)
		partsObj, _ := parts.(*Obj)
		if partsObj == nil {
			partsObj = O()
		}
		prev := partsObj.ObjAt(it.part)
		state := it.state
		state.Set("since", now)
		if prev != nil && prev.Str("status") == state.Str("status") {
			state.Set("since", prev.Str("since"))
		}
		partsObj.Set(it.part, state)
		r.svc.Store.exec(`INSERT INTO unit_state(key,health,parts,promises,checked_at) VALUES(?,?,?,?,?)
			ON CONFLICT(key) DO UPDATE SET parts=excluded.parts,checked_at=excluded.checked_at`,
			it.key, health, string(ToJSON(partsObj)),
			func() string {
				if row != nil {
					return row.Str("promises")
				}
				return "{}"
			}(), now)
	}
}

// recordEvent keeps an event for the caller to insert after its work, or inserts it now when it
// has an id already.
func (r *Registry) recordEvent(list *[]*Obj, ev *Obj) {
	if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(id))
	}
	*list = append(*list, ev)
}
