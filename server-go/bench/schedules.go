package bench

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

// Seen, pinned, reports and schedules (src/schedules.mjs, src/reports.mjs and their parts of
// src/store.mjs and src/service.mjs).

// --- store ---------------------------------------------------------------------------

func (s *Store) MarkSeen(id string) *Obj {
	s.exec("UPDATE sessions SET seen_at=? WHERE id=?", isoNow(), id)
	return s.GetSession(id)
}

func (s *Store) SetPinned(id string, on bool) *Obj {
	s.exec("UPDATE sessions SET pinned=? WHERE id=?", sqlVal(on), id)
	return s.GetSession(id)
}

func (s *Store) schedule(r *Obj) *Obj {
	if r == nil {
		return nil
	}
	r.Set("enabled", truthy(r.Get("enabled")))
	r.Set("keep_board", truthy(r.Get("keep_board")))
	r.Delete("watch_hash")
	r.Delete("archived_at")
	if w := r.Str("watch"); w != "" {
		r.Set("watch", ParseJSON(w))
	} else {
		r.Set("watch", nil)
	}
	return r
}

// watchColumn is a watch as its column holds it: JSON, or NULL.
func watchColumn(v any) any {
	if w, ok := v.(*Obj); ok && w != nil {
		return string(ToJSON(w))
	}
	return nil
}

func (s *Store) ListSchedules() []*Obj {
	rows := s.all("SELECT * FROM schedules WHERE archived_at IS NULL ORDER BY created_at")
	for _, r := range rows {
		s.schedule(r)
	}
	return nonNil(rows)
}

func (s *Store) GetSchedule(id string) *Obj {
	return s.schedule(s.one("SELECT * FROM schedules WHERE id=? AND archived_at IS NULL", id))
}

// ArchivedSchedules are the deleted schedules the archive can bring back.
func (s *Store) ArchivedSchedules() []*Obj {
	rows := s.all("SELECT id,title,archived_at FROM schedules WHERE archived_at IS NOT NULL ORDER BY archived_at DESC")
	return nonNil(rows)
}

// RestoreSchedule brings a deleted schedule back, off, so it does not run until turned on.
func (s *Store) RestoreSchedule(id string) bool {
	return changes(s.exec("UPDATE schedules SET archived_at=NULL WHERE id=? AND archived_at IS NOT NULL", id)) > 0
}

