package bench

// Undoing a takeover (docs/SYSTEMS.md sections 11 and 14b). A takeover keeps what it removed in
// its unit.takeover event: the cron lines, the crontab as it was, the systemd units it stopped,
// its commit, and the observed part as it was declared. Undo puts all of it back in one step
// through the gate: it stops the part Bench started, writes the cron lines back (the saved
// crontab exactly, when nothing else changed it since), starts the old systemd units again, and
// commits the manifest with the part observed again, then records part.takeover_undone.
//
// When a step fails, the steps before it are put back, so the part is never left run by
// neither cron nor Bench.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// lastTakeover is the newest unit.takeover event of a part that has not been undone.
func (r *Registry) lastTakeover(unitID, part string) *Obj {
	row := r.svc.Store.one("SELECT * FROM events WHERE kind='unit.takeover' AND unit_id=? AND part=? ORDER BY id DESC LIMIT 1", unitID, part)
	if row == nil {
		return nil
	}
	if r.svc.Store.one("SELECT id FROM events WHERE kind='part.takeover_undone' AND caused_by=?", row.Get("id")) != nil {
		return nil
	}
	return eventOut(row)
}

// UndoTakeover gives a part Bench took over back to what ran it before.
func (r *Registry) UndoTakeover(ref, project, partName string, act gateActor) (*Obj, error) {
	v, u, repo, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	p := u.part(partName)
	if p == nil {
		return nil, fail("There is no part named "+partName+" in "+u.Name+".", 404)
	}
	if p.Kind == "observed" {
		return nil, failf(409, "%s is an observed part already; there is no takeover to undo.", partName)
	}
	took := r.lastTakeover(firstNonEmpty(v.ID, v.Key), partName)
	if took == nil {
		return nil, failf(409, "Bench has no record of taking over %s, so there is nothing to put back.", partName)
	}
	data := took.ObjAt("data")
	if data == nil {
		data = O()
	}

	target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Part: partName, Slug: v.Slug, Spends: p.Spends != ""}
	decision, reason := r.gate(act, target, "takeover")
	if decision == "deny" {
		return nil, failf(403, "Bench does not allow undoing this takeover: %s", reason)
	}
	if decision == "ask" {
		why := "Undo the takeover of " + partName + ": " + reason
		approval, _ := r.askApprovalWith(act, target, "takeover", why, string(ToJSON(O("undo", true))))
		return O("unit", u.Name, "slug", u.Slug, "part", partName, "decision", "ask", "reason", why, "approval", approval), nil
	}

	// The manifest with the part observed again, decided before anything changes.
	path := filepath.Join(repo, filepath.FromSlash(v.Path))
	cur, err := os.ReadFile(path)
	if err != nil {
		return nil, fail("Could not read the manifest: "+err.Error(), 500)
	}
	next, how, err := observedManifest(repo, v.Path, cur, data, partName)
	if err != nil {
		return nil, err
	}
	if err := validateManifestText(v.Slug, next); err != nil {
		return nil, err
	}

	// Stop the part Bench started.
	runner := r.runnerDo(context.Background())
	lp := r.livePartOf(v, u, repo, p)
	spec := lp.spec(runner.Name())
	key := v.Key + "\x1f" + partName
	local := true
	if row := r.svc.Store.one("SELECT runner FROM supervised WHERE key=?", key); row != nil && strings.HasPrefix(row.Str("runner"), "worker:") {
		local = false // its worker stops it when its next list leaves it out
	}
	restart := func() {
		if local {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			runner.Apply(ctx, spec)
			cancel()
		}
	}
	if local {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		runner.Stop(ctx, spec)
		cancel()
	}

	// The cron lines back.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cronBefore, restored, exact, err := r.restoreTakeoverCron(ctx, data)
	if err != nil {
		restart()
		return nil, err
	}
	// The old systemd units back.
	var started, notStarted []string
	for _, x := range arr(data.Get("stopped")) {
		unit, _ := x.(string)
		if unit == "" {
			continue
		}
		c, cc := context.WithTimeout(context.Background(), 20*time.Second)
		_, errOut, err := runLimited(c, "systemctl", "--user", "enable", "--now", unit)
		cc()
		if err != nil {
			notStarted = append(notStarted, unit+" ("+strings.TrimSpace(firstLine(errOut))+")")
		} else {
			started = append(started, unit)
		}
	}

	commit, err := r.writeManifest(repo, v.Path, path, cur, next, act, "Undo the takeover of "+v.Slug+"/"+partName)
	if err != nil {
		if len(restored) > 0 {
			r.restoreCronText(context.Background(), cronBefore, "undo failed")
		}
		restart()
		return nil, err
	}
	r.deleteSupervised(key)
	r.svc.Store.exec("DELETE FROM part_runs WHERE key=?", key)
	r.IndexAll()
	if !local {
		// Its worker is told now: the list it is sent next leaves the part out.
		r.Supervise()
	}
	r.writePartStates([]partStateWrite{{key: v.Key, unitID: v.ID, unitName: v.Name, part: partName,
		state: partState("unknown", "Given back to what ran it before the takeover; Bench watches it again.", nil)}})

	summary := "Undid the takeover of " + partName + ": "
	switch {
	case len(restored) > 0 && len(started) > 0:
		summary += "its cron lines and systemd units are back, and Bench watches it again."
	case len(restored) > 0:
		summary += "its cron lines are back, and Bench watches it again."
	case len(started) > 0:
		summary += "its systemd units run again, and Bench watches it again."
	default:
		summary += "Bench watches it again."
	}
	evData := O("commit", commit, "takeover_event", took.Get("id"), "restored_cron", strs(restored),
		"crontab_exact", exact, "started_systemd", strs(started), "manifest", how)
	if len(notStarted) > 0 {
		evData.Set("not_started", strs(notStarted))
		summary += " These units did not start: " + strings.Join(notStarted, ", ") + "."
	}
	ev := newEvent(v.ID, partName, "part.takeover_undone", act.Kind, act.ID, summary, evData)
	ev.Set("caused_by", took.Get("id"))
	r.publishNow(ev)
	return O("unit", u.Name, "slug", u.Slug, "part", partName, "decision", "allow", "commit", commit,
		"restored_cron", strs(restored), "started_systemd", strs(started), "manifest", how, "summary", summary), nil
}

