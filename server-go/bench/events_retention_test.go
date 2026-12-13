package bench

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// retentionNow is a fixed "now" so the day boundaries are exact: the cutoff day is
// 2026-06-16, the first day still kept whole.
var retentionNow = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func ago(days int, extra time.Duration) string {
	return isoTime(retentionNow.Add(-time.Duration(days)*24*time.Hour + extra))
}

func addEventAt(t *testing.T, svc *Service, at, unit, kind string) int64 {
	t.Helper()
	ev := newEvent(unit, "web", kind, "supervisor", "", kind+" happened", O("n", 1))
	ev.Set("at", at)
	id, err := insertEvent(svc.Store.DB, nil, ev)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func dumpEvents(svc *Service) string {
	return string(ToJSON(svc.Store.all("SELECT * FROM events ORDER BY id")))
}

// seedRetention writes events around the 180-day line for one Unit, the lab and the history
// views' kinds, and returns the ids of the 181-day events of the Unit.
func seedRetention(t *testing.T, svc *Service) []int64 {
	t.Helper()
	// In time order, as events are written: ids follow time.
	addEventAt(t, svc, ago(200, 0), "", "worker.joined")       // no Unit: a lab-wide summary
	addEventAt(t, svc, ago(200, 0), "01OTHER", "unit.changed") // another Unit, another summary
	addEventAt(t, svc, ago(200, time.Hour), "", "worker.left")
	svc.Store.addHistoryEvent(ago(200, 0), "task.decision", "person", "", "", "Old decision",
		O("task_id", "t1", "session_id", nil, "decision", "Old decision", "evidence", "e", "kind", "decision"), nil)
	svc.Store.addHistoryEvent(ago(200, 0), "activity.housekeeping", "schedule", "housekeeping", "", "Old line",
		O("kind", "housekeeping", "title", "Old line", "by", "Housekeeping", "detail", "", "session_id", nil, "undo", nil), nil)
	// 181 days ago (2026-06-15): three events of the vault, at 06:00, 06:30 and 23:00.
	var old []int64
	old = append(old, addEventAt(t, svc, ago(181, -6*time.Hour), "01VAULT", "part.started"))
	old = append(old, addEventAt(t, svc, ago(181, -5*time.Hour-30*time.Minute), "01VAULT", "promise.broken"))
	old = append(old, addEventAt(t, svc, ago(181, 11*time.Hour), "01VAULT", "part.started"))
	addEventAt(t, svc, ago(180, 0), "01VAULT", "part.started") // 180 days: 2026-06-16, kept
	addEventAt(t, svc, ago(179, 0), "01VAULT", "part.crashed") // 179 days, kept
	return old
}

// TestRetentionBoundaries: 179 and 180 days stay raw, 181 days becomes one summary per Unit
// per day, events with no Unit get a lab-wide one, and the history views' events stay.
func TestRetentionBoundaries(t *testing.T) {
	svc := testService(t)
	old := seedRetention(t, svc)
	if got := eventsCutoffDay(retentionNow); got != "2026-06-16" {
		t.Fatalf("cutoff day %s", got)
	}
	n, removed, err := svc.Store.CompactEvents(retentionNow)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || removed != 6 {
		t.Fatalf("summaries %d, removed %d", n, removed)
	}
	kinds := func(unit string) []string {
		var out []string
		for _, r := range svc.Store.all("SELECT kind FROM events WHERE unit_id=? ORDER BY id", unit) {
			out = append(out, r.Str("kind"))
		}
		return out
	}
	// The vault: its 181-day day is one summary, in the place of its newest event; 180 and 179 stay.
	if got := strings.Join(kinds("01VAULT"), ","); got != "events.summary,part.started,part.crashed" {
		t.Fatalf("vault events: %s", got)
	}
	sum := svc.Store.one("SELECT * FROM events WHERE unit_id='01VAULT' AND kind='events.summary'")
	if int64(sum.Num("id")) != old[2] {
		t.Fatalf("the summary does not take the newest event's id: %v, want %d", sum.Num("id"), old[2])
	}
	if sum.Str("at") != "2026-06-15T23:00:00.000Z" || sum.Str("actor_kind") != "schedule" || sum.Str("actor_id") != "housekeeping" || sum.Str("part") != "" {
		t.Fatalf("summary row: %v", sum)
	}
	if sum.Str("summary") != "Summary of 2026-06-15: 3 events (2 part.started, 1 promise.broken), from 06:00 to 23:00 UTC." {
		t.Fatalf("summary text: %q", sum.Str("summary"))
	}
	if d := sum.Str("data"); d != `{"day":"2026-06-15","scope":"unit","total":3,"counts":{"part.started":2,"promise.broken":1},"first_at":"2026-06-15T06:00:00.000Z","last_at":"2026-06-15T23:00:00.000Z","last_id":`+itoa(old[2])+`}` {
		t.Fatalf("summary data: %s", d)
	}
	// No Unit: a lab-wide summary with an empty unit_id.
	lab := svc.Store.one("SELECT * FROM events WHERE unit_id='' AND kind='events.summary'")
	if lab == nil || !strings.HasPrefix(lab.Str("summary"), "Lab-wide summary of 2026-05-27: 2 events (1 worker.joined, 1 worker.left)") ||
		!strings.Contains(lab.Str("data"), `"scope":"lab"`) {
		t.Fatalf("lab-wide summary: %v", lab)
	}
	if got := strings.Join(kinds("01OTHER"), ","); got != "events.summary" {
		t.Fatalf("other unit: %s", got)
	}
	// The task log and Activity are never compacted.
	if len(svc.Store.ListLog("t1", 10)) != 1 || svc.Store.one("SELECT * FROM activity WHERE title='Old line'") == nil {
		t.Fatal("a task log or activity row was compacted")
	}
	// A second run finds nothing to do and changes nothing.
	before := dumpEvents(svc)
	if n, removed, _ := svc.Store.CompactEvents(retentionNow); n != 0 || removed != 0 || dumpEvents(svc) != before {
		t.Fatalf("a second run did something: %d %d", n, removed)
	}
	// A day later, the 180-day event crosses the line too.
	if n, _, _ := svc.Store.CompactEvents(retentionNow.Add(24 * time.Hour)); n != 1 {
		t.Fatalf("the next day: %d summaries", n)
	}
	if got := strings.Join(kinds("01VAULT"), ","); got != "events.summary,events.summary,part.crashed" {
		t.Fatalf("vault the next day: %s", got)
	}
}

func itoa(n int64) string { return string(ToJSON(float64(n))) }

// TestRetentionCrashBetweenSummaryAndDelete: a run that stops after the summary is written
// and before the raw events are deleted either leaves nothing (one transaction) or, if the
// summary were kept, is finished by the next run without counting anything twice.
func TestRetentionCrashBetweenSummaryAndDelete(t *testing.T) {
	clean := testService(t)
	seedRetention(t, clean)
	if _, _, err := clean.Store.CompactEvents(retentionNow); err != nil {
		t.Fatal(err)
	}
	want := clean.Store.all("SELECT unit_id,kind,at,summary,data FROM events ORDER BY id")

	// A crash inside the transaction: nothing is left behind, and the retry is a clean run.
	svc := testService(t)
	seedRetention(t, svc)
	before := dumpEvents(svc)
	compactHook = func(unit, day string) error { return errors.New("crash") }
	_, _, err := svc.Store.CompactEvents(retentionNow)
	compactHook = nil
	if err == nil {
		t.Fatal("the crash was not reported")
	}
	if dumpEvents(svc) != before {
		t.Fatal("a crashed run left a change")
	}
	if _, _, err := svc.Store.CompactEvents(retentionNow); err != nil {
		t.Fatal(err)
	}
	if got := svc.Store.all("SELECT unit_id,kind,at,summary,data FROM events ORDER BY id"); string(ToJSON(got)) != string(ToJSON(want)) {
		t.Fatalf("after the retry:\n%s\nwant\n%s", ToJSON(got), ToJSON(want))
	}

	// The summary kept and the delete never run: the next run deletes, and counts nothing again.
	svc = testService(t)
	seedRetention(t, svc)
	compactCommitEarly = true
	svc.Store.CompactEvents(retentionNow)
	compactCommitEarly = false
	if n := svc.Store.one("SELECT COUNT(*) AS n FROM events WHERE unit_id='01VAULT' AND at<'2026-06-16' AND kind<>'events.summary'").Num("n"); n != 2 {
		t.Fatalf("the half-done state should keep 2 raw events beside the summary: %v", n)
	}
	if _, _, err := svc.Store.CompactEvents(retentionNow); err != nil {
		t.Fatal(err)
	}
	if got := svc.Store.all("SELECT unit_id,kind,at,summary,data FROM events ORDER BY id"); string(ToJSON(got)) != string(ToJSON(want)) {
		t.Fatalf("after finishing a half-done run:\n%s\nwant\n%s", ToJSON(got), ToJSON(want))
	}
}

// TestRetentionFoldsLateEvents: an old-dated event that arrives after its day was summarised
// is added to that day's summary, which stays one row in its place.
func TestRetentionFoldsLateEvents(t *testing.T) {
	svc := testService(t)
	old := seedRetention(t, svc)
	svc.Store.CompactEvents(retentionNow)
	late := addEventAt(t, svc, ago(181, -7*time.Hour), "01VAULT", "part.crashed")
	if n, removed, _ := svc.Store.CompactEvents(retentionNow); n != 1 || removed != 1 {
		t.Fatalf("late event: %d %d", n, removed)
	}
	rows := svc.Store.all("SELECT * FROM events WHERE unit_id='01VAULT' AND kind='events.summary'")
	if len(rows) != 1 {
		t.Fatalf("%d summaries for one day", len(rows))
	}
	d := jsonCol(rows[0].Get("data")).(*Obj)
	if d.Num("total") != 4 || d.ObjAt("counts").Num("part.crashed") != 1 || d.Str("first_at") != "2026-06-15T05:00:00.000Z" ||
		int64(d.Num("last_id")) != late || int64(rows[0].Num("id")) != old[2] {
		t.Fatalf("merged summary: %v %s", rows[0].Get("id"), ToJSON(d))
	}
}

// TestRetentionInTheHistoryAndHousekeeper: the history reads a summary in its day's place,
// by Unit and by kind, and the daily housekeeping pass compacts and says so in Activity.
func TestRetentionInTheHistoryAndHousekeeper(t *testing.T) {
	svc := testService(t)
	seedRetention(t, svc)
	svc.Housekeep(retentionNow, true)
	page := svc.Lab.Events(LabEventQuery{Unit: "01VAULT"})
	evs := objs(page.Get("events"))
	if len(evs) != 3 || evs[0].Str("kind") != "part.crashed" || evs[2].Str("kind") != "events.summary" || evs[2].ObjAt("data").Num("total") != 3 {
		t.Fatalf("the vault's history, newest first: %s", ToJSON(evs))
	}
	if evs := objs(svc.Lab.Events(LabEventQuery{Kind: "events.summary"}).Get("events")); len(evs) != 3 {
		t.Fatalf("summaries by kind: %d", len(evs))
	}
	// Paging by id still works across a summary.
	if evs := objs(svc.Lab.Events(LabEventQuery{Unit: "01VAULT", Before: int64(evs[0].Num("id")) + 1, Limit: 1}).Get("events")); len(evs) != 1 {
		t.Fatalf("paging: %s", ToJSON(evs))
	}
	var line *Obj
	for _, it := range objs(svc.Activity(7).Get("items")) {
		if strings.HasPrefix(it.Str("title"), "Summarised") {
			line = it
		}
	}
	if line == nil || line.Str("title") != "Summarised 6 old events" || line.Str("detail") != "Events older than 180 days are kept as 3 daily summaries" {
		t.Fatalf("activity line: %v", line)
	}
}
