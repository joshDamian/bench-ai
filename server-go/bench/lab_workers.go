package bench

// Parts on workers (docs/SYSTEMS.md sections 5 and 14a). The registry decides where each part
// runs: a part pinned with `on:` runs on that machine, a part with `needs:` runs on a
// connected worker with every label, and anything else runs on this server. A placed part
// stays where it is, and moves only when the part sets `move_after` and its machine has been
// gone that long.
//
// The server sends each worker the full list of parts placed on it (`parts`), on link and on
// every change; the worker runs them with its own runner and reports each part's state
// (`part_state`) and each check's result (`check_result`). The server records both as it
// records its own parts and checks: the same events, the same hysteresis. The gate still
// decides every start and restart here, before a part is put in a worker's list.

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"bench/server-go/partrun"
)

const placementSchema = `
  -- Where each part placed on a worker runs. A part on this server has no row. gone_since is
  -- when its worker was last seen to go, for move_after. spec is the last spec put in the
  -- worker's list, so a change the gate has not allowed yet leaves the old one running.
  CREATE TABLE IF NOT EXISTS placements(key TEXT PRIMARY KEY,unit_key TEXT NOT NULL DEFAULT '',
    part TEXT NOT NULL DEFAULT '',worker_id TEXT NOT NULL DEFAULT '',placed_at TEXT NOT NULL DEFAULT '',
    gone_since TEXT NOT NULL DEFAULT '',spec TEXT NOT NULL DEFAULT '');
  CREATE INDEX IF NOT EXISTS placements_by_worker ON placements(worker_id);
`

// workerParts is what the registry holds in memory about parts on workers.
type workerParts struct {
	mu       sync.Mutex
	next     map[string][]partrun.Spec // this round's lists, by worker id
	specs    map[string][]partrun.Spec // the lists from the last round
	checks   map[string][]*Obj         // the checks each worker runs
	remote   map[string]string         // key\x1fpromise -> the worker that checks it
	sent     map[string]string         // worker id -> hash of the last list it was sent
	reported map[string]*Obj           // key\x1fpart -> the last state its worker reported
	// ready is set after the first full round. Until then no list is sent: an empty list sent
	// to a worker that links before the first round would tell it to stop everything.
	ready bool
}

func newWorkerParts() *workerParts {
	return &workerParts{next: map[string][]partrun.Spec{}, specs: map[string][]partrun.Spec{},
		checks: map[string][]*Obj{}, remote: map[string]string{}, sent: map[string]string{}, reported: map[string]*Obj{}}
}

func (wp *workerParts) beginRound() {
	wp.mu.Lock()
	wp.next = map[string][]partrun.Spec{}
	wp.mu.Unlock()
}

func (wp *workerParts) add(workerID string, s partrun.Spec) {
	wp.mu.Lock()
	wp.next[workerID] = append(wp.next[workerID], s)
	wp.mu.Unlock()
}

func (wp *workerParts) lastReported(key string) *Obj {
	wp.mu.Lock()
	defer wp.mu.Unlock()
	return wp.reported[key]
}

// checkedOn is the worker that checks a promise, or "" when this server does.
func (wp *workerParts) checkedOn(key, promise string) string {
	wp.mu.Lock()
	defer wp.mu.Unlock()
	return wp.remote[key+"\x1f"+promise]
}

// runnerLocked is the runner for parts on this server, chosen on first use: systemd where the
// user has one, launchd on a Mac, the native runner elsewhere. Callers hold r.mu.
func (r *Registry) runnerLocked() PartRunner {
	if r.runner == nil {
		r.runner = newMachineRunner(runtime.GOOS, os.Getenv("BENCH_RUNNER"), r.svc.Root, partrun.SystemdUserWorks)
	}
	return r.runner
}

// declare copies what placement reads from the manifest.
func (lp *livePart) declare(p *UnitPart) {
	lp.on, lp.needs, lp.moveAfter = strings.TrimSpace(p.On), p.Needs, p.MoveAfter
	lp.listen, lp.timeout = p.Listen, p.Timeout
}

