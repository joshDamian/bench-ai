package bench

// Writing a manifest and taking over a part (docs/SYSTEMS.md sections 8 and 11).
//
// A manifest change is a patch merged into the file as written, so comments and key order
// survive; the result is validated, gated, committed as the actor who asked, and indexed in the
// same call. A takeover moves one observed part to a part Bench runs: it records the promise
// hold, saves the cron lines, removes them, rewrites the manifest, starts the part through its
// runner, and rolls the whole step back if the part does not come up.

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// --- manifest patches ------------------------------------------------------------------------

// applyPatch validates, gates, merges and commits a patch to one unit's manifest.
func (r *Registry) applyPatch(ref, patchText string, act gateActor) (*Obj, error) {
	v, u, repo, err := r.controlTarget(ref, "")
	if err != nil {
		return nil, err
	}
	patch, err := yamlTree([]byte(patchText))
	if err != nil {
		return nil, fail("The patch is not valid YAML or JSON: "+err.Error(), 400)
	}
	patchObj, ok := patch.(*Obj)
	if !ok {
		return nil, fail("The patch must be a mapping of keys to set.", 400)
	}
	if nextID := patchObj.Str("id"); nextID != "" && u.ID != "" && nextID != u.ID {
		return nil, fail("A unit's id never changes. Leave it out of the patch.", 400)
	}
	path := filepath.Join(repo, filepath.FromSlash(v.Path))
	old, err := os.ReadFile(path)
	if err != nil {
		return nil, fail("Could not read the manifest: "+err.Error(), 500)
	}
	next, err := mergeManifest(old, patchObj)
	if err != nil {
		return nil, fail("The patch does not fit the manifest: "+err.Error(), 400)
	}
	if err := validateManifestText(v.Slug, next); err != nil {
		return nil, err
	}
	// A Unit that live Units still use is not archived from under them (lab_deps.go). This is
	// before the gate, so nobody is asked a question whose answer cannot be carried out.
	if patchObj.Str("stage") == "archived" && u.Stage != "archived" {
		if err := r.refuseArchiveInUse(v.Key, v.Name); err != nil {
			return nil, err
		}
	}
	if bytes.Equal(bytes.TrimSpace(old), bytes.TrimSpace(next)) {
		return O("unit", u.Name, "slug", u.Slug, "path", v.Path, "changed", false, "commit", ""), nil
	}

	target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Slug: v.Slug}
	decision, reason := r.gate(act, target, "manifest_change")
	if decision == "deny" {
		return nil, failf(403, "Bench does not allow this manifest change: %s", reason)
	}
	if decision == "ask" {
		request := string(ToJSON(O("patch", patchText)))
		approval, _ := r.askApprovalWith(act, target, "manifest_change", reason, request)
		return O("unit", u.Name, "slug", u.Slug, "decision", "ask", "reason", reason, "approval", approval), nil
	}

	commit, err := r.writeManifest(repo, v.Path, path, old, next, act,
		"Change "+v.Slug+": "+patchSummary(patchObj))
	if err != nil {
		return nil, err
	}
	r.IndexAll()
	r.recordPartEvent(&livePart{unitID: v.ID, unitName: v.Name, slug: v.Slug, partName: "", key: v.Key},
		"unit.applied", act, "Applied a change to "+v.Name+": "+patchSummary(patchObj),
		O("commit", commit, "path", v.Path, "keys", patchKeys(patchObj)))
	return O("unit", u.Name, "slug", u.Slug, "path", v.Path, "changed", true, "commit", commit,
		"summary", patchSummary(patchObj)), nil
}

// writeManifest writes the new text and commits only that file, as the actor. It returns the
// commit's short hash.
func (r *Registry) writeManifest(repo, rel, path string, old, next []byte, act gateActor, message string) (string, error) {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode()
	}
	if err := os.WriteFile(path, next, mode); err != nil {
		return "", fail("Could not write the manifest: "+err.Error(), 500)
	}
	env := actorGitEnv(act)
	if _, err := Git(repo, []string{"add", "--", rel}); err != nil {
		os.WriteFile(path, old, mode)
		return "", fail("Could not stage the manifest: "+GitError(err), 500)
	}
	if _, err := Git(repo, []string{"commit", "-m", message + "\n\nCo-Authored-By: Bench <bench@localhost>", "--", rel}, env...); err != nil {
		os.WriteFile(path, old, mode)
		Git(repo, []string{"reset", "--", rel})
		return "", fail("Could not commit the manifest: "+GitError(err), 500)
	}
	commit, _ := Git(repo, []string{"rev-parse", "--short", "HEAD"})
	return commit, nil
}

