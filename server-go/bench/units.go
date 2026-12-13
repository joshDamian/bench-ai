package bench

// Units: the manifest model (docs/SYSTEMS.md section 3). A Unit is declared in a YAML file in
// git, `.bench/units/<slug>.yaml`; a Type is a template for Units, `.bench/types/<name>.yaml`.
// This file reads a manifest into an ordered tree (so nothing is dropped, unknown keys
// included), checks it against the field table in units_schema.go, and builds the typed Unit
// from it. It never writes to a project.

import (
	"fmt"
	"net"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	unitSchema = "bench/unit@1"
	typeSchema = "bench/type@1"
)

var (
	unitKinds   = []string{"system", "app", "resource"}
	unitStages  = []string{"draft", "live", "archived"}
	partKinds   = []string{"service", "schedule", "job", "agent", "observed"}
	checkKinds  = []string{"up", "http", "fresh", "silence", "metric", "script"}
	severities  = []string{"low", "medium", "high", "critical"}
	restarts    = []string{"always", "on-failure", "never"}
	openModes   = []string{"embed", "browser", "native"}
	isolations  = []string{"strict", "default"}
	ulidRe      = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
	slugRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	typeRefRe   = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*)@([0-9]+)$`)
	durationRe  = regexp.MustCompile(`^([0-9]+(s|m|h|d))+$`)
	durationBit = regexp.MustCompile(`([0-9]+)(s|m|h|d)`)
	systemdRe   = regexp.MustCompile(`^[A-Za-z0-9:_.@\\-]+$`)
)

// UnitProblem is one thing wrong with a manifest, at a field path such as `parts.portal.listen`.
type UnitProblem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Level   string `json:"level"` // "error" or "warning"
}

func (p UnitProblem) String() string { return p.Path + ": " + p.Message }

func (p UnitProblem) obj() *Obj {
	return O("path", p.Path, "message", p.Message, "level", p.Level)
}

// problemList collects problems while a manifest is checked.
type problemList struct{ list []UnitProblem }

func (pl *problemList) errorf(path, format string, a ...any) {
	pl.list = append(pl.list, UnitProblem{Path: path, Message: fmt.Sprintf(format, a...), Level: "error"})
}

func (pl *problemList) warnf(path, format string, a ...any) {
	pl.list = append(pl.list, UnitProblem{Path: path, Message: fmt.Sprintf(format, a...), Level: "warning"})
}

func problemErrors(list []UnitProblem) int {
	n := 0
	for _, p := range list {
		if p.Level == "error" {
			n++
		}
	}
	return n
}

// UnitMatch says how to find an observed part that Bench does not run.
type UnitMatch struct {
	Process string // regular expression on the full command line
	Cwd     string // optional: the process runs in this folder (relative to the repository) or below it
	Cron    string // a substring of a crontab line
	Systemd string // a user unit name
}

func (m *UnitMatch) empty() bool {
	return m == nil || (m.Process == "" && m.Cron == "" && m.Systemd == "")
}

// UnitPart is one runnable thing in a Unit.
type UnitPart struct {
	Name, Kind, Says, Run, Listen, Every, Cron, Restart, On, Prompt, Spends, Timeout, TakeoverAfter string
	Needs                                                                                           []string
	Match                                                                                           *UnitMatch
}

// UnitCheck is what a promise checks. Kind is one of checkKinds; Arg is the check's own value.
type UnitCheck struct {
	Kind  string
	Arg   any // a string, or an *Obj of options
	Every string
}

// UnitPromise is a written health promise with a check.
type UnitPromise struct {
	Name, Says, Severity, Every string
	FailAfter, RecoverAfter     int
	Check                       UnitCheck
}

// UnitOpen says how an App opens.
type UnitOpen struct{ Mode, Part, Path, Isolate string }

// Unit is a manifest, read. Raw is the whole file as an ordered tree, unknown keys included.
type Unit struct {
	Schema, ID, Slug, Kind, Stage, Name, Purpose, Type, Root, Area, Owner, Runbook string
	Uses, Apps, SecretFiles                                                        []string
	Parts                                                                          []*UnitPart
	Promises                                                                       []*UnitPromise
	Open                                                                           *UnitOpen
	Inputs                                                                         *Obj
	Raw                                                                            *Obj

	// Set by the indexer.
	ProjectID string
	Path      string
	GitHash   string
	Problems  []UnitProblem
}

func (u *Unit) part(name string) *UnitPart {
	for _, p := range u.Parts {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// UnitType is a template for Units: what it asks of each instance and promises to give it.
type UnitType struct {
	Name, Version, Kind, Purpose, Runbook string
	Inputs                                []TypeInput
	Promises                              []*UnitPromise
	Outline, Uses                         []string
	Raw                                   *Obj
	ProjectID, Path, GitHash              string
	Problems                              []UnitProblem
}

// TypeInput is one input a type asks each instance for.
type TypeInput struct {
	Name, Says string
	Required   bool
	Default    any
}

func (t *UnitType) ref() string { return t.Name + "@" + t.Version }

// --- reading YAML ----------------------------------------------------------------------

// yamlTree reads YAML text into ordered objects, lists and scalars, so a manifest is kept as
// written. Numbers are float64, as everywhere in this server.
func yamlTree(text []byte) (any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		return nil, nil
	}
	return nodeValue(&doc, 0)
}

func nodeValue(n *yaml.Node, depth int) (any, error) {
	if depth > 40 {
		return nil, fmt.Errorf("line %d: nested too deeply", n.Line)
	}
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return nodeValue(n.Content[0], depth+1)
	case yaml.AliasNode:
		return nodeValue(n.Alias, depth+1)
	case yaml.MappingNode:
		o := O()
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("line %d: a key must be a word", key.Line)
			}
			v, err := nodeValue(n.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(key.Value, v)
		}
		return o, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := nodeValue(c, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, fmt.Errorf("line %d: %v", n.Line, err)
	}
	switch x := v.(type) {
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case time.Time:
		return x.UTC().Format(time.RFC3339), nil
	}
	return v, nil
}

// --- small checks ------------------------------------------------------------------------

// parseUnitDuration reads 30s, 10m, 4h, 7d, or a run of them such as 1h30m.
func parseUnitDuration(s string) (time.Duration, bool) {
	if !durationRe.MatchString(s) {
		return 0, false
	}
	var d time.Duration
	for _, m := range durationBit.FindAllStringSubmatch(s, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, false
		}
		unit := map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
		d += time.Duration(n) * unit
	}
	return d, true
}

// splitListen reads host:port. The host is an IP, localhost or tailnet.
func splitListen(s string) (host string, port int, msg string) {
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, "expected host:port"
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, "port must be a number from 1 to 65535"
	}
	if h != "tailnet" && h != "localhost" && net.ParseIP(h) == nil {
		return "", 0, "host must be an IP address, localhost or tailnet"
	}
	return h, n, ""
}

// repoPath says whether p stays inside the repository: not absolute, no `..` out of it.
func repoPath(p string) bool {
	if p == "" || path.IsAbs(p) || strings.HasPrefix(p, "~") {
		return false
	}
	c := path.Clean(p)
	return c != ".." && !strings.HasPrefix(c, "../")
}

func cronOK(s string) string {
	f := strings.Fields(s)
	if len(f) != 5 {
		return "expected 5 fields: minute hour day month weekday"
	}
	for _, x := range f {
		if strings.Trim(x, "0123456789*/,-?abcdefABCDEF") != "" {
			return "unexpected character in " + strconv.Quote(x)
		}
	}
	return ""
}

// --- typed readers (lenient: the field table has already reported what is wrong) ------------

func objStr(o *Obj, k string) string { return o.Str(k) }

func objStrings(o *Obj, k string) []string {
	var out []string
	for _, x := range arr(o.Get(k)) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func objInt(o *Obj, k string) int { return int(o.Num(k)) }

func partFrom(name string, o *Obj) *UnitPart {
	p := &UnitPart{Name: name, Kind: o.Str("kind"), Says: o.Str("says"), Run: o.Str("run"), Listen: o.Str("listen"), Every: o.Str("every"),
		Cron: o.Str("cron"), Restart: o.Str("restart"), On: o.Str("on"), Prompt: o.Str("prompt"), Spends: o.Str("spends"),
		Timeout: o.Str("timeout"), TakeoverAfter: o.Str("takeover_after"), Needs: objStrings(o, "needs")}
	if m := o.ObjAt("match"); m != nil {
		p.Match = &UnitMatch{Process: m.Str("process"), Cwd: m.Str("cwd"), Cron: m.Str("cron"), Systemd: m.Str("systemd")}
	}
	return p
}

func promiseFrom(name string, o *Obj) *UnitPromise {
	p := &UnitPromise{Name: name, Says: o.Str("says"), Severity: o.Str("severity"), Every: o.Str("every"),
		FailAfter: objInt(o, "fail_after"), RecoverAfter: objInt(o, "recover_after")}
	if c := o.ObjAt("check"); c != nil {
		p.Check.Every = c.Str("every")
		for _, k := range checkKinds {
			if c.Has(k) {
				p.Check.Kind, p.Check.Arg = k, c.Get(k)
				break
			}
		}
	}
	return p
}

func promisesFrom(o *Obj) []*UnitPromise {
	var out []*UnitPromise
	for _, k := range o.Keys() {
		if po := o.ObjAt(k); po != nil {
			out = append(out, promiseFrom(k, po))
		}
	}
	return out
}

// unitFrom builds the typed Unit from a manifest tree.
func unitFrom(raw *Obj, slug string) *Unit {
	u := &Unit{Schema: raw.Str("schema"), ID: raw.Str("id"), Slug: slug, Kind: raw.Str("kind"), Stage: raw.Str("stage"), Name: raw.Str("name"),
		Purpose: raw.Str("purpose"), Type: raw.Str("type"), Root: raw.Str("root"), Area: raw.Str("area"), Owner: raw.Str("owner"),
		Runbook: raw.Str("runbook"), Uses: objStrings(raw, "uses"), Apps: objStrings(raw, "apps"), SecretFiles: objStrings(raw, "secret_files"),
		Inputs: raw.ObjAt("inputs"), Raw: raw}
	if parts := raw.ObjAt("parts"); parts != nil {
		for _, k := range parts.Keys() {
			if po := parts.ObjAt(k); po != nil {
				u.Parts = append(u.Parts, partFrom(k, po))
			}
		}
	}
	if pr := raw.ObjAt("promises"); pr != nil {
		u.Promises = promisesFrom(pr)
	}
	if o := raw.ObjAt("open"); o != nil {
		u.Open = &UnitOpen{Mode: o.Str("mode"), Part: o.Str("part"), Path: o.Str("path"), Isolate: o.Str("isolate")}
	}
	return u
}

// typeFrom builds the typed UnitType from a type tree.
func typeFrom(raw *Obj) *UnitType {
	t := &UnitType{Name: raw.Str("name"), Kind: raw.Str("kind"), Purpose: raw.Str("purpose"), Runbook: raw.Str("runbook"),
		Outline: objStrings(raw, "runbook_outline"), Uses: objStrings(raw, "uses"), Raw: raw}
	switch v := raw.Get("version").(type) {
	case float64:
		t.Version = strconv.Itoa(int(v))
	case string:
		t.Version = v
	}
	if in := raw.ObjAt("inputs"); in != nil {
		for _, k := range in.Keys() {
			ti := TypeInput{Name: k}
			if io := in.ObjAt(k); io != nil {
				ti.Says, ti.Required, ti.Default = io.Str("says"), io.Bool("required"), io.Get("default")
			}
			t.Inputs = append(t.Inputs, ti)
		}
	}
	if pr := raw.ObjAt("promises"); pr != nil {
		t.Promises = promisesFrom(pr)
	}
	return t
}

// --- parsing and checking ------------------------------------------------------------------

// ParseUnit reads one unit manifest. The Unit is nil when the file is not YAML or not a
// mapping; otherwise it is returned with whatever problems the manifest has. Cross-unit
// checks (duplicate ids, references) are the indexer's: see checkUnitRefs.
func ParseUnit(slug string, text []byte) (*Unit, []UnitProblem) {
	tree, err := yamlTree(text)
	raw, _ := tree.(*Obj)
	if err != nil || raw == nil {
		msg := "the file is not a YAML mapping"
		if err != nil {
			msg = "not valid YAML: " + err.Error()
		}
		return nil, []UnitProblem{{Path: "", Message: msg, Level: "error"}}
	}
	pl := &problemList{}
	validateField(pl, "", unitSpec, raw)
	u := unitFrom(raw, slug)
	if !slugRe.MatchString(slug) {
		pl.errorf("", "the file name %q is the unit's slug and must be lower-case words joined by dashes", slug)
	}
	validateUnitRules(pl, u)
	u.Problems = pl.list
	return u, pl.list
}

// ParseUnitType reads one type manifest.
func ParseUnitType(text []byte) (*UnitType, []UnitProblem) {
	tree, err := yamlTree(text)
	raw, _ := tree.(*Obj)
	if err != nil || raw == nil {
		msg := "the file is not a YAML mapping"
		if err != nil {
			msg = "not valid YAML: " + err.Error()
		}
		return nil, []UnitProblem{{Message: msg, Level: "error"}}
	}
	pl := &problemList{}
	validateField(pl, "", typeSpec, raw)
	t := typeFrom(raw)
	if t.Name != "" && !slugRe.MatchString(t.Name) {
		pl.errorf("name", "expected lower-case words joined by dashes")
	}
	for _, p := range t.Promises {
		if p.Says == "" {
			pl.errorf("promises."+p.Name+".says", "required")
		}
		// A template with no check was allowed before types gave their promises to Units. It
		// stays valid, but it is not given to Units: a promise needs a check to be kept.
		if raw.ObjAt("promises").ObjAt(p.Name).ObjAt("check") == nil {
			pl.warnf("promises."+p.Name+".check", "a promise template with no check is not given to the type's Units")
		}
	}
	t.Problems = pl.list
	return t, pl.list
}

// validateUnitRules is what the field table cannot say: rules across a unit's own fields.
func validateUnitRules(pl *problemList, u *Unit) {
	if u.Schema != "" && u.Schema != unitSchema {
		pl.errorf("schema", "unsupported schema %q; this Bench reads %s", u.Schema, unitSchema)
	}
	if u.Owner != "" && (u.Owner == u.Slug || u.Owner == u.ID) {
		pl.errorf("owner", "a unit cannot own itself")
	}
	for _, p := range u.Parts {
		validatePart(pl, "parts."+p.Name, p)
	}
	if u.Open != nil && u.Open.Part != "" && u.part(u.Open.Part) == nil {
		pl.errorf("open.part", "no part named %q", u.Open.Part)
	}
	if u.Kind == "app" && u.Open == nil {
		pl.warnf("open", "an app says how it opens")
	}
	for _, pr := range u.Promises {
		validatePromise(pl, "promises."+pr.Name, u, pr)
	}
	for i, f := range u.SecretFiles {
		if !repoPath(f) {
			pl.errorf(fmt.Sprintf("secret_files.%d", i), "expected a path inside the repository")
		}
	}
	if u.Runbook != "" && !repoPath(u.Runbook) {
		pl.errorf("runbook", "expected a path inside the repository")
	}
	if u.Root != "" && !repoPath(u.Root) {
		pl.errorf("root", "expected a path inside the repository")
	}
}

func validatePart(pl *problemList, at string, p *UnitPart) {
	need := func(field, value string) {
		if value == "" {
			pl.errorf(at+"."+field, "required for a %s part", p.Kind)
		}
	}
	switch p.Kind {
	case "service", "job":
		need("run", p.Run)
	case "schedule":
		need("run", p.Run)
		if (p.Every == "") == (p.Cron == "") {
			pl.errorf(at, "a schedule needs exactly one of every and cron")
		}
	case "agent":
		need("prompt", p.Prompt)
	case "observed":
		if p.Match.empty() {
			pl.errorf(at+".match", "an observed part says how to find it: process, cron or systemd")
		}
	}
	if p.Match != nil && p.Match.Cwd != "" && !repoPath(p.Match.Cwd) {
		pl.errorf(at+".match.cwd", "expected a path inside the repository")
	}
}

func validatePromise(pl *problemList, at string, u *Unit, p *UnitPromise) {
	kinds := 0
	if c := checkObj(u, p.Name); c != nil {
		for _, k := range checkKinds {
			if c.Has(k) {
				kinds++
			}
		}
		for _, k := range c.Keys() {
			if k != "every" && !contains(checkKinds, k) {
				pl.errorf(at+".check."+k, "unknown check kind; use one of %s", strings.Join(checkKinds, ", "))
			}
		}
		if kinds != 1 {
			pl.errorf(at+".check", "give exactly one of %s", strings.Join(checkKinds, ", "))
		}
	}
	if kinds != 1 {
		return
	}
	arg := p.Check.Arg
	ao, _ := arg.(*Obj)
	partRef := func(field string) {
		name := ao.Str(field)
		switch {
		case ao != nil && name != "" && u.part(name) == nil:
			pl.errorf(at+".check."+p.Check.Kind+"."+field, "no part named %q", name)
		case ao != nil && name == "" && field == "part" && p.Check.Kind == "up":
			pl.errorf(at+".check.up.part", "required")
		}
	}
	switch p.Check.Kind {
	case "up":
		if s, ok := arg.(string); ok {
			if u.part(s) == nil {
				pl.errorf(at+".check.up", "no part named %q", s)
			}
		} else if ao == nil {
			pl.errorf(at+".check.up", "expected {part: <name>}")
		} else {
			partRef("part")
		}
	case "http":
		switch {
		case ao == nil:
			pl.errorf(at+".check.http", "expected {part, path} or {url}")
		case ao.Str("url") != "":
			if !strings.HasPrefix(ao.Str("url"), "http://") && !strings.HasPrefix(ao.Str("url"), "https://") {
				pl.errorf(at+".check.http.url", "expected an http:// or https:// address")
			}
		case ao.Str("part") == "":
			pl.errorf(at+".check.http", "give a part (with its listen address) or a url")
		default:
			partRef("part")
			if pt := u.part(ao.Str("part")); pt != nil && pt.Listen == "" {
				pl.errorf(at+".check.http.part", "part %q has no listen address", pt.Name)
			}
		}
		if ao != nil {
			checkDuration(pl, at+".check.http.within", ao.Get("within"))
		}
	case "fresh":
		if ao == nil || ao.Str("file") == "" {
			pl.errorf(at+".check.fresh.file", "required")
		} else if !repoPath(ao.Str("file")) {
			pl.errorf(at+".check.fresh.file", "expected a path inside the repository")
		}
		if ao == nil || ao.Str("within") == "" {
			pl.errorf(at+".check.fresh.within", "required")
		} else {
			checkDuration(pl, at+".check.fresh.within", ao.Get("within"))
		}
	case "silence":
		if ao == nil {
			pl.errorf(at+".check.silence", "expected {file, pattern, within}")
			break
		}
		if ao.Str("file") == "" {
			pl.errorf(at+".check.silence.file", "required")
		} else if !repoPath(ao.Str("file")) {
			pl.errorf(at+".check.silence.file", "expected a path inside the repository")
		}
		if ao.Str("pattern") == "" {
			pl.errorf(at+".check.silence.pattern", "required")
		} else if _, err := regexp.Compile(ao.Str("pattern")); err != nil {
			pl.errorf(at+".check.silence.pattern", "not a valid regular expression: %s", err.Error())
		}
		if ao.Str("within") == "" {
			pl.errorf(at+".check.silence.within", "required")
		} else {
			checkDuration(pl, at+".check.silence.within", ao.Get("within"))
		}
	case "metric":
		if ao == nil {
			pl.errorf(at+".check.metric", "expected {run, min, max} or {url, min, max}")
			break
		}
		run, addr := ao.Str("run"), ao.Str("url")
		if (run == "") == (addr == "") {
			pl.errorf(at+".check.metric", "give exactly one of run and url")
		}
		if addr != "" && !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
			pl.errorf(at+".check.metric.url", "expected an http:// or https:// address")
		}
		if ao.Get("min") == nil && ao.Get("max") == nil {
			pl.errorf(at+".check.metric", "give min, max, or both")
		}
		checkDuration(pl, at+".check.metric.within", ao.Get("within"))
	case "script":
		run := scriptRun(arg)
		if run == "" {
			pl.errorf(at+".check.script", "expected a path to a script, or {run: <command>}")
		} else if f := strings.Fields(run); !repoPath(f[0]) {
			pl.errorf(at+".check.script", "the script must be a path inside the repository")
		}
		if ao != nil {
			if ao.Str("run") != "" && ao.Str("path") != "" {
				pl.errorf(at+".check.script", "give run or path, not both")
			}
			if path := ao.Str("path"); path != "" && !repoPath(path) {
				pl.errorf(at+".check.script.path", "expected a path inside the repository")
			}
			if ao.Get("within") != nil {
				checkDuration(pl, at+".check.script.within", ao.Get("within"))
			}
		}
	}
	for _, f := range []struct{ n, v string }{{"every", p.Every}, {"check.every", p.Check.Every}} {
		if f.v != "" {
			if d, ok := parseUnitDuration(f.v); ok && d < 10*time.Second {
				pl.errorf(at+"."+f.n, "at least 10s")
			}
		}
	}
}

func checkDuration(pl *problemList, at string, v any) {
	if s, ok := v.(string); ok {
		if _, ok := parseUnitDuration(s); !ok {
			pl.errorf(at, "expected a duration such as 30s, 10m, 4h or 7d")
		}
	}
}

// checkObj is the raw check mapping of a promise.
func checkObj(u *Unit, promise string) *Obj {
	return u.Raw.ObjAt("promises").ObjAt(promise).ObjAt("check")
}

// scriptRun is the command of a script check: the string itself, {run: ...}, or {path: ...}.
// A bare path runs as written, so its shebang must be present.
func scriptRun(arg any) string {
	switch x := arg.(type) {
	case string:
		return strings.TrimSpace(x)
	case *Obj:
		if run := strings.TrimSpace(x.Str("run")); run != "" {
			return run
		}
		return strings.TrimSpace(x.Str("path"))
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sortedUnique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