// placedState says in a part's state where it is placed.
func placedState(st *Obj, lp *livePart) *Obj {
	if st == nil {
		return nil
	}
	if lp.machine != "" {
		st.Set("machine", lp.machine)
	}
	if lp.workerID != "" {
		st.Set("worker_id", lp.workerID)
	}
	return st
}

// --- placement ---------------------------------------------------------------------------------

type workerInfo struct {
	id, name string
	online   bool
	labels   map[string]bool
	// runsParts: the worker said in its hello which runner it runs parts with. An older worker
	// does not, and is never given a part.
	runsParts bool
}

func (w *workerInfo) has(needs []string) bool {
	for _, n := range needs {
		if !w.labels[strings.ToLower(strings.TrimSpace(n))] {
			return false
		}
	}
	return true
}

// workerInfos is every enrolled worker, in a stable order: by name, then id.
func (r *Registry) workerInfos() []*workerInfo {
	var out []*workerInfo
	for _, w := range r.svc.Workers().List() {
		wi := &workerInfo{id: w.Str("id"), name: w.Str("name"), online: truthy(w.Get("online")), labels: map[string]bool{},
			runsParts: w.Str("supervisor") != ""}
		for _, l := range arr(w.Get("labels")) {
			wi.labels[strings.ToLower(str(l))] = true
		}
		out = append(out, wi)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].id < out[j].id
	})
	return out
}

// placeParts decides where each live part runs this round, and forgets the placement of a
// part that is no longer live.
func (r *Registry) placeParts(live map[string]*livePart) {
	infos := r.workerInfos()
	rows := map[string]*Obj{}
	for _, row := range r.svc.Store.all("SELECT key,worker_id,placed_at,gone_since FROM placements") {
		rows[row.Str("key")] = row
	}
	keys := make([]string, 0, len(live))
	for k := range live {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	now := time.Now()
	for _, k := range keys {
		r.placeOne(live[k], rows[k], infos, now)
		delete(rows, k)
	}
	for k := range rows {
		r.svc.Store.exec("DELETE FROM placements WHERE key=?", k)
	}
}

// placementOf places one part the way the supervisor would, for an action on it.
func (r *Registry) placementOf(lp *livePart) {
	row := r.svc.Store.one("SELECT key,worker_id,placed_at,gone_since FROM placements WHERE key=?", lp.key+"\x1f"+lp.partName)
	r.placeOne(lp, row, r.workerInfos(), time.Now())
}

// placeOne sets where one part runs, and records it.
func (r *Registry) placeOne(lp *livePart, prev *Obj, infos []*workerInfo, now time.Time) {
	key := lp.key + "\x1f" + lp.partName
	lp.machine, lp.workerID, lp.workerName, lp.workerUp, lp.pinned = r.machine, "", "", false, ""
	onServer := func() {
		if prev != nil {
			r.svc.Store.exec("DELETE FROM placements WHERE key=?", key)
		}
	}
	byID := func(id string) *workerInfo {
		for _, w := range infos {
			if w.id == id {
				return w
			}
		}
		return nil
	}
	candidate := func(skip string) *workerInfo {
		for _, w := range infos {
			if w.online && w.runsParts && w.id != skip && w.has(lp.needs) {
				return w
			}
		}
		return nil
	}

	if lp.on != "" {
		if strings.EqualFold(lp.on, r.machine) || strings.EqualFold(lp.on, "server") {
			onServer()
			return
		}
		for _, w := range infos {
			if strings.EqualFold(w.name, lp.on) {
				if w.online && !w.runsParts {
					lp.pinned = "Pinned to " + w.name + ", but its worker is too old to run parts. Update it on that machine: get the latest Bench source, run \"go build -o ~/bin/bench-worker ./cmd/bench-worker\" in server-go, then restart the worker."
					onServer()
					return
				}
				r.setPlaced(lp, w, prev, now)
				return
			}
		}
		lp.pinned = "Pinned to " + lp.on + ", but no machine of that name is enrolled. This server is " + r.machine + "."
		onServer()
		return
	}
	if len(lp.needs) == 0 {
		onServer()
		return
	}
	if prev != nil {
		if w := byID(prev.Str("worker_id")); w != nil && w.has(lp.needs) {
			if !w.online {
				gone, ok := parseISO(prev.Str("gone_since"))
				if !ok {
					gone = now
				}
				if d, ok := parseUnitDuration(lp.moveAfter); ok && d > 0 && now.Sub(gone) >= d {
					if c := candidate(w.id); c != nil {
						r.setPlaced(lp, c, prev, now)
						r.publishNow(newEvent(lp.unitID, lp.partName, "part.moved", "supervisor", r.machine,
							"Moved "+lp.partName+" from "+w.name+" to "+c.name+": "+w.name+" was gone for longer than "+lp.moveAfter+".",
							O("from", w.name, "from_id", w.id, "to", c.name, "to_id", c.id, "move_after", lp.moveAfter)))
						return
					}
				}
			}
			// A placed part stays where it is.
			r.setPlaced(lp, w, prev, now)
			return
		}
	}
	if c := candidate(""); c != nil {
		r.setPlaced(lp, c, prev, now)
		return
	}
	lp.pinned = "No connected worker has every label it needs: " + strings.Join(lp.needs, ", ") + "."
	onServer()
}

func (r *Registry) setPlaced(lp *livePart, w *workerInfo, prev *Obj, now time.Time) {
	lp.workerID, lp.workerName, lp.machine, lp.workerUp = w.id, w.name, w.name, w.online
	placedAt, gone := isoTime(now), ""
	if prev != nil && prev.Str("worker_id") == w.id {
		placedAt = prev.Str("placed_at")
		gone = prev.Str("gone_since")
	}
	if w.online {
		gone = ""
	} else if gone == "" {
		gone = isoTime(now)
	}
	if prev != nil && prev.Str("worker_id") == w.id && prev.Str("placed_at") == placedAt && prev.Str("gone_since") == gone {
		return
	}
	r.svc.Store.exec(`INSERT INTO placements(key,unit_key,part,worker_id,placed_at,gone_since) VALUES(?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET unit_key=excluded.unit_key,part=excluded.part,worker_id=excluded.worker_id,
		placed_at=excluded.placed_at,gone_since=excluded.gone_since`,
		lp.key+"\x1f"+lp.partName, lp.key, lp.partName, w.id, placedAt, gone)
}

func (r *Registry) publishNow(ev *Obj) {
	if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(id))
		r.publish(ev)
	}
}

