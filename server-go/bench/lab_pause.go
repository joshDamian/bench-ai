package bench

// Paused and Archived (Design-brief.md, "View: Home"; docs/SYSTEMS.md, the lifecycle).
//
// Paused is the person stopping a System on purpose, for now: every part Bench runs is held
// stopped, its promises are not checked, and it says "Paused" instead of "Broken". Nothing in
// the manifest changes, so Resume puts it back exactly as declared. It lives here, in the
// registry's own table, because it is a decision about this lab, not about the code.
//
// Archived is the end of a System's life: `stage: archived` in its manifest, committed like
// any manifest change. The supervisor then stops its parts and the checks skip it; its history,
// runbook and work sessions stay. Restore writes `stage: live` back.

import (
	"strings"
)

const pauseSchema = `
  CREATE TABLE IF NOT EXISTS unit_pauses(key TEXT PRIMARY KEY,unit_id TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL,by TEXT NOT NULL DEFAULT '',reason TEXT NOT NULL DEFAULT '');
`

type unitPause struct{ At, By, Reason string }

// loadPauses reads which Systems are paused, by unit key.
func (r *Registry) loadPauses() map[string]*unitPause {
	out := map[string]*unitPause{}
	for _, row := range r.svc.Store.all("SELECT key,at,by,reason FROM unit_pauses") {
		out[row.Str("key")] = &unitPause{At: row.Str("at"), By: row.Str("by"), Reason: row.Str("reason")}
	}
	return out
}

func (r *Registry) isPaused(key string) bool {
	return r.svc.Store.one("SELECT key FROM unit_pauses WHERE key=?", key) != nil
}

// Pause holds every service and schedule part of a System stopped and stops checking its
// promises. Parts Bench only observes keep running where they run; Bench stops watching them.
func (r *Registry) Pause(ref, reason string, act gateActor) (*Obj, error) {
	v, u, _, err := r.controlTarget(ref, "")
	if err != nil {
		return nil, err
	}
	if u.Stage == "archived" {
		return nil, failf(409, "%s is archived. Restore it before pausing it.", u.Name)
	}
	if r.isPaused(v.Key) {
		return r.Unit(v.Key, "")
	}
	r.svc.Store.exec("INSERT INTO unit_pauses(key,unit_id,at,by,reason) VALUES(?,?,?,?,?)",
		v.Key, firstNonEmpty(v.ID, v.Key), isoNow(), act.Kind, strings.TrimSpace(reason))
	stopped, asked := []string{}, []string{}
	if u.Stage == "live" {
		for _, p := range u.Parts {
			if p.Kind != "service" && p.Kind != "schedule" {
				continue
			}
			res, err := r.Control(v.Key, "", p.Name, "stop", act)
			switch {
			case err != nil:
				asked = append(asked, p.Name+": "+err.Error())
			case res.Str("decision") == "ask":
				asked = append(asked, p.Name)
			default:
				stopped = append(stopped, p.Name)
			}
		}
	}
	summary := "Paused " + u.Name + "."
	if strings.TrimSpace(reason) != "" {
		summary += " " + strings.TrimSpace(reason)
	}
	r.publishUnitEvent(firstNonEmpty(v.ID, v.Key), "unit.paused", act, summary,
		O("stopped", anyStrings(stopped), "waiting", anyStrings(asked), "reason", reason))
	r.syncDegraded()
	out, err := r.Unit(v.Key, "")
	if err != nil {
		return nil, err
	}
	return out.Set("stopped", anyStrings(stopped)).Set("waiting", anyStrings(asked)), nil
}

// Resume takes the pause away and starts the parts it held, as the manifest declares them.
func (r *Registry) Resume(ref string, act gateActor) (*Obj, error) {
	v, u, _, err := r.controlTarget(ref, "")
	if err != nil {
		return nil, err
	}
	if !r.isPaused(v.Key) {
		return r.Unit(v.Key, "")
	}
	r.svc.Store.exec("DELETE FROM unit_pauses WHERE key=?", v.Key)
	started, asked := []string{}, []string{}
	if u.Stage == "live" {
		for _, p := range u.Parts {
			if p.Kind != "service" && p.Kind != "schedule" {
				continue
			}
			res, err := r.Control(v.Key, "", p.Name, "start", act)
			switch {
			case err != nil:
				asked = append(asked, p.Name+": "+err.Error())
			case res.Str("decision") == "ask":
				asked = append(asked, p.Name)
			default:
				started = append(started, p.Name)
			}
		}
	}
	r.publishUnitEvent(firstNonEmpty(v.ID, v.Key), "unit.resumed", act, "Resumed "+u.Name+".",
		O("started", anyStrings(started), "waiting", anyStrings(asked)))
	r.syncDegraded()
	out, err := r.Unit(v.Key, "")
	if err != nil {
		return nil, err
	}
	return out.Set("started", anyStrings(started)).Set("waiting", anyStrings(asked)), nil
}

// Archive ends a System's life by writing `stage: archived` to its manifest. The commit is the
// record; the supervisor stops its parts on its next round. A pause has no meaning after it.
func (r *Registry) Archive(ref string, act gateActor) (*Obj, error) {
	v, u, _, err := r.controlTarget(ref, "")
	if err != nil {
		return nil, err
	}
	if u.Stage == "archived" {
		return r.Unit(v.Key, "")
	}
	res, err := r.applyPatch(v.Key, "stage: archived\n", act)
	if err != nil {
		return nil, err
	}
	if res.Str("decision") == "ask" {
		return res, nil
	}
	r.svc.Store.exec("DELETE FROM unit_pauses WHERE key=?", v.Key)
	r.publishUnitEvent(firstNonEmpty(v.ID, v.Key), "unit.archived", act, "Archived "+u.Name+". Its history and runbook are kept.",
		O("commit", res.Get("commit"), "from", u.Stage))
	return r.Unit(v.Key, "")
}

// Restore brings an archived System back to live.
func (r *Registry) Restore(ref string, act gateActor) (*Obj, error) {
	v, u, _, err := r.controlTarget(ref, "")
	if err != nil {
		return nil, err
	}
	if u.Stage != "archived" {
		return r.Unit(v.Key, "")
	}
	res, err := r.applyPatch(v.Key, "stage: live\n", act)
	if err != nil {
		return nil, err
	}
	if res.Str("decision") == "ask" {
		return res, nil
	}
	r.publishUnitEvent(firstNonEmpty(v.ID, v.Key), "unit.restored", act, "Restored "+u.Name+" to live.", O("commit", res.Get("commit")))
	return r.Unit(v.Key, "")
}

func (r *Registry) publishUnitEvent(unitID, kind string, act gateActor, summary string, data *Obj) {
	ev := newEvent(unitID, "", kind, act.Kind, act.ID, summary, data)
	if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(id))
		r.publish(ev)
	}
}

func anyStrings(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}
