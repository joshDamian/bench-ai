package bench

// One history, not three (docs/SYSTEMS.md sections 7 and 14b). What used to be kept in the
// `activity` and `task_log` tables is now written to `events`, as `activity.<kind>` and
// `task.<kind>` events with the old fields in data. `activity` and `task_log` are SQL views
// over `events` that give back the exact old columns, so every reader, route and client that
// read the tables keeps working unchanged.
//
// Ids. A row's id in a view is the id it had in the old table when it came from there (kept
// in data as legacy_id), and the event's own id when it was written as an event. When the old
// rows are moved, the events id counter is first raised past the largest old id, so a new id
// can never be the same as an old one and ids keep growing in the order rows were written.
//
// Undo. The old code changed an activity row in place when the person undid it. Events are
// not changed: an `activity.undone` event, caused by the row it undoes, is written instead,
// and the view shows that row as the old UPDATE left it (no undo, " · undone" after detail).

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
)

// The kinds that make up the old tables. Retention leaves them alone, and the lab's history
// shows them only when they are asked for by kind.
const (
	taskKindPrefix     = "task."
	activityKindPrefix = "activity."
	activityUndone     = "activity.undone"
)

// viewID is the id a view row shows: the old table's id, or the event's own.
const viewID = `CAST(COALESCE(json_extract(e.data,'$.legacy_id'), e.id) AS INTEGER)`

// The columns and their order are those of the old tables: task_log got `kind` last, from a
// later ALTER TABLE. CAST gives the id INTEGER affinity, so `WHERE id=?` with a text id
// matches as it did on the old INTEGER PRIMARY KEY.
const taskLogView = `CREATE VIEW IF NOT EXISTS task_log AS SELECT ` + viewID + ` AS id,
  json_extract(e.data,'$.task_id') AS task_id, json_extract(e.data,'$.session_id') AS session_id,
  json_extract(e.data,'$.decision') AS decision, json_extract(e.data,'$.evidence') AS evidence,
  e.at AS created_at, json_extract(e.data,'$.kind') AS kind
  FROM events e WHERE e.kind GLOB 'task.*'`

const activityUndoneExists = `EXISTS(SELECT 1 FROM events u WHERE u.kind='activity.undone' AND u.caused_by=e.id)`

const activityView = `CREATE VIEW IF NOT EXISTS activity AS SELECT ` + viewID + ` AS id,
  e.at AS at, json_extract(e.data,'$.kind') AS kind, json_extract(e.data,'$.title') AS title,
  json_extract(e.data,'$.by') AS "by",
  CASE WHEN ` + activityUndoneExists + ` THEN COALESCE(json_extract(e.data,'$.detail'),'') || ' · undone'
    ELSE json_extract(e.data,'$.detail') END AS detail,
  json_extract(e.data,'$.session_id') AS session_id,
  CASE WHEN ` + activityUndoneExists + ` THEN NULL ELSE json_extract(e.data,'$.undo') END AS undo
  FROM events e WHERE e.kind GLOB 'activity.*' AND e.kind <> 'activity.undone'`

// The task log is read by task, and Activity by time; an undone row is found by caused_by.
// The old Node store (src/store.mjs, still opened by the `bench` CLI) makes task_log and its
// index only where task_log is not a view, since a view cannot be indexed.
const historyIndexes = `
  CREATE INDEX IF NOT EXISTS events_task_log ON events(json_extract(data,'$.task_id'), id) WHERE kind GLOB 'task.*';
  CREATE INDEX IF NOT EXISTS events_activity ON events(at) WHERE kind GLOB 'activity.*';
  CREATE INDEX IF NOT EXISTS events_undone ON events(caused_by) WHERE kind = 'activity.undone';`

