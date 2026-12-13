package bench

// Dependencies (docs/SYSTEMS.md sections 9 and 14b). A Unit's `uses` has three effects:
//
//   - Impact. A live Unit that uses a Unit whose state is broken shows `degraded`, with the
//     names of the Units it waits on. One unit.degraded event is written for each dependent
//     when that starts, and one unit.recovered when it ends. The dependent's own broken
//     promise always wins: a Unit that is broken itself says broken, not degraded.
//   - Order. In each round the supervisor applies the parts of the Units a Unit uses before
//     its own. The Units of a cycle are applied in name order; the cycle itself is a problem
//     on each of them (lab_index.go), not a hang.
//   - Safety. Archiving a Unit that a live Unit uses is refused, naming the Units that use it.

import (
	"sort"
	"strings"
	"sync"
)

const depsSchema = `
  CREATE TABLE IF NOT EXISTS unit_degraded(key TEXT PRIMARY KEY,unit_id TEXT NOT NULL DEFAULT '',
    waiting_on TEXT NOT NULL DEFAULT '[]',since TEXT NOT NULL,event_id INTEGER);
`

// degradedMu keeps two callers from writing the same unit.degraded or unit.recovered twice.
var degradedMu sync.Mutex

// applyDegraded marks each live, unpaused Unit that uses a broken Unit as degraded. It reads
// the states the views already hold, from a set taken first, so the result does not depend
// on the order of the list: degraded does not spread to the Units that use a degraded Unit,
// because only a broken promise is a fault, and the Unit that broke is the one to look at.
//
// A Unit whose own promise is broken keeps saying broken, but still carries what it waits
// on: the wait has not ended, it is only outranked, so no unit.recovered is written for it.
func applyDegraded(all []*unitView) {
	x := newUnitIndex(all)
	broken := map[*unitView]bool{}
	for _, v := range all {
		if v.State == "broken" && v.Stage != "archived" && v.Paused == nil {
			broken[v] = true
		}
	}
	for _, v := range all {
		if v.Stage != "live" || v.Paused != nil {
			continue
		}
		var waiting []*unitView
		for _, ref := range objStrings(v.Declared, "uses") {
			dep, _ := x.find(ref, v.ProjectID)
			if dep == nil || dep == v || !broken[dep] {
				continue
			}
			dup := false
			for _, w := range waiting {
				dup = dup || w == dep
			}
			if !dup {
				waiting = append(waiting, dep)
			}
		}
		if len(waiting) == 0 {
			continue
		}
		sort.SliceStable(waiting, func(i, j int) bool { return strings.ToLower(waiting[i].Name) < strings.ToLower(waiting[j].Name) })
		v.WaitingOn = waiting
		if v.State != "broken" {
			v.State = "degraded"
			v.attention = attentionOf("degraded", v.errors() > 0, v.Stage)
		}
	}
}

// waitingOnObj is the list a client shows: who this Unit waits on.
func (v *unitView) waitingOnObj() []any {
	out := make([]any, 0, len(v.WaitingOn))
	for _, w := range v.WaitingOn {
		out = append(out, O("id", w.ID, "slug", w.Slug, "name", w.Name))
	}
	return out
}

func (v *unitView) waitingNames() []string {
	var names []string
	for _, w := range v.WaitingOn {
		names = append(names, w.Name)
	}
	return names
}