// --- the supervisor's part ---------------------------------------------------------------------

// reconcileWorkerPart puts a part placed on a worker into that worker's list, after the gate.
// It returns the state to show, or nil when the worker's own reports are the state.
func (r *Registry) reconcileWorkerPart(lp *livePart, sup *supervisedRow, local PartRunner, events *[]*Obj) *Obj {
	runnerName := "worker:" + lp.workerID
	key := lp.key + "\x1f" + lp.partName
	spec := lp.spec(runnerName)
	if sup != nil && sup.runner == local.Name() && sup.unitName != "" {
		// It ran on this server before it was placed on the worker; it must not run twice.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		local.Stop(ctx, spec)
		cancel()
		r.deleteSupervised(key)
		r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.stopped", "supervisor", r.machine,
			"Stopped "+lp.partName+" on this server: it is placed on "+lp.workerName+" now.",
			O("runner", local.Name(), "worker", lp.workerName)))
		sup = nil
	}
	if !lp.workerUp {
		if sup == nil || sup.runner != runnerName {
			return partState("unknown", "Placed on "+lp.workerName+", which is not connected. It starts when "+lp.workerName+" links.", nil)
		}
		// It stays in the worker's list, so the list sent when the worker links again does not
		// tell it to stop what it runs. A changed manifest waits for the gate, after the link.
		if sup.fingerprint == lp.fingerprint {
			r.addWorkerSpec(lp, key)
		} else {
			r.addStoredSpec(lp.workerID, key)
		}
		return partState("unknown", lp.workerName+" is not connected, so Bench cannot see this part.", nil)
	}
	var blocked *Obj
	first := sup == nil || sup.runner != runnerName || sup.fingerprint != lp.fingerprint
	if first {
		action := "start"
		if sup != nil && sup.runner == runnerName {
			action = "restart"
		}
		if decision, reason := r.gate(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), action); decision != "allow" {
			if action == "restart" {
				r.addStoredSpec(lp.workerID, key) // the old version keeps running until the answer
			}
			return r.blockPart(lp, action, decision, reason)
		}
		r.upsertSupervised(lp, runnerName, spec.unitName())
		if lp.kind == "job" {
			r.jobBegan(lp)
		}
		summary := "Sent " + lp.partName + " to " + lp.workerName + " to run."
		if action == "restart" {
			summary = "Sent the changed " + lp.partName + " to " + lp.workerName + ": its manifest changed."
		}
		r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.placed", "supervisor", r.machine, summary,
			O("worker", lp.workerName, "worker_id", lp.workerID, "fingerprint", lp.fingerprint)))
	} else if last := r.wp.lastReported(key); last != nil && last.Str("status") == "down" && lp.kind != "job" {
		// The worker's runner restarts a service by its policy. Like the supervisor here, Bench
		// asks for a start again only when the part stays down, and not too often.
		if since, ok := parseISO(sup.appliedAt); !ok || time.Since(since) >= 2*time.Minute {
			if decision, reason := r.gate(gateActor{Kind: "supervisor", ID: r.machine}, lp.target(lp.spends), "restart"); decision != "allow" {
				blocked = r.blockPart(lp, "restart", decision, reason)
			} else {
				r.touchSupervised(key)
				r.recordEvent(events, newEvent(lp.unitID, lp.partName, "part.restarted", "supervisor", r.machine,
					"Asked "+lp.workerName+" to start "+lp.partName+" again: it was not running.",
					O("worker", lp.workerName, "detail", last.Str("detail"))))
			}
		}
	}
	r.addWorkerSpec(lp, key)
	if blocked != nil {
		return blocked
	}
	if r.wp.lastReported(key) != nil {
		return nil
	}
	return partState("unknown", "Sent to "+lp.workerName+"; waiting for its first report.", nil)
}