func actorGitEnv(act gateActor) []string {
	if act.Kind == "person" {
		return nil
	}
	name := "Bench " + act.Kind
	email := act.Kind + "@bench.local"
	return []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}
}

func validateManifestText(slug string, text []byte) error {
	u, problems := ParseUnit(slug, text)
	if n := problemErrors(problems); n > 0 {
		lines := []string{}
		for _, p := range problems {
			if p.Level == "error" {
				lines = append(lines, p.Path+": "+p.Message)
			}
		}
		return failf(422, "The change makes the manifest invalid (%d errors): %s", n, strings.Join(lines, "; "))
	}
	_ = u
	return nil
}

// mergeManifest merges a patch into YAML text while keeping comments, key order and quotes. A
// patch value of null deletes the key. A list replaces the list; a mapping merges into the
// mapping at that path.
func mergeManifest(old []byte, patch *Obj) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(old, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("the manifest is empty")
	}
	if err := mergeNode(doc.Content[0], patch); err != nil {
		return nil, err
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

func mergeNode(n *yaml.Node, patch *Obj) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("the manifest's top level is not a mapping")
	}
	for _, key := range patch.Keys() {
		val := patch.Get(key)
		idx := -1
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				idx = i
				break
			}
		}
		if val == nil {
			if idx >= 0 {
				n.Content = append(n.Content[:idx], n.Content[idx+2:]...)
			}
			continue
		}
		if obj, ok := val.(*Obj); ok && idx >= 0 && n.Content[idx+1].Kind == yaml.MappingNode {
			if err := mergeNode(n.Content[idx+1], obj); err != nil {
				return fmt.Errorf("%s: %s", key, err)
			}
			continue
		}
		valNode, err := nodeFor(val)
		if err != nil {
			return fmt.Errorf("%s: %s", key, err)
		}
		if idx >= 0 {
			old := n.Content[idx+1]
			// A replaced value keeps the comments around it, which describe the key and the
			// choice made for it, not the old value.
			if old.HeadComment != "" && valNode.HeadComment == "" {
				valNode.HeadComment = old.HeadComment
			}
			if old.LineComment != "" && valNode.LineComment == "" {
				valNode.LineComment = old.LineComment
			}
			if old.FootComment != "" && valNode.FootComment == "" {
				valNode.FootComment = old.FootComment
			}
			n.Content[idx+1] = valNode
			continue
		}
		keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
		n.Content = append(n.Content, keyNode, valNode)
	}
	return nil
}

func nodeFor(v any) (*yaml.Node, error) {
	// An Obj or a list has no YAML marshaller of its own: yaml.Marshal would write an Obj as {}
	// and lose a nested mapping a patch adds (operator: {on: true, ...}). Build those node by
	// node, in the Obj's key order; plain values marshal as they are.
	switch v.(type) {
	case *Obj, []any:
		return yamlNodeOf(v)
	}
	raw, err := yaml.Marshal(v)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return doc.Content[0], nil
	}
	return &doc, nil
}

// patchSummary is a short human sentence about which keys a patch touched.
func patchSummary(patch *Obj) string {
	keys := patchKeys(patch)
	if len(keys) == 0 {
		return "an empty patch"
	}
	if len(keys) <= 3 {
		return strings.Join(keys, ", ")
	}
	return strings.Join(keys[:3], ", ") + " and " + strconvItoa(len(keys)-3) + " more"
}

func patchKeys(patch *Obj) []string {
	keys := append([]string{}, patch.Keys()...)
	sort.Strings(keys)
	return keys
}

func strconvItoa(n int) string { return fmt.Sprintf("%d", n) }

// --- takeover ----------------------------------------------------------------------------------

// TakeoverRequest is what a takeover needs beyond names: the part's declaration after it is
// taken over, and the old lines or units to stop.
type TakeoverRequest struct {
	Become      *Obj     // fields merged into the part: kind, run, every or cron, restart, timeout
	RemoveCron  []string // substrings of crontab lines to remove; defaults to the part's match.cron
	StopSystemd []string // user units to stop and disable
	Force       bool     // person only: skip the promise hold check
}

