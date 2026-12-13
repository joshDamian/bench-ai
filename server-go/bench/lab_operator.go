package bench

// Operators (docs/SYSTEMS.md section 14a): an agent that looks after one Unit. Bench wakes it
// on the events the Unit's manifest lists, gives it one session at a time, holds it to the
// Unit's budget or a default rate, and makes sure it writes down what it learned.
//
// Everything the waker decides from is in the database: the open session is a row in
// `sessions`, the rate is counted from `operator.woke` events, the budget from what the
// Unit's sessions cost, and what an operator session still owes (a note) is a row in
// `operator_sessions`. Only the 60-second grouping window is kept in memory; a restart
// inside one minute can at worst send one event as its own message.

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const operatorSchema = `
  -- One row per operator session: what woke it, and what it still owes. episode_from is the
  -- last event id before the current piece of work began (the wake, or the last event sent
  -- into it); acts and notes after it count for that piece of work.
  CREATE TABLE IF NOT EXISTS operator_sessions(session_id TEXT PRIMARY KEY,unit_id TEXT NOT NULL,
    woke_event INTEGER NULL,episode_from INTEGER NOT NULL DEFAULT 0,broken INTEGER NOT NULL DEFAULT 0,
    reminded INTEGER NOT NULL DEFAULT 0,unrecorded INTEGER NOT NULL DEFAULT 0,created_at TEXT NOT NULL);
  CREATE INDEX IF NOT EXISTS operator_sessions_by_unit ON operator_sessions(unit_id);
  -- The last event the waker has read, so events that happen while Bench is down are not lost.
  CREATE TABLE IF NOT EXISTS operator_cursor(id INTEGER PRIMARY KEY CHECK(id=1),last_event INTEGER NOT NULL DEFAULT 0);
`

var (
	// operatorWindow groups events: those within it of the first wake one session.
	operatorWindow = 60 * time.Second
	// With no budget, an operator wakes at most once in operatorEvery and operatorPerDay a day.
	operatorEvery  = 30 * time.Minute
	operatorPerDay = 6
	// operatorCatchUp is how old an event missed while Bench was down may be and still wake.
	operatorCatchUp = 15 * time.Minute
)

// wakeNames maps an event kind to the name a manifest's operator.wake uses.
var wakeNames = map[string]string{
	"promise.broken":       "promise_broken",
	"promise.at_risk":      "promise_at_risk",
	"part.crashed":         "part_crashed",
	"part.failed":          "part_failed",
	"unit.takeover_failed": "takeover_failed",
}

// defaultWake is what an operator wakes on when the manifest says on and lists nothing.
var defaultWake = []string{"promise_broken", "part_crashed"}

var wakeReasons = map[string]string{
	"promise_broken":    "a promise broke",
	"promise_at_risk":   "a promise is at risk",
	"part_crashed":      "a part stopped",
	"part_failed":       "a part failed to start",
	"takeover_failed":   "a takeover failed",
	"dependency_broken": "a Unit it uses broke a promise",
}

type operatorWaker struct {
	r       *Registry
	mu      sync.Mutex // guards groups and stopped
	wakeMu  sync.Mutex // one decision to wake or deliver at a time
	enfMu   sync.Mutex // one note check at a time
	groups  map[string]*wakeGroup
	stopped bool
	stopSub func()
	offTurn func()
}

type wakeGroup struct {
	pending []pendingWake
	timer   *time.Timer
}

type pendingWake struct {
	name string
	ev   *Obj
}

// StartOperators follows the event stream and wakes operators. It is safe to call more than
// once; StopOperators ends it.
func (r *Registry) StartOperators() {
	r.mu.Lock()
	if r.ops != nil {
		r.mu.Unlock()
		return
	}
	w := &operatorWaker{r: r, groups: map[string]*wakeGroup{}}
	r.ops = w
	r.mu.Unlock()

	ch, stop := r.Subscribe()
	w.stopSub = stop
	w.offTurn = r.svc.Runtime.On("turn-done", func(x any) {
		td, ok := x.(TurnDone)
		if !ok || td.Session == nil || td.Session.Str("purpose") != "operator" {
			return
		}
		go w.turnDone(td.Session.Str("id"))
	})
	maxID := w.maxEventID()
	last := w.cursor()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		if last == 0 {
			// The first start: history is not news.
			w.setCursor(maxID)
		} else if last < maxID {
			// Events that happened while Bench was down still wake, if they are recent.
			since := isoTime(time.Now().Add(-operatorCatchUp))
			for _, row := range r.svc.Store.all("SELECT * FROM events WHERE id>? AND id<=? ORDER BY id", last, maxID) {
				if row.Str("at") >= since {
					w.handle(eventOut(row))
				}
			}
			w.setCursor(maxID)
		}
		for ev := range ch {
			if int64(ev.Num("id")) <= maxID {
				continue
			}
			w.handle(ev)
			w.setCursor(int64(ev.Num("id")))
		}
	}()
}

