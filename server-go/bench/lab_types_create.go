package bench

// Creating a Unit (docs/SYSTEMS.md sections 12 and 14a): POST /api/v1/units and the
// unit_create tool. A new Unit is a draft manifest at `.bench/units/<slug>.yaml` with a fresh
// ULID. From a type, it pins the type and holds the inputs, and gets a runbook at
// `.bench/runbooks/<slug>.md` made from the type's outline; its promises and parts come from
// the type by inheritance (lab_types.go), so the file holds only what is the Unit's own.
//
// The write goes through the gate as unit_create, is committed as the actor, and is indexed in
// the same call, so the Unit is in the registry when the call returns.

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// UnitCreate is what a new Unit is made from.
type UnitCreate struct {
	Project, Slug, Name, Kind, Area, Purpose, Type string
	Inputs                                         *Obj
	// ID is set when an approved ask runs, so the Unit gets the id its approval named.
	ID string
}

// unitCreateFrom reads a create request from a body or a tool's arguments.
func unitCreateFrom(a *Obj) UnitCreate {
	c := UnitCreate{Project: strings.TrimSpace(a.Str("project")), Slug: strings.TrimSpace(a.Str("slug")),
		Name: strings.TrimSpace(a.Str("name")), Kind: strings.TrimSpace(a.Str("kind")),
		Area: strings.TrimSpace(a.Str("area")), Purpose: strings.TrimSpace(a.Str("purpose")),
		Type: strings.TrimSpace(a.Str("type")), ID: strings.TrimSpace(a.Str("id"))}
	switch v := a.Get("inputs").(type) {
	case *Obj:
		c.Inputs = v
	case string:
		if t, err := yamlTree([]byte(v)); err == nil {
			c.Inputs, _ = t.(*Obj)
		}
	}
	return c
}

func (c UnitCreate) request() *Obj {
	o := O("project", c.Project, "slug", c.Slug, "name", c.Name, "kind", c.Kind, "area", c.Area,
		"purpose", c.Purpose, "type", c.Type, "id", c.ID)
	if c.Inputs != nil {
		o.Set("inputs", c.Inputs)
	}
	return o
}

// createMu keeps two creates from taking the same slug between the check and the commit.
var createMu sync.Mutex

