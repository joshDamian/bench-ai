package bench

// Lab: the registry of Units (docs/SYSTEMS.md sections 4, 6 and 7). Phase 1 is read-only. It
// reads manifests from each project's git at HEAD, keeps observed part and promise state,
// appends events, and answers the REST and agent reads. It never writes to a project.
//
// Everything here is built around one idea: git is the source of truth and this is an index
// of it. The index can be thrown away and built again, and nothing is lost but observation
// state.

import (
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const labSchema = `
  -- An index of the manifests in git, one row per manifest file. key is project_id and the
  -- file's name, so a manifest that is not yet valid (no id) still has a stable row.
  CREATE TABLE IF NOT EXISTS units(key TEXT PRIMARY KEY,project_id TEXT NOT NULL,project_name TEXT NOT NULL,
    path TEXT NOT NULL,slug TEXT NOT NULL,id TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL DEFAULT '',
    stage TEXT NOT NULL DEFAULT '',name TEXT NOT NULL DEFAULT '',purpose TEXT NOT NULL DEFAULT '',
    type TEXT NOT NULL DEFAULT '',area TEXT NOT NULL DEFAULT '',owner TEXT NOT NULL DEFAULT '',
    root TEXT NOT NULL DEFAULT '',commit_sha TEXT NOT NULL DEFAULT '',git_hash TEXT NOT NULL DEFAULT '',
    declared TEXT NOT NULL DEFAULT '{}',manifest TEXT NOT NULL DEFAULT '',
    problems TEXT NOT NULL DEFAULT '[]',indexed_at TEXT NOT NULL DEFAULT '');
  CREATE UNIQUE INDEX IF NOT EXISTS units_by_file ON units(project_id,path);
  CREATE INDEX IF NOT EXISTS units_by_id ON units(id);
  CREATE INDEX IF NOT EXISTS units_by_slug ON units(slug);
  CREATE INDEX IF NOT EXISTS units_by_name ON units(name COLLATE NOCASE);
  -- The type library: project types and the person's own, which have no project.
  CREATE TABLE IF NOT EXISTS unit_types(key TEXT PRIMARY KEY,project_id TEXT NOT NULL DEFAULT '',
    project_name TEXT NOT NULL DEFAULT '',path TEXT NOT NULL,name TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL DEFAULT '',purpose TEXT NOT NULL DEFAULT '',
    declared TEXT NOT NULL DEFAULT '{}',problems TEXT NOT NULL DEFAULT '[]',indexed_at TEXT NOT NULL DEFAULT '');
  CREATE INDEX IF NOT EXISTS types_by_name ON unit_types(name,version);
  -- What was observed, never what was declared: a part's status and a promise's state.
  CREATE TABLE IF NOT EXISTS unit_state(key TEXT PRIMARY KEY,health TEXT NOT NULL DEFAULT 'unknown',
    parts TEXT NOT NULL DEFAULT '{}',promises TEXT NOT NULL DEFAULT '{}',checked_at TEXT NOT NULL DEFAULT '');
  -- Everything that happened. Append-only. unit_id is the ULID when the manifest has one,
  -- and project/path when it does not, so a broken manifest's history is not lost.
  CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,
    unit_id TEXT NOT NULL DEFAULT '',part TEXT NOT NULL DEFAULT '',kind TEXT NOT NULL,
    actor_kind TEXT NOT NULL DEFAULT '',actor_id TEXT NOT NULL DEFAULT '',summary TEXT NOT NULL DEFAULT '',
    data TEXT NOT NULL DEFAULT '{}',caused_by INTEGER NULL);
  CREATE INDEX IF NOT EXISTS events_by_unit ON events(unit_id, at);
  CREATE INDEX IF NOT EXISTS events_by_kind ON events(kind, at);
  CREATE INDEX IF NOT EXISTS events_by_actor ON events(actor_id, at);
  -- The parts the supervisor started on this machine, so it can keep them in line and stop
  -- the ones a manifest no longer declares. A part Bench only watches is not here.
  CREATE TABLE IF NOT EXISTS supervised(key TEXT PRIMARY KEY,unit_id TEXT NOT NULL DEFAULT '',
    unit_key TEXT NOT NULL DEFAULT '',slug TEXT NOT NULL DEFAULT '',part TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT '',runner TEXT NOT NULL DEFAULT '',unit_name TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',applied_at TEXT NOT NULL DEFAULT '',
    hold TEXT NOT NULL DEFAULT '');
  CREATE INDEX IF NOT EXISTS supervised_by_unit ON supervised(unit_key);
  -- Asks that wait for the person. The request is the action to run when the answer is allow.
  CREATE TABLE IF NOT EXISTS approvals(id INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,
    unit_id TEXT NOT NULL DEFAULT '',unit_name TEXT NOT NULL DEFAULT '',part TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,actor_kind TEXT NOT NULL DEFAULT '',actor_id TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',status TEXT NOT NULL DEFAULT 'pending',request TEXT NOT NULL DEFAULT '{}',
    decision TEXT NOT NULL DEFAULT '',answered_at TEXT NOT NULL DEFAULT '',answered_by TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '');
  CREATE INDEX IF NOT EXISTS approvals_by_status ON approvals(status, at);
  CREATE INDEX IF NOT EXISTS approvals_by_unit ON approvals(unit_id, at);
  -- What the person has decided for a unit and an action. An explicit decision by the person
  -- wins over the Bench default and the unit's policy.
  CREATE TABLE IF NOT EXISTS policy_overrides(unit_id TEXT NOT NULL,action TEXT NOT NULL,
    decision TEXT NOT NULL,scope TEXT NOT NULL DEFAULT '',at TEXT NOT NULL,by TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(unit_id,action));
  -- How far a silence promise has read a log. Each byte is read once, so a match found in a
  -- line is not found again on the next check; last_match_at is when a match was last seen,
  -- and it is what the promise's window is measured from.
  CREATE TABLE IF NOT EXISTS check_cursors(key TEXT NOT NULL,promise TEXT NOT NULL,
    path TEXT NOT NULL DEFAULT '',size INTEGER NOT NULL DEFAULT 0,
    last_match_at TEXT NOT NULL DEFAULT '',last_scan_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(key,promise));
`

// Registry keeps the index, the observed state, and the event stream. One is made per
// Service; the server starts its loops once it is ready to serve.
type Registry struct {
	svc *Service

	indexMu sync.Mutex // one index run at a time
	stateMu sync.Mutex // one read-modify-write of unit_state at a time
	mu      sync.Mutex // protects everything below, and sends to subscribers

	started        bool
	stop           chan struct{}
	wg             sync.WaitGroup
	indexEvery     time.Duration
	checkEvery     time.Duration
	superviseEvery time.Duration

	lastIndexAt  string
	lastIndexErr string
	indexProject []*Obj
	checkedAt    string
	checkErr     string
	checking     bool
	supervising  bool
	superviseErr string
	supervisedAt string

	machine string     // this machine's name, for a part's `on:`
	runner  PartRunner // how a part on this machine is run; chosen on first use unless a test sets it
	wp      *workerParts // the parts placed on workers (lab_workers.go)

	subs map[chan *Obj]bool

	ops    *operatorWaker // the operator waker, while it runs (lab_operator.go)
	agents *agentParts    // the agent parts' loop, while it runs (lab_agents.go)

	// Tickets for embedded App origins (lab_app.go). In memory only: a ticket that a restart
	// forgets is a ticket that a restart revokes, which is the safer default.
	appMu      sync.Mutex
	appTickets map[string]*appTicket
	publicHost string // the host an agent's App link should name, set by the server at start
	// appOrigin gives an App its tailnet origin (lab_app_ports.go); "" when the host is not a tailnet name.
	appOrigin func(slug, requestHost string) (string, error)

	// Facts about the machine that many checks share, read at most once in a while.
	tailnet    string
	tailnetAt  time.Time
	crontab    string
	crontabAt  time.Time
	crontabErr string
}

func NewRegistry(svc *Service) *Registry {
	machine, _ := os.Hostname()
	return &Registry{
		svc:            svc,
		indexEvery:     30 * time.Second,
		checkEvery:     10 * time.Second,
		superviseEvery: 15 * time.Second,
		machine:        machine,
		wp:             newWorkerParts(),
		subs:           map[chan *Obj]bool{},
		appTickets:     map[string]*appTicket{},
	}
}

// SetRunner replaces how parts on this machine are run. The server uses systemd; a test uses
// a fake so it never starts a real process.
func (r *Registry) SetRunner(runner PartRunner) {
	r.mu.Lock()
	r.runner = runner
	r.mu.Unlock()
}

// Machine is this server's name, as a part's `on:` may name it.
func (r *Registry) Machine() string { return r.machine }

// Start indexes once and then keeps the index and the observed state current. It is safe to
// call more than once.
func (r *Registry) Start() {
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	r.started = true
	r.stop = make(chan struct{})
	stop := r.stop
	r.mu.Unlock()

	r.IndexAll()
	r.wg.Add(3)
	go r.loop(r.indexEvery, r.IndexAll, stop)
	go r.loop(r.checkEvery, r.CheckDue, stop)
	go r.loop(r.superviseEvery, r.Supervise, stop)
	r.StartNotifications()
	r.StartOperators()
	r.StartAgents()
	// Reconcile once now, so a part declared live starts when Bench does, not 15 seconds later.
	if os.Getenv("BENCH_NO_SUPERVISOR") == "1" {
		r.mu.Lock()
		r.superviseErr = "The supervisor is off: BENCH_NO_SUPERVISOR=1."
		r.mu.Unlock()
	} else {
		r.Supervise()
	}
}

func (r *Registry) loop(every time.Duration, fn func(), stop chan struct{}) {
	defer r.wg.Done()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			fn()
		}
	}
}