// Takeover moves one observed part to a part Bench runs. The person may force it; an agent
// cannot, and must still pass the gate.
func (r *Registry) Takeover(ref, project, partName string, req TakeoverRequest, act gateActor) (*Obj, error) {
	if req.Force && act.Kind != "person" {
		return nil, fail("Only the person may force a takeover.", 403)
	}
	v, u, repo, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	p := u.part(partName)
	if p == nil {
		return nil, fail("There is no part named "+partName+" in "+u.Name+".", 404)
	}
	if p.Kind != "observed" {
		return nil, failf(409, "%s is already a %s part; there is nothing to take over.", partName, p.Kind)
	}
	if u.Stage != "live" {
		return nil, fail("The unit is "+u.Stage+". A takeover needs a live unit.", 409)
	}
	if req.Become == nil {
		return nil, fail("A takeover needs `become`: the part's kind, run command and schedule after it is taken over.", 400)
	}
	nextKind := req.Become.Str("kind")
	if nextKind == "" {
		nextKind = "service"
	}
	if nextKind != "service" && nextKind != "schedule" {
		return nil, fail("`become.kind` must be service or schedule.", 400)
	}
	if strings.TrimSpace(req.Become.Str("run")) == "" {
		return nil, fail("`become.run` is required: the command Bench will run.", 400)
	}
	if nextKind == "schedule" && req.Become.Str("every") == "" && req.Become.Str("cron") == "" {
		return nil, fail("A schedule part needs `every` or `cron`.", 400)
	}

	held, why, heldSince := r.takeoverHold(v.Key, u, p)
	if !held && !req.Force {
		return nil, failf(409, "This part may not be taken over yet: %s Watch the promises until they keep, then take it over.", why)
	}

	// The new part: the old declaration, minus its matcher, plus what `become` says.
	pattern := append([]string{}, req.RemoveCron...)
	oldPart := u.Raw.ObjAt("parts").ObjAt(partName).Clone()
	if oldPart == nil {
		return nil, fail("The manifest has no part body for "+partName+".", 500)
	}
	observed := oldPart.Clone() // kept in the event, so the takeover can be undone
	oldPart.Delete("match")
	for _, k := range req.Become.Keys() {
		oldPart.Set(k, req.Become.Get(k))
	}
	oldPart.Set("kind", nextKind)
	// The patch carries match: null, so the merge removes the matcher from the file.
	patchPart := oldPart.Clone()
	patchPart.Set("match", nil)
	patchText := string(ToJSON(O("parts", O(partName, patchPart))))

	target := gateTarget{UnitID: v.ID, UnitName: v.Name, UnitKey: v.Key, Part: partName, Slug: v.Slug, Spends: p.Spends != ""}
	decision, reason := r.gate(act, target, "manifest_change")
	if decision == "deny" {
		return nil, failf(403, "Bench does not allow this takeover: %s", reason)
	}
	if decision == "ask" {
		request := string(ToJSON(O("become", req.Become, "remove_cron", strs(pattern),
			"stop_systemd", strs(req.StopSystemd), "force", req.Force, "patch", patchText)))
		approval, _ := r.askApprovalWith(act, target, "takeover", reason, request)
		return O("unit", u.Name, "slug", u.Slug, "part", partName, "decision", "ask", "reason", reason, "approval", approval), nil
	}

	// Everything is decided; now do the step, keeping what it takes to undo each part.
	backup, oldCron, err := r.backupAndRemoveCron(context.Background(), partName, p, pattern)
	if err != nil {
		return nil, err
	}
	undo := func(reason string) {
		if backup == "" {
			return
		}
		// The crontab goes back exactly as it was backed up, including lines the takeover
		// never touched: restoring only the removed lines would drop the others.
		if text, err := os.ReadFile(backup); err == nil {
			r.restoreCronText(context.Background(), string(text), reason)
		}
	}
	var stopped []string
	for _, unit := range req.StopSystemd {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		runLimited(ctx, "systemctl", "--user", "stop", unit)
		runLimited(ctx, "systemctl", "--user", "disable", unit)
		cancel()
		stopped = append(stopped, unit)
	}

	path := filepath.Join(repo, filepath.FromSlash(v.Path))
	oldText, err := os.ReadFile(path)
	if err != nil {
		undo("manifest unreadable")
		return nil, fail("Could not read the manifest: "+err.Error(), 500)
	}
	nextText, err := mergeManifest(oldText, O("parts", O(partName, patchPart)))
	if err != nil {
		undo("patch failed")
		return nil, fail("The takeover patch does not fit the manifest: "+err.Error(), 400)
	}
	if err := validateManifestText(v.Slug, nextText); err != nil {
		undo("manifest invalid")
		return nil, err
	}
	commit, err := r.writeManifest(repo, v.Path, path, oldText, nextText, act,
		"Take over "+v.Slug+"/"+partName+" from cron")
	if err != nil {
		undo("commit failed")
		return nil, err
	}
	r.IndexAll()

	// Start it in the same step, as section 11 says.
	lp := &livePart{key: v.Key, unitID: v.ID, unitName: v.Name, slug: v.Slug, partName: partName, kind: nextKind,
		run: oldPart.Str("run"), root: strings.TrimSuffix(repo+"/"+strings.TrimPrefix(u.Root, "/"), "/"),
		restart: oldPart.Str("restart"), every: oldPart.Str("every"), cron: oldPart.Str("cron"), project: v.ProjectID}
	if u.Root == "" {
		lp.root = strings.TrimSuffix(repo, "/")
	}
	lp.fingerprint = partFingerprint(lp)
	if r.isPaused(v.Key) {
		// A paused System stays paused: the part is Bench's now, but it is held stopped until
		// the person resumes the System, which starts it with the rest.
		r.upsertSupervised(lp, r.runnerName(), lp.spec(r.runnerName()).unitName())
		r.markHold(lp, lp.spec(r.runnerName()).unitName(), true)
		held := partState("down", "Held while "+u.Name+" is paused.", nil)
		r.writePartStates([]partStateWrite{{key: v.Key, unitID: v.ID, unitName: v.Name, part: partName, state: held}})
		r.recordPartEvent(lp, "unit.takeover", act, "Took over "+partName+" from cron. It stays stopped while "+u.Name+" is paused.",
			O("commit", commit, "removed_cron", strs(oldCron), "backup", backup, "stopped", strs(stopped),
				"unit_name", lp.spec(r.runnerName()).unitName(), "held_since", heldSince, "observed", observed, "path", v.Path,
				"paused", true,
				"undo", "Undo it with takeover_undo, or POST /api/v1/units/"+firstNonEmpty(v.Slug, v.ID)+"/parts/"+partName+"/takeover/undo."))
		return O("unit", u.Name, "slug", u.Slug, "part", partName, "decision", "allow", "state", "down",
			"detail", held.Str("detail"), "commit", commit, "removed_cron", strs(oldCron), "backup", backup), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	state := r.runnerDo(ctx).Apply(ctx, lp.spec(r.runnerName()))
	cancel()
	if state.Str("status") != "up" {
		// Put everything back. The commit is undone by a revert commit, so history says who and why.
		os.WriteFile(path, oldText, 0o644)
		Git(repo, []string{"commit", "-m", "Undo the takeover of " + v.Slug + "/" + partName + ": the part did not start.\n\nCo-Authored-By: Bench <bench@localhost>", "--", v.Path}, actorGitEnv(act)...)
		r.IndexAll()
		undo("the part did not start")
		r.recordPartEvent(lp, "unit.takeover_failed", act,
			"Could not take over "+partName+": "+state.Str("detail"),
			O("removed_cron", strs(oldCron), "backup", backup, "revert", commit, "detail", state.Str("detail")))
		return nil, failf(502, "The takeover did not start the part, so it was undone: %s", state.Str("detail"))
	}
	r.upsertSupervised(lp, r.runnerName(), lp.spec(r.runnerName()).unitName())
	r.writePartStates([]partStateWrite{{key: v.Key, unitID: v.ID, unitName: v.Name, part: partName, state: state}})
	r.recordPartEvent(lp, "unit.takeover", act, "Took over "+partName+" from cron.",
		O("commit", commit, "removed_cron", strs(oldCron), "backup", backup, "stopped", strs(stopped),
			"unit_name", lp.spec(r.runnerName()).unitName(), "held_since", heldSince, "observed", observed, "path", v.Path,
			"undo", "Undo it with takeover_undo, or POST /api/v1/units/"+firstNonEmpty(v.Slug, v.ID)+"/parts/"+partName+"/takeover/undo."))
	return O("unit", u.Name, "slug", u.Slug, "part", partName, "decision", "allow", "state", state.Str("status"),
		"detail", state.Str("detail"), "commit", commit, "removed_cron", strs(oldCron), "backup", backup), nil
}

// takeoverHold says whether the part's promises have held long enough. A part with no promise
// has nothing to hold, so Bench will not take it over by itself.
func (r *Registry) takeoverHold(key string, u *Unit, p *UnitPart) (bool, string, string) {
	var promises []*UnitPromise
	for _, pr := range u.Promises {
		if partOf(pr) == p.Name {
			promises = append(promises, pr)
		}
	}
	if len(promises) == 0 {
		return false, "no promise names this part, so there is nothing that says it works.", ""
	}
	st := r.loadStates()[key]
	if st == nil {
		return false, "no promise on it has been checked yet.", ""
	}
	after := 7 * 24 * time.Hour
	if d, ok := parseUnitDuration(p.TakeoverAfter); ok && d > 0 {
		after = d
	} else {
		after = 7 * 24 * time.Hour
	}
	youngest := time.Time{}
	youngestName := ""
	for _, pr := range promises {
		ps := st.promises.ObjAt(pr.Name)
		if ps == nil || ps.Str("state") != "kept" {
			name := pr.Name
			state := "unknown"
			if ps != nil {
				state = ps.Str("state")
			}
			return false, "the promise " + name + " is " + state + ", not kept.", ""
		}
		if t, ok := parseISO(ps.Str("since")); ok {
			if youngest.IsZero() || t.After(youngest) {
				youngest, youngestName = t, pr.Name
			}
		}
	}
	if youngest.IsZero() {
		return false, "the promises have no start time yet.", ""
	}
	age := time.Since(youngest)
	if age < after {
		return false, fmt.Sprintf("the promise %s has held only %s of the %s it needs.", youngestName, roundDuration(age), roundDuration(after)),
			isoTime(youngest)
	}
	return true, "", isoTime(youngest)
}

func roundDuration(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%.1f days", d.Hours()/24)
	case d >= time.Hour:
		return fmt.Sprintf("%.1f hours", d.Hours())
	}
	return fmt.Sprintf("%.0f minutes", d.Minutes())
}

