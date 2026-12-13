package bench

// Events over time (docs/SYSTEMS.md sections 7 and 14b). Raw events are kept for 180 days.
// Once a day the housekeeper turns each older day into one `events.summary` event per Unit
// (counts by kind, the first and the last time), and deletes the raw events it counted.
// Events with no Unit get one lab-wide summary per day, with an empty unit_id.
//
// Where a summary sits. A day's summary takes the id of the newest event it replaces (and
// keeps it when late events are folded in later), and the time of that day's last event, so in the history (newest first, paged by id) it stands where the
// day's events stood, and a paging client or the operator's cursor never sees it as new.
//
// Interrupted work. Each Unit-day is done in one transaction: the newest event is turned into
// the summary, then the rest are deleted. The summary records last_id, the largest id it has
// counted. If a run were cut off after the summary and before the delete, the next run
// counts nothing at or below last_id again: it only deletes those rows. So a day is never
// counted twice, and a run can be repeated at any time.
//
// What is not compacted: the task.* and activity.* events behind the task_log and activity
// views (history_views.go). Those tables were never trimmed, and a task's decision log is
// read whole on the task's Log tab however old the task is.

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	eventsKeepDays = 180
	summaryKind    = "events.summary"
)

// compactHook, for tests, runs between writing a summary and deleting what it counts. An
// error rolls the Unit-day back, as a crash there would.
var compactHook func(unitID, day string) error

// compactCommitEarly, for tests, commits a Unit-day after the summary is written and before
// the delete: the state a crash would leave if the two were not in one transaction.
var compactCommitEarly bool

// eventsCutoffDay is the first day still kept whole: every day before it is older than
// eventsKeepDays from now.
func eventsCutoffDay(now time.Time) string {
	return now.UTC().Add(-eventsKeepDays * 24 * time.Hour).Format("2006-01-02")
}

const compactable = `kind NOT GLOB 'task.*' AND kind NOT GLOB 'activity.*'`

// CompactEvents summarises every day before the cutoff that still has raw events. It returns
// how many summaries it wrote or updated and how many raw events it removed.
func (s *Store) CompactEvents(now time.Time) (summaries, removed int, err error) {
	cutoff := eventsCutoffDay(now)
	var units []string
	for _, r := range s.all("SELECT DISTINCT unit_id FROM events") {
		units = append(units, r.Str("unit_id"))
	}
	for _, unit := range units {
		days := s.all(`SELECT substr(at,1,10) AS day FROM events WHERE unit_id=? AND at<? AND kind<>? AND `+compactable+
			` GROUP BY day ORDER BY day`, unit, cutoff, summaryKind)
		for _, d := range days {
			n, err := s.compactDay(unit, d.Str("day"))
			if err != nil {
				return summaries, removed, err
			}
			if n > 0 {
				summaries++
				removed += n
			}
		}
	}
	return summaries, removed, nil
}

type compactRow struct {
	id       int64
	kind, at string
	data     *Obj
}