// syncDegraded writes the events for every change in degraded since the last call. What was
// degraded is kept in its own table, so a restart does not write the same event again.
func (r *Registry) syncDegraded() {
	degradedMu.Lock()
	defer degradedMu.Unlock()
	views := r.views()
	was := map[string]*Obj{}
	for _, row := range r.svc.Store.all("SELECT key,unit_id,waiting_on,since,event_id FROM unit_degraded") {
		was[row.Str("key")] = row
	}
	var events []*Obj
	seen := map[string]bool{}
	for _, v := range views {
		if len(v.WaitingOn) == 0 {
			continue
		}
		seen[v.Key] = true
		names := v.waitingNames()
		if was[v.Key] != nil {
			// Still degraded. The Units it waits on may change; that is not a new event.
			r.svc.Store.exec("UPDATE unit_degraded SET waiting_on=? WHERE key=?", string(ToJSON(anyStrings(names))), v.Key)
			continue
		}
		summary := v.Name + " is degraded: it waits on " + plainList(names) + ", which " +
			map[bool]string{true: "is", false: "are"}[len(names) == 1] + " broken."
		if v.State == "broken" {
			summary += " Its own broken promise is shown first."
		}
		ev := newEvent(firstNonEmpty(v.ID, v.Key), "", "unit.degraded", "supervisor", "dependencies", summary,
			O("waiting_on", v.waitingOnObj()))
		// The history reads as a story: this follows the promise that broke in what it uses.
		if len(v.WaitingOn) > 0 {
			dep := v.WaitingOn[0]
			if row := r.svc.Store.one("SELECT id FROM events WHERE unit_id=? AND kind='promise.broken' ORDER BY id DESC LIMIT 1",
				firstNonEmpty(dep.ID, dep.Key)); row != nil {
				ev.Set("caused_by", row.Num("id"))
			}
		}
		id, err := insertEvent(r.svc.Store.DB, nil, ev)
		if err != nil {
			continue
		}
		ev.Set("id", float64(id))
		r.svc.Store.exec("INSERT INTO unit_degraded(key,unit_id,waiting_on,since,event_id) VALUES(?,?,?,?,?)",
			v.Key, firstNonEmpty(v.ID, v.Key), string(ToJSON(anyStrings(names))), ev.Str("at"), id)
		events = append(events, ev)
	}
	keys := make([]string, 0, len(was))
	for k := range was {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if seen[k] {
			continue
		}
		row := was[k]
		r.svc.Store.exec("DELETE FROM unit_degraded WHERE key=?", k)
		v := viewFor(views, k)
		if v == nil {
			// The Unit left the index; there is no one to tell.
			continue
		}
		var names []string
		for _, n := range arr(jsonCol(row.Get("waiting_on"))) {
			if s, ok := n.(string); ok {
				names = append(names, s)
			}
		}
		summary := v.Name + " is no longer degraded"
		switch {
		case v.Paused != nil:
			summary += ": it is paused."
		case v.Stage != "live":
			summary += ": it is " + v.Stage + "."
		default:
			summary += ": nothing it uses is broken now."
		}
		ev := newEvent(firstNonEmpty(v.ID, v.Key), "", "unit.recovered", "supervisor", "dependencies", summary,
			O("waited_on", anyStrings(names), "since", row.Str("since"), "state", v.State))
		if id := row.Num("event_id"); id > 0 {
			ev.Set("caused_by", id)
		}
		if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
			ev.Set("id", float64(id))
			events = append(events, ev)
		}
	}
	for _, ev := range events {
		r.publish(ev)
	}
}

// --- order ----------------------------------------------------------------------------------

// depNode is one Unit as the supervisor sees it, for ordering.
type depNode struct {
	key, id, slug, name, project string
	uses                         []string
}