func (r *Registry) Stop() {
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return
	}
	r.started = false
	close(r.stop)
	ops := r.ops
	r.mu.Unlock()
	if ops != nil {
		r.StopOperators()
	}
	r.StopAgents()
	r.mu.Lock()
	for ch := range r.subs {
		delete(r.subs, ch)
		close(ch)
	}
	r.mu.Unlock()
	r.wg.Wait()
}

// --- events -------------------------------------------------------------------------------

// insertEvent writes an event, inside tx when one is given, and returns its id. data is
// stored as JSON and kept as an object on the way out.
func insertEvent(db *sql.DB, tx *sql.Tx, ev *Obj) (int64, error) {
	data := ev.Get("data")
	if data == nil {
		data = O()
	}
	q := `INSERT INTO events(at,unit_id,part,kind,actor_kind,actor_id,summary,data,caused_by) VALUES(?,?,?,?,?,?,?,?,?)`
	args := []any{ev.Str("at"), ev.Str("unit_id"), ev.Str("part"), ev.Str("kind"), ev.Str("actor_kind"),
		ev.Str("actor_id"), ev.Str("summary"), string(ToJSON(data)), nullInt(ev.Get("caused_by"))}
	var res sql.Result
	var err error
	if tx != nil {
		res, err = tx.Exec(q, args...)
	} else {
		res, err = db.Exec(q, args...)
	}
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullInt(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case int:
		return x
	case int64:
		return x
	case float64:
		if x == 0 {
			return nil
		}
		return int64(x)
	}
	return nil
}

