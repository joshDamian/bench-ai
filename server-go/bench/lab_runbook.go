package bench

// Writing back to a Unit's runbook (docs/SYSTEMS.md section 14a, "Writing back"). A note is a
// dated entry under the runbook's `## Log` heading, committed to the Unit's repository like a
// manifest change, with who wrote it as the author. It changes no declared state, so it does
// not pass the gate.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// runbookFallback is where a Unit's runbook lives when its manifest names none.
func runbookFallback(slug string) string { return ".bench/runbooks/" + slug + ".md" }

// runbookNoteMax is the longest note Bench takes. A note is what was learned, not a log dump.
const runbookNoteMax = 16 << 10

// notesMu keeps two notes from committing in the same repository at once.
var notesMu sync.Mutex

// noteAuthor is the name a note is signed with, and the git identity its commit uses. The
// person's own commits use the repository's identity, as manifest changes do.
func noteAuthor(repo, slug string, act gateActor) (string, []string) {
	var name, email string
	switch act.Kind {
	case "person":
		who, _ := Git(repo, []string{"config", "user.name"})
		if who = strings.TrimSpace(who); who == "" {
			who = "the person"
		}
		return who, nil
	case "operator":
		name, email = "Bench (operator: "+slug+")", "operator@bench.local"
	case "agent":
		name, email = "Bench (agent: "+short(act.ID)+")", "agent@bench.local"
	default:
		name, email = "Bench ("+act.Kind+": "+act.ID+")", act.Kind+"@bench.local"
	}
	return name, []string{"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email}
}

// appendLogEntry puts entry at the end of the `## Log` section, adding the section at the end
// of the file when it has none.
func appendLogEntry(text, entry string) string {
	lines := strings.Split(text, "\n")
	at := -1
	for i, l := range lines {
		if strings.TrimRight(l, " \t\r") == "## Log" {
			at = i
			break
		}
	}
	if at < 0 {
		out := strings.TrimRight(text, "\n")
		if out != "" {
			out += "\n\n"
		}
		return out + "## Log\n\n" + entry
	}
	end := len(lines)
	for j := at + 1; j < len(lines); j++ {
		if strings.HasPrefix(lines[j], "## ") || strings.HasPrefix(lines[j], "# ") {
			end = j
			break
		}
	}
	before := strings.TrimRight(strings.Join(lines[:end], "\n"), "\n") + "\n\n" + entry
	if end == len(lines) {
		return before
	}
	return before + "\n" + strings.Join(lines[end:], "\n")
}

// RunbookNote appends a note to the Unit's runbook and commits it. sessionID is the session
// that wrote it, when one did.
func (r *Registry) RunbookNote(ref, project, text string, act gateActor, sessionID string) (*Obj, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fail("Give the note's text.", 400)
	}
	if len(text) > runbookNoteMax {
		return nil, failf(400, "The note is longer than %d characters. Write what was learned; put long output in a file.", runbookNoteMax)
	}
	v, _, repo, err := r.controlTarget(ref, project)
	if err != nil {
		return nil, err
	}
	if repo == "" {
		return nil, fail("The Unit's repository is not a Bench project.", 409)
	}
	rel := strings.TrimSpace(v.Declared.Str("runbook"))
	if rel == "" {
		rel = runbookFallback(v.Slug)
	}
	root := filepath.Clean(repo)
	file := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	if file == root || !strings.HasPrefix(file, root+string(filepath.Separator)) {
		return nil, fail("The runbook path leaves the repository.", 422)
	}
	relGit := filepath.ToSlash(strings.TrimPrefix(file, root+string(filepath.Separator)))
	who, env := noteAuthor(repo, v.Slug, act)

	notesMu.Lock()
	defer notesMu.Unlock()
	old, readErr := os.ReadFile(file)
	created := os.IsNotExist(readErr)
	if readErr != nil && !created {
		return nil, fail("Could not read the runbook: "+readErr.Error(), 500)
	}
	body := string(old)
	if created {
		body = "# " + v.Name + " runbook\n"
	}
	heading := "### " + time.Now().Format("2006-01-02 15:04:05") + " — " + who
	next := appendLogEntry(body, heading+"\n"+text+"\n")
	if created {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, fail("Could not make the runbook's folder: "+err.Error(), 500)
		}
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(file); err == nil {
		mode = st.Mode()
	}
	undo := func() {
		if created {
			os.Remove(file)
		} else {
			os.WriteFile(file, old, mode)
		}
		Git(repo, []string{"reset", "-q", "--", relGit})
	}
	if err := os.WriteFile(file, []byte(next), mode); err != nil {
		return nil, fail("Could not write the runbook: "+err.Error(), 500)
	}
	if _, err := Git(repo, []string{"add", "--", relGit}); err != nil {
		undo()
		return nil, fail("Could not stage the runbook: "+GitError(err), 500)
	}
	msg := "Runbook " + v.Slug + ": a note from " + who + "\n\nCo-Authored-By: Bench <bench@localhost>"
	if _, err := Git(repo, []string{"commit", "-q", "-m", msg, "--", relGit}, env...); err != nil {
		undo()
		return nil, fail("Could not commit the runbook: "+GitError(err), 500)
	}
	commit, _ := Git(repo, []string{"rev-parse", "HEAD"})
	commit = strings.TrimSpace(commit)

	unitID := operatorUnitID(v)
	data := O("path", rel, "commit", commit, "created", created, "author", who)
	if sessionID != "" {
		data.Set("session", sessionID)
	}
	var causedBy int64
	if act.Kind == "operator" {
		causedBy = r.wokeEvent(sessionID)
	}
	ev := newEvent(unitID, "", "operator.noted", act.Kind, act.ID,
		fmt.Sprintf("%s wrote in the runbook of %s: %s", who, v.Name, oneLine(text, 160)), data)
	if causedBy > 0 {
		ev.Set("caused_by", float64(causedBy))
	}
	if id, err := insertEvent(r.svc.Store.DB, nil, ev); err == nil {
		ev.Set("id", float64(id))
		r.publish(ev)
	}
	return O("unit", O("id", v.ID, "slug", v.Slug, "name", v.Name), "path", rel, "created", created,
		"heading", heading, "author", who, "commit", commit), nil
}