// StopOperators ends the waker. Grouped events not yet sent are dropped; the database still
// holds everything the next start needs.
func (r *Registry) StopOperators() {
	r.mu.Lock()
	w := r.ops
	r.ops = nil
	r.mu.Unlock()
	if w == nil {
		return
	}
	w.mu.Lock()
	w.stopped = true
	for _, g := range w.groups {
		if g.timer != nil {
			g.timer.Stop()
		}
	}
	w.groups = map[string]*wakeGroup{}
	w.mu.Unlock()
	w.offTurn()
	w.stopSub()
}

func (w *operatorWaker) maxEventID() int64 {
	row := w.r.svc.Store.one("SELECT COALESCE(MAX(id),0) AS n FROM events")
	if row == nil {
		return 0
	}
	return int64(row.Num("n"))
}

func (w *operatorWaker) cursor() int64 {
	row := w.r.svc.Store.one("SELECT last_event FROM operator_cursor WHERE id=1")
	if row == nil {
		return 0
	}
	return int64(row.Num("last_event"))
}

func (w *operatorWaker) setCursor(id int64) {
	w.r.svc.Store.exec(`INSERT INTO operator_cursor(id,last_event) VALUES(1,?)
		ON CONFLICT(id) DO UPDATE SET last_event=MAX(last_event,excluded.last_event)`, id)
}

// --- which Units an event wakes -------------------------------------------------------------

// operatorUnitID is the value a Unit's operator events and sessions carry: its id, or its
// key when the manifest has none yet. It is the same value a session stores in unit_id.
func operatorUnitID(v *unitView) string { return firstNonEmpty(v.ID, v.Key) }

func viewFor(views []*unitView, ref string) *unitView {
	if ref == "" {
		return nil
	}
	for _, v := range views {
		if (v.ID != "" && v.ID == ref) || v.Key == ref {
			return v
		}
	}
	return nil
}

// usesUnit says whether v names dep in its `uses` list, by slug or by id.
func usesUnit(v, dep *unitView) bool {
	for _, x := range arr(v.Declared.Get("uses")) {
		s, _ := x.(string)
		if s != "" && (s == dep.Slug || (dep.ID != "" && s == dep.ID)) {
			return true
		}
	}
	return false
}

// operatorWants applies the manifest's rules: a live Unit, not paused, with operator.on, and
// the event in its wake list (or the default list).
func operatorWants(v *unitView, name string) bool {
	if v == nil || v.Stage != "live" || v.Paused != nil {
		return false
	}
	op := v.Declared.ObjAt("operator")
	if op == nil || op.Get("on") != true {
		return false
	}
	list := defaultWake
	if raw := arr(op.Get("wake")); len(raw) > 0 {
		list = nil
		for _, x := range raw {
			if s, ok := x.(string); ok {
				list = append(list, s)
			}
		}
	}
	return contains(list, name)
}

func (w *operatorWaker) handle(ev *Obj) {
	name := wakeNames[ev.Str("kind")]
	if name == "" {
		return
	}
	views := w.r.views()
	if v := viewFor(views, ev.Str("unit_id")); v != nil {
		if operatorWants(v, name) {
			w.consider(v, name, ev)
		}
		if ev.Str("kind") == "promise.broken" {
			for _, other := range views {
				if other != v && usesUnit(other, v) && operatorWants(other, "dependency_broken") {
					w.consider(other, "dependency_broken", ev)
				}
			}
		}
	}
}