// gitShow reads a file at a commit exactly as git has it.
func gitShow(repo, rev, rel string) ([]byte, error) {
	cmd := exec.Command("git", "show", rev+":"+rel)
	cmd.Dir = repo
	return cmd.Output()
}

// observedManifest is the manifest with the part as it was declared before the takeover. When
// the file is still what the takeover committed, it is the file from before that commit, byte
// for byte; when it changed since, only the part is put back, as the takeover saved it.
func observedManifest(repo, rel string, cur []byte, data *Obj, part string) ([]byte, string, error) {
	commit := data.Str("commit")
	var before []byte
	if commit != "" {
		atTake, err1 := gitShow(repo, commit, rel)
		prev, err2 := gitShow(repo, commit+"~1", rel)
		if err1 == nil && err2 == nil {
			if bytes.Equal(bytes.TrimSpace(atTake), bytes.TrimSpace(cur)) {
				return prev, "restored", nil
			}
			before = prev
		}
	}
	body := data.ObjAt("observed")
	if body == nil && before != nil {
		if tree, err := yamlTree(before); err == nil {
			if o, ok := tree.(*Obj); ok {
				body = o.ObjAt("parts").ObjAt(part)
			}
		}
	}
	if body == nil {
		return nil, "", failf(409, "Bench cannot tell how %s was declared before the takeover, so it cannot put it back. Set it back to observed with unit_apply.", part)
	}
	next, err := replacePartNode(cur, part, body)
	if err != nil {
		return nil, "", fail("Could not put the observed part back in the manifest: "+err.Error(), 500)
	}
	return next, "part", nil
}

// replacePartNode puts a part's declaration in place of the one there, keeping the rest of the
// file, its comments and its order.
func replacePartNode(text []byte, part string, body *Obj) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("the manifest's top level is not a mapping")
	}
	top := doc.Content[0]
	var parts *yaml.Node
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value == "parts" {
			parts = top.Content[i+1]
		}
	}
	if parts == nil || parts.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("the manifest has no parts")
	}
	node, err := yamlNodeOf(body)
	if err != nil {
		return nil, err
	}
	found := false
	for i := 0; i+1 < len(parts.Content); i += 2 {
		if parts.Content[i].Value == part {
			parts.Content[i+1] = node
			found = true
		}
	}
	if !found {
		parts.Content = append(parts.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: part}, node)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	enc.Close()
	return buf.Bytes(), nil
}

// restoreTakeoverCron writes the cron lines a takeover removed back. When the crontab is still
// what the takeover left, the saved crontab goes back exactly; otherwise each removed line that
// is missing is added at the end. It returns the crontab before, the lines put back, and
// whether the saved crontab was restored as it was.
func (r *Registry) restoreTakeoverCron(ctx context.Context, data *Obj) (string, []string, bool, error) {
	var removed []string
	for _, x := range arr(data.Get("removed_cron")) {
		if s, ok := x.(string); ok && s != "" {
			removed = append(removed, s)
		}
	}
	if len(removed) == 0 {
		return "", nil, false, nil
	}
	cur, err := r.freshCrontab(ctx)
	if err != nil {
		return "", nil, false, err
	}
	if backup := data.Str("backup"); backup != "" {
		if saved, err := os.ReadFile(backup); err == nil && cronWithout(string(saved), removed) == cur {
			if err := writeCrontab(ctx, string(saved)); err != nil {
				return cur, nil, false, fail("Could not write the crontab: "+err.Error(), 502)
			}
			r.invalidateCrontab()
			return cur, removed, true, nil
		}
	}
	have := map[string]bool{}
	for _, line := range strings.Split(cur, "\n") {
		have[line] = true
	}
	next := cur
	if next != "" && !strings.HasSuffix(next, "\n") {
		next += "\n"
	}
	var added []string
	for _, line := range removed {
		if !have[line] {
			next += line + "\n"
			added = append(added, line)
		}
	}
	if len(added) == 0 {
		return cur, nil, false, nil
	}
	if err := writeCrontab(ctx, next); err != nil {
		return cur, nil, false, fail("Could not write the crontab: "+err.Error(), 502)
	}
	r.invalidateCrontab()
	return cur, added, false, nil
}

// cronWithout is a crontab as a takeover leaves it after removing lines: the same rule
// backupAndRemoveCron writes by.
func cronWithout(text string, removed []string) string {
	drop := map[string]bool{}
	for _, l := range removed {
		drop[l] = true
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if line == "" || drop[line] {
			continue
		}
		kept = append(kept, line)
	}
	out := strings.Join(kept, "\n")
	if out != "" {
		out += "\n"
	}
	return out
}