func (s *Store) AddSchedule(o *Obj) *Obj {
	id := NewID()
	enabled := 1
	if v, ok := o.Get("enabled").(bool); ok && !v {
		enabled = 0
	}
	keep := 0
	if truthy(o.Get("keep_board")) {
		keep = 1
	}
	s.exec("INSERT INTO schedules(id,title,project_id,prompt,days,time,tz,mode,model_id,provider_id,effort,enabled,created_at,keep_board,watch) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		id, o.Str("title"), o.Str("project_id"), o.Str("prompt"), o.Str("days"), o.Str("time"), o.Str("tz"), o.Get("mode"), o.Get("model_id"), o.Get("provider_id"), o.Get("effort"), enabled, isoNow(), keep, watchColumn(o.Get("watch")))
	return s.GetSchedule(id)
}

func (s *Store) UpdateSchedule(id string, patch *Obj) *Obj {
	for _, k := range []string{"enabled", "keep_board"} {
		if v, ok := patch.Get(k).(bool); ok {
			patch = patch.Clone().Set(k, sqlVal(v))
		}
	}
	if patch.Has("watch") {
		patch = patch.Clone().Set("watch", watchColumn(patch.Get("watch")))
	}
	s.patch("schedules", id, patch)
	return s.GetSchedule(id)
}

// DeleteSchedule puts a schedule in the archive: off, and out of every list.
func (s *Store) DeleteSchedule(id string) bool {
	return changes(s.exec("UPDATE schedules SET archived_at=?, enabled=0 WHERE id=? AND archived_at IS NULL", isoNow(), id)) > 0
}

// PurgeSchedule removes a schedule for good.
func (s *Store) PurgeSchedule(id string) bool {
	return changes(s.exec("DELETE FROM schedules WHERE id=?", id)) > 0
}

// --- schedule times ----------------------------------------------------------------------

func zone(tz string) *time.Location {
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	return time.UTC
}

func validZone(tz string) bool {
	_, err := time.LoadLocation(tz)
	return err == nil && tz != ""
}

func scheduleDays(sch *Obj) []int {
	var out []int
	for _, x := range strings.Split(sch.Str("days"), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil && n >= 0 && n <= 6 {
			out = append(out, n)
		}
	}
	return out
}

func hasDay(days []int, d int) bool {
	for _, x := range days {
		if x == d {
			return true
		}
	}
	return false
}

// NextRun is when a schedule next starts a session, or nil when it is off or has no days.
func NextRun(sch *Obj, from time.Time) *time.Time {
	if !truthy(sch.Get("enabled")) || sch.ObjAt("watch") != nil {
		return nil
	}
	days := scheduleDays(sch)
	if len(days) == 0 {
		return nil
	}
	loc := zone(sch.Str("tz"))
	today := from.In(loc)
	hh, mm := 0, 0
	fmt.Sscanf(sch.Str("time"), "%d:%d", &hh, &mm)
	ranToday := false
	if lr, ok := parseISO(sch.Str("last_run_at")); ok && sch.Str("last_run_at") != "" {
		ranToday = lr.In(loc).Format("2006-01-02") == today.Format("2006-01-02")
	}
	for i := 0; i < 8; i++ {
		day := time.Date(today.Year(), today.Month(), today.Day()+i, 12, 0, 0, 0, loc)
		if !hasDay(days, int(day.Weekday())) {
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, loc)
		if at.After(from) && !(i == 0 && ranToday) {
			return &at
		}
	}
	return nil
}

// Due is whether a schedule should start a session now: on one of its days, at or after its
// time, and not yet that day.
func Due(sch *Obj, at time.Time) bool {
	if !truthy(sch.Get("enabled")) || sch.ObjAt("watch") != nil {
		return false
	}
	loc := zone(sch.Str("tz"))
	now := at.In(loc)
	if !hasDay(scheduleDays(sch), int(now.Weekday())) || now.Format("15:04") < sch.Str("time") {
		return false
	}
	lr, ok := parseISO(sch.Str("last_run_at"))
	return sch.Str("last_run_at") == "" || !ok || lr.In(loc).Format("2006-01-02") != now.Format("2006-01-02")
}

func scheduleView(sch *Obj) *Obj {
	if n := NextRun(sch, time.Now()); n != nil {
		sch.Set("next_run_at", isoTime(*n))
	} else {
		sch.Set("next_run_at", nil)
	}
	return sch
}

// Scheduler checks the schedules every half minute and starts what is due.
type Scheduler struct {
	svc  *Service
	stop chan struct{}
	once sync.Once
	// Watches whose page is being fetched now, so one look is not started twice.
	mu      sync.Mutex
	looking map[string]bool
}

func NewScheduler(svc *Service) *Scheduler {
	sc := &Scheduler{svc: svc, stop: make(chan struct{}), looking: map[string]bool{}}
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-sc.stop:
				return
			case now := <-t.C:
				sc.Tick(now)
			}
		}
	}()
	return sc
}

func (sc *Scheduler) Tick(at time.Time) {
	sc.svc.MorningBrief(at)
	sc.svc.Housekeep(at, false)
	for _, sch := range sc.svc.Store.ListSchedules() {
		if CheckDue(sch, at) {
			go sc.Look(sch, at)
		}
		if !Due(sch, at) {
			continue
		}
		// The gate's spending rule decides (lab_spend.go). Paused: it waits, and runs later
		// today if unpaused. Over the day's cap: skipped for today.
		if ok, paused, reason := sc.svc.unattendedAllowed(sch.Str("id")); !ok {
			if paused {
				continue
			}
			sc.svc.Store.UpdateSchedule(sch.Str("id"), O("last_run_at", isoTime(at)))
			fmt.Fprintf(os.Stderr, "schedule %s: skipped, %s\n", sch.Str("title"), reason)
			continue
		}
		if _, err := sc.svc.RunSchedule(sch.Str("id")); err != nil {
			sc.svc.Store.UpdateSchedule(sch.Str("id"), O("last_run_at", isoTime(at)))
			fmt.Fprintf(os.Stderr, "schedule %s: %v\n", sch.Str("title"), err)
		}
	}
}

func (sc *Scheduler) Stop() { sc.once.Do(func() { close(sc.stop) }) }