// consider acts on the first event for a Unit at once and holds those that follow within the
// window, so they arrive together as one message.
func (w *operatorWaker) consider(v *unitView, name string, ev *Obj) {
	key := operatorUnitID(v)
	w.mu.Lock()
	if w.stopped {
		w.mu.Unlock()
		return
	}
	if g := w.groups[key]; g != nil {
		g.pending = append(g.pending, pendingWake{name, ev})
		w.mu.Unlock()
		return
	}
	g := &wakeGroup{}
	w.groups[key] = g
	w.mu.Unlock()
	w.act(key, []pendingWake{{name, ev}})
	w.arm(key, g)
}

func (w *operatorWaker) arm(key string, g *wakeGroup) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped || w.groups[key] != g {
		return
	}
	g.timer = time.AfterFunc(operatorWindow, func() { w.flush(key, g) })
}

func (w *operatorWaker) flush(key string, g *wakeGroup) {
	w.mu.Lock()
	if w.stopped || w.groups[key] != g {
		w.mu.Unlock()
		return
	}
	pending := g.pending
	if len(pending) == 0 {
		delete(w.groups, key)
		w.mu.Unlock()
		return
	}
	next := &wakeGroup{}
	w.groups[key] = next
	w.mu.Unlock()
	w.act(key, pending)
	w.arm(key, next)
}

// --- waking -------------------------------------------------------------------------------

// act wakes the Unit's operator for these events, or sends them into the session that is
// already open, or records why it did neither.
func (w *operatorWaker) act(key string, pending []pendingWake) {
	w.wakeMu.Lock()
	defer w.wakeMu.Unlock()
	r := w.r
	v := viewFor(r.views(), key)
	if v == nil || len(pending) == 0 {
		return
	}
	// The rules again: the Unit may have been paused or archived inside the window.
	if !operatorWants(v, pending[0].name) {
		return
	}
	first := pending[0].ev
	if open := w.openSession(v); open != "" {
		// What the operator's own tool calls caused, it has already been told by the tool. Sent
		// back in, a failing restart would wake it to restart again, in a loop.
		var keep []pendingWake
		for _, p := range pending {
			if p.ev.Str("actor_kind") != "operator" {
				keep = append(keep, p)
			}
		}
		if len(keep) == 0 {
			return
		}
		if over, why := w.overBudget(v); over {
			w.skipped(v, keep[0], why)
			return
		}
		from := w.maxEventID()
		if _, err := r.svc.Send(open, deliveryMessage(v, keep), SendOpts{}); err != nil {
			w.skipped(v, keep[0], "Bench could not send the event into its open session: "+err.Error())
			return
		}
		broken := 0
		for _, p := range keep {
			if p.name == "promise_broken" {
				broken = 1
			}
		}
		r.svc.Store.exec(`UPDATE operator_sessions SET episode_from=?,broken=?,reminded=0,unrecorded=0 WHERE session_id=?`,
			from, broken, open)
		return
	}

	// A new session. Its cost is held to the budget, or with none to the default rate. What an
	// operator caused itself is always held to the rate, so it cannot wake itself in a loop.
	selfCaused := true
	for _, p := range pending {
		if p.ev.Str("actor_kind") != "operator" {
			selfCaused = false
		}
	}
	budgeted := w.hasBudget(v)
	if budgeted {
		if over, why := w.overBudget(v); over {
			w.skipped(v, pending[0], why)
			return
		}
	}
	if !budgeted || selfCaused {
		if limited, why := w.rateLimited(v); limited {
			w.skipped(v, pending[0], why)
			return
		}
	}
	if ready, why := w.modelReady(); !ready {
		w.skipped(v, pending[0], why)
		return
	}
	s, err := r.svc.CreateSession(O("unitId", key, "title", operatorTitle(first), "prompt", wakeMessage(v, pending),
		"startedBy", "operator", "purpose", "operator", "mode", "default"))
	if err != nil {
		w.skipped(v, pending[0], "Bench could not start its session: "+strings.TrimSuffix(err.Error(), ".")+".")
		return
	}
	sid := s.Str("id")
	names := []any{}
	for _, p := range pending {
		names = append(names, p.name)
	}
	woke := r.recordOperatorEvent(key, "operator.woke",
		fmt.Sprintf("The operator of %s woke: %s.", v.Name, wakeReasons[pending[0].name]),
		O("session", sid, "wake", pending[0].name, "events", eventIDs(pending), "names", names),
		int64(first.Num("id")))
	broken := 0
	for _, p := range pending {
		if p.name == "promise_broken" {
			broken = 1
		}
	}
	r.svc.Store.exec(`INSERT INTO operator_sessions(session_id,unit_id,woke_event,episode_from,broken,created_at)
		VALUES(?,?,?,?,?,?)`, sid, key, nullInt(woke), woke, broken, isoNow())
}