func newEvent(unitID, part, kind, actorKind, actorID, summary string, data *Obj) *Obj {
	return O("at", isoNow(), "unit_id", unitID, "part", part, "kind", kind, "actor_kind", actorKind,
		"actor_id", actorID, "summary", summary, "data", data, "caused_by", nil)
}

// publish sends an event to every live stream, without ever waiting for one. A stream that
// falls behind can ask for the events after its last id and catch up.
func (r *Registry) publish(ev *Obj) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Subscribe returns a channel of new events and the function that ends the subscription.
func (r *Registry) Subscribe() (chan *Obj, func()) {
	ch := make(chan *Obj, 128)
	r.mu.Lock()
	r.subs[ch] = true
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		if r.subs[ch] {
			delete(r.subs, ch)
			close(ch)
		}
		r.mu.Unlock()
	}
}

// LabEventQuery is what to read from the registry history. The zero value is the newest first page.
type LabEventQuery struct {
	Unit   string // id, slug or project-qualified key
	Kind   string // one kind, a comma-separated list, or a prefix ending in . or *
	Actor  string
	Since  string // an event id, or a time
	Until  string
	Before int64
	Limit  int
}

// Events reads history, newest first, and says how to ask for the next page.
func (r *Registry) Events(q LabEventQuery) *Obj {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	var where []string
	var args []any
	if q.Unit != "" {
		ids := r.unitIdentifiers(q.Unit)
		if len(ids) == 1 {
			where = append(where, "unit_id=?")
			args = append(args, ids[0])
		} else {
			where = append(where, "unit_id IN ("+placeholders(len(ids))+")")
			for _, id := range ids {
				args = append(args, id)
			}
		}
	}
	if q.Actor != "" {
		where = append(where, "actor_id=?")
		args = append(args, q.Actor)
	}
	if q.Kind != "" {
		var or []string
		for _, k := range strings.Split(q.Kind, ",") {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if strings.HasSuffix(k, "*") {
				or = append(or, "kind LIKE ?")
				args = append(args, strings.TrimSuffix(k, "*")+"%")
			} else if strings.HasSuffix(k, ".") {
				or = append(or, "kind LIKE ?")
				args = append(args, k+"%")
			} else {
				or = append(or, "kind=?")
				args = append(args, k)
			}
		}
		if len(or) > 0 {
			where = append(where, "("+strings.Join(or, " OR ")+")")
		}
	}
	if strings.TrimSpace(strings.ReplaceAll(q.Kind, ",", "")) == "" {
		// The events behind the activity and task_log views (history_views.go) are the
		// Activity screen's and the tasks' own; the lab's history shows them when asked by kind.
		where = append(where, "kind NOT GLOB 'task.*' AND kind NOT GLOB 'activity.*'")
	}
	if q.Since != "" {
		if id, ok := intValue(q.Since); ok {
			where = append(where, "id>?")
			args = append(args, id)
		} else {
			where = append(where, "at>?")
			args = append(args, q.Since)
		}
	}
	if q.Until != "" {
		if id, ok := intValue(q.Until); ok {
			where = append(where, "id<=?")
			args = append(args, id)
		} else {
			where = append(where, "at<=?")
			args = append(args, q.Until)
		}
	}
	if q.Before > 0 {
		where = append(where, "id<?")
		args = append(args, q.Before)
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	// Read one more than asked: if it is there, an older page exists, and the page is cut back
	// to the limit. next_before is then never set on the last page.
	rows := r.svc.Store.all("SELECT id,at,unit_id,part,kind,actor_kind,actor_id,summary,data,caused_by FROM events"+clause+
		" ORDER BY id DESC LIMIT ?", append(args, limit+1)...)
	var next any
	if len(rows) > limit {
		next = rows[limit-1].Num("id")
		rows = rows[:limit]
	}
	events := make([]any, 0, len(rows))
	for _, row := range rows {
		events = append(events, eventOut(row))
	}
	return O("events", events, "count", float64(len(events)), "limit", float64(limit), "next_before", next)
}

func placeholders(n int) string {
	if n == 0 {
		return "''"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func intValue(s string) (int64, bool) {
	var n int64
	if s == "" {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int64(c-'0')
	}
	return n, true
}

func eventOut(row *Obj) *Obj {
	data := jsonCol(row.Get("data"))
	if data == nil {
		data = O()
	}
	return O("id", row.Get("id"), "at", row.Str("at"), "unit_id", row.Str("unit_id"), "part", row.Str("part"),
		"kind", row.Str("kind"), "actor_kind", row.Str("actor_kind"), "actor_id", row.Str("actor_id"),
		"summary", row.Str("summary"), "data", data, "caused_by", row.Get("caused_by"))
}

// unitIdentifiers lists the values events may hold for a unit named by id, slug or key:
// the ULID, the key, and the path form used for a manifest with no id.
func (r *Registry) unitIdentifiers(ref string) []string {
	if ref == "" {
		return nil
	}
	out := []string{ref}
	for _, row := range r.svc.Store.all("SELECT key,id FROM units WHERE id=? OR slug=? OR key=?", ref, ref, ref) {
		for _, v := range []string{row.Str("id"), row.Str("key")} {
			if v != "" && !contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// --- registry rows and views ---------------------------------------------------------------

// UnitQuery filters the list.
type UnitQuery struct {
	Kind, Stage, Area, Project, Health, Search, Sort string
}

// unitView is one row plus what was observed, ready to read.
type unitView struct {
	Key, ProjectID, ProjectName, Path, Slug, ID, Kind, Stage, Name, Purpose string
	Type, Area, Owner, Root, Commit, GitHash, IndexedAt                     string
	Declared                                                                *Obj
	// Manifest is the file as git has it, for the Manifest tab. It is not the source of
	// truth the registry works from; Declared is.
	Manifest        string
	Problems        []UnitProblem
	State           string
	Parts, Promises []*Obj
	// Paused is set while the person has paused the System (lab_pause.go).
	Paused *unitPause
	// PausedWith is the System an App was paused together with; SystemPaused is a paused
	// System that uses this App while the App was kept open.
	PausedWith, SystemPaused *unitView
	// WaitingOn is set while the Unit is degraded: the broken Units it uses (lab_deps.go).
	WaitingOn []*unitView
	attention int
}

func (v *unitView) errors() int { return problemErrors(v.Problems) }

// views reads every indexed unit. It is small enough (a lab, not a database of customers)
// that a full read is the simplest honest thing to do.
func (r *Registry) views() []*unitView {
	rows := r.svc.Store.all(`SELECT key,project_id,project_name,path,slug,id,kind,stage,name,purpose,type,area,
		owner,root,commit_sha,git_hash,declared,manifest,problems,indexed_at FROM units`)
	states := r.loadStates()
	pauses := r.loadPauses()
	out := make([]*unitView, 0, len(rows))
	for _, row := range rows {
		v := &unitView{
			Key: row.Str("key"), ProjectID: row.Str("project_id"), ProjectName: row.Str("project_name"),
			Path: row.Str("path"), Slug: row.Str("slug"), ID: row.Str("id"), Kind: row.Str("kind"),
			Stage: row.Str("stage"), Name: row.Str("name"), Purpose: row.Str("purpose"), Type: row.Str("type"),
			Area: row.Str("area"), Owner: row.Str("owner"), Root: row.Str("root"), Commit: row.Str("commit_sha"),
			GitHash: row.Str("git_hash"), IndexedAt: row.Str("indexed_at"),
		}
		v.Manifest = row.Str("manifest")
		v.Declared, _ = jsonCol(row.Get("declared")).(*Obj)
		if v.Declared == nil {
			v.Declared = O()
		}
		for _, p := range arr(jsonCol(row.Get("problems"))) {
			if po, ok := p.(*Obj); ok {
				v.Problems = append(v.Problems, UnitProblem{Path: po.Str("path"), Message: po.Str("message"), Level: po.Str("level")})
			}
		}
		st := states[v.Key]
		if st == nil {
			// A unit that has never been checked still has every declared part and promise,
			// each saying it is unknown.
			st = &unitStateRow{parts: O(), promises: O()}
		}
		v.Parts = assembleParts(v.Declared, st)
		v.Promises, v.State = assemblePromises(v.Declared, st)
		v.attention = attentionOf(v.State, v.errors() > 0, v.Stage)
		if p := pauses[v.Key]; p != nil && v.Stage != "archived" {
			// Paused on purpose: not a fault, and nothing to look at until it is resumed. Its
			// promises are not checked, so their last result is history, not the present: each
			// says paused, with what it last said kept beside it.
			v.Paused, v.State, v.attention = p, "paused", 8
			for _, pr := range v.Promises {
				if st := pr.ObjAt("state"); st != nil {
					pr.Set("state", st.Clone().Set("last", st.Get("state")).Set("state", "paused"))
				}
			}
		}
		out = append(out, v)
	}
	applyDegraded(out)
	applyAppPauses(out)
	return out
}

// applyAppPauses ties each App to its System's pause: the System it was paused with, or, when
// the person kept it open, the paused System that names it in `apps:`.
func applyAppPauses(views []*unitView) {
	byKey := map[string]*unitView{}
	x := newUnitIndex(views)
	for _, v := range views {
		byKey[v.Key] = v
	}
	for _, v := range views {
		if v.Paused != nil && v.Paused.With != "" {
			v.PausedWith = byKey[v.Paused.With]
		}
	}
	for _, sys := range views {
		if sys.Paused == nil || sys.Kind == "app" {
			continue
		}
		for _, a := range objStrings(sys.Declared, "apps") {
			for _, app := range append(append([]*unitView{}, x.byID[a]...), x.bySlug[a]...) {
				if app.Kind == "app" && app.Paused == nil && app.SystemPaused == nil {
					app.SystemPaused = sys
				}
			}
		}
	}
}

type unitStateRow struct {
	health, checkedAt string
	parts, promises   *Obj
}

func (r *Registry) loadStates() map[string]*unitStateRow {
	out := map[string]*unitStateRow{}
	for _, row := range r.svc.Store.all("SELECT key,health,parts,promises,checked_at FROM unit_state") {
		st := &unitStateRow{health: row.Str("health"), checkedAt: row.Str("checked_at")}
		st.parts, _ = jsonCol(row.Get("parts")).(*Obj)
		st.promises, _ = jsonCol(row.Get("promises")).(*Obj)
		if st.parts == nil {
			st.parts = O()
		}
		if st.promises == nil {
			st.promises = O()
		}
		out[row.Str("key")] = st
	}
	return out
}

func assembleParts(declared *Obj, st *unitStateRow) []*Obj {
	raw := declared.ObjAt("parts")
	out := []*Obj{}
	if raw == nil {
		return out
	}
	for _, name := range raw.Keys() {
		po := raw.ObjAt(name)
		o := O("name", name)
		if po != nil {
			for _, k := range po.Keys() {
				if k != "name" {
					o.Set(k, po.Get(k))
				}
			}
		}
		state := st.parts.ObjAt(name)
		if state == nil {
			state = O("status", "unknown", "detail", "Not checked yet.", "pid", nil, "since", "", "checked_at", "")
		}
		o.Set("state", state)
		out = append(out, o)
	}
	return out
}

func assemblePromises(declared *Obj, st *unitStateRow) ([]*Obj, string) {
	raw := declared.ObjAt("promises")
	out := []*Obj{}
	counts := map[string]int{}
	order := []string{"broken", "at_risk", "recovering", "unknown", "kept"}
	if raw != nil {
		for _, name := range raw.Keys() {
			po := raw.ObjAt(name)
			o := O("name", name)
			if po != nil {
				for _, k := range po.Keys() {
					if k != "name" {
						o.Set(k, po.Get(k))
					}
				}
			}
			state := st.promises.ObjAt(name)
			if state == nil {
				state = O("state", "unknown", "since", "", "checked_at", "", "passes", 0, "failures", 0,
					"result", O("status", "", "summary", "Not checked yet.", "facts", O(), "action", ""))
			}
			counts[state.Str("state")]++
			o.Set("state", state)
			out = append(out, o)
		}
	}
	health := "unknown"
	for _, s := range order {
		if counts[s] > 0 {
			health = s
			break
		}
	}
	return out, health
}

// attentionOf orders the home: what is wrong first, what is fine last, archived after all.
func attentionOf(state string, invalid bool, stage string) int {
	if stage == "archived" {
		return 9
	}
	if invalid {
		return 0
	}
	switch state {
	case "broken":
		return 1
	case "degraded":
		// Its own promises may be kept, but something it uses is broken.
		return 2
	case "at_risk":
		return 3
	case "unknown":
		return 4
	case "recovering":
		return 5
	case "kept":
		return 6
	}
	return 4
}

func problemObjs(list []UnitProblem) []any {
	out := make([]any, 0, len(list))
	for _, p := range list {
		out = append(out, p.obj())
	}
	return out
}

func (v *unitView) healthCounts() *Obj {
	c := map[string]int{"kept": 0, "at_risk": 0, "broken": 0, "recovering": 0, "unknown": 0}
	for _, p := range v.Promises {
		c[p.ObjAt("state").Str("state")]++
	}
	partsUp := 0
	for _, p := range v.Parts {
		if p.ObjAt("state").Str("status") == "up" {
			partsUp++
		}
	}
	return O("parts", float64(len(v.Parts)), "parts_up", float64(partsUp), "promises", float64(len(v.Promises)),
		"kept", float64(c["kept"]), "at_risk", float64(c["at_risk"]), "broken", float64(c["broken"]),
		"recovering", float64(c["recovering"]), "unknown", float64(c["unknown"]))
}

func (v *unitView) summary() *Obj {
	return O("id", v.ID, "slug", v.Slug, "key", v.Key, "kind", v.Kind, "stage", v.Stage, "name", v.Name,
		"purpose", v.Purpose, "type", v.Type, "area", v.Area, "owner", v.Owner, "root", v.Root,
		"project", O("id", v.ProjectID, "name", v.ProjectName), "path", v.Path, "commit", v.Commit,
		"git_hash", v.GitHash, "indexed_at", v.IndexedAt, "state", v.State, "valid", v.errors() == 0,
		"attention", float64(v.attention), "problems", problemObjs(v.Problems), "counts", v.healthCounts(),
		"paused", v.pausedObj(), "system_paused", v.systemPausedObj(), "waiting_on", v.waitingOnObj(), "pulse", v.pulse())
}

func (v *unitView) pausedObj() any {
	if v.Paused == nil {
		return nil
	}
	o := O("at", v.Paused.At, "by", v.Paused.By, "reason", v.Paused.Reason)
	if w := v.PausedWith; w != nil {
		o.Set("with", O("id", w.ID, "slug", w.Slug, "name", w.Name))
	}
	return o
}

// systemPausedObj names the paused System an open App belongs to, so the App can say so.
func (v *unitView) systemPausedObj() any {
	w := v.SystemPaused
	if w == nil {
		return nil
	}
	return O("id", w.ID, "slug", w.Slug, "name", w.Name, "at", w.Paused.At, "reason", w.Paused.Reason)
}

// unitIndex resolves references across the whole lab. A slug used in two projects is not
// silently guessed: the resolution reports both.
type unitIndex struct{ byID, bySlug map[string][]*unitView }

func newUnitIndex(views []*unitView) *unitIndex {
	x := &unitIndex{byID: map[string][]*unitView{}, bySlug: map[string][]*unitView{}}
	for _, v := range views {
		if v.ID != "" {
			x.byID[v.ID] = append(x.byID[v.ID], v)
		}
		x.bySlug[v.Slug] = append(x.bySlug[v.Slug], v)
	}
	return x
}

// find returns one match, or nil when there is none or more than one.
func (x *unitIndex) find(ref string, preferProject string) (*unitView, int) {
	var matches []*unitView
	if ulidRe.MatchString(ref) {
		matches = x.byID[ref]
	} else {
		matches = x.bySlug[ref]
	}
	if len(matches) > 1 && preferProject != "" {
		var kept []*unitView
		for _, v := range matches {
			if v.ProjectID == preferProject {
				kept = append(kept, v)
			}
		}
		if len(kept) == 1 {
			matches = kept
		}
	}
	return firstView(matches), len(matches)
}

func firstView(list []*unitView) *unitView {
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

func (v *unitView) refObject(ref string, x *unitIndex) *Obj {
	o := O("ref", ref)
	found, n := x.find(ref, v.ProjectID)
	switch {
	case n == 0:
		o.Set("found", false)
	case found == nil:
		o.Set("found", false)
		o.Set("ambiguous", float64(n))
	default:
		o.Set("found", true).Set("id", found.ID).Set("slug", found.Slug).Set("name", found.Name).
			Set("kind", found.Kind).Set("stage", found.Stage).
			Set("project", O("id", found.ProjectID, "name", found.ProjectName))
	}
	return o
}

func (v *unitView) links(x *unitIndex) *Obj {
	uses := []any{}
	for _, u := range objStrings(v.Declared, "uses") {
		uses = append(uses, v.refObject(u, x))
	}
	apps := []any{}
	for _, a := range objStrings(v.Declared, "apps") {
		apps = append(apps, v.refObject(a, x))
	}
	var owner any
	if v.Owner != "" {
		owner = v.refObject(v.Owner, x)
	}
	return O("uses", uses, "apps", apps, "owner", owner)
}

func (v *unitView) full(x *unitIndex) *Obj {
	o := v.summary()
	o.Set("declared", v.Declared)
	o.Set("manifest", v.Manifest)
	o.Set("parts", v.Parts)
	o.Set("promises", v.Promises)
	o.Set("links", v.links(x))
	return o
}

// Units is the registry, filtered and ordered for attention. With full, every unit carries
// its declared manifest, parts, promises and links; without it, only the summary.
func (r *Registry) Units(q UnitQuery, full bool) *Obj {
	all := r.views()
	x := newUnitIndex(all)
	byHealth := map[string]int{"kept": 0, "at_risk": 0, "broken": 0, "degraded": 0, "recovering": 0, "unknown": 0}
	byKind := map[string]int{"system": 0, "app": 0, "resource": 0}
	byStage := map[string]int{"draft": 0, "live": 0, "archived": 0}
	for _, v := range all {
		byHealth[v.State]++
		byKind[v.Kind]++
		byStage[v.Stage]++
	}
	search := strings.ToLower(strings.TrimSpace(q.Search))
	kept := []*unitView{}
	for _, v := range all {
		if q.Kind != "" && v.Kind != q.Kind {
			continue
		}
		if q.Stage != "" && v.Stage != q.Stage {
			continue
		}
		if q.Area != "" && !strings.EqualFold(v.Area, q.Area) {
			continue
		}
		if q.Health != "" && v.State != q.Health {
			continue
		}
		if q.Project != "" && v.ProjectID != q.Project && !strings.EqualFold(v.ProjectName, q.Project) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(v.Name+" "+v.Slug+" "+v.Purpose+" "+v.Area), search) {
			continue
		}
		kept = append(kept, v)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if q.Sort != "name" && a.attention != b.attention {
			return a.attention < b.attention
		}
		if !strings.EqualFold(a.Area, b.Area) {
			return strings.ToLower(a.Area) < strings.ToLower(b.Area)
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	units := make([]any, 0, len(kept))
	for _, v := range kept {
		if full {
			units = append(units, v.full(x))
		} else {
			units = append(units, v.summary())
		}
	}
	return O("units", units, "count", float64(len(units)), "counts", O(
		"total", float64(len(all)),
		"health", O("kept", float64(byHealth["kept"]), "at_risk", float64(byHealth["at_risk"]),
			"broken", float64(byHealth["broken"]), "degraded", float64(byHealth["degraded"]),
			"recovering", float64(byHealth["recovering"]),
			"unknown", float64(byHealth["unknown"])),
		"kind", O("system", float64(byKind["system"]), "app", float64(byKind["app"]), "resource", float64(byKind["resource"])),
		"stage", O("draft", float64(byStage["draft"]), "live", float64(byStage["live"]), "archived", float64(byStage["archived"]))),
		"index", r.Meta(), "spend", r.LabSpend())
}

// Unit reads one unit by id or slug. An unknown unit is 404; a name used in more than one
// project is 409, naming the projects, rather than a guess.
func (r *Registry) Unit(ref, project string) (*Obj, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, fail("Name a unit by id or slug", 400)
	}
	all := r.views()
	var matches []*unitView
	for _, v := range all {
		if (v.ID != "" && v.ID == ref) || v.Slug == ref || v.Key == ref {
			if project != "" && v.ProjectID != project && !strings.EqualFold(v.ProjectName, project) {
				continue
			}
			matches = append(matches, v)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fail("No unit named "+ref, 404)
	case 1:
		return matches[0].full(newUnitIndex(all)), nil
	}
	var names []string
	for _, v := range matches {
		names = append(names, v.ProjectName)
	}
	return nil, failf(409, "%s is used in more than one project: %s. Give ?project= to choose.", ref, strings.Join(sortedUnique(names), ", "))
}

// Types is the type library, project types and the person's own together.
func (r *Registry) Types(kind string) *Obj {
	rows := r.svc.Store.all(`SELECT key,project_id,project_name,path,name,version,kind,purpose,declared,problems,indexed_at
		FROM unit_types`)
	list := []any{}
	for _, row := range rows {
		if kind != "" && row.Str("kind") != kind {
			continue
		}
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		problems := problemsOf(jsonCol(row.Get("problems")))
		list = append(list, O("name", row.Str("name"), "version", row.Str("version"),
			"ref", row.Str("name")+"@"+row.Str("version"), "kind", row.Str("kind"),
			"purpose", row.Str("purpose"), "project", O("id", row.Str("project_id"), "name", row.Str("project_name")),
			"path", row.Str("path"), "indexed_at", row.Str("indexed_at"),
			"valid", problemErrors(problems) == 0,
			"problems", problemObjs(problems), "declared", declared))
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].(*Obj), list[j].(*Obj)
		if !strings.EqualFold(a.Str("name"), b.Str("name")) {
			return strings.ToLower(a.Str("name")) < strings.ToLower(b.Str("name"))
		}
		av, _ := strconv.Atoi(a.Str("version"))
		bv, _ := strconv.Atoi(b.Str("version"))
		return av < bv
	})
	return O("types", list, "count", float64(len(list)), "index", r.Meta())
}

func problemsOf(v any) []UnitProblem {
	var out []UnitProblem
	for _, p := range arr(v) {
		if po, ok := p.(*Obj); ok {
			out = append(out, UnitProblem{Path: po.Str("path"), Message: po.Str("message"), Level: po.Str("level")})
		}
	}
	return out
}

// Meta says when the index last ran and how each project fared.
func (r *Registry) Meta() *Obj {
	r.mu.Lock()
	defer r.mu.Unlock()
	projects := make([]any, 0, len(r.indexProject))
	for _, p := range r.indexProject {
		projects = append(projects, p)
	}
	return O("at", r.lastIndexAt, "every_seconds", float64(r.indexEvery/time.Second), "error", r.lastIndexErr,
		"projects", projects, "checked_at", r.checkedAt, "check_every_seconds", float64(r.checkEvery/time.Second),
		"check_error", r.checkErr, "machine", r.machine, "runner", r.runnerLocked().Name(),
		"supervised_at", r.supervisedAt, "supervise_every_seconds", float64(r.superviseEvery/time.Second),
		"supervise_error", r.superviseErr, "supervising", r.supervising)
}

// --- the person's own types ------------------------------------------------------------------

// globalTypesDir is the type library shared by every project: ~/.bench/types.
func globalTypesDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".bench", "types")
}

// unitKey is a row's key: the project and the file. It never depends on the declared id, so a
// manifest stays the same row while its id is being fixed.
func unitKey(projectID, file string) string { return projectID + "\x1f" + file }