// --- service -------------------------------------------------------------------------

func (s *Service) MarkSeen(id string) (*Obj, error) {
	if _, err := s.Session(id); err != nil {
		return nil, err
	}
	ss := s.Store.MarkSeen(id)
	s.Runtime.Emit("session", ss)
	return ss, nil
}

func (s *Service) Schedules() []*Obj {
	out := s.Store.ListSchedules()
	for _, x := range out {
		scheduleView(x)
	}
	return out
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (s *Service) scheduleFields(o *Obj, partial bool) (*Obj, error) {
	row := O()
	need := func(k string) bool { return !partial || (o.Has(k) && !isUndef(o.Get(k))) }
	if need("title") {
		if strings.TrimSpace(str(o.Get("title"))) == "" {
			return nil, fail("A schedule needs a title")
		}
		row.Set("title", strings.TrimSpace(str(o.Get("title"))))
	}
	if need("prompt") {
		if strings.TrimSpace(str(o.Get("prompt"))) == "" {
			return nil, fail("A schedule needs a prompt")
		}
		row.Set("prompt", strings.TrimSpace(str(o.Get("prompt"))))
	}
	if need("projectId") {
		p, err := s.Project(str(o.Get("projectId")))
		if err != nil {
			return nil, err
		}
		row.Set("project_id", p.Str("id"))
	}
	if o.Has("watch") && !isUndef(o.Get("watch")) {
		w, err := watchFields(o.Get("watch"))
		if err != nil {
			return nil, err
		}
		row.Set("watch", w)
	}
	// A watch runs when its page changes, so it needs no days or time.
	watching := row.ObjAt("watch") != nil
	absent := func(k string) bool { return !o.Has(k) || isUndef(o.Get(k)) }
	if watching && !partial {
		if absent("days") {
			row.Set("days", "")
		}
		if absent("time") {
			row.Set("time", "00:00")
		}
	}
	if need("days") && !(watching && absent("days")) {
		var raw []string
		if a, ok := o.Get("days").([]any); ok {
			for _, x := range a {
				raw = append(raw, str(x))
			}
		} else {
			raw = strings.Split(str(o.Get("days")), ",")
		}
		seen := map[int]bool{}
		var days []string
		for _, x := range raw {
			f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			n := int(f)
			if err != nil || float64(n) != f || n < 0 || n > 6 || seen[n] {
				continue
			}
			seen[n] = true
			days = append(days, strconv.Itoa(n))
		}
		if len(days) == 0 {
			return nil, fail("Pick at least one day")
		}
		sort.Strings(days)
		row.Set("days", strings.Join(days, ","))
	}
	if need("time") && !(watching && absent("time")) {
		if !hhmm.MatchString(str(o.Get("time"))) {
			return nil, fail("Time is HH:MM, 24-hour")
		}
		row.Set("time", str(o.Get("time")))
	}
	if need("tz") {
		tz := str(o.Get("tz"))
		if tz == "" {
			tz = "UTC"
		}
		if !validZone(tz) {
			return nil, fail("Unknown time zone " + tz)
		}
		row.Set("tz", tz)
	}
	if o.Has("mode") && !isUndef(o.Get("mode")) {
		m := o.Get("mode")
		if m != nil && !inList(Modes, str(m)) {
			return nil, fail("Unknown mode " + str(m))
		}
		row.Set("mode", m)
	}
	for _, kc := range [][2]string{{"modelId", "model_id"}, {"providerId", "provider_id"}, {"effort", "effort"}} {
		if o.Has(kc[0]) && !isUndef(o.Get(kc[0])) {
			if truthy(o.Get(kc[0])) {
				row.Set(kc[1], o.Get(kc[0]))
			} else {
				row.Set(kc[1], nil)
			}
		}
	}
	if o.Has("enabled") && !isUndef(o.Get("enabled")) {
		row.Set("enabled", truthy(o.Get("enabled")))
	}
	if o.Has("keepBoard") && !isUndef(o.Get("keepBoard")) {
		row.Set("keep_board", truthy(o.Get("keepBoard")))
	}
	return row, nil
}

func (s *Service) AddSchedule(o *Obj) (*Obj, error) {
	row, err := s.scheduleFields(o, false)
	if err != nil {
		return nil, err
	}
	return scheduleView(s.Store.AddSchedule(row)), nil
}

func (s *Service) UpdateSchedule(id string, o *Obj) (*Obj, error) {
	was := s.Store.GetSchedule(id)
	if was == nil {
		return nil, fail("No such schedule", 404)
	}
	row, err := s.scheduleFields(o, true)
	if err != nil {
		return nil, err
	}
	// A different page starts again from its first look.
	if row.Has("watch") && row.ObjAt("watch").Str("url") != was.ObjAt("watch").Str("url") {
		row.Set("watch_hash", nil).Set("checked_at", nil)
		os.Remove(watchFile(s.Store.Dir, id))
	}
	return scheduleView(s.Store.UpdateSchedule(id, row)), nil
}

// DeleteSchedule puts a schedule in the archive; with runs, the sessions it started go there too.
func (s *Service) DeleteSchedule(id string, runs bool) (*Obj, error) {
	if !s.Store.DeleteSchedule(id) {
		return nil, fail("No such schedule", 404)
	}
	if runs {
		for _, r := range s.Store.SessionsOfSchedule(id) {
			if r.Str("archived_at") == "" {
				s.ArchiveSession(r.Str("id"), true)
			}
		}
	}
	return O("ok", true), nil
}

// RunSchedule starts a schedule's session now, as its time would; for a watch, with what
// changed on its page.
func (s *Service) RunSchedule(id string, added ...string) (*Obj, error) {
	sch := s.Store.GetSchedule(id)
	if sch == nil {
		return nil, fail("No such schedule", 404)
	}
	o := O("projectId", sch.Str("project_id"), "title", sch.Str("title"))
	for _, kc := range [][2]string{{"mode", "mode"}, {"provider_id", "providerId"}, {"model_id", "modelId"}, {"effort", "effort"}} {
		if v := sch.Str(kc[0]); v != "" {
			o.Set(kc[1], v)
		}
	}
	ss, err := s.CreateSession(o)
	if err != nil {
		return nil, err
	}
	s.Runtime.Emit("session", s.Store.UpdateSession(ss.Str("id"), O("schedule_id", id, "budget", s.Spending().Settings().Num("run_cap"))))
	s.Store.UpdateSchedule(id, O("last_run_at", isoNow()))
	// A schedule that keeps one board: the version before this run is kept, and the run is told where the board is.
	prompt := sch.Str("prompt")
	if w := sch.ObjAt("watch"); w != nil {
		a := ""
		if len(added) > 0 {
			a = added[0]
		}
		prompt = WatchPrompt(prompt, w.Str("url"), a)
	}
	if p := s.Store.GetProject(sch.Str("project_id")); p != nil && truthy(sch.Get("keep_board")) {
		SnapshotBoard(p.Str("path"), sch.Str("title"))
		prompt += "\n\n" + BoardNote(p.Str("path"), sch.Str("title"))
	}
	if _, err := s.Send(ss.Str("id"), prompt, SendOpts{}); err != nil {
		return nil, err
	}
	return s.Session(ss.Str("id"))
}

// Research is the Research project: a folder in the projects folder, made on first use.
func (s *Service) Research() (*Obj, error) {
	dir := filepath.Join(s.ProjectsDir(), "research")
	os.MkdirAll(dir, 0o755)
	return s.AddProject(O("path", dir, "name", "Research", "init", true))
}

// --- reports -----------------------------------------------------------------------

func ReportsDir(attachments string) string { return filepath.Join(attachments, "reports") }

func ReportsNote(dir string) string {
	return "# Reports for the person\n\nWhen the person asked for something to read or use - research, a shortlist, a comparison, a plan, emails to send - put it in this session's reports folder, " + dir + " (create it if it is not there), and give its full path in your reply, so the person can open it from there. Bench lists it on the person's phone and Mac, where they read it later, often away from you. Pick the format by what they will do with it:\n\n" +
		"- To read: Markdown (.md). Lead with the answer, then the detail; links inline.\n" +
		"- To use: one self-contained HTML page (.html) when it needs sorting, filtering, checkboxes or a chart. Inline its CSS and script; it gets no network. Use the CSS variables --bg, --surface, --text, --muted, --accent, --line for colours, so it matches the person's light or dark theme, and keep state in localStorage. For choices use buttons or chips, not <select>: a select opens the phone's own unstyled picker.\n" +
		"- Emails to send: a drafts file (name.drafts.json): {\"title\": \"...\", \"drafts\": [{\"to\": \"address\", \"subject\": \"...\", \"body\": \"plain text\", \"why\": \"one line on why this person\"}]}. Bench never sends them; the person opens each in their own email app. Never send email yourself.\n\n" +
		"One file per output, with a clear name - it is what the person sees. Mixing is fine: a job hunt can be an HTML board and a drafts file.\n\n" +
		"When there is an obvious next step the person may want, end your reply with it on its own line, as \"Then: \" and the step in a few words they would say themselves (\"Then: Draft cold emails for the top 3\"). Two at most; none when nothing follows."
}

func reportKind(file string) string {
	l := strings.ToLower(file)
	switch {
	case strings.HasSuffix(file, ".drafts.json"):
		return "drafts"
	case strings.HasSuffix(l, ".html") || strings.HasSuffix(l, ".htm"):
		return "page"
	case strings.HasSuffix(l, ".md") || strings.HasSuffix(l, ".markdown"):
		return "report"
	}
	return "file"
}

var (
	mdHeading = regexp.MustCompile(`(?m)^#\s+(.+)$`)
	htmlTitle = regexp.MustCompile(`(?i)<title>([^<]+)</title>`)
	lastExt   = regexp.MustCompile(`\.drafts\.json$|\.[^.]+$`)
)

func reportTitle(full, kind string) string {
	name := lastExt.ReplaceAllString(filepath.Base(full), "")
	b, err := os.ReadFile(full)
	if err != nil {
		return name
	}
	head := string(b)
	if len(head) > 20000 {
		head = head[:20000]
	}
	switch kind {
	case "report":
		if m := mdHeading.FindStringSubmatch(head); m != nil && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	case "page":
		if m := htmlTitle.FindStringSubmatch(head); m != nil && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	case "drafts":
		if d, ok := ParseJSON(string(b)).(*Obj); ok && truthy(d.Get("title")) {
			return str(d.Get("title"))
		}
	}
	return name
}

// reportPreview adds what Home shows of a report without opening it: "gist", its first
// paragraph, and "preview", up to three lines of what it lists ({title, sub}). For drafts, the
// first unsent emails: who to, and the subject.
func reportPreview(item *Obj, full, kind string) {
	switch kind {
	case "drafts":
		lines := []any{}
		for _, x := range draftList(full) {
			d, ok := x.(*Obj)
			if !ok || truthy(d.Get("sent_at")) {
				continue
			}
			lines = append(lines, O("title", clip(d.Str("subject"), 90), "sub", clip("To "+d.Str("to"), 60)))
			if len(lines) == 2 {
				break
			}
		}
		item.Set("preview", lines)
	case "report", "board":
		b, err := os.ReadFile(full)
		if err != nil {
			return
		}
		text := string(b)
		if len(text) > 40000 {
			text = text[:40000]
		}
		gist, lines := mdPreview(text)
		if gist != "" {
			item.Set("gist", gist)
		}
		if len(lines) > 0 {
			item.Set("preview", lines)
		}
	}
}

var mdMark = regexp.MustCompile(`\*\*|__|` + "`" + `|\[([^\]]*)\]\([^)]*\)`)

func plainMD(s string) string {
	return strings.TrimSpace(mdMark.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "[") {
			return mdMark.FindStringSubmatch(m)[1]
		}
		return ""
	}))
}