// CreateUnit validates, gates, writes, commits and indexes a new Unit.
func (r *Registry) CreateUnit(c UnitCreate, act gateActor) (*Obj, error) {
	createMu.Lock()
	defer createMu.Unlock()

	// With no project, the Unit gets a small repository of its own that Bench makes and manages
	// (docs/SYSTEMS.md section 15, decision 3), so every Unit has a history and the same review
	// path. It is made only once the gate allows the create.
	managed := c.Project == ""
	var project *Obj
	if !managed {
		p, err := r.createProject(c.Project)
		if err != nil {
			return nil, err
		}
		project = p
	}
	if c.Slug == "" {
		return nil, fail("Give the new unit a slug: lower-case words joined by dashes, such as fx-node.", 400)
	}
	if !slugRe.MatchString(c.Slug) {
		return nil, failf(400, "The slug %q is not lower-case words joined by dashes, such as fx-node.", c.Slug)
	}
	if c.Name == "" {
		return nil, fail("Give the new unit a name: what you say out loud.", 400)
	}
	if row := r.svc.Store.one("SELECT project_name,path FROM units WHERE slug=?", c.Slug); row != nil {
		return nil, failf(409, "The slug %s is taken: %s in %s already uses it. Choose another.",
			c.Slug, row.Str("path"), row.Str("project_name"))
	}
	rel := ".bench/units/" + c.Slug + ".yaml"
	repo := ""
	if managed {
		repo = filepath.Join(r.svc.ProjectsDir(), c.Slug)
		if _, err := os.Stat(repo); err == nil {
			return nil, failf(409, "The folder %s already exists, so Bench cannot make a repository for %s there. Choose another slug, or give the project to put it in.", repo, c.Slug)
		}
		project = O("id", "", "name", c.Slug, "path", repo)
	} else {
		repo = project.Str("path")
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(rel))); err == nil {
			return nil, failf(409, "%s already exists in %s. Choose another slug.", rel, project.Str("name"))
		}
	}

	var typ *UnitType
	if c.Type != "" {
		if !typeRefRe.MatchString(c.Type) {
			return nil, failf(400, "The type %q is not name@version, such as fx-liquidity-node@1.", c.Type)
		}
		t, msg := r.indexedTypes().resolve(project.Str("id"), c.Type)
		if msg != "" {
			return nil, failf(400, "Bench cannot make a unit of type %s: %s.", c.Type, msg)
		}
		if n := problemErrors(t.Problems); n > 0 {
			return nil, failf(400, "The type %s has %d problem%s; fix it before making units from it.", c.Type, n, pluralSuffix(n))
		}
		typ = t
		if c.Kind == "" {
			c.Kind = t.Kind
		}
		if t.Kind != "" && c.Kind != t.Kind {
			return nil, failf(400, "%s makes a %s, not %s %s.", c.Type, t.Kind, article(c.Kind), c.Kind)
		}
		if err := checkCreateInputs(typ, c.Inputs); err != nil {
			return nil, err
		}
	} else if c.Inputs != nil && c.Inputs.Len() > 0 {
		return nil, fail("Inputs are what a type asks for; this unit names no type.", 400)
	}
	if c.Kind == "" {
		return nil, fail("Say what kind of unit it is: system, app or resource.", 400)
	}
	if !contains(unitKinds, c.Kind) {
		return nil, failf(400, "The kind %q is not one of system, app or resource.", c.Kind)
	}

	runbookRel := ""
	if typ != nil || managed {
		// A managed repository always starts with a runbook: there is no other place for notes.
		runbookRel = ".bench/runbooks/" + c.Slug + ".md"
		if _, err := os.Stat(filepath.Join(repo, filepath.FromSlash(runbookRel))); err == nil {
			return nil, failf(409, "%s already exists in %s. Bench does not write over a runbook; move it or choose another slug.",
				runbookRel, project.Str("name"))
		}
	}
	if c.ID == "" {
		c.ID = newUnitULID()
	}
	text, err := newManifestText(c, runbookRel)
	if err != nil {
		return nil, fail("Could not write the manifest: "+err.Error(), 500)
	}
	if err := validateManifestText(c.Slug, text); err != nil {
		return nil, err
	}

	target := gateTarget{UnitID: c.ID, UnitName: c.Name, Slug: c.Slug}
	decision, reason := r.gate(act, target, "unit_create")
	if decision == "deny" {
		return nil, failf(403, "Bench does not allow making this unit: %s", reason)
	}
	if decision == "ask" {
		approval, _ := r.askApprovalWith(act, target, "unit_create", reason, string(ToJSON(c.request())))
		return O("unit", c.Name, "slug", c.Slug, "id", c.ID, "decision", "ask", "reason", reason,
			"approval", approval), nil
	}

	files := map[string][]byte{rel: text}
	if runbookRel != "" {
		var outline []string
		if typ != nil {
			outline = typ.Outline
		}
		files[runbookRel] = runbookText(c.Name, outline)
	}
	message := "Create " + c.Slug
	if c.Type != "" {
		message += " from " + c.Type
	}
	if managed {
		if err := initManagedRepo(repo); err != nil {
			return nil, err
		}
	}
	commit, err := commitNewFiles(repo, files, act, message)
	if err != nil {
		if managed {
			os.RemoveAll(repo)
		}
		return nil, err
	}
	if managed {
		p, err := r.svc.AddProject(O("name", c.Slug, "path", repo))
		if err != nil {
			return nil, fail("Made the repository at "+repo+" but could not add it as a project: "+err.Error(), 500)
		}
		project = p
	} else {
		r.IndexAll()
	}

	summary := "Created " + c.Name + " as a draft"
	if c.Type != "" {
		summary += " from " + c.Type
	}
	data := O("project", project.Str("name"), "path", rel, "commit", commit, "type", c.Type)
	if runbookRel != "" {
		data.Set("runbook", runbookRel)
	}
	if managed {
		summary += " in a new repository at " + repo
		data.Set("managed", true).Set("repo", repo)
	}
	r.recordPartEvent(&livePart{unitID: c.ID, unitName: c.Name, slug: c.Slug}, "unit.created", act, summary+".", data)

	out := O("unit", c.Name, "slug", c.Slug, "id", c.ID, "decision", "allow", "path", rel,
		"runbook", runbookRel, "commit", commit)
	if managed {
		out.Set("project", O("id", project.Str("id"), "name", project.Str("name"), "path", repo, "managed", true))
	}
	if u, err := r.Unit(c.ID, ""); err == nil {
		out.Set("registry", u)
	}
	return out, nil
}