// applyOrder ranks Units so that a Unit comes after every Unit it uses. The Units of a cycle
// share a place and are ranked among themselves by name. It never loops: each Unit is visited
// once (Tarjan's strongly connected components, which come out dependencies first).
func applyOrder(nodes []depNode) map[string]int {
	byID := map[string][]*depNode{}
	bySlug := map[string][]*depNode{}
	for i := range nodes {
		n := &nodes[i]
		if n.id != "" {
			byID[n.id] = append(byID[n.id], n)
		}
		bySlug[n.slug] = append(bySlug[n.slug], n)
	}
	resolve := func(from *depNode, ref string) *depNode {
		list := bySlug[ref]
		if ulidRe.MatchString(ref) {
			list = byID[ref]
		}
		if len(list) > 1 {
			var same []*depNode
			for _, n := range list {
				if n.project == from.project {
					same = append(same, n)
				}
			}
			list = same
		}
		if len(list) == 1 && list[0] != from {
			return list[0]
		}
		return nil
	}
	less := func(a, b *depNode) bool {
		if !strings.EqualFold(a.name, b.name) {
			return strings.ToLower(a.name) < strings.ToLower(b.name)
		}
		return a.key < b.key
	}
	ordered := make([]*depNode, len(nodes))
	for i := range nodes {
		ordered[i] = &nodes[i]
	}
	sort.SliceStable(ordered, func(i, j int) bool { return less(ordered[i], ordered[j]) })
	edges := map[*depNode][]*depNode{}
	for _, n := range ordered {
		var deps []*depNode
		for _, ref := range n.uses {
			if d := resolve(n, ref); d != nil {
				deps = append(deps, d)
			}
		}
		sort.SliceStable(deps, func(i, j int) bool { return less(deps[i], deps[j]) })
		edges[n] = deps
	}

	index, low := map[*depNode]int{}, map[*depNode]int{}
	onStack := map[*depNode]bool{}
	var stack []*depNode
	next := 0
	rank := map[string]int{}
	place := 0
	var strong func(n *depNode)
	strong = func(n *depNode) {
		index[n], low[n] = next, next
		next++
		stack = append(stack, n)
		onStack[n] = true
		for _, d := range edges[n] {
			if _, seen := index[d]; !seen {
				strong(d)
				if low[d] < low[n] {
					low[n] = low[d]
				}
			} else if onStack[d] && index[d] < low[n] {
				low[n] = index[d]
			}
		}
		if low[n] != index[n] {
			return
		}
		var group []*depNode
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[top] = false
			group = append(group, top)
			if top == n {
				break
			}
		}
		sort.SliceStable(group, func(i, j int) bool { return less(group[i], group[j]) })
		for _, g := range group {
			rank[g.key] = place
			place++
		}
	}
	for _, n := range ordered {
		if _, seen := index[n]; !seen {
			strong(n)
		}
	}
	return rank
}

// unitApplyOrder ranks the indexed Units for the supervisor's round.
func unitApplyOrder(units map[string]*Unit) map[string]int {
	nodes := make([]depNode, 0, len(units))
	for key, u := range units {
		nodes = append(nodes, depNode{key: key, id: u.ID, slug: u.Slug, name: u.Name, project: u.ProjectID, uses: u.Uses})
	}
	return applyOrder(nodes)
}

// --- safety ---------------------------------------------------------------------------------

// liveUsersOf lists the live Units that use the Unit with this key, by name.
func (r *Registry) liveUsersOf(key string) []string {
	views := r.views()
	target := viewFor(views, key)
	if target == nil {
		return nil
	}
	x := newUnitIndex(views)
	var names []string
	for _, v := range views {
		if v == target || v.Stage != "live" {
			continue
		}
		for _, ref := range objStrings(v.Declared, "uses") {
			if dep, _ := x.find(ref, v.ProjectID); dep == target {
				names = append(names, v.Name)
				break
			}
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	return names
}

// refuseArchiveInUse is the error for archiving a Unit that live Units still use.
func (r *Registry) refuseArchiveInUse(key, name string) error {
	users := r.liveUsersOf(key)
	if len(users) == 0 {
		return nil
	}
	verb := "uses"
	if len(users) > 1 {
		verb = "use"
	}
	one := len(users) == 1
	return failf(409, "%s cannot be archived: %s still %s it. Archive %s first, or remove %s from %s uses.",
		name, plainList(users), verb, map[bool]string{true: "it", false: "them"}[one], name,
		map[bool]string{true: "its", false: "their"}[one])
}