// mdPreview: the first paragraph after the title, and the first three items the report lists
// (sub-headings, else list items), each split at a dash or colon into a title and the rest.
func mdPreview(text string) (string, []any) {
	gist := ""
	var heads, items []any
	para := []string{}
	split := func(s string) *Obj {
		s = plainMD(s)
		for _, sep := range []string{" — ", " – ", " - ", ": "} {
			if i := strings.Index(s, sep); i > 0 && i < 70 {
				return O("title", clip(strings.TrimSpace(s[:i]), 70), "sub", clip(strings.TrimSpace(s[i+len(sep):]), 90))
			}
		}
		return O("title", clip(s, 90))
	}
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(l, "# "):
			continue
		case strings.HasPrefix(l, "## ") || strings.HasPrefix(l, "### "):
			if gist == "" && len(para) > 0 {
				gist = strings.Join(para, " ")
			}
			h := strings.TrimSpace(strings.TrimLeft(l, "#"))
			if len(heads) < 3 && !strings.EqualFold(h, "summary") && !strings.EqualFold(h, "sources") {
				heads = append(heads, split(h))
			}
		case strings.HasPrefix(l, "- ") || strings.HasPrefix(l, "* ") || (len(l) > 3 && l[0] >= '0' && l[0] <= '9' && strings.HasPrefix(l[1:], ". ")):
			if gist == "" && len(para) > 0 {
				gist = strings.Join(para, " ")
			}
			if len(items) < 3 {
				items = append(items, split(strings.TrimSpace(l[strings.Index(l, " ")+1:])))
			}
		case l == "" || strings.HasPrefix(l, "|") || strings.HasPrefix(l, ">") || strings.HasPrefix(l, "!["):
			if gist == "" && len(para) > 0 {
				gist = strings.Join(para, " ")
			}
		default:
			if gist == "" {
				para = append(para, l)
			}
		}
	}
	if gist == "" && len(para) > 0 {
		gist = strings.Join(para, " ")
	}
	lines := heads
	if len(lines) == 0 {
		lines = items
	}
	return clip(plainMD(gist), 220), lines
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func draftList(full string) []any {
	b, err := os.ReadFile(full)
	if err != nil {
		return nil
	}
	if d, ok := ParseJSON(string(b)).(*Obj); ok {
		if a, ok := d.Get("drafts").([]any); ok {
			return a
		}
	}
	return nil
}

