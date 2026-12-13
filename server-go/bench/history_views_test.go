package bench

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The old tables, exactly as the server before this change created them: task_log from the
// main schema plus the kind column a later ALTER TABLE added, and activity from activity.go.
const legacyHistorySchema = `
  CREATE TABLE task_log(id INTEGER PRIMARY KEY AUTOINCREMENT,task_id TEXT NOT NULL,session_id TEXT,decision TEXT NOT NULL,evidence TEXT NOT NULL,created_at TEXT NOT NULL);
  CREATE INDEX task_log_by_task ON task_log(task_id,id);
  ALTER TABLE task_log ADD COLUMN kind TEXT NOT NULL DEFAULT 'decision';
  CREATE TABLE activity(id INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,kind TEXT NOT NULL,title TEXT NOT NULL,
    by TEXT,detail TEXT,session_id TEXT,undo TEXT);
  CREATE INDEX activity_by_at ON activity(at);`

// legacyHistory turns a fresh store back into one from before the change: the views go, the
// old tables come back, seeded with rows that cover every column's odd cases.
func legacyHistory(t *testing.T, svc *Service, taskID, sessionID string) {
	t.Helper()
	for _, q := range []string{"DROP VIEW task_log", "DROP VIEW activity", "DROP INDEX events_task_log", "DROP INDEX events_activity", "DROP INDEX events_undone"} {
		if _, err := svc.Store.DB.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if _, err := svc.Store.DB.Exec(legacyHistorySchema); err != nil {
		t.Fatal(err)
	}
	day := func(d int, clock string) string {
		return time.Now().UTC().Add(-time.Duration(d)*24*time.Hour).Format("2006-01-02") + "T" + clock + "Z"
	}
	// Ids with gaps, as deletes and failed inserts leave them; ids larger than any event's.
	for _, r := range [][]any{
		{3, taskID, sessionID, "Use the Go server", "conformance: 225 of 225", day(3, "09:00:00.000"), "decision"},
		{7, taskID, nil, "Loop ended: done", "check passed\nexit 0", day(2, "10:15:30.250"), "loop"},
		{9, taskID, "", "Review by \"Sonnet\"", "Findings: café, naïve, 日本語 and a \\ backslash", day(1, "23:59:59.999"), "review"},
		{40, "other-task", sessionID, "Not this task", "-", day(1, "01:00:00.000"), "decision"},
	} {
		if _, err := svc.Store.DB.Exec("INSERT INTO task_log(id,task_id,session_id,decision,evidence,created_at,kind) VALUES(?,?,?,?,?,?,?)", r...); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range [][]any{
		{2, day(5, "08:00:00.000"), "never", "Stopped before it could send email", "In Inbox", "On your Never list", sessionID, nil},
		{5, day(4, "03:00:00.000"), "housekeeping", "Archived 2 conversations", "Housekeeping", "Not opened in 30 days", nil, `{"sessions":["a","b"]}`},
		{6, day(3, "03:00:00.000"), "housekeeping", "Archived 1 conversation", "Housekeeping", "Not opened in 30 days · undone", nil, nil},
		{11, day(1, "03:00:00.000"), "housekeeping", "Freed 12 MB", nil, nil, nil, nil},
		{12, day(1, "04:00:00.000"), "never", "Stopped before it could \"rm -rf\" ✓", "Never rule", "", "", nil},
		{13, day(40, "04:00:00.000"), "housekeeping", "Too old for the screen", "Housekeeping", "", nil, nil},
	} {
		if _, err := svc.Store.DB.Exec(`INSERT INTO activity(id,at,kind,title,by,detail,session_id,undo) VALUES(?,?,?,?,?,?,?,?)`, r...); err != nil {
			t.Fatal(err)
		}
	}
}

func rawGet(t *testing.T, ts *httptest.Server, path string) string {
	t.Helper()
	resp, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %d %s", path, resp.StatusCode, b)
	}
	return string(b)
}

func rawPost(t *testing.T, ts *httptest.Server, path string) (int, string) {
	t.Helper()
	resp, err := http.Post(ts.URL+path, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// historyReads is every reader of the old tables, as bytes: the routes, the task tool's list,
// the morning brief's query and the undo lookup.
func historyReads(t *testing.T, svc *Service, ts *httptest.Server, taskID string) map[string]string {
	t.Helper()
	since := isoTime(time.Now().Add(-30 * 24 * time.Hour))
	return map[string]string{
		"GET /api/activity":          rawGet(t, ts, "/api/activity?days=30"),
		"GET /api/activity (7 days)": rawGet(t, ts, "/api/activity"),
		"GET /api/tasks/:id/log":     rawGet(t, ts, "/api/tasks/"+taskID+"/log"),
		"GET other task's log":       string(ToJSON(svc.Store.ListLog("other-task", 500))),
		"ListLog limit 2":            string(ToJSON(svc.Store.ListLog(taskID, 2))),
		"morning brief nevers":       string(ToJSON(svc.Store.all("SELECT * FROM activity WHERE kind='never' AND at >= ? ORDER BY at", since))),
		"undo lookup by text id":     string(ToJSON(svc.Store.one("SELECT * FROM activity WHERE id=?", "5"))),
		"columns of task_log":        string(ToJSON(svc.Store.all("SELECT * FROM task_log ORDER BY id"))),
		"columns of activity":        string(ToJSON(svc.Store.all("SELECT * FROM activity ORDER BY id"))),
	}
}

func historyFixture(t *testing.T) (*Service, *httptest.Server, string, string) {
	t.Helper()
	svc := testService(t)
	p, err := svc.AddProject(O("path", t.TempDir(), "name", "History", "init", true))
	if err != nil {
		t.Fatal(err)
	}
	task := svc.Store.AddTask(O("id", NewID(), "project_id", p.Str("id"), "title", "Old work", "branch", "b", "worktree", t.TempDir()))
	ss, err := svc.CreateSession(O("projectId", p.Str("id"), "title", "On the vault"))
	if err != nil {
		t.Fatal(err)
	}
	svc.Store.exec("UPDATE sessions SET unit_id='01VAULT', task_id=? WHERE id=?", task.Str("id"), ss.Str("id"))
	ts := httptest.NewServer(NewServer(svc, AppRoot))
	t.Cleanup(ts.Close)
	return svc, ts, task.Str("id"), ss.Str("id")
}

// TestHistoryViewsGiveTheOldAnswers seeds a database as the old server left it, reads every
// reader of activity and task_log, moves the tables into events, and reads them all again:
// the answers are byte for byte the same, ids and times included.
func TestHistoryViewsGiveTheOldAnswers(t *testing.T) {
	svc, ts, taskID, sid := historyFixture(t)
	// Lab events from before: their ids are below the old tables' largest ids.
	for i := 0; i < 3; i++ {
		insertEvent(svc.Store.DB, nil, newEvent("01VAULT", "web", "part.started", "supervisor", "", "Started", O()))
	}
	legacyHistory(t, svc, taskID, sid)
	before := historyReads(t, svc, ts, taskID)
	if !strings.Contains(before["GET /api/tasks/:id/log"], "Use the Go server") || !strings.Contains(before["GET /api/activity"], "Archived 2 conversations") {
		t.Fatalf("the seeded rows are not read: %v", before)
	}
	if strings.Contains(before["GET /api/activity"], "Too old for the screen") {
		t.Fatal("the 40-day row should be outside the window")
	}

	if err := svc.Store.historyViews(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"task_log", "activity"} {
		if r := svc.Store.one("SELECT type FROM sqlite_master WHERE name=?", name); r == nil || r.Str("type") != "view" {
			t.Fatalf("%s is not a view: %v", name, r)
		}
	}
	after := historyReads(t, svc, ts, taskID)
	for k, want := range before {
		if after[k] != want {
			t.Fatalf("%s changed after the move:\nbefore %s\nafter  %s", k, want, after[k])
		}
	}

	// The move happens once: another pass, and opening the store again, change nothing.
	count := func() float64 { return svc.Store.one("SELECT COUNT(*) AS n FROM events").Num("n") }
	n := count()
	if n != 3+4+6 {
		t.Fatalf("events after the move: %v", n)
	}
	if err := svc.Store.historyViews(); err != nil {
		t.Fatal(err)
	}
	again, err := NewStore(svc.Store.Root)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if count() != n {
		t.Fatalf("a second pass copied again: %v then %v", n, count())
	}
	for k, want := range before {
		if got := historyReads(t, svc, ts, taskID)[k]; got != want {
			t.Fatalf("%s changed after a second pass", k)
		}
	}

	// The moved rows are events with the right kinds, actors and Unit, at their old times.
	ev := svc.Store.one("SELECT * FROM events WHERE kind='task.decision' AND json_extract(data,'$.legacy_id')=3")
	if ev == nil || ev.Str("unit_id") != "01VAULT" || ev.Str("actor_kind") != "agent" || ev.Str("actor_id") != sid ||
		ev.Str("summary") != "Use the Go server" || !strings.HasSuffix(ev.Str("at"), "T09:00:00.000Z") {
		t.Fatalf("moved task row: %v", ev)
	}
	if ev := svc.Store.one("SELECT * FROM events WHERE kind='task.loop'"); ev == nil || ev.Str("actor_kind") != "person" || ev.Str("unit_id") != "" {
		t.Fatalf("moved loop row with no session: %v", ev)
	}
	if ev := svc.Store.one("SELECT * FROM events WHERE kind='activity.housekeeping' AND json_extract(data,'$.legacy_id')=5"); ev == nil ||
		ev.Str("actor_kind") != "schedule" || ev.Str("actor_id") != "housekeeping" {
		t.Fatalf("moved housekeeping row: %v", ev)
	}
	if ev := svc.Store.one("SELECT * FROM events WHERE kind='activity.never' AND json_extract(data,'$.legacy_id')=2"); ev == nil || ev.Str("unit_id") != "01VAULT" {
		t.Fatalf("moved never row: %v", ev)
	}

	// Undo through the old route, with an old id: the row reads as the old UPDATE left it.
	if code, body := rawPost(t, ts, "/api/activity/5/undo"); code != 200 || !strings.Contains(body, `"restored"`) {
		t.Fatalf("undo: %d %s", code, body)
	}
	row := svc.Store.one("SELECT * FROM activity WHERE id=5")
	if row.Str("detail") != "Not opened in 30 days · undone" || row.Get("undo") != nil {
		t.Fatalf("undone row: %v", row)
	}
	if code, _ := rawPost(t, ts, "/api/activity/5/undo"); code != 404 {
		t.Fatalf("a second undo: %d", code)
	}
	if u := svc.Store.one("SELECT * FROM events WHERE kind='activity.undone'"); u == nil || u.Str("actor_kind") != "person" ||
		svc.Store.one("SELECT id FROM events WHERE id=?", u.Get("caused_by")) == nil {
		t.Fatalf("undo event: %v", u)
	}
	// Undo writes an event and changes no event: the moved row is as it was.
	if ev := svc.Store.one("SELECT data FROM events WHERE json_extract(data,'$.legacy_id')=5 AND kind='activity.housekeeping'"); !strings.Contains(ev.Str("data"), `"undo":"{\"sessions\":[\"a\",\"b\"]}"`) {
		t.Fatalf("the undone row's event was changed: %v", ev)
	}

	// New writes are events and appear in the views, with ids after every old one.
	entry, err := svc.LogDecision(sid, "Keep the views", "byte-identical reads")
	if err != nil {
		t.Fatal(err)
	}
	svc.Store.AddActivity("never", "Stopped before it could push", "In On the vault", "On your Never list", sid, nil)
	svc.Store.AddActivity("housekeeping", "Archived 1 conversation", "Housekeeping", "Not opened in 30 days", "", O("sessions", []any{"c"}))
	if entry.Num("id") <= 40 {
		t.Fatalf("a new id is not after the old ones: %v", entry.Num("id"))
	}
	logRows := svc.Store.ListLog(taskID, 500)
	if len(logRows) != 4 || logRows[0].Str("decision") != "Keep the views" || logRows[0].Num("id") != entry.Num("id") ||
		logRows[0].Str("session_id") != sid || logRows[0].Str("kind") != "decision" || logRows[0].Str("created_at") != entry.Str("created_at") {
		t.Fatalf("new log row in the view: %s", ToJSON(logRows))
	}
	if strings.Join(logRows[0].Keys(), ",") != "id,task_id,session_id,decision,evidence,created_at,kind" {
		t.Fatalf("task_log columns: %v", logRows[0].Keys())
	}
	te := svc.Store.one("SELECT * FROM events WHERE id=?", entry.Num("id"))
	if te == nil || te.Str("kind") != "task.decision" || te.Str("unit_id") != "01VAULT" || te.Str("actor_id") != sid {
		t.Fatalf("new log event: %v", te)
	}
	acts := svc.Activity(7).Get("items").([]*Obj)
	var newer *Obj
	for _, it := range acts {
		if it.Str("title") == "Archived 1 conversation" && it.Get("undo") == true {
			newer = it
		}
	}
	if newer == nil || newer.Num("id") <= entry.Num("id") {
		t.Fatalf("new activity in the view: %s", ToJSON(acts))
	}
	if strings.Join(svc.Store.one("SELECT * FROM activity WHERE id=?", newer.Num("id")).Keys(), ",") != "id,at,kind,title,by,detail,session_id,undo" {
		t.Fatal("activity columns changed")
	}
	if ev := svc.Store.one("SELECT * FROM events WHERE kind='activity.never' AND summary='Stopped before it could push'"); ev == nil || ev.Str("unit_id") != "01VAULT" {
		t.Fatalf("new never event: %v", ev)
	}
	// A new row can be undone too.
	if code, body := rawPost(t, ts, fmt.Sprintf("/api/activity/%d/undo", int64(newer.Num("id")))); code != 200 {
		t.Fatalf("undo a new row: %d %s", code, body)
	}
}

// TestHistoryViewsOnAFreshDatabase: a new database has the views from the start, reads the
// task log through its index, and the lab's history keeps them apart unless asked.
func TestHistoryViewsOnAFreshDatabase(t *testing.T) {
	svc := testService(t)
	for _, name := range []string{"task_log", "activity"} {
		if r := svc.Store.one("SELECT type FROM sqlite_master WHERE name=?", name); r == nil || r.Str("type") != "view" {
			t.Fatalf("%s: %v", name, r)
		}
	}
	// The task log is read through the partial index, not a scan of every event.
	plan := ToJSON(svc.Store.all("EXPLAIN QUERY PLAN SELECT * FROM task_log WHERE task_id=? ORDER BY id DESC LIMIT 500", "x"))
	if !strings.Contains(string(plan), "events_task_log") {
		t.Fatalf("plan: %s", plan)
	}
	plan = ToJSON(svc.Store.all("EXPLAIN QUERY PLAN SELECT * FROM activity WHERE at >= ? ORDER BY at DESC LIMIT 200", "x"))
	if !strings.Contains(string(plan), "events_activity") {
		t.Fatalf("activity plan: %s", plan)
	}
	// The lab's history leaves the task and activity events out unless they are asked for.
	svc.Store.AddLog(O("task_id", "t1", "session_id", nil, "decision", "d", "evidence", "e"))
	svc.Store.AddActivity("housekeeping", "Freed 1 MB", "Housekeeping", "", "", nil)
	insertEvent(svc.Store.DB, nil, newEvent("u1", "", "part.started", "supervisor", "", "Started", O()))
	if evs := arr(svc.Lab.Events(LabEventQuery{}).Get("events")); len(evs) != 1 {
		t.Fatalf("default history: %s", ToJSON(evs))
	}
	if evs := arr(svc.Lab.Events(LabEventQuery{Kind: "task."}).Get("events")); len(evs) != 1 {
		t.Fatalf("asked for task events: %s", ToJSON(evs))
	}
	if evs := arr(svc.Lab.Events(LabEventQuery{Kind: "activity.housekeeping"}).Get("events")); len(evs) != 1 {
		t.Fatalf("asked for activity events: %s", ToJSON(evs))
	}
}

// TestHistoryMoveIsAllOrNothing: a move that fails part way leaves the old table, with all its
// rows, and copies nothing into events; the next open moves it whole.
func TestHistoryMoveIsAllOrNothing(t *testing.T) {
	svc, _, taskID, sid := historyFixture(t)
	legacyHistory(t, svc, taskID, sid)
	// A trigger stands in for a crash halfway through the copy.
	svc.Store.DB.Exec(`CREATE TRIGGER crash BEFORE INSERT ON events WHEN json_extract(NEW.data,'$.legacy_id')=9 BEGIN SELECT RAISE(ABORT,'crash'); END`)
	if err := svc.Store.historyViews(); err == nil {
		t.Fatal("the move did not fail")
	}
	if r := svc.Store.one("SELECT type FROM sqlite_master WHERE name='task_log'"); r.Str("type") != "table" {
		t.Fatalf("task_log after a failed move: %v", r)
	}
	if n := svc.Store.one("SELECT COUNT(*) AS n FROM events WHERE kind GLOB 'task.*'").Num("n"); n != 0 {
		t.Fatalf("%v rows copied by a failed move", n)
	}
	svc.Store.DB.Exec("DROP TRIGGER crash")
	if err := svc.Store.historyViews(); err != nil {
		t.Fatal(err)
	}
	if n := len(svc.Store.all("SELECT * FROM task_log")); n != 4 {
		t.Fatalf("rows after the retry: %d", n)
	}
}
