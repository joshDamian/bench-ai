package bench

// A Unit's pulse and the context a session on it starts from.
//
// The pulse is one line a client can show beside a System's name: the latest sign that it
// works ("Book reconciled", seen at a time) or, when a promise is not kept, what is wrong in
// words ("Nothing new", quiet since a time). It is made here, from the promise's own
// sentence, so every client says the same thing and none of them shows a file path or a
// check's raw summary.
//
// The context is what docs/SYSTEMS.md section 12 promises a session linked to a Unit: its
// runbook, its promise states and its recent events, given by the server when the session
// starts, so conversations are disposable and no client builds it on its own.

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var (
	pulseWindow = regexp.MustCompile(`(?i)\s+(in|within) the (last|past)\b.*$`)
	pulseLead   = regexp.MustCompile(`(?i)^(the|a|an)\s+`)
	pulseAux    = regexp.MustCompile(`(?i)\s+(was|were|is|are|has been|have been)\s+`)
)

// pulseHeadline turns "The book was reconciled in the last 15 minutes" into "Book
// reconciled", the headline form a row has room for. A sentence with no time window ("FX
// rates are less than 10 minutes old") gives "", and the caller falls back.
func pulseHeadline(says string) string {
	s := strings.TrimSpace(says)
	if !pulseWindow.MatchString(s) {
		return ""
	}
	s = pulseWindow.ReplaceAllString(s, "")
	s = pulseLead.ReplaceAllString(s, "")
	s = pulseAux.ReplaceAllString(s, " ")
	s = strings.TrimSpace(strings.TrimRight(s, "."))
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func promiseFacts(pr *Obj) *Obj {
	return pr.ObjAt("state").ObjAt("result").ObjAt("facts")
}

func promiseCheckKind(pr *Obj) string {
	if c := pr.ObjAt("check"); c != nil {
		for _, k := range c.Keys() {
			return k
		}
	}
	return ""
}

// pulse is nil when there is nothing true and short to say (a draft, nothing checked yet).
func (v *unitView) pulse() any {
	if v.Paused != nil || v.Stage == "archived" {
		return nil
	}
	// Degraded: its own promises are not broken, but a Unit it uses is. That is the one line to
	// say, because the fix is over there (lab_deps.go).
	if v.State == "degraded" && len(v.WaitingOn) > 0 {
		out := O("state", "failing", "text", "Waiting on "+plainList(v.waitingNames()))
		if since := v.WaitingOn[0].brokenSince(); since != "" {
			out.Set("since", since)
		}
		return out
	}
	// Not kept: the worst promise, in words.
	var worst *Obj
	rank := map[string]int{"broken": 3, "at_risk": 2, "recovering": 1}
	for _, pr := range v.Promises {
		st := pr.ObjAt("state").Str("state")
		if rank[st] > 0 && (worst == nil || rank[st] > rank[worst.ObjAt("state").Str("state")]) {
			worst = pr
		}
	}
	if worst != nil {
		facts := promiseFacts(worst)
		out := O("state", "failing", "promise", worst.Str("says"))
		switch promiseCheckKind(worst) {
		case "fresh":
			out.Set("text", "Nothing new")
			if at := facts.Str("modified_at"); at != "" {
				out.Set("at", at)
			}
		case "up":
			out.Set("text", "Not running")
		case "http":
			out.Set("text", "Not answering")
		default:
			out.Set("text", "Failing")
		}
		if out.Get("at") == nil {
			if since := worst.ObjAt("state").Str("since"); since != "" {
				out.Set("since", since)
			}
		}
		return out
	}
	// Kept: the freshest sign of work.
	var best *Obj
	bestAt := ""
	running := false
	for _, pr := range v.Promises {
		if pr.ObjAt("state").Str("state") != "kept" {
			continue
		}
		if promiseCheckKind(pr) == "up" {
			running = true
		}
		at := promiseFacts(pr).Str("modified_at")
		if at != "" && pulseHeadline(pr.Str("says")) != "" && at > bestAt {
			best, bestAt = pr, at
		}
	}
	if best != nil {
		return O("state", "ok", "text", pulseHeadline(best.Str("says")), "at", bestAt)
	}
	if running {
		return O("state", "ok", "text", "Running")
	}
	return nil
}

// brokenSince is when the earliest of a Unit's broken promises broke, or "".
func (v *unitView) brokenSince() string {
	at := ""
	for _, pr := range v.Promises {
		st := pr.ObjAt("state")
		if st.Str("state") == "broken" && st.Str("since") != "" && (at == "" || st.Str("since") < at) {
			at = st.Str("since")
		}
	}
	return at
}

// runbookContextMax is the most of a runbook a session is given at start. The whole file is
// one tool call away; the start needs the gist.
const runbookContextMax = 12 << 10

// UnitContext is the text a session on u starts with, and a summary of what it held, which
// the session keeps so a client can say "Started from its notes, 3 checks and 20 events".
func (r *Registry) UnitContext(u *Obj) (string, *Obj) {
	var b strings.Builder
	kind := u.Str("kind")
	fmt.Fprintf(&b, "This conversation is about the Bench %s %q (%s). ", kind, u.Str("name"), u.Str("stage"))
	if p := strings.TrimSpace(u.Str("purpose")); p != "" {
		fmt.Fprintf(&b, "Its purpose: %s", p)
	}
	b.WriteString("\nWhat it knows is below. Anything you learn that the next conversation needs belongs in its runbook or its history, not only in this chat.\n")

	summary := O("notes", false, "checks", float64(0), "events", float64(0))
	if rb, err := r.UnitRunbook(u.Str("id"), ""); err == nil && rb.Bool("found") {
		text := rb.Str("text")
		if len(text) > runbookContextMax {
			text = text[:runbookContextMax] + "\n… (cut; read the whole file at " + rb.Str("path") + ")"
		}
		fmt.Fprintf(&b, "\nIts runbook (%s):\n%s\n", rb.Str("path"), text)
		summary.Set("notes", true)
	}
	if prs := objList(u.Get("promises")); len(prs) > 0 {
		b.WriteString("\nIts promises now:\n")
		for _, pr := range prs {
			st := pr.ObjAt("state")
			fmt.Fprintf(&b, "- %s: %s", pr.Str("says"), orText(st.Str("state"), "unknown"))
			if s := st.ObjAt("result").Str("summary"); s != "" {
				fmt.Fprintf(&b, " (%s)", s)
			}
			b.WriteString("\n")
		}
		summary.Set("checks", float64(len(prs)))
	}
	if parts := objList(u.Get("parts")); len(parts) > 0 {
		b.WriteString("\nIts parts:\n")
		for _, p := range parts {
			fmt.Fprintf(&b, "- %s (%s): %s\n", p.Str("name"), p.Str("kind"), orText(p.ObjAt("state").Str("status"), "unknown"))
		}
	}
	ev := arr(r.Events(LabEventQuery{Unit: u.Str("id"), Limit: 20}).Get("events"))
	if len(ev) > 0 {
		b.WriteString("\nIts recent events, newest first:\n")
		for _, e := range ev {
			o, _ := e.(*Obj)
			if o == nil {
				continue
			}
			fmt.Fprintf(&b, "- %s %s\n", o.Str("at"), orText(o.Str("summary"), o.Str("kind")))
		}
		summary.Set("events", float64(len(ev)))
	}
	if root := u.Str("root"); root != "" {
		fmt.Fprintf(&b, "\nIts code is in the folder %q of its repository; its manifest is %s.\n", root, u.Str("path"))
	}
	return b.String(), summary
}

// joinContext puts the server's context before the caller's, with a blank line between.
func joinContext(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}

func orText(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// objList reads a list of objects whether it was built in Go ([]*Obj) or parsed ([]any).
func objList(v any) []*Obj {
	switch l := v.(type) {
	case []*Obj:
		return l
	case []any:
		out := make([]*Obj, 0, len(l))
		for _, x := range l {
			if o, ok := x.(*Obj); ok {
				out = append(out, o)
			}
		}
		return out
	}
	return nil
}