// backupAndRemoveCron saves the crontab and removes the lines that run the old part, in one
// write. It returns the backup path and the lines it removed.
func (r *Registry) backupAndRemoveCron(ctx context.Context, part string, p *UnitPart, patterns []string) (string, []string, error) {
	if len(patterns) == 0 && (p.Match == nil || p.Match.Cron == "") {
		return "", nil, nil
	}
	if len(patterns) == 0 {
		patterns = []string{p.Match.Cron}
	}
	old, err := r.freshCrontab(ctx)
	if err != nil {
		return "", nil, err
	}
	lines := strings.Split(strings.TrimRight(old, "\n"), "\n")
	var kept, removed []string
	for _, line := range lines {
		if line == "" {
			continue
		}
		hit := false
		for _, pat := range patterns {
			if pat != "" && strings.Contains(line, pat) {
				hit = true
				break
			}
		}
		if hit {
			removed = append(removed, line)
		} else {
			kept = append(kept, line)
		}
	}
	if len(removed) == 0 {
		return "", nil, failf(409, "No crontab line matches %s, so there is nothing to remove.", strings.Join(patterns, ", "))
	}
	backup := filepath.Join(filepath.Dir(r.svc.Store.File), "takeover-backups", "crontab-"+time.Now().UTC().Format("20060102T150405")+".txt")
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err == nil {
		os.WriteFile(backup, []byte(old), 0o644)
	}
	next := strings.Join(kept, "\n")
	if next != "" {
		next += "\n"
	}
	if err := writeCrontab(ctx, next); err != nil {
		return backup, nil, fail("Could not write the crontab: "+err.Error(), 502)
	}
	r.invalidateCrontab()
	return backup, removed, nil
}