func (s *Service) Reports() []*Obj {
	root := filepath.Join(s.Store.Dir, "attachments")
	out := []*Obj{}
	ids, _ := os.ReadDir(root)
	for _, e := range ids {
		ss := s.Store.GetSession(e.Name())
		if ss == nil {
			continue
		}
		dir := ReportsDir(filepath.Join(root, e.Name()))
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, f := range files {
			full := filepath.Join(dir, f.Name())
			st, err := os.Stat(full)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			kind := reportKind(f.Name())
			modified := isoTime(st.ModTime())
			seen := ss.Str("seen_at") != "" && ss.Str("seen_at") >= modified
			var schedID any
			if v := ss.Str("schedule_id"); v != "" {
				schedID = v
			}
			item := O("session_id", e.Name(), "path", full, "name", f.Name(), "kind", kind, "title", reportTitle(full, kind), "size", st.Size(), "modified", modified, "seen", seen, "schedule_id", schedID)
			if kind == "drafts" {
				list := draftList(full)
				unsent := 0
				for _, x := range list {
					if d, ok := x.(*Obj); !ok || !truthy(d.Get("sent_at")) {
						unsent++
					}
				}
				item.Set("drafts", len(list))
				item.Set("unsent", unsent)
			}
			reportPreview(item, full, kind)
			out = append(out, item)
		}
	}
	out = append(out, s.boardReports()...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Str("modified") > out[j].Str("modified") })
	return out
}

