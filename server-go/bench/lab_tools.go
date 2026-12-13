package bench

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The lab tools are what an agent reads the registry with. They answer in prose that is
// cheap to read and short enough to keep in context: the shape on the wire is for clients,
// the shape here is for a model.
//
// Changing a unit goes through the gate, never a tool that writes directly. The one write
// that does not is runbook_note: a note changes no declared state (lab_runbook.go).
//
// An operator session acts as the operator of its Unit; any other session as an agent.

func labTools(svc *Service, tools map[string]func(context.Context, *Obj) *Obj, sessionID string) {
	lab := svc.Lab
	agent := sessionActor(svc, sessionID)

	tools["unit_list"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		q := UnitQuery{Kind: a.Str("kind"), Stage: a.Str("stage"), Area: a.Str("area"),
			Project: a.Str("project"), Health: a.Str("health"), Search: a.Str("q"),
			Sort: a.Str("sort")}
		page := lab.Units(q, false)
		return labListText(page), nil
	})

	tools["unit_get"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		u, err := lab.Unit(ref, a.Str("project"))
		if err != nil {
			return "", err
		}
		evs := lab.Events(LabEventQuery{Unit: u.Str("id"), Limit: 8})
		return labUnitText(u, evs), nil
	})

	tools["events_query"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		limit := int(a.Num("limit"))
		if limit <= 0 {
			limit = 40
		}
		page := lab.Events(LabEventQuery{Unit: a.Str("unit"), Kind: a.Str("kind"),
			Actor: a.Str("actor"), Since: a.Str("since"), Until: a.Str("until"), Limit: limit})
		return labEventsText(page), nil
	})

	tools["type_list"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		return labTypesText(lab.Types(a.Str("kind"))), nil
	})

	tools["unit_apply"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		patch := a.Get("patch")
		text := ""
		switch v := patch.(type) {
		case string:
			text = v
		case *Obj:
			text = string(ToJSON(v))
		}
		if text == "" {
			return "", fail("Give a patch: a mapping of manifest keys to set.", 400)
		}
		res, err := lab.applyPatch(ref, text, agent)
		if agent.Kind == "operator" {
			lab.recordOperatorActed(sessionID, agent, "manifest_change", ref, "", res, err)
		}
		if err != nil {
			return "", err
		}
		return labApplyText(res), nil
	})

	tools["unit_create"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		req := unitCreateFrom(a)
		req.ID = ""
		res, err := lab.CreateUnit(req, agent)
		if err != nil {
			return "", err
		}
		return labCreateText(res), nil
	})

	tools["part_control"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		action := a.Str("action")
		res, err := lab.Control(ref, a.Str("project"), a.Str("part"), action, agent)
		if agent.Kind == "operator" {
			lab.recordOperatorActed(sessionID, agent, action, ref, a.Str("part"), res, err)
		}
		if err != nil {
			return "", err
		}
		return labControlText(res), nil
	})

	tools["takeover_undo"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		res, err := lab.UndoTakeover(ref, a.Str("project"), a.Str("part"), agent)
		if agent.Kind == "operator" {
			lab.recordOperatorActed(sessionID, agent, "takeover_undo", ref, a.Str("part"), res, err)
		}
		if err != nil {
			return "", err
		}
		if res.Str("decision") == "ask" {
			return fmt.Sprintf("The gate asks the person first (%s). Nothing changed yet; the person answers approval %s. Do not retry.",
				res.Str("reason"), plainNum(res.ObjAt("approval").Get("id"))), nil
		}
		return res.Str("summary") + " Commit " + res.Str("commit") + ".", nil
	})

	tools["part_logs"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		res, err := lab.PartLogs(ref, a.Str("project"), a.Str("part"), int(a.Num("lines")), a.Str("since"))
		if err != nil {
			return "", err
		}
		return labLogsText(res), nil
	})

	// A note in the Unit's runbook, under its Log. An operator writes in its own Unit's
	// runbook only; any other session names a Unit, or writes in the one it is linked to.
	tools["runbook_note"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		own := ""
		if s := svc.Store.GetSession(sessionID); s != nil {
			own = s.Str("unit_id")
		}
		if agent.Kind == "operator" {
			if ref != "" && ref != own {
				if u, err := lab.Unit(ref, a.Str("project")); err != nil || unitSessionID(u) != own {
					return "", fail("An operator writes only in its own Unit's runbook. Leave out unit.", 403)
				}
			}
			ref = own
		}
		if ref == "" {
			ref = own
		}
		if ref == "" {
			return "", fail("Name the unit: this session is not linked to one.", 400)
		}
		res, err := lab.RunbookNote(ref, a.Str("project"), a.Str("text"), agent, sessionID)
		if err != nil {
			return "", err
		}
		how := "Added to"
		if res.Bool("created") {
			how = "Started"
		}
		return fmt.Sprintf("%s the runbook of %s (%s), under Log, as %q.\ncommit %s",
			how, res.ObjAt("unit").Str("name"), res.Str("path"), res.Str("heading"), short(res.Str("commit"))), nil
	})

	// Opening an App gives a link with a short-lived ticket. The ticket opens that App's
	// origin only: it is not a Bench token and cannot call the API.
	tools["app_open"] = toolFn(func(ctx context.Context, a *Obj) (string, error) {
		ref := a.Str("unit")
		if ref == "" {
			ref = a.Str("id")
		}
		res, err := lab.OpenApp(ref, a.Str("project"), "http", lab.PublicHost())
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Open %s: %s\nThe ticket is good until %s, for this App's origin only.",
			res.ObjAt("unit").Str("name"), res.Str("url"), res.Str("expires_at")), nil
	})
}