// historyViews moves the old tables into events once and puts the views in their place. It
// runs on every open: a database that has the views already is left as it is. Each table is
// moved in one transaction (the copy, the drop and the view together), so a move that is cut
// off leaves the table as it was, and the next open does it again from the start.
func (s *Store) historyViews() error {
	for _, m := range []struct {
		table, view string
		move        func(tx *sql.Tx) error
	}{
		{"task_log", taskLogView, moveTaskLog},
		{"activity", activityView, moveActivity},
	} {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		var typ string
		tx.QueryRow("SELECT type FROM sqlite_master WHERE name=?", m.table).Scan(&typ)
		if typ == "table" {
			if err := m.move(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("moving %s into events: %w", m.table, err)
			}
			if _, err := tx.Exec("DROP TABLE " + m.table); err != nil {
				tx.Rollback()
				return err
			}
		}
		if _, err := tx.Exec(m.view); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	_, err := s.DB.Exec(historyIndexes)
	return err
}

// raiseEventIDs makes the next event id larger than every id in table.
func raiseEventIDs(tx *sql.Tx, table string) error {
	var n sql.NullInt64
	if err := tx.QueryRow("SELECT MAX(id) FROM " + table).Scan(&n); err != nil {
		return err
	}
	var seq sql.NullInt64
	tx.QueryRow("SELECT MAX(id) FROM events").Scan(&seq)
	var have sql.NullInt64
	err := tx.QueryRow("SELECT seq FROM sqlite_sequence WHERE name='events'").Scan(&have)
	top := n.Int64
	if seq.Int64 > top {
		top = seq.Int64
	}
	if have.Int64 > top {
		top = have.Int64
	}
	if err == sql.ErrNoRows {
		_, err = tx.Exec("INSERT INTO sqlite_sequence(name,seq) VALUES('events',?)", top)
		return err
	}
	_, err = tx.Exec("UPDATE sqlite_sequence SET seq=? WHERE name='events'", top)
	return err
}

func hasColumn(tx *sql.Tx, table, col string) bool {
	rows, err := tx.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for _, r := range scanRows(rows) {
		if r.Str("name") == col {
			return true
		}
	}
	return false
}

func moveTaskLog(tx *sql.Tx) error {
	if !hasColumn(tx, "task_log", "kind") {
		if _, err := tx.Exec("ALTER TABLE task_log ADD COLUMN kind TEXT NOT NULL DEFAULT 'decision'"); err != nil {
			return err
		}
	}
	if err := raiseEventIDs(tx, "task_log"); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO events(at,unit_id,part,kind,actor_kind,actor_id,summary,data,caused_by)
	  SELECT t.created_at, COALESCE(se.unit_id,''), '', 'task.' || t.kind,
	    CASE WHEN COALESCE(t.session_id,'')<>'' THEN 'agent' ELSE 'person' END, COALESCE(t.session_id,''), t.decision,
	    json_object('legacy_id',t.id,'task_id',t.task_id,'session_id',t.session_id,'decision',t.decision,
	      'evidence',t.evidence,'kind',t.kind), NULL
	  FROM task_log t LEFT JOIN sessions se ON se.id=t.session_id ORDER BY t.id`)
	return err
}

func moveActivity(tx *sql.Tx) error {
	if err := raiseEventIDs(tx, "activity"); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO events(at,unit_id,part,kind,actor_kind,actor_id,summary,data,caused_by)
	  SELECT a.at, COALESCE(se.unit_id,''), '', 'activity.' || a.kind,
	    CASE WHEN COALESCE(a.session_id,'')<>'' THEN 'agent' WHEN a.kind='housekeeping' THEN 'schedule' ELSE 'agent' END,
	    CASE WHEN COALESCE(a.session_id,'')<>'' THEN a.session_id WHEN a.kind='housekeeping' THEN 'housekeeping' ELSE '' END,
	    a.title,
	    json_object('legacy_id',a.id,'kind',a.kind,'title',a.title,'by',a."by",'detail',a.detail,
	      'session_id',a.session_id,'undo',a.undo), NULL
	  FROM activity a LEFT JOIN sessions se ON se.id=a.session_id ORDER BY a.id`)
	return err
}

// sessionUnit is the Unit a session works on, or "".
func (s *Store) sessionUnit(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	if r := s.one("SELECT unit_id FROM sessions WHERE id=?", sessionID); r != nil {
		return r.Str("unit_id")
	}
	return ""
}

// addHistoryEvent writes one event for a row of the old tables and returns its id.
func (s *Store) addHistoryEvent(at, kind, actorKind, actorID, sessionID, summary string, data *Obj, causedBy any) int64 {
	ev := O("at", at, "unit_id", s.sessionUnit(sessionID), "part", "", "kind", kind, "actor_kind", actorKind,
		"actor_id", actorID, "summary", summary, "data", data, "caused_by", causedBy)
	id, err := insertEvent(s.DB, nil, ev)
	if err != nil {
		fmt.Fprintln(os.Stderr, "store:", err, kind)
	}
	return id
}

// activityEvent finds the event behind an activity row's id: its event id, unit and title.
func (s *Store) activityEvent(id string) *Obj {
	return s.one(`SELECT e.id AS event_id, e.unit_id AS unit_id, json_extract(e.data,'$.title') AS title FROM events e
	  WHERE e.kind GLOB 'activity.*' AND e.kind <> 'activity.undone' AND `+viewID+`=CAST(? AS INTEGER)`, id)
}

// undoActivity marks an activity row undone, as an event caused by the row's own event.
func (s *Store) undoActivity(id string) {
	a := s.activityEvent(id)
	if a == nil {
		return
	}
	title := strings.TrimSpace(a.Str("title"))
	ev := O("at", isoNow(), "unit_id", a.Str("unit_id"), "part", "", "kind", activityUndone, "actor_kind", "person",
		"actor_id", "", "summary", "Undid: "+title, "data", O(), "caused_by", int64(a.Num("event_id")))
	if _, err := insertEvent(s.DB, nil, ev); err != nil {
		fmt.Fprintln(os.Stderr, "store:", err, activityUndone)
	}
}
