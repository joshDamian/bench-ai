package bench

// Indexing: read manifests from git at HEAD and keep the units and unit_types tables equal to
// what git says. Nothing here writes to a project. A manifest in a task worktree is a
// proposal, not a live Unit, until it is merged, so only the main checkout is read.

import (
	"fmt"
	"os"
	gopath "path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// bfile is one manifest file as git has it.
type bfile struct {
	path, hash string
	text       []byte
}

// parsedUnit carries a manifest and where it came from.
type parsedUnit struct {
	key, projectID, projectName, path, slug, commit, hash string
	// text is the manifest file exactly as git has it, comments included. The parsed Unit is
	// what the registry works from; this is what the Manifest tab shows the person.
	text     string
	u        *Unit
	problems []UnitProblem
}

// parsedType carries a type manifest and where it came from.
type parsedType struct {
	key, projectID, projectName, path, hash string
	t                                       *UnitType
	problems                                []UnitProblem
}

// IndexAll reads every project and the person's own types, then makes the tables match git.
// It is the only writer of the index, and it is safe to run at any time.
func (r *Registry) IndexAll() {
	// A changed `uses`, stage or Unit can start or end a degraded state; its events are
	// written after the index lock is let go.
	defer r.syncDegraded()
	r.indexMu.Lock()
	defer r.indexMu.Unlock()
	started := isoNow()

	projects := r.svc.Store.ListProjects()
	var units []*parsedUnit
	var types []*parsedType
	var report []*Obj
	var firstErr string
	present := map[string]bool{}
	read := map[string]bool{}

	for _, p := range projects {
		id, name, repo := p.Str("id"), p.Str("name"), p.Str("path")
		present[id] = true
		pu, pt, commit, err := readProjectManifests(id, name, repo)
		meta := O("id", id, "name", name, "commit", commit, "units", float64(len(pu)), "types", float64(len(pt)))
		if err != nil {
			// The project could not be read. Keep what was indexed before: a broken checkout
			// must not wipe the lab's memory of it.
			meta.Set("error", err.Error())
			if firstErr == "" {
				firstErr = name + ": " + err.Error()
			}
		} else {
			read[id] = true
			meta.Set("error", "")
		}
		report = append(report, meta)
		units = append(units, pu...)
		types = append(types, pt...)
	}

	global, gerr := readGlobalTypes()
	if gerr != nil && firstErr == "" {
		firstErr = "your types: " + gerr.Error()
	}
	types = append(types, global...)

	// Cross-unit checks run over the whole lab, because a Vault in one project may be used by a
	// trader in another. They change a unit's problems, so they run before the rows are compared.
	checkUnitRefs(units, types)

	events, err := r.writeIndex(units, types, present, read)
	r.mu.Lock()
	r.lastIndexAt, r.lastIndexErr, r.indexProject = started, firstErr, report
	if err != nil {
		r.lastIndexErr = err.Error()
	}
	r.mu.Unlock()
	for _, ev := range events {
		r.publish(ev)
	}
}

// readProjectManifests reads `.bench/units` and `.bench/types` from one project's HEAD.
func readProjectManifests(projectID, projectName, repo string) ([]*parsedUnit, []*parsedType, string, error) {
	commit, err := GitAsync(repo, []string{"rev-parse", "--verify", "--quiet", "HEAD^{commit}"}, 10*time.Second)
	if err != nil || commit == "" {
		return nil, nil, "", fmt.Errorf("the project has no commit to read")
	}
	commit = strings.TrimSpace(commit)
	out, err := GitAsync(repo, []string{"ls-tree", "-r", "-z", commit, "--", ".bench/units", ".bench/types"}, 10*time.Second)
	if err != nil {
		return nil, nil, commit, fmt.Errorf("could not list the manifests: %s", GitError(err))
	}
	var unitFiles, typeFiles []bfile
	for _, rec := range strings.Split(out, "\x00") {
		if rec == "" {
			continue
		}
		tab := strings.IndexByte(rec, '\t')
		if tab < 0 {
			continue
		}
		meta := strings.Fields(rec[:tab])
		if len(meta) != 3 || meta[1] != "blob" {
			continue
		}
		p := rec[tab+1:]
		dir, base := gopath.Dir(p), gopath.Base(p)
		ext := gopath.Ext(base)
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		if dir != ".bench/units" && dir != ".bench/types" {
			continue
		}
		text, gerr := GitAsync(repo, []string{"cat-file", "blob", meta[2]}, 10*time.Second)
		if gerr != nil {
			return nil, nil, commit, fmt.Errorf("could not read %s: %s", p, GitError(gerr))
		}
		f := bfile{path: p, hash: meta[2], text: []byte(text)}
		if dir == ".bench/units" {
			unitFiles = append(unitFiles, f)
		} else {
			typeFiles = append(typeFiles, f)
		}
	}
	sort.Slice(unitFiles, func(i, j int) bool { return unitFiles[i].path < unitFiles[j].path })
	sort.Slice(typeFiles, func(i, j int) bool { return typeFiles[i].path < typeFiles[j].path })

	types := make([]*parsedType, 0, len(typeFiles))
	for _, f := range typeFiles {
		t, problems := ParseUnitType(f.text)
		if t == nil {
			// A file that is not a mapping has no type to show, but it must still be visible.
			t = &UnitType{Path: f.path}
		}
		base := strings.TrimSuffix(gopath.Base(f.path), gopath.Ext(f.path))
		if t.Name != "" && t.Name != base {
			problems = append(problems, UnitProblem{Path: "name", Level: "warning",
				Message: fmt.Sprintf("the file is called %s; give the type the same name", base)})
		}
		t.ProjectID, t.Path, t.GitHash, t.Problems = projectID, f.path, f.hash, problems
		types = append(types, &parsedType{key: unitKey(projectID, f.path), projectID: projectID, projectName: projectName,
			path: f.path, hash: f.hash, t: t, problems: problems})
	}
	units := make([]*parsedUnit, 0, len(unitFiles))
	for _, f := range unitFiles {
		slug := strings.TrimSuffix(gopath.Base(f.path), gopath.Ext(f.path))
		u, problems := ParseUnit(slug, f.text)
		if u == nil {
			u = &Unit{Slug: slug, Name: slug, Raw: O()}
			u.Problems = problems
		}
		u.ProjectID, u.Path, u.GitHash = projectID, f.path, f.hash
		units = append(units, &parsedUnit{key: unitKey(projectID, f.path), projectID: projectID, projectName: projectName,
			path: f.path, slug: slug, commit: commit, hash: f.hash, text: string(f.text), u: u, problems: problems})
	}
	return units, types, commit, nil
}

// readGlobalTypes reads the type library shared by every project from ~/.bench/types.
func readGlobalTypes() ([]*parsedType, error) {
	dir := globalTypesDir()
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []*parsedType
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		t, problems := ParseUnitType(text)
		if t == nil {
			t = &UnitType{Path: e.Name()}
		}
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if t.Name != "" && t.Name != base {
			problems = append(problems, UnitProblem{Path: "name", Level: "warning",
				Message: fmt.Sprintf("the file is called %s; give the type the same name", base)})
		}
		hash := "fs:" + Hash(string(text))
		t.ProjectID, t.Path, t.GitHash, t.Problems = "", e.Name(), hash, problems
		out = append(out, &parsedType{key: "global:" + e.Name(), path: e.Name(), hash: hash, t: t, problems: problems})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

// --- cross-unit checks ---------------------------------------------------------------------

// checkUnitRefs resolves ids, names, types, inputs and dependencies across the whole lab. A
// reference that does not resolve is an error: a Unit that names a thing that is not there
// must not look healthy.
func checkUnitRefs(units []*parsedUnit, types []*parsedType) {
	byID := map[string][]*parsedUnit{}
	bySlug := map[string][]*parsedUnit{}
	for _, pu := range units {
		if pu.u == nil {
			continue
		}
		if pu.u.ID != "" {
			byID[pu.u.ID] = append(byID[pu.u.ID], pu)
		}
		bySlug[pu.slug] = append(bySlug[pu.slug], pu)
	}
	typeSet := newTypeSet(types)

	resolveUnit := func(ref string) (*parsedUnit, string) {
		var matches []*parsedUnit
		if ulidRe.MatchString(ref) {
			matches = byID[ref]
		} else {
			matches = bySlug[ref]
		}
		switch len(matches) {
		case 0:
			if ulidRe.MatchString(ref) {
				return nil, "no unit has the id " + ref
			}
			return nil, "no unit is named " + ref
		case 1:
			return matches[0], ""
		}
		var where []string
		for _, m := range matches {
			where = append(where, m.projectName+"/"+m.slug)
		}
		return nil, fmt.Sprintf("%s is used in more than one project (%s); use the unit's id", ref, strings.Join(sortedUnique(where), ", "))
	}

	// cycleFor returns the path of a dependency cycle that runs through start, or "".
	cycleFor := func(start *parsedUnit) string {
		on := map[*parsedUnit]bool{}
		var walk func(u *parsedUnit, path []string) string
		walk = func(u *parsedUnit, path []string) string {
			if u == nil || u.u == nil || len(path) > 32 {
				return ""
			}
			path = append(path, u.u.Name)
			on[u] = true
			defer func() { delete(on, u) }()
			for _, ref := range u.u.Uses {
				next, _ := resolveUnit(ref)
				if next == nil {
					continue
				}
				if next == start {
					return strings.Join(append(path, start.u.Name), " -> ")
				}
				if on[next] {
					continue
				}
				if c := walk(next, path); c != "" {
					return c
				}
			}
			return ""
		}
		return walk(start, nil)
	}

	for _, pu := range units {
		u := pu.u
		if u == nil {
			continue
		}
		pl := &problemList{list: append([]UnitProblem(nil), pu.problems...)}

		if same := byID[u.ID]; u.ID != "" && len(same) > 1 {
			var others []string
			for _, o := range same {
				if o != pu {
					others = append(others, o.projectName+"/"+o.slug)
				}
			}
			if len(others) > 0 {
				pl.errorf("id", "the id is also used by %s", strings.Join(others, ", "))
			}
		}
		if same := bySlug[pu.slug]; len(same) > 1 {
			var others []string
			for _, o := range same {
				if o != pu {
					others = append(others, o.projectName)
				}
			}
			if len(others) > 0 {
				pl.warnf("", "the name %q is also used in %s; links to it need the unit's id", pu.slug, strings.Join(sortedUnique(others), ", "))
			}
		}

		for i, ref := range u.Uses {
			at := fmt.Sprintf("uses.%d", i)
			to, msg := resolveUnit(ref)
			if msg != "" {
				pl.errorf(at, "%s", msg)
				continue
			}
			if to == pu {
				pl.errorf(at, "a unit cannot use itself")
				continue
			}
			if to.u.Stage == "archived" {
				pl.warnf(at, "%s is archived", to.u.Name)
			}
		}
		for i, ref := range u.Apps {
			at := fmt.Sprintf("apps.%d", i)
			to, msg := resolveUnit(ref)
			if msg != "" {
				pl.errorf(at, "%s", msg)
				continue
			}
			if to.u.Kind != "app" {
				pl.errorf(at, "%s is a %s, not an app", to.u.Name, to.u.Kind)
			}
		}
		if u.Owner != "" {
			to, msg := resolveUnit(u.Owner)
			if msg != "" {
				pl.errorf("owner", "%s", msg)
			} else if to == pu {
				pl.errorf("owner", "a unit cannot own itself")
			} else if to.u.Kind != "system" {
				pl.warnf("owner", "%s is a %s; an owner is normally a system", to.u.Name, to.u.Kind)
			}
		}
		if u.Type != "" && typeRefRe.MatchString(u.Type) {
			if t, msg := typeSet.resolve(pu.projectID, u.Type); msg != "" {
				pl.errorf("type", "%s", msg)
			} else if t != nil {
				kindOK := true
				if t.Kind != "" && u.Kind != "" && t.Kind != u.Kind {
					pl.errorf("type", "%s makes a %s, not a %s", u.Type, t.Kind, u.Kind)
					kindOK = false
				}
				given := map[string]bool{}
				if u.Inputs != nil {
					for _, k := range u.Inputs.Keys() {
						given[k] = true
					}
				}
				asked := map[string]bool{}
				for _, in := range t.Inputs {
					asked[in.Name] = true
					if in.Required && !given[in.Name] {
						pl.errorf("inputs."+in.Name, "required by %s", u.Type)
					}
				}
				if u.Inputs != nil {
					for _, k := range u.Inputs.Keys() {
						if !asked[k] {
							pl.warnf("inputs."+k, "%s does not ask for this input", u.Type)
						}
					}
				}
				if kindOK {
					// The Unit takes the type's promises and parts (lab_types.go).
					u = inheritType(u, t, pl)
					pu.u = u
				}
			}
		}
		if cycle := cycleFor(pu); cycle != "" {
			pl.warnf("uses", "forms a dependency cycle: %s", cycle)
		}
		u.Problems = pl.list
		pu.problems = pl.list
	}
}

// typeSet is the type library seen from one project: its own types win, then the person's,
// then a type that only one other project defines.
type typeSet struct {
	byProject map[string]map[string][]*parsedType
	global    map[string][]*parsedType
}

func newTypeSet(types []*parsedType) *typeSet {
	x := &typeSet{byProject: map[string]map[string][]*parsedType{}, global: map[string][]*parsedType{}}
	for _, pt := range types {
		if pt.t == nil {
			continue
		}
		ref := pt.t.ref()
		if pt.projectID == "" {
			x.global[ref] = append(x.global[ref], pt)
			continue
		}
		if x.byProject[pt.projectID] == nil {
			x.byProject[pt.projectID] = map[string][]*parsedType{}
		}
		x.byProject[pt.projectID][ref] = append(x.byProject[pt.projectID][ref], pt)
	}
	return x
}

func (x *typeSet) resolve(projectID, ref string) (*UnitType, string) {
	one := func(list []*parsedType, where string) (*UnitType, string) {
		switch len(list) {
		case 0:
			return nil, ""
		case 1:
			return list[0].t, ""
		}
		var files []string
		for _, pt := range list {
			files = append(files, pt.path)
		}
		return nil, fmt.Sprintf("%s is defined more than once in %s: %s", ref, where, strings.Join(files, ", "))
	}
	if own := x.byProject[projectID]; own != nil {
		if t, msg := one(own[ref], "this project"); msg != "" || t != nil {
			return t, msg
		}
	}
	if t, msg := one(x.global[ref], "your types"); msg != "" || t != nil {
		return t, msg
	}
	var elsewhere []*parsedType
	for id, m := range x.byProject {
		if id != projectID {
			elsewhere = append(elsewhere, m[ref]...)
		}
	}
	if len(elsewhere) == 1 {
		return elsewhere[0].t, ""
	}
	if len(elsewhere) > 1 {
		var where []string
		for _, pt := range elsewhere {
			where = append(where, pt.projectName)
		}
		return nil, fmt.Sprintf("%s is defined in more than one project (%s); keep one copy or give it a different version", ref, strings.Join(sortedUnique(where), ", "))
	}
	return nil, "no type is named " + ref
}

// --- writing the index ---------------------------------------------------------------------

// writeIndex makes the tables match git in one transaction, and returns the events to publish
// after it commits. Change detection is on content: a new commit that leaves a manifest alone
// updates the row's commit but is not an event.
func (r *Registry) writeIndex(units []*parsedUnit, types []*parsedType, present, read map[string]bool) ([]*Obj, error) {
	db := r.svc.Store.DB
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	existingUnits := map[string]*Obj{}
	for _, row := range r.svc.Store.all("SELECT key,project_id,project_name,path,slug,id,kind,stage,name,purpose,type,area,owner,root,commit_sha,git_hash,declared,problems,indexed_at FROM units") {
		existingUnits[row.Str("key")] = row
	}
	existingTypes := map[string]*Obj{}
	for _, row := range r.svc.Store.all("SELECT key,project_id,project_name,path,name,version,kind,purpose,declared,problems,indexed_at FROM unit_types") {
		existingTypes[row.Str("key")] = row
	}

	now := isoNow()
	var events []*Obj
	keepUnits := map[string]bool{}
	for _, pu := range units {
		keepUnits[pu.key] = true
		old := existingUnits[pu.key]
		declared := "{}"
		if pu.u != nil && pu.u.Raw != nil {
			declared = string(ToJSON(pu.u.Raw))
		}
		problems := string(ToJSON(problemObjs(pu.problems)))
		uid := unitStr(pu, "id")
		if uid == "" {
			uid = pu.key
		}
		if old != nil && old.Str("declared") == declared && old.Str("problems") == problems {
			// The manifest did not change in meaning. Where it is read from can have changed,
			// and so can its text - a comment or a reordering is still what the person sees in
			// the Manifest tab - so the text is written on every round.
			_, err = tx.Exec(`UPDATE units SET project_name=?,path=?,commit_sha=?,git_hash=?,name=?,kind=?,stage=?,id=?,
				purpose=?,type=?,area=?,owner=?,root=?,manifest=? WHERE key=?`,
				pu.projectName, pu.path, pu.commit, pu.hash, unitName(pu), unitStr(pu, "kind"), unitStr(pu, "stage"),
				uid, unitStr(pu, "purpose"), unitStr(pu, "type"), unitStr(pu, "area"),
				unitStr(pu, "owner"), unitStr(pu, "root"), pu.text, pu.key)
			if err != nil {
				tx.Rollback()
				return nil, err
			}
			continue
		}
		_, err = tx.Exec(`INSERT INTO units(key,project_id,project_name,path,slug,id,kind,stage,name,purpose,type,area,
			owner,root,commit_sha,git_hash,declared,manifest,problems,indexed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(key) DO UPDATE SET project_id=excluded.project_id,project_name=excluded.project_name,
			path=excluded.path,slug=excluded.slug,id=excluded.id,kind=excluded.kind,stage=excluded.stage,
			name=excluded.name,purpose=excluded.purpose,type=excluded.type,area=excluded.area,owner=excluded.owner,
			root=excluded.root,commit_sha=excluded.commit_sha,git_hash=excluded.git_hash,declared=excluded.declared,
			manifest=excluded.manifest,problems=excluded.problems,indexed_at=excluded.indexed_at`,
			pu.key, pu.projectID, pu.projectName, pu.path, pu.slug, uid, unitStr(pu, "kind"),
			unitStr(pu, "stage"), unitName(pu), unitStr(pu, "purpose"), unitStr(pu, "type"), unitStr(pu, "area"),
			unitStr(pu, "owner"), unitStr(pu, "root"), pu.commit, pu.hash, declared, pu.text, problems, now)
		if err != nil {
			tx.Rollback()
			return nil, err
		}
		if old == nil {
			ev := newEvent(uid, "", "unit.indexed", "supervisor", "indexer", unitName(pu)+" was indexed",
				O("project", pu.projectName, "path", pu.path, "kind", unitStr(pu, "kind"), "stage", unitStr(pu, "stage")))
			if id, e := insertEvent(db, tx, ev); e == nil {
				ev.Set("id", float64(id))
				events = append(events, ev)
			}
		} else {
			ev := newEvent(uid, "", "unit.changed", "supervisor", "indexer", unitName(pu)+" changed",
				O("project", pu.projectName, "path", pu.path, "commit", pu.commit,
					"previous_commit", old.Str("commit_sha"), "problems", float64(problemErrors(pu.problems))))
			if id, e := insertEvent(db, tx, ev); e == nil {
				ev.Set("id", float64(id))
				events = append(events, ev)
			}
		}
	}
	// A manifest removed from git, or a project removed from Bench, leaves the index. A
	// project that could not be read keeps every row it had.
	removed := []*Obj{}
	for key, row := range existingUnits {
		pid := row.Str("project_id")
		if !present[pid] || (read[pid] && !keepUnits[key]) {
			removed = append(removed, row)
		}
	}
	sort.Slice(removed, func(i, j int) bool {
		a, b := removed[i], removed[j]
		if a.Str("project_id") != b.Str("project_id") {
			return a.Str("project_id") < b.Str("project_id")
		}
		return a.Str("path") < b.Str("path")
	})
	for _, row := range removed {
		if _, err := tx.Exec("DELETE FROM units WHERE key=?", row.Str("key")); err != nil {
			tx.Rollback()
			return nil, err
		}
		uid := row.Str("id")
		if uid == "" {
			uid = row.Str("key")
		}
		ev := newEvent(uid, "", "unit.removed", "supervisor", "indexer", row.Str("name")+" left the lab",
			O("project", row.Str("project_name"), "path", row.Str("path")))
		if id, e := insertEvent(db, tx, ev); e == nil {
			ev.Set("id", float64(id))
			events = append(events, ev)
		}
	}

	keepTypes := map[string]bool{}
	for _, pt := range types {
		if pt.t == nil {
			continue
		}
		keepTypes[pt.key] = true
		declared := "{}"
		if pt.t.Raw != nil {
			declared = string(ToJSON(pt.t.Raw))
		}
		problems := string(ToJSON(problemObjs(pt.problems)))
		old := existingTypes[pt.key]
		indexedAt := now
		if old != nil && old.Str("declared") == declared && old.Str("problems") == problems {
			indexedAt = old.Str("indexed_at")
		}
		_, err = tx.Exec(`INSERT INTO unit_types(key,project_id,project_name,path,name,version,kind,purpose,declared,problems,indexed_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET project_id=excluded.project_id,
			project_name=excluded.project_name,path=excluded.path,name=excluded.name,version=excluded.version,
			kind=excluded.kind,purpose=excluded.purpose,declared=excluded.declared,problems=excluded.problems,
			indexed_at=excluded.indexed_at`,
			pt.key, pt.projectID, pt.projectName, pt.path, pt.t.Name, pt.t.Version, pt.t.Kind, pt.t.Purpose,
			declared, problems, indexedAt)
		if err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	for key, row := range existingTypes {
		if keepTypes[key] {
			continue
		}
		pid := row.Str("project_id")
		if pid != "" && present[pid] && !read[pid] {
			continue
		}
		if _, err := tx.Exec("DELETE FROM unit_types WHERE key=?", key); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	if _, err := tx.Exec("DELETE FROM unit_state WHERE key NOT IN (SELECT key FROM units)"); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return events, nil
}

func unitName(pu *parsedUnit) string {
	if pu.u != nil && pu.u.Name != "" {
		return pu.u.Name
	}
	return pu.slug
}

func unitStr(pu *parsedUnit, field string) string {
	if pu.u == nil || pu.u.Raw == nil || field == "" {
		return ""
	}
	return pu.u.Raw.Str(field)
}