// addWorkerSpec puts the part in its worker's list for this round.
func (r *Registry) addWorkerSpec(lp *livePart, key string) {
	applied := ""
	if row := r.svc.Store.one("SELECT applied_at FROM supervised WHERE key=?", key); row != nil {
		applied = row.Str("applied_at")
	}
	s := partrun.Spec{UnitKey: lp.key, UnitID: lp.unitID, Slug: lp.slug, Name: lp.partName,
		Kind: lp.kind, Run: lp.run, Root: lp.root, Restart: lp.restart, Every: lp.every, Cron: lp.cron,
		Timeout: lp.timeout, Listen: lp.listen, Fingerprint: lp.fingerprint, Applied: applied}
	raw, _ := json.Marshal(s)
	r.svc.Store.exec("UPDATE placements SET spec=? WHERE key=? AND spec<>?", string(raw), key, string(raw))
	r.wp.add(lp.workerID, s)
}

// addStoredSpec puts the last spec the worker was given back in its list.
func (r *Registry) addStoredSpec(workerID, key string) {
	row := r.svc.Store.one("SELECT spec FROM placements WHERE key=? AND worker_id=?", key, workerID)
	if row == nil || row.Str("spec") == "" {
		return
	}
	var s partrun.Spec
	if json.Unmarshal([]byte(row.Str("spec")), &s) == nil {
		r.wp.add(workerID, s)
	}
}