func (r *Registry) restoreCron(ctx context.Context, lines []string) {
	text := strings.Join(lines, "\n")
	if text != "" {
		text += "\n"
	}
	r.restoreCronText(ctx, text, "rollback")
}

// restoreCronText puts a saved crontab back. A failure is recorded in the log, never hidden:
// a person may have to put the line back by hand.
func (r *Registry) restoreCronText(ctx context.Context, text, why string) {
	if err := writeCrontab(ctx, text); err != nil {
		log.Printf("crontab restore after %s failed: %v", why, err)
	}
	r.invalidateCrontab()
}

// freshCrontab reads the crontab now, without the cache, because a takeover must see the truth.
func (r *Registry) freshCrontab(ctx context.Context) (string, error) {
	out, errOut, err := runLimited(ctx, "crontab", "-l")
	if err != nil {
		if strings.Contains(strings.ToLower(errOut), "no crontab") {
			return "", nil
		}
		return "", fail("Could not read the crontab: "+firstLine(errOut), 502)
	}
	return out, nil
}

func (r *Registry) invalidateCrontab() {
	r.mu.Lock()
	r.crontabAt = time.Time{}
	r.mu.Unlock()
}

func writeCrontab(ctx context.Context, text string) error {
	cmd := exec.CommandContext(ctx, "crontab", "-")
	cmd.Stdin = strings.NewReader(text)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(firstLine(errb.String()))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}
