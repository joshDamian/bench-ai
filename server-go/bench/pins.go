package bench

// Pins: what the person keeps on Home whatever its limits (Design-brief.md, Home). They live
// here, not on a device, so the phone and the Mac show the same pinned Apps, automations and
// code. A pin names a unit (an App or an automation) or a project by its id.

const pinsSchema = `
  CREATE TABLE IF NOT EXISTS home_pins(kind TEXT NOT NULL,id TEXT NOT NULL,at TEXT NOT NULL,
    PRIMARY KEY(kind,id));
`

// Pins lists the pins, oldest first, so a section shows them in the order they were pinned.
func (s *Store) Pins() *Obj {
	pins := []any{}
	for _, r := range s.all("SELECT kind,id,at FROM home_pins ORDER BY at, kind, id") {
		pins = append(pins, O("kind", r.Str("kind"), "id", r.Str("id"), "at", r.Str("at")))
	}
	return O("pins", pins)
}

// SetPin pins or unpins one item and answers the list after the change.
func (s *Store) SetPin(kind, id string, pinned bool) (*Obj, error) {
	if kind != "unit" && kind != "project" {
		return nil, fail("`kind` is unit or project.", 400)
	}
	if id == "" {
		return nil, fail("`id` is required.", 400)
	}
	if pinned {
		s.exec("INSERT OR IGNORE INTO home_pins(kind,id,at) VALUES(?,?,?)", kind, id, isoNow())
	} else {
		s.exec("DELETE FROM home_pins WHERE kind=? AND id=?", kind, id)
	}
	return s.Pins(), nil
}