// publishWorkerParts works out which promises each worker checks, and sends each connected
// worker its list when it changed.
func (r *Registry) publishWorkerParts(live map[string]*livePart, units map[string]*Unit) {
	repos := map[string]string{}
	for _, p := range r.svc.Store.ListProjects() {
		repos[p.Str("id")] = p.Str("path")
	}
	paused := r.loadPauses()
	remote := map[string]string{}
	checks := map[string][]*Obj{}
	keys := make([]string, 0, len(units))
	for k := range units {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		u := units[key]
		if u.Stage != "live" || paused[key] != nil || len(u.Promises) == 0 {
			continue
		}
		// Which worker runs each part of the unit; a check that names no part goes to the
		// worker only when every part Bench runs for the unit is on that one worker.
		on := map[string]string{}
		listen := O()
		same, mixed := "", false
		for _, p := range u.Parts {
			if p.Listen != "" {
				listen.Set(p.Name, p.Listen)
			}
			lp := live[key+"\x1f"+p.Name]
			if lp == nil {
				continue
			}
			on[p.Name] = lp.workerID
			if same == "" && !mixed {
				same = lp.workerID
			}
			if lp.workerID != same {
				mixed = true
			}
		}
		if mixed {
			same = ""
		}
		for _, pr := range u.Promises {
			if !contains(checkKinds, pr.Check.Kind) {
				continue
			}
			wid := same
			if name := partOf(pr); name != "" {
				wid = on[name]
			}
			if wid == "" {
				continue
			}
			every := pr.Every
			if every == "" {
				every = pr.Check.Every
			}
			remote[key+"\x1f"+pr.Name] = wid
			checks[wid] = append(checks[wid], O("unit_key", key, "slug", u.Slug, "promise", pr.Name,
				"kind", pr.Check.Kind, "arg", pr.Check.Arg, "every", every, "repo", repos[u.ProjectID],
				"part", partOf(pr), "listen", listen))
		}
	}
	r.wp.mu.Lock()
	for id := range r.wp.specs {
		if _, ok := r.wp.next[id]; !ok {
			r.wp.next[id] = nil // it had parts and has none now: it must be told
		}
	}
	for id := range checks {
		if _, ok := r.wp.next[id]; !ok {
			r.wp.next[id] = nil
		}
	}
	r.wp.specs, r.wp.checks, r.wp.remote = r.wp.next, checks, remote
	r.wp.next = map[string][]partrun.Spec{}
	r.wp.ready = true
	ids := make([]string, 0, len(r.wp.specs))
	for id := range r.wp.specs {
		ids = append(ids, id)
	}
	r.wp.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		r.sendWorkerParts(id, false)
	}
}

// workerMessage is the `parts` message for one worker.
func (r *Registry) workerMessage(id string) *Obj {
	r.wp.mu.Lock()
	defer r.wp.mu.Unlock()
	parts := []any{}
	for _, s := range r.wp.specs[id] {
		raw, _ := json.Marshal(s)
		parts = append(parts, ParseJSON(string(raw)))
	}
	checks := []any{}
	for _, c := range r.wp.checks[id] {
		checks = append(checks, c)
	}
	return O("type", "parts", "parts", parts, "checks", checks)
}

// sendWorkerParts sends a worker its list when it changed, or always when force is set.
func (r *Registry) sendWorkerParts(id string, force bool) {
	msg := r.workerMessage(id)
	hash := Hash(string(ToJSON(msg)))
	r.wp.mu.Lock()
	same, ready := r.wp.sent[id] == hash, r.wp.ready
	r.wp.mu.Unlock()
	if !ready || (same && !force) {
		return
	}
	if w := r.svc.Workers().Worker(id); w == nil || w.Str("supervisor") == "" {
		return // an older worker cannot read a list of parts
	}
	if err := r.svc.Workers().Send(id, msg); err != nil {
		return
	}
	r.wp.mu.Lock()
	r.wp.sent[id] = hash
	r.wp.mu.Unlock()
}

// --- the link ---------------------------------------------------------------------------------

// WorkerLinked sends a worker that just said hello the parts placed on it, and reconciles
// again, since a part that needs its labels may be waiting for it.
func (r *Registry) WorkerLinked(id string) {
	r.svc.Store.exec("UPDATE placements SET gone_since='' WHERE worker_id=?", id)
	r.sendWorkerParts(id, true)
	go r.Supervise()
}

// WorkerGone marks the parts on a worker that has gone as unknown: Bench cannot see them.
func (r *Registry) WorkerGone(id, name string) {
	r.wp.mu.Lock()
	delete(r.wp.sent, id)
	r.wp.mu.Unlock()
	now := isoNow()
	r.svc.Store.exec("UPDATE placements SET gone_since=? WHERE worker_id=? AND gone_since=''", now, id)
	var states []partStateWrite
	for _, row := range r.svc.Store.all("SELECT unit_key,part FROM placements WHERE worker_id=?", id) {
		u := r.svc.Store.one("SELECT id,name FROM units WHERE key=?", row.Str("unit_key"))
		if u == nil {
			continue
		}
		if name == "" {
			name = "Its worker"
		}
		st := partState("unknown", name+" is not connected, so Bench cannot see this part.", nil)
		st.Set("machine", name).Set("worker_id", id)
		states = append(states, partStateWrite{key: row.Str("unit_key"), unitID: u.Str("id"), unitName: u.Str("name"),
			part: row.Str("part"), state: st})
	}
	r.writePartStates(states)
}

