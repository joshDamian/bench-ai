package bench

// The work around a Unit: the sessions that worked on it, its runbook as written, and what
// it spent. These are what the System page's Runbook, Work sessions and Budget sections read
// (Design-brief.md, "View: a System"). Nothing here is specific to one lab.

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// runbookMax is the most of a runbook the API returns. A runbook is prose for a person and
// an agent; one that is larger than this is a log, not a runbook.
const runbookMax = 256 << 10

// unitRef resolves a reference to the one Unit it names, the same way GET /units/:id does.
func (r *Registry) unitRef(ref, project string) (*Obj, error) {
	return r.Unit(ref, project)
}

// unitSessionID is the value a session stores in unit_id: the Unit's stable id, or its key
// when it has none yet (a manifest written before ids).
func unitSessionID(u *Obj) string {
	if id := u.Str("id"); id != "" {
		return id
	}
	return u.Str("key")
}

// UnitSessions lists the sessions that worked on a Unit, newest first.
func (r *Registry) UnitSessions(ref, project string) (*Obj, error) {
	u, err := r.unitRef(ref, project)
	if err != nil {
		return nil, err
	}
	ids := []any{unitSessionID(u)}
	if k := u.Str("key"); k != "" && k != ids[0] {
		ids = append(ids, k)
	}
	rows := r.svc.Store.all("SELECT * FROM sessions WHERE unit_id IN ("+placeholders(len(ids))+") ORDER BY updated_at DESC", ids...)
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		s := r.svc.Store.session(row)
		// The last thing the agent said, so a list can show where a conversation stands
		// without opening it ("I can make it retry. May I?").
		if said := r.lastSaid(s.Str("id")); said != "" {
			s.Set("last_said", said)
		}
		out = append(out, s)
	}
	return O("unit", O("id", u.Str("id"), "slug", u.Str("slug"), "name", u.Str("name")), "sessions", out), nil
}

// UnitRunbook reads the runbook the manifest names, from the Unit's own repository. A
// manifest that names none uses .bench/runbooks/<slug>.md when that file exists, the file a
// runbook note starts (lab_runbook.go). A manifest with no runbook, or one whose file is
// missing, says so rather than failing: the page shows the empty state and the way to make one.
func (r *Registry) UnitRunbook(ref, project string) (*Obj, error) {
	u, err := r.unitRef(ref, project)
	if err != nil {
		return nil, err
	}
	rel := ""
	if d := u.ObjAt("declared"); d != nil {
		rel = strings.TrimSpace(d.Str("runbook"))
	}
	p := r.svc.Store.GetProject(u.ObjAt("project").Str("id"))
	if rel == "" && p != nil && u.Str("slug") != "" {
		fallback := runbookFallback(u.Str("slug"))
		if st, err := os.Stat(filepath.Join(p.Str("path"), filepath.FromSlash(fallback))); err == nil && !st.IsDir() {
			rel = fallback
		}
	}
	out := O("path", rel, "found", false, "text", "")
	if rel == "" {
		return out, nil
	}
	if p == nil {
		return out, nil
	}
	root := filepath.Clean(p.Str("path"))
	file := filepath.Clean(filepath.Join(root, rel))
	// The runbook is the Unit's own file. A path that climbs out of its repository is a
	// manifest problem, not a file to read.
	if file != root && !strings.HasPrefix(file, root+string(filepath.Separator)) {
		out.Set("error", "The runbook path leaves the repository")
		return out, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return out, nil
	}
	truncated := len(b) > runbookMax
	if truncated {
		b = b[:runbookMax]
	}
	st, _ := os.Stat(file)
	out.Set("found", true).Set("text", string(b)).Set("truncated", truncated)
	if st != nil {
		out.Set("modified_at", isoTime(st.ModTime()))
	}
	return out, nil
}

// unitSpend is what the sessions that worked on a Unit cost: today and in the last 7 days,
// in dollars and tokens. It counts a session by the day it started, the same rule the
// unattended spending cap uses (spending.go), so the two never disagree.
func (r *Registry) unitSpend(ids []any) *Obj {
	now := time.Now()
	today := StartOfDay(now)
	week := StartOfDay(now.AddDate(0, 0, -6))
	sum := func(since string) (float64, float64, float64) {
		args := append(append([]any{}, ids...), since)
		row := r.svc.Store.one("SELECT COALESCE(SUM(cost),0) AS cost, COALESCE(SUM(input_tokens+output_tokens),0) AS tokens, COUNT(*) AS n FROM sessions WHERE unit_id IN ("+placeholders(len(ids))+") AND created_at >= ?", args...)
		if row == nil {
			return 0, 0, 0
		}
		return row.Num("cost"), row.Num("tokens"), row.Num("n")
	}
	tc, tt, tn := sum(today)
	wc, wt, wn := sum(week)
	return O("today", O("cost", math.Round(tc*100)/100, "tokens", tt, "sessions", tn),
		"week", O("cost", math.Round(wc*100)/100, "tokens", wt, "sessions", wn))
}

// UnitBudget is the Unit's declared limits beside what it spent against them.
func (r *Registry) UnitBudget(ref, project string) (*Obj, error) {
	u, err := r.unitRef(ref, project)
	if err != nil {
		return nil, err
	}
	ids := []any{unitSessionID(u)}
	if k := u.Str("key"); k != "" && k != ids[0] {
		ids = append(ids, k)
	}
	var declared any
	if d := u.ObjAt("declared"); d != nil {
		declared = d.Get("budget")
	}
	return O("declared", declared, "spent", r.unitSpend(ids)), nil
}

// LabSpend is what every session cost today, for the Home summary sentence.
func (r *Registry) LabSpend() *Obj {
	row := r.svc.Store.one("SELECT COALESCE(SUM(cost),0) AS cost, COUNT(*) AS n FROM sessions WHERE created_at >= ?", StartOfDay(time.Now()))
	if row == nil {
		return O("today", 0.0, "sessions", 0.0)
	}
	return O("today", math.Round(row.Num("cost")*100)/100, "sessions", row.Num("n"))
}

// lastSaidMax is how much of the agent's last words a list carries.
const lastSaidMax = 280

// lastSaid is the text of the newest assistant message in a session that has any text,
// trimmed to a sentence or two. Tool calls carry no text and are skipped.
func (r *Registry) lastSaid(sessionID string) string {
	rows := r.svc.Store.all("SELECT data FROM session_events WHERE session_id=? AND kind='assistant' ORDER BY id DESC LIMIT 12", sessionID)
	for _, row := range rows {
		d, _ := jsonCol(row.Get("data")).(*Obj)
		if d == nil {
			continue
		}
		var parts []string
		for _, c := range objList(d.Get("content")) {
			if c.Str("type") == "text" {
				if t := strings.TrimSpace(c.Str("text")); t != "" {
					parts = append(parts, t)
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		t := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
		if len([]rune(t)) > lastSaidMax {
			rs := []rune(t)
			t = strings.TrimSpace(string(rs[len(rs)-lastSaidMax:]))
			t = "…" + t
		}
		return t
	}
	return ""
}