// initManagedRepo makes the empty repository a Unit without code lives in. It commits as Bench,
// so a machine with no git identity can still make one.
func initManagedRepo(repo string) error {
	if err := os.MkdirAll(repo, 0o755); err != nil {
		return fail("Could not make the folder "+repo+": "+err.Error(), 500)
	}
	if _, err := Git(repo, []string{"init", "-q"}); err != nil {
		os.RemoveAll(repo)
		return fail("Could not make a git repository at "+repo+": "+GitError(err), 500)
	}
	Git(repo, []string{"config", "user.email", "bench@localhost"})
	Git(repo, []string{"config", "user.name", "Bench"})
	return nil
}

// createProject finds the project a Unit is made in, by id or by name.
func (r *Registry) createProject(ref string) (*Obj, error) {
	if ref == "" {
		return nil, fail("Say which project the unit goes in.", 400)
	}
	if p := r.svc.Store.GetProject(ref); p != nil {
		return p, nil
	}
	var found []*Obj
	for _, p := range r.svc.Store.ListProjects() {
		if strings.EqualFold(p.Str("name"), ref) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return nil, failf(404, "No project is named %s.", ref)
	case 1:
		return found[0], nil
	}
	return nil, failf(409, "More than one project is named %s; give the project's id.", ref)
}

// indexedTypes is the type library as the index has it.
func (r *Registry) indexedTypes() *typeSet {
	var list []*parsedType
	for _, row := range r.svc.Store.all("SELECT key,project_id,project_name,path,declared,problems FROM unit_types") {
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil {
			continue
		}
		t := typeFrom(declared)
		t.ProjectID, t.Path, t.Problems = row.Str("project_id"), row.Str("path"), problemsOf(jsonCol(row.Get("problems")))
		list = append(list, &parsedType{key: row.Str("key"), projectID: row.Str("project_id"),
			projectName: row.Str("project_name"), path: row.Str("path"), t: t, problems: t.Problems})
	}
	return newTypeSet(list)
}

// checkCreateInputs refuses a create that leaves out a required input or gives one the type
// does not ask for, so a new Unit does not start life with a problem.
func checkCreateInputs(t *UnitType, inputs *Obj) error {
	asked := map[string]bool{}
	var missing []string
	for _, in := range t.Inputs {
		asked[in.Name] = true
		if in.Required && (inputs == nil || inputs.Get(in.Name) == nil) {
			missing = append(missing, in.Name)
		}
	}
	if len(missing) > 0 {
		return failf(400, "%s needs %s; give %s in inputs.", t.ref(), plainList(missing),
			map[bool]string{true: "it", false: "them"}[len(missing) == 1])
	}
	if inputs != nil {
		var extra []string
		for _, k := range inputs.Keys() {
			if !asked[k] {
				extra = append(extra, k)
			}
		}
		if len(extra) > 0 {
			return failf(400, "%s does not ask for %s.", t.ref(), plainList(extra))
		}
	}
	return nil
}