func eventIDs(pending []pendingWake) []any {
	out := []any{}
	for _, p := range pending {
		out = append(out, p.ev.Get("id"))
	}
	return out
}

// openSession is the Unit's operator session that is not archived and not in error, if any.
func (w *operatorWaker) openSession(v *unitView) string {
	ids := []any{operatorUnitID(v)}
	if v.Key != ids[0] {
		ids = append(ids, v.Key)
	}
	row := w.r.svc.Store.one(`SELECT id FROM sessions WHERE purpose='operator' AND archived_at IS NULL
		AND COALESCE(status,'')<>'error' AND unit_id IN (`+placeholders(len(ids))+`) ORDER BY created_at DESC LIMIT 1`, ids...)
	if row == nil {
		return ""
	}
	return row.Str("id")
}

func (w *operatorWaker) hasBudget(v *unitView) bool {
	b := v.Declared.ObjAt("budget")
	return b != nil && (b.Num("money_per_day") > 0 || b.Num("tokens_per_day") > 0)
}

// overBudget says whether the Unit's sessions have spent today what its budget allows.
func (w *operatorWaker) overBudget(v *unitView) (bool, string) {
	b := v.Declared.ObjAt("budget")
	if b == nil {
		return false, ""
	}
	ids := []any{operatorUnitID(v)}
	if v.Key != ids[0] {
		ids = append(ids, v.Key)
	}
	today := w.r.unitSpend(ids).ObjAt("today")
	if m := b.Num("money_per_day"); m > 0 && today.Num("cost") >= m {
		return true, fmt.Sprintf("Its sessions have spent $%.2f today, and its budget is $%.2f a day.", today.Num("cost"), m)
	}
	if t := b.Num("tokens_per_day"); t > 0 && today.Num("tokens") >= t {
		return true, fmt.Sprintf("Its sessions have used %d tokens today, and its budget is %d a day.", int64(today.Num("tokens")), int64(t))
	}
	return false, ""
}

// rateLimited is the default limit for a Unit with no budget: once in 30 minutes, six a day.
func (w *operatorWaker) rateLimited(v *unitView) (bool, string) {
	unitID := operatorUnitID(v)
	recent := w.r.svc.Store.one("SELECT at FROM events WHERE kind='operator.woke' AND unit_id=? AND at>=? ORDER BY id DESC LIMIT 1",
		unitID, isoTime(time.Now().Add(-operatorEvery)))
	if recent != nil {
		return true, fmt.Sprintf("It woke less than %d minutes ago (at %s), and with no budget it wakes at most once in %d minutes.",
			int(operatorEvery.Minutes()), localClock(recent.Str("at")), int(operatorEvery.Minutes()))
	}
	row := w.r.svc.Store.one("SELECT COUNT(*) AS n FROM events WHERE kind='operator.woke' AND unit_id=? AND at>=?",
		unitID, StartOfDay(time.Now()))
	if row != nil && int(row.Num("n")) >= operatorPerDay {
		return true, fmt.Sprintf("It has woken %d times today, the most for a Unit with no budget.", int(row.Num("n")))
	}
	return false, ""
}

// modelReady uses the rule a new session uses: the default provider, else the next ready one.
func (w *operatorWaker) modelReady() (bool, string) {
	svc := w.r.svc
	def := svc.Store.GetProvider(svc.Defaults().Str("providerId"))
	next, why := svc.nextReadyProvider(def)
	if next == nil {
		return false, "No model is ready: no provider is set up."
	}
	if ok, reason := ProviderReady(next); !ok {
		if why == "" {
			why = str(reason)
		}
		return false, fmt.Sprintf("No model is ready: %s: %s.", next.Str("name"), strings.TrimSuffix(why, "."))
	}
	return true, ""
}