// compactDay folds one Unit's raw events of one day into its summary. It returns how many
// raw events it removed.
func (s *Store) compactDay(unit, day string) (int, error) {
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return 0, err
	}
	next := start.Add(24 * time.Hour).Format("2006-01-02")
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,kind,at,data FROM events WHERE unit_id=? AND at>=? AND at<? AND `+compactable+` ORDER BY id`, unit, day, next)
	if err != nil {
		return 0, err
	}
	var all []compactRow
	for _, r := range scanRows(rows) {
		d, _ := jsonCol(r.Get("data")).(*Obj)
		if d == nil {
			d = O()
		}
		all = append(all, compactRow{id: int64(r.Num("id")), kind: r.Str("kind"), at: r.Str("at"), data: d})
	}
	// The summary that has counted the most is the one to build on; anything at or below its
	// last_id, other summaries included, is already in its counts.
	var top *compactRow
	for i := range all {
		if all[i].kind == summaryKind && (top == nil || int64(all[i].data.Num("last_id")) > int64(top.data.Num("last_id"))) {
			top = &all[i]
		}
	}
	counts := map[string]int{}
	first, last := "", ""
	var covered int64
	if top != nil {
		covered = int64(top.data.Num("last_id"))
		if c := top.data.ObjAt("counts"); c != nil {
			for _, k := range c.Keys() {
				counts[k] += int(c.Num(k))
			}
		}
		first, last = top.data.Str("first_at"), top.data.Str("last_at")
	}
	var target, lastID int64
	for _, r := range all {
		if r.id > target {
			target = r.id
		}
		if r.id > lastID {
			lastID = r.id
		}
		if r.kind == summaryKind {
			if top != nil && r.id == top.id {
				continue
			}
			if r.id > covered {
				// A summary nothing has counted yet: add what it counted.
				if c := r.data.ObjAt("counts"); c != nil {
					for _, k := range c.Keys() {
						counts[k] += int(c.Num(k))
					}
				}
				first, last = earliest(first, r.data.Str("first_at")), latest(last, r.data.Str("last_at"))
			}
			continue
		}
		if r.id > covered {
			counts[r.kind]++
			first, last = earliest(first, r.at), latest(last, r.at)
		}
	}
	// The summary keeps the row of the summary it builds on, so it does not move in the
	// history when a late event is folded in; a day's first summary takes its newest event.
	if top != nil {
		target = top.id
	}
	if covered > lastID {
		lastID = covered
	}
	raw := 0
	for _, r := range all {
		if r.kind != summaryKind {
			raw++
		}
	}
	if raw == 0 {
		return 0, nil
	}
	data := summaryData(unit, day, counts, first, last, lastID)
	if _, err := tx.Exec(`UPDATE events SET at=?,part='',kind=?,actor_kind='schedule',actor_id='housekeeping',summary=?,data=?,caused_by=NULL WHERE id=?`,
		last, summaryKind, summaryText(unit, day, counts, first, last), string(ToJSON(data)), target); err != nil {
		return 0, err
	}
	if compactCommitEarly {
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return raw, nil
	}
	if compactHook != nil {
		if err := compactHook(unit, day); err != nil {
			return 0, err
		}
	}
	// The transaction took the write lock when it began (_txlock=immediate), so this range
	// holds exactly the rows read above.
	if _, err := tx.Exec(`DELETE FROM events WHERE unit_id=? AND at>=? AND at<? AND id<>? AND `+compactable, unit, day, next, target); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return raw, nil
}

func earliest(a, b string) string {
	if a == "" || (b != "" && b < a) {
		return b
	}
	return a
}

func latest(a, b string) string {
	if b > a {
		return b
	}
	return a
}

func summaryData(unit, day string, counts map[string]int, first, last string, lastID int64) *Obj {
	c := O()
	total := 0
	for _, k := range sortedKinds(counts) {
		c.Set(k, float64(counts[k]))
		total += counts[k]
	}
	scope := "unit"
	if unit == "" {
		scope = "lab"
	}
	return O("day", day, "scope", scope, "total", float64(total), "counts", c, "first_at", first, "last_at", last, "last_id", float64(lastID))
}

// sortedKinds lists the kinds most frequent first, then by name.
func sortedKinds(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

// summaryText is the line a person reads in the history, for example
// "Summary of 2026-05-01: 3 events (2 part.started, 1 promise.broken), from 09:12 to 17:40 UTC."
func summaryText(unit, day string, counts map[string]int, first, last string) string {
	total := 0
	var parts []string
	for _, k := range sortedKinds(counts) {
		total += counts[k]
		parts = append(parts, fmt.Sprintf("%d %s", counts[k], k))
	}
	head := "Summary of " + day
	if unit == "" {
		head = "Lab-wide summary of " + day
	}
	clock := func(at string) string {
		if len(at) >= 16 {
			return at[11:16]
		}
		return at
	}
	return fmt.Sprintf("%s: %d %s (%s), from %s to %s UTC.", head, total, plural(total, "event"), strings.Join(parts, ", "), clock(first), clock(last))
}

// compactEventsPass is the housekeeper's daily pass. It says what it did in Activity.
func (s *Service) compactEventsPass(at time.Time) {
	n, removed, err := s.Store.CompactEvents(at)
	if err != nil {
		fmt.Fprintln(os.Stderr, "housekeeping: events:", err)
	}
	if n > 0 {
		s.Store.AddActivity("housekeeping", fmt.Sprintf("Summarised %d old %s", removed, plural(removed, "event")), "Housekeeping",
			fmt.Sprintf("Events older than %d days are kept as %s", eventsKeepDays, pluralN(n, "daily summary", "daily summaries")), "", nil)
	}
}