// WorkerMessage records what a worker reports about its parts and checks. A worker speaks
// only for the parts placed on it and the checks given to it.
func (r *Registry) WorkerMessage(id string, msg *Obj) {
	switch msg.Str("type") {
	case "part_state":
		r.recordWorkerStates(id, objs(msg.Get("parts")))
	case "check_result":
		r.recordWorkerChecks(id, objs(msg.Get("results")))
	}
}

func (r *Registry) recordWorkerStates(workerID string, items []*Obj) {
	var states []partStateWrite
	var events []*Obj
	name := ""
	if w := r.svc.Workers().Worker(workerID); w != nil {
		name = w.Str("name")
	}
	for _, it := range items {
		unitKey, part := it.Str("unit_key"), it.Str("part")
		key := unitKey + "\x1f" + part
		row := r.svc.Store.one("SELECT worker_id FROM placements WHERE key=?", key)
		if row == nil || row.Str("worker_id") != workerID {
			continue
		}
		u := r.svc.Store.one("SELECT id,name FROM units WHERE key=?", unitKey)
		if u == nil {
			continue
		}
		status := it.Str("status")
		if status != "up" && status != "down" && status != "done" && status != "failed" {
			status = "unknown"
		}
		var pid any
		if n := it.Num("pid"); n > 0 {
			pid = n
		}
		st := partState(status, it.Str("detail"), pid)
		if it.Has("last_exit") && it.Get("last_exit") != nil {
			st.Set("last_exit", it.Num("last_exit"))
		}
		st.Set("machine", name).Set("worker_id", workerID).Set("runner", it.Str("runner"))

		was := ""
		if last := r.wp.lastReported(key); last != nil {
			was = last.Str("status")
		} else if s := r.loadStates()[unitKey]; s != nil {
			if ps := s.parts.ObjAt(part); ps != nil && ps.Str("status") != "unknown" {
				was = ps.Str("status")
			}
		}
		unitID := u.Str("id")
		if unitID == "" {
			unitID = unitKey
		}
		switch {
		case status == "up" && was != "up":
			events = append(events, newEvent(unitID, part, "part.started", "supervisor", workerID,
				part+" is running on "+name+".", O("worker", name, "runner", it.Str("runner"), "pid", pid, "detail", it.Str("detail"))))
		case status == "down" && was == "up":
			data := O("worker", name, "runner", it.Str("runner"), "detail", it.Str("detail"))
			if it.Has("last_exit") {
				data.Set("last_exit", it.Get("last_exit"))
			}
			if logTail := it.Str("log"); logTail != "" {
				data.Set("log", logTail)
			}
			events = append(events, newEvent(unitID, part, "part.crashed", "supervisor", workerID,
				part+" stopped on "+name+": "+it.Str("detail"), data))
		}
		if status == "done" || status == "failed" {
			// A job on the worker ended: recorded once, with its last lines.
			r.workerJobReport(unitKey, unitID, u.Str("name"), part, workerID, name, st, it.Str("log"))
			if pr := r.partRun(key); pr != nil && pr.tail != "" {
				st.Set("tail", pr.tail)
			}
		}
		r.wp.mu.Lock()
		r.wp.reported[key] = st.Clone()
		r.wp.mu.Unlock()
		states = append(states, partStateWrite{key: unitKey, unitID: unitID, unitName: u.Str("name"), part: part, state: st})
	}
	r.writePartStates(states)
	for _, ev := range events {
		r.publishNow(ev)
	}
}