func (w *operatorWaker) skipped(v *unitView, p pendingWake, why string) {
	w.r.recordOperatorEvent(operatorUnitID(v), "operator.skipped",
		fmt.Sprintf("The operator of %s did not wake. %s", v.Name, why),
		O("reason", why, "wake", p.name, "event", p.ev.Get("id")), int64(p.ev.Num("id")))
}

// recordOperatorEvent writes and publishes one operator.* event and returns its id.
func (r *Registry) recordOperatorEvent(unitID, kind, summary string, data *Obj, causedBy int64) int64 {
	ev := newEvent(unitID, "", kind, "operator", unitID, summary, data)
	if causedBy > 0 {
		ev.Set("caused_by", float64(causedBy))
	}
	id, err := insertEvent(r.svc.Store.DB, nil, ev)
	if err != nil {
		return 0
	}
	ev.Set("id", float64(id))
	r.publish(ev)
	return id
}

// --- what the operator is told --------------------------------------------------------------

func operatorTitle(ev *Obj) string {
	what := strings.TrimSpace(ev.Str("summary"))
	if what == "" {
		what = ev.Str("kind")
	}
	return "Operator: " + oneLine(what, 72)
}

func eventLine(ev *Obj) string {
	what := strings.TrimSpace(ev.Str("summary"))
	if what == "" {
		what = ev.Str("kind")
	}
	return fmt.Sprintf("%s (event #%v, %s, at %s)", strings.TrimSuffix(what, "."), ev.Get("id"), ev.Str("kind"), ev.Str("at"))
}

const operatorRules = `Rules:
1. Read the runbook first. It is above, under "Its runbook". If there is none, start one with runbook_note.
2. Act only through the Bench tools: unit_get, events_query and part_logs to look; part_control and unit_apply to change something. Each change passes the gate. When the gate asks, the person answers: say what you asked, and do not try another way.
3. Before you stop, record what you found and what you did with runbook_note, even when you changed nothing. Bench checks that you did.`

func wakeMessage(v *unitView, pending []pendingWake) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are the operator of %s. Bench woke you because %s.\n\n", v.Name, wakeReasons[pending[0].name])
	fmt.Fprintf(&b, "What happened: %s.\n", eventLine(pending[0].ev))
	if len(pending) > 1 {
		b.WriteString("Also, within the same minute:\n")
		for _, p := range pending[1:] {
			fmt.Fprintf(&b, "- %s.\n", eventLine(p.ev))
		}
	}
	b.WriteString("\n")
	b.WriteString(operatorRules)
	return b.String()
}

func deliveryMessage(v *unitView, pending []pendingWake) string {
	var b strings.Builder
	fmt.Fprintf(&b, "More happened to %s:\n", v.Name)
	for _, p := range pending {
		fmt.Fprintf(&b, "- %s.\n", eventLine(p.ev))
	}
	b.WriteString("\nLook at it the same way: act through the Bench tools, and record what you found and did with runbook_note.")
	return b.String()
}

const operatorReminder = "Before you stop: record what you found and what you did in the runbook with runbook_note. Write it even if you changed nothing, so the next operator does not start from zero."

// --- authority ----------------------------------------------------------------------------

// sessionActor is who a session's tool calls act as: an operator session acts as the operator
// of its Unit, any other session as an agent with its own id.
func sessionActor(svc *Service, sessionID string) gateActor {
	if s := svc.Store.GetSession(sessionID); s != nil && s.Str("purpose") == "operator" && s.Str("unit_id") != "" {
		return gateActor{Kind: "operator", ID: s.Str("unit_id")}
	}
	return gateActor{Kind: "agent", ID: sessionID}
}

// wokeEvent is the operator.woke event behind a session, for caused_by.
func (r *Registry) wokeEvent(sessionID string) int64 {
	row := r.svc.Store.one("SELECT woke_event FROM operator_sessions WHERE session_id=?", sessionID)
	if row == nil {
		return 0
	}
	return int64(row.Num("woke_event"))
}