// labListText renders the registry as lines, worst first. The order is the store's: what
// needs attention before what is fine, so an agent that reads only the top is not misled.
func labListText(page *Obj) string {
	units := objs(page.Get("units"))
	if len(units) == 0 {
		n := int(page.Get("counts").(*Obj).Num("total"))
		return fmt.Sprintf("No units match. The lab has %d unit%s in all.", n, pluralSuffix(n))
	}
	counts := page.Get("counts").(*Obj)
	health := counts.Get("health").(*Obj)
	var b strings.Builder
	fmt.Fprintf(&b, "%d unit%s", len(units), pluralSuffix(len(units)))
	if n := int(counts.Num("total")); n > len(units) {
		fmt.Fprintf(&b, " of %d", n)
	}
	var parts []string
	for _, s := range []string{"broken", "degraded", "at_risk", "recovering", "unknown", "kept"} {
		if n := int(health.Num(s)); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, s))
		}
	}
	if len(parts) > 0 {
		b.WriteString(". ")
		b.WriteString(strings.Join(parts, ", "))
	}
	b.WriteString(".\n")
	for _, u := range units {
		fmt.Fprintf(&b, "\n%s  %s/%s  %s  %s", pad(u.Str("state"), 10), u.Str("kind"), u.Str("stage"),
			u.Str("area"), u.Str("name"))
		if s := u.Str("slug"); s != "" {
			fmt.Fprintf(&b, " (%s)", s)
		}
		if p := u.Str("purpose"); p != "" {
			fmt.Fprintf(&b, "\n  %s", oneLine(p, 160))
		}
		var notes []string
		if w := objs(u.Get("waiting_on")); len(w) > 0 {
			var names []string
			for _, x := range w {
				names = append(names, x.Str("name"))
			}
			notes = append(notes, "waiting on "+plainList(names)+", which "+map[bool]string{true: "is", false: "are"}[len(names) == 1]+" broken")
		}
		if pr := objs(u.Get("problems")); len(pr) > 0 {
			notes = append(notes, fmt.Sprintf("%d manifest problem%s", len(pr), pluralSuffix(len(pr))))
		}
		if c := u.ObjAt("counts"); c != nil {
			if n := int(c.Num("broken")); n > 0 {
				notes = append(notes, fmt.Sprintf("%d promise%s broken", n, pluralSuffix(n)))
			}
			if n := int(c.Num("at_risk")); n > 0 {
				notes = append(notes, fmt.Sprintf("%d at risk", n))
			}
		}
		if len(notes) > 0 {
			fmt.Fprintf(&b, "\n  %s", strings.Join(notes, "; "))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// labUnitText renders one unit for an agent: what it is, how it is, then its parts, its
// promises with the words they failed with, its problems, its links and its last events.
func labUnitText(u, evs *Obj) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s  (%s, %s, %s)\n", u.Str("name"), u.Str("kind"), u.Str("stage"), u.Str("state"))
	if p := u.Str("purpose"); p != "" {
		fmt.Fprintf(&b, "%s\n", oneLine(p, 400))
	}
	fmt.Fprintf(&b, "slug %s  id %s\n", dash(u.Str("slug")), dash(u.Str("id")))
	if w := objs(u.Get("waiting_on")); len(w) > 0 {
		var names []string
		for _, x := range w {
			names = append(names, x.Str("name")+" ("+x.Str("slug")+")")
		}
		fmt.Fprintf(&b, "degraded: it waits on %s, which %s broken; look there first\n", plainList(names),
			map[bool]string{true: "is", false: "are"}[len(names) == 1])
	}
	proj := u.ObjAt("project")
	fmt.Fprintf(&b, "project %s  manifest %s\n", dash(proj.Str("name")), dash(u.Str("path")))
	if v := u.Str("area"); v != "" {
		fmt.Fprintf(&b, "area %s  ", v)
	}
	if v := u.Str("type"); v != "" {
		fmt.Fprintf(&b, "type %s  ", v)
	}
	if v := u.Str("owner"); v != "" {
		fmt.Fprintf(&b, "owner %s", v)
	}
	b.WriteString("\n")

	parts := objs(u.Get("parts"))
	if len(parts) > 0 {
		fmt.Fprintf(&b, "\nParts (%d):\n", len(parts))
		for _, p := range parts {
			st := p.ObjAt("state")
			fmt.Fprintf(&b, "  %s  %s  %s", p.Str("name"), dash(p.Str("kind")), st.Str("status"))
			if pid := st.Get("pid"); pid != nil {
				fmt.Fprintf(&b, "  pid %s", plainNum(pid))
			}
			if d := st.Str("detail"); d != "" {
				fmt.Fprintf(&b, "  %s", oneLine(d, 200))
			}
			b.WriteString("\n")
		}
	}

	promises := objs(u.Get("promises"))
	if len(promises) > 0 {
		fmt.Fprintf(&b, "\nPromises (%d):\n", len(promises))
		for _, p := range promises {
			st := p.ObjAt("state")
			res := st.ObjAt("result")
			fmt.Fprintf(&b, "  %s  %s  %s", p.Str("name"), dash(st.Str("state")), dash(res.Str("status")))
			if says := p.Str("says"); says != "" {
				fmt.Fprintf(&b, "  %s", oneLine(says, 160))
			}
			b.WriteString("\n")
			if s := res.Str("summary"); s != "" {
				fmt.Fprintf(&b, "    %s\n", oneLine(s, 300))
			}
			if f := res.ObjAt("facts"); f != nil && len(f.Keys()) > 0 {
				fmt.Fprintf(&b, "    facts %s\n", factsLine(f))
			}
			if act := res.Str("action"); act != "" {
				fmt.Fprintf(&b, "    action: %s\n", oneLine(act, 300))
			}
		}
	}

	if issues := objs(u.Get("problems")); len(issues) > 0 {
		fmt.Fprintf(&b, "\nManifest problems (%d):\n", len(issues))
		for _, p := range issues {
			fmt.Fprintf(&b, "  %s  %s: %s\n", p.Str("level"), dash(p.Str("path")), p.Str("message"))
		}
	}

	if links := u.ObjAt("links"); links != nil {
		var lines []string
		for _, k := range []string{"uses", "apps"} {
			var names []string
			for _, l := range objs(links.Get(k)) {
				names = append(names, refLine(l))
			}
			if len(names) > 0 {
				lines = append(lines, k+" "+strings.Join(names, ", "))
			}
		}
		if o := links.ObjAt("owner"); o != nil {
			lines = append(lines, "owner "+refLine(o))
		}
		if len(lines) > 0 {
			b.WriteString("\n")
			b.WriteString(strings.Join(lines, "\n"))
			b.WriteString("\n")
		}
	}

	if list := objs(evs.Get("events")); len(list) > 0 {
		fmt.Fprintf(&b, "\nLast events:\n")
		for _, e := range list {
			fmt.Fprintf(&b, "  %s  %s  %s\n", shortTime(e.Str("at")), e.Str("kind"), oneLine(e.Str("summary"), 160))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func labEventsText(page *Obj) string {
	list := objs(page.Get("events"))
	if len(list) == 0 {
		return "No events match."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d event%s, newest first.\n", len(list), pluralSuffix(len(list)))
	for _, e := range list {
		fmt.Fprintf(&b, "\n#%s  %s  %s", plainNum(e.Get("id")), shortTime(e.Str("at")), e.Str("kind"))
		if u := e.Str("unit_id"); u != "" {
			fmt.Fprintf(&b, "  %s", u)
		}
		if p := e.Str("part"); p != "" {
			fmt.Fprintf(&b, "  part %s", p)
		}
		if s := e.Str("summary"); s != "" {
			fmt.Fprintf(&b, "\n  %s", oneLine(s, 300))
		}
	}
	if next := page.Get("next_before"); next != nil {
		fmt.Fprintf(&b, "\n\nOlder: call again with before=%s", plainNum(next))
	}
	return b.String()
}

func labTypesText(page *Obj) string {
	list := objs(page.Get("types"))
	if len(list) == 0 {
		return "The type library is empty."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d type%s.\n", len(list), pluralSuffix(len(list)))
	for _, t := range list {
		// A type that does not parse has no name, so show its file: that is what a person
		// has to open to fix it.
		title := t.Str("ref")
		if t.Str("name") == "" {
			title = t.Str("path") + " (not valid)"
		}
		fmt.Fprintf(&b, "\n%s  %s  %s", title, dash(t.Str("kind")), t.Str("purpose"))
		if p := t.ObjAt("project"); p != nil && p.Str("name") != "" {
			fmt.Fprintf(&b, "\n  from %s  %s", p.Str("name"), t.Str("path"))
		}
		if probs := objs(t.Get("problems")); len(probs) > 0 {
			fmt.Fprintf(&b, "\n  %d problem%s", len(probs), pluralSuffix(len(probs)))
			for _, p := range probs {
				fmt.Fprintf(&b, "\n  %s: %s", p.Str("level"), p.Str("message"))
			}
		}
	}
	return b.String()
}

// labApplyText renders a manifest change for an agent: what happened, the commit, or the
// question that waits for the person.
func labApplyText(res *Obj) string {
	var b strings.Builder
	if d := res.Str("decision"); d == "ask" {
		fmt.Fprintf(&b, "Waiting for the person's answer before anything changes.\n%s\n", res.Str("reason"))
		if ap := res.ObjAt("approval"); ap != nil {
			fmt.Fprintf(&b, "approval #%s  %s", plainNum(ap.Get("id")), ap.Str("action"))
		}
		return b.String()
	}
	if res.Get("changed") == false {
		fmt.Fprintf(&b, "No change: the manifest already says that.")
		return b.String()
	}
	fmt.Fprintf(&b, "Applied to %s (%s): %s.\ncommit %s", res.Str("unit"), res.Str("slug"),
		res.Str("summary"), res.Str("commit"))
	return b.String()
}

func labControlText(res *Obj) string {
	var b strings.Builder
	switch res.Str("decision") {
	case "ask":
		fmt.Fprintf(&b, "%s is waiting for the person's answer: %s", res.Str("part"), res.Str("reason"))
		if ap := res.ObjAt("approval"); ap != nil {
			fmt.Fprintf(&b, "\napproval #%s", plainNum(ap.Get("id")))
		}
		return b.String()
	case "allow":
		fmt.Fprintf(&b, "%s %s: %s. %s", res.Str("action"), res.Str("part"), dash(res.Str("state")), res.Str("detail"))
		return b.String()
	}
	fmt.Fprintf(&b, "%s %s: %s", dash(res.Str("action")), res.Str("part"), res.Str("decision"))
	return b.String()
}

func labLogsText(res *Obj) string {
	if h := res.Str("hint"); h != "" && res.Str("logs") == "" {
		return h
	}
	text := res.Str("logs")
	if strings.TrimSpace(text) == "" {
		return "The log is empty (the runner gave no lines)."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Log of %s in %s, through %s (%s lines):\n", res.Str("part"), res.Str("unit"),
		dash(res.Str("runner")), plainNum(res.Get("lines")))
	b.WriteString(text)
	return strings.TrimRight(b.String(), "\n")
}

// --- small text helpers ---------------------------------------------------------------------

func objs(v any) []*Obj {
	if list, ok := v.([]*Obj); ok {
		return list
	}
	list, _ := v.([]any)
	out := make([]*Obj, 0, len(list))
	for _, x := range list {
		if o, ok := x.(*Obj); ok {
			out = append(out, o)
		}
	}
	return out
}

func refLine(o *Obj) string {
	name := o.Str("name")
	if name == "" {
		name = o.Str("ref")
	}
	if o.Get("found") == false && name == "" {
		return o.Str("ref") + " (not found)"
	}
	if o.Get("found") == false {
		return name + " (not found)"
	}
	if amb := int(o.Num("ambiguous")); amb > 1 {
		return o.Str("ref") + " (ambiguous)"
	}
	if s := o.Str("slug"); s != "" && s != name {
		return name + " (" + s + ")"
	}
	return name
}

func factsLine(f *Obj) string {
	var parts []string
	for _, k := range f.Keys() {
		parts = append(parts, k+"="+plainNum(f.Get(k)))
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if max > 0 && len(s) > max {
		// Trim at a word boundary so the last word is not cut in half.
		cut := s[:max]
		if i := strings.LastIndex(cut, " "); i > max/2 {
			cut = cut[:i]
		}
		s = cut + "..."
	}
	return s
}

func pad(s string, n int) string {
	for len(s) < n {
		s += " "
	}
	return s
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// shortTime shows the hour and minute of an event's time; the date is the same day in almost
// every case an agent asks about.
func shortTime(at string) string {
	if len(at) >= 16 && at[10] == 'T' {
		return at[11:16]
	}
	return at
}

// labCreateText says what unit_create did: made the Unit, or asked the person.
func labCreateText(res *Obj) string {
	if res.Str("decision") == "ask" {
		ap := res.ObjAt("approval")
		return fmt.Sprintf("Nothing is created yet. Making %s (%s) needs the person's answer: %s The approval is %s and waits for them; do not ask again until they answer.",
			res.Str("unit"), res.Str("slug"), res.Str("reason"), plainNum(ap.Get("id")))
	}
	out := fmt.Sprintf("Created %s as a draft: %s, id %s, commit %s.", res.Str("unit"), res.Str("path"), res.Str("id"), res.Str("commit"))
	if rb := res.Str("runbook"); rb != "" {
		out += " Its runbook is " + rb + "."
	}
	if p := res.ObjAt("project"); p != nil && p.Bool("managed") {
		out += fmt.Sprintf(" It has no code, so Bench made a repository for it at %s and added it as the project %s.", p.Str("path"), p.Str("name"))
	}
	return out
}

// plainNum prints a JSON value for a person: a whole number as digits (3380504, not the
// 3.380504e+06 that %v gives a float64), anything else as fmt prints it.
func plainNum(v any) string {
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return fmt.Sprint(v)
}