func (r *Registry) recordWorkerChecks(workerID string, items []*Obj) {
	rows := []*Obj{}
	seen := map[string]bool{}
	byKey := map[string][]*checkItem{}
	line := map[string]*Obj{}
	for _, it := range items {
		key, name := it.Str("unit_key"), it.Str("promise")
		if r.wp.checkedOn(key, name) != workerID {
			continue
		}
		res := it.ObjAt("result")
		if res == nil {
			continue
		}
		status := res.Str("status")
		if status != "ok" && status != "warn" && status != "fail" {
			continue
		}
		row := r.svc.Store.one("SELECT key,project_id,project_name,slug,declared FROM units WHERE key=?", key)
		if row == nil {
			continue
		}
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil {
			continue
		}
		u := unitFrom(declared, row.Str("slug"))
		var promise *UnitPromise
		for _, p := range u.Promises {
			if p.Name == name {
				promise = p
			}
		}
		if promise == nil {
			continue
		}
		if !seen[key] {
			seen[key] = true
			rows = append(rows, row)
		}
		facts := res.ObjAt("facts")
		if facts == nil {
			facts = O()
		}
		byKey[key] = append(byKey[key], &checkItem{key: key, unit: u, promise: promise})
		line[key+"\x1f"+name] = O("status", status, "summary", res.Str("summary"), "facts", facts, "action", res.Str("action"))
	}
	if len(byKey) > 0 {
		r.recordChecks(rows, nil, byKey, line, nil, nil)
	}
}

// --- control and logs --------------------------------------------------------------------------

// controlOnWorker starts, restarts or stops a part placed on a worker. The gate has allowed it.
// The worker is told through its list, so the change is the same as one the supervisor makes.
func (r *Registry) controlOnWorker(lp *livePart, action string, act gateActor) (*Obj, error) {
	runnerName := "worker:" + lp.workerID
	unitName := lp.spec(runnerName).unitName()
	var state *Obj
	switch action {
	case "stop":
		r.markHold(lp, unitName, true)
		r.recordPartEvent(lp, "part.stopped", act, "Stopped "+lp.partName+" on "+lp.workerName+".", O("runner", runnerName))
		state = partState("down", "Stopped by the person; "+lp.workerName+" is told to stop it.", nil)
	default:
		r.upsertSupervised(lp, runnerName, unitName) // a new applied time makes the worker apply it again
		r.markHold(lp, unitName, false)
		kind, summary := "part.started", "Asked "+lp.workerName+" to start "+lp.partName+"."
		if action == "restart" {
			kind, summary = "part.restarted", "Asked "+lp.workerName+" to restart "+lp.partName+"."
		}
		r.recordPartEvent(lp, kind, act, summary, O("runner", runnerName, "worker", lp.workerName))
		state = partState("unknown", "Sent to "+lp.workerName+"; waiting for its report.", nil)
	}
	r.writePartStates([]partStateWrite{{key: lp.key, unitID: lp.unitID, unitName: lp.unitName, part: lp.partName, state: placedState(state, lp)}})
	r.Supervise()
	return O("action", action, "part", lp.partName, "unit", lp.unitName, "decision", "allow",
		"state", state.Str("status"), "detail", state.Str("detail"), "runner", runnerName, "machine", lp.workerName), nil
}

// workerPartLogs asks the worker for the tail of a part's log.
func (r *Registry) workerPartLogs(lp *livePart, unitName string, lines int, since string) (*Obj, error) {
	if !lp.workerUp {
		return nil, fail(lp.workerName+" is not connected, so its log cannot be read now.", 503)
	}
	reply, err := r.svc.Workers().Ask(lp.workerID, O("type", "part_logs", "unit_key", lp.key, "part", lp.partName,
		"lines", float64(lines), "since", since), 20*time.Second)
	if err != nil {
		return nil, fail("Could not read the log from "+lp.workerName+": "+err.Error(), 502)
	}
	if e := reply.Str("error"); e != "" {
		return nil, fail("Could not read the log from "+lp.workerName+": "+e, 502)
	}
	text := reply.Str("logs")
	return O("part", lp.partName, "unit", unitName, "runner", "worker:"+lp.workerID, "machine", lp.workerName,
		"logs", text, "lines", float64(strings.Count(text, "\n")), "since", since), nil
}