// newManifestText writes the draft manifest.
func newManifestText(c UnitCreate, runbookRel string) ([]byte, error) {
	o := O("schema", unitSchema, "id", c.ID, "kind", c.Kind, "stage", "draft", "name", c.Name)
	if c.Purpose != "" {
		o.Set("purpose", c.Purpose)
	}
	if c.Type != "" {
		o.Set("type", c.Type)
	}
	if c.Area != "" {
		o.Set("area", c.Area)
	}
	if c.Inputs != nil && c.Inputs.Len() > 0 {
		o.Set("inputs", c.Inputs)
	}
	if runbookRel != "" {
		o.Set("runbook", runbookRel)
	}
	node, err := yamlNodeOf(o)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return nil, err
	}
	enc.Close()
	return buf.Bytes(), nil
}

// yamlNodeOf turns a manifest tree into YAML, keys in their order.
func yamlNodeOf(v any) (*yaml.Node, error) {
	switch x := v.(type) {
	case *Obj:
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, k := range x.Keys() {
			val, err := yamlNodeOf(x.Get(k))
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, val)
		}
		return n, nil
	case []any:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
		for _, e := range x {
			val, err := yamlNodeOf(e)
			if err != nil {
				return nil, err
			}
			if val.Kind != yaml.ScalarNode {
				n.Style = 0
			}
			n.Content = append(n.Content, val)
		}
		return n, nil
	}
	return nodeFor(v)
}

// runbookText is a new runbook: the title, one section per line of the type's outline, and the
// Log that operators write to.
func runbookText(name string, outline []string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", name)
	hasLog := false
	for _, h := range outline {
		h = strings.TrimSpace(strings.TrimLeft(h, "# "))
		if h == "" {
			continue
		}
		if strings.EqualFold(h, "log") {
			hasLog = true
		}
		fmt.Fprintf(&b, "\n## %s\n", h)
	}
	if !hasLog {
		b.WriteString("\n## Log\n")
	}
	return []byte(b.String())
}

// commitNewFiles writes new files and commits only them, as the actor. On a failure the files
// are removed again, so a refused commit leaves the checkout as it was.
func commitNewFiles(repo string, files map[string][]byte, act gateActor, message string) (string, error) {
	var rels []string
	for rel := range files {
		rels = append(rels, rel)
	}
	rels = sortedUnique(rels)
	var made []string
	undo := func() {
		for _, p := range made {
			os.Remove(p)
		}
		Git(repo, append([]string{"reset", "-q", "--"}, rels...))
	}
	for _, rel := range rels {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			undo()
			return "", fail("Could not make the folder for "+rel+": "+err.Error(), 500)
		}
		if err := os.WriteFile(full, files[rel], 0o644); err != nil {
			undo()
			return "", fail("Could not write "+rel+": "+err.Error(), 500)
		}
		made = append(made, full)
	}
	if _, err := Git(repo, append([]string{"add", "--"}, rels...)); err != nil {
		undo()
		return "", fail("Could not stage the new unit: "+GitError(err), 500)
	}
	args := append([]string{"commit", "-m", message + "\n\nCo-Authored-By: Bench <bench@localhost>", "--"}, rels...)
	if _, err := Git(repo, args, actorGitEnv(act)...); err != nil {
		undo()
		return "", fail("Could not commit the new unit: "+GitError(err), 500)
	}
	commit, _ := Git(repo, []string{"rev-parse", "--short", "HEAD"})
	return strings.TrimSpace(commit), nil
}

// newUnitULID is a ULID: 48 bits of milliseconds and 80 random bits, in Crockford's base32.
func newUnitULID() string {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var b [16]byte
	ms := uint64(time.Now().UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	rand.Read(b[6:])
	// 128 bits as 26 characters of 5 bits, the first carrying the top 3 bits.
	out := make([]byte, 26)
	var acc uint64
	bits := 0
	pos := 25
	for i := 15; i >= 0; i-- {
		acc |= uint64(b[i]) << bits
		bits += 8
		for bits >= 5 && pos >= 0 {
			out[pos] = alphabet[acc&31]
			acc >>= 5
			bits -= 5
			pos--
		}
	}
	if pos >= 0 {
		out[pos] = alphabet[acc&31]
	}
	return string(out)
}

// article is "an" before a vowel sound, "a" otherwise.
func article(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}