func (s *Service) MarkDraft(sessionID, file string, index int, sent bool) (*Obj, error) {
	if _, err := s.Session(sessionID); err != nil {
		return nil, err
	}
	dir := ReportsDir(s.Runtime.AttachmentsDir(sessionID))
	full := filepath.Join(dir, filepath.Base(file))
	st, err := os.Stat(full)
	if err != nil || reportKind(full) != "drafts" {
		return nil, fail("No such drafts file", 404)
	}
	b, _ := os.ReadFile(full)
	d, ok := ParseJSON(string(b)).(*Obj)
	if !ok {
		return nil, fail("No such draft", 404)
	}
	list, _ := d.Get("drafts").([]any)
	if index < 0 || index >= len(list) {
		return nil, fail("No such draft", 404)
	}
	item, ok := list[index].(*Obj)
	if !ok {
		return nil, fail("No such draft", 404)
	}
	if sent {
		item.Set("sent_at", isoNow())
	} else {
		item.Delete("sent_at")
	}
	os.WriteFile(full, ToJSON(d), 0o644)
	os.Chtimes(full, st.ModTime(), st.ModTime())
	var at any
	if sent {
		at = item.Get("sent_at")
	}
	return O("ok", true, "sent_at", at), nil
}

func inList(list []string, x string) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}
