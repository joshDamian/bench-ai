package bench

// Notifications from events (docs/SYSTEMS.md section 7: "only events wake operators and send
// notifications"). The event table is the single source; this follows the same live stream
// clients use and sends a push for the few kinds that must reach the person away from Bench.
// An approval.asked event is skipped: the gate already notifies it with the approval's own
// tag, and two pushes for one question would be noise.

import (
	"strings"
	"time"
)

// StartNotifications follows new events and pushes the ones that matter. It stops when the
// registry stops.
func (r *Registry) StartNotifications() {
	ch, stop := r.Subscribe()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer stop()
		for ev := range ch {
			msg := r.notificationFor(ev)
			if msg == nil {
				continue
			}
			if notifier := r.svc.Notifier; notifier != nil {
				notifier(msg)
			}
		}
	}()
}

// notificationFor builds the push for an event, or nil when the event is not one the person
// must be woken for.
func (r *Registry) notificationFor(ev *Obj) *Obj {
	if ev == nil {
		return nil
	}
	kind := ev.Str("kind")
	title := ""
	switch kind {
	case "promise.broken":
		title = "Promise broken"
	case "promise.at_risk":
		// A low or medium promise that is at risk is visible in the lab; only a high one is
		// worth a push before it breaks.
		switch ev.ObjAt("data").Str("severity") {
		case "high", "critical":
			title = "Promise at risk"
		default:
			return nil
		}
	case "part.crashed":
		title = "Part stopped"
	case "unit.takeover_failed":
		title = "Takeover failed"
	case "operator.unrecorded":
		title = "Operator left no note"
	case "operator.skipped":
		// A refused wake is worth knowing about, but not every time: once a day per Unit.
		if r.earlierToday(ev) {
			return nil
		}
		title = "Operator did not wake"
	default:
		return nil
	}
	body := strings.TrimSpace(ev.Str("summary"))
	if body == "" {
		body = kind
	}
	tag := kind + "-" + ev.Str("unit_id")
	if part := ev.Str("part"); part != "" {
		tag += "-" + part
	}
	msg := O("title", title, "body", body, "tag", tag)
	if slug := r.unitSlug(ev.Str("unit_id")); slug != "" {
		msg.Set("url", "/lab/units/"+slug)
	}
	return msg
}

// unitSlug finds the slug for an event's unit_id, which is the ULID when the manifest has one
// and the project key when it does not.
func (r *Registry) unitSlug(unitID string) string {
	if unitID == "" {
		return ""
	}
	rows := r.svc.Store.all("SELECT slug FROM units WHERE id=? OR key=? LIMIT 1", unitID, unitID)
	if len(rows) == 0 {
		return ""
	}
	return rows[0].Str("slug")
}

// earlierToday says whether the same kind of event was recorded for the same Unit earlier
// today, before this one.
func (r *Registry) earlierToday(ev *Obj) bool {
	row := r.svc.Store.one("SELECT id FROM events WHERE kind=? AND unit_id=? AND at>=? AND id<? LIMIT 1",
		ev.Str("kind"), ev.Str("unit_id"), StartOfDay(time.Now()), int64(ev.Num("id")))
	return row != nil
}