// recordOperatorActed writes operator.acted for one gated action an operator session asked for.
func (r *Registry) recordOperatorActed(sessionID string, act gateActor, action, unitRef, part string, res *Obj, err error) {
	name := act.ID
	if v := viewFor(r.views(), act.ID); v != nil {
		name = v.Name
	}
	decision, outcome := "", ""
	data := O("session", sessionID, "action", action, "unit", unitRef, "part", part)
	switch {
	case err != nil:
		decision, outcome = "error", "it failed: "+strings.TrimSuffix(err.Error(), ".")
		data.Set("error", err.Error())
	case res.Str("decision") == "ask":
		decision, outcome = "ask", "it waits for the person's answer"
		if ap := res.ObjAt("approval"); ap != nil {
			data.Set("approval", ap.Get("id"))
		}
	case res.Str("decision") == "deny":
		decision, outcome = "deny", "the gate refused it"
	default:
		decision, outcome = "allow", "done"
		if c := res.Str("commit"); c != "" {
			data.Set("commit", c)
		}
	}
	data.Set("decision", decision)
	what := action
	if part != "" {
		what += " " + part
	}
	r.recordOperatorEvent(act.ID, "operator.acted",
		fmt.Sprintf("The operator of %s asked to %s: %s.", name, what, outcome), data, r.wokeEvent(sessionID))
}

// --- holding the operator to its note ---------------------------------------------------------

// sessionEventCount counts operator events of one kind made for a session after an event id.
func (r *Registry) sessionEventCount(unitID, kind, sessionID string, after int64) int {
	n := 0
	for _, row := range r.svc.Store.all("SELECT data FROM events WHERE kind=? AND unit_id=? AND id>?", kind, unitID, after) {
		if d, _ := jsonCol(row.Get("data")).(*Obj); d != nil && d.Str("session") == sessionID {
			n++
		}
	}
	return n
}

// turnDone runs when an operator session goes idle. If it acted through the gate, or a broken
// promise woke it, and it wrote no note, it is asked once; the second time, Bench records it.
func (w *operatorWaker) turnDone(sessionID string) {
	w.enfMu.Lock()
	defer w.enfMu.Unlock()
	r := w.r
	row := r.svc.Store.one("SELECT * FROM operator_sessions WHERE session_id=?", sessionID)
	if row == nil {
		return
	}
	s := r.svc.Store.GetSession(sessionID)
	if s == nil || truthy(s.Get("archived_at")) {
		return
	}
	unitID, from := row.Str("unit_id"), int64(row.Num("episode_from"))
	acted := r.sessionEventCount(unitID, "operator.acted", sessionID, from) > 0
	broken := row.Num("broken") > 0
	if !acted && !broken {
		return
	}
	if r.sessionEventCount(unitID, "operator.noted", sessionID, from) > 0 {
		return
	}
	switch {
	case row.Num("reminded") == 0:
		r.svc.Store.exec("UPDATE operator_sessions SET reminded=1 WHERE session_id=?", sessionID)
		if _, err := r.svc.Send(sessionID, operatorReminder, SendOpts{}); err != nil {
			// It cannot be asked, so it is as if it was asked and did not answer.
			r.svc.Store.exec("UPDATE operator_sessions SET unrecorded=1 WHERE session_id=?", sessionID)
			w.unrecorded(unitID, sessionID, acted, int64(row.Num("woke_event")), "Bench could not ask it: "+err.Error())
		}
	case row.Num("unrecorded") == 0:
		r.svc.Store.exec("UPDATE operator_sessions SET unrecorded=1 WHERE session_id=?", sessionID)
		w.unrecorded(unitID, sessionID, acted, int64(row.Num("woke_event")), "")
	}
}

func (w *operatorWaker) unrecorded(unitID, sessionID string, acted bool, woke int64, extra string) {
	name := unitID
	if v := viewFor(w.r.views(), unitID); v != nil {
		name = v.Name
	}
	why := "a broken promise woke it"
	if acted {
		why = "it acted through the gate"
	}
	summary := fmt.Sprintf("The operator of %s stopped without a note in the runbook, although %s and Bench asked once.", name, why)
	if extra != "" {
		summary = fmt.Sprintf("The operator of %s stopped without a note in the runbook, although %s. %s", name, why, extra)
	}
	w.r.recordOperatorEvent(unitID, "operator.unrecorded", summary, O("session", sessionID, "acted", acted), woke)
}

// localClock shows a stored time as the server's hour and minute.
func localClock(at string) string {
	t, err := time.Parse("2006-01-02T15:04:05.000Z", at)
	if err != nil {
		return at
	}
	return t.Local().Format("15:04")
}
