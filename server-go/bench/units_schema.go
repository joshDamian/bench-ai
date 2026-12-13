package bench

// The field table of a unit manifest. One table drives both the checks (validateField) and
// the JSON Schema that GET /api/v1/schema/unit publishes, so the two cannot drift apart.

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

type fieldKind int

const (
	fString fieldKind = iota
	fEnum
	fULID
	fDuration
	fCron
	fHostPort
	fInt
	fBool
	fList
	fMap
	fObject
	fAny
	fRegex
	fPath
	fName // a unit's slug or id, resolved by the indexer
	fTypeRef
	fSystemd
	fConst
	fNumber
)

type fspec struct {
	Kind     fieldKind
	Desc     string
	Required bool
	Enum     []string // fEnum; also the one value of fConst
	Fields   []field  // fObject
	Elem     *fspec   // fList and fMap
}

type field struct {
	Name string
	Spec *fspec
}

func (s *fspec) required() *fspec { c := *s; c.Required = true; return &c }

func sText(desc string) *fspec              { return &fspec{Kind: fString, Desc: desc} }
func sEnum(desc string, v ...string) *fspec { return &fspec{Kind: fEnum, Desc: desc, Enum: v} }
func sOf(k fieldKind, desc string) *fspec   { return &fspec{Kind: k, Desc: desc} }
func sList(desc string, elem *fspec) *fspec { return &fspec{Kind: fList, Desc: desc, Elem: elem} }
func sMap(desc string, elem *fspec) *fspec  { return &fspec{Kind: fMap, Desc: desc, Elem: elem} }
func sObject(desc string, f ...field) *fspec {
	return &fspec{Kind: fObject, Desc: desc, Fields: f}
}
func f(name string, s *fspec) field { return field{name, s} }

var partSpec = sObject("One runnable thing in a unit.",
	f("kind", sEnum("What kind of part it is.", partKinds...).required()),
	f("title", sText("A short name for people, such as \"Launch stream\". The part's key is used when it has none.")),
	f("says", sText("One line on what the part does.")),
	f("run", sText("The command, run from the unit's root.")),
	f("listen", sOf(fHostPort, "host:port it listens on; host is an IP, localhost or tailnet.")),
	f("every", sOf(fDuration, "How often a schedule runs, such as 5m.")),
	f("cron", sOf(fCron, "A five-field cron expression.")),
	f("restart", sEnum("When a service restarts.", restarts...)),
	f("needs", sList("What the machine must offer, such as tailnet or gpu.", sText(""))),
	f("on", sText("Pin the part to a machine.")),
	f("wake", sText("For an agent part: the event that starts a run, one of promise_broken, promise_at_risk, part_crashed, part_failed, takeover_failed or dependency_broken.")),
	f("move_after", sOf(fDuration, "How long the machine a part runs on may be gone before Bench moves the part to another one that has its needs. Off when not set.")),
	f("prompt", sText("What an agent part asks Claude to do.")),
	f("model", sText("The model an agent part runs on, by its id or name. The default model when not set.")),
	f("spends", sText("Marks a part that can spend, such as money.")),
	f("timeout", sOf(fDuration, "How long one run may take.")),
	f("takeover_after", sOf(fDuration, "How long an observed part must hold before it may be taken over (default 7d).")),
	f("match", sObject("How to find an observed part that Bench does not run.",
		f("process", sOf(fRegex, "A regular expression on the full command line.")),
		f("cwd", sOf(fPath, "The process runs in this folder, relative to the repository, or below it.")),
		f("cron", sText("A substring of a crontab line.")),
		f("systemd", sOf(fSystemd, "A user unit name for systemctl --user.")))),
)

var checkSpec = sObject("What the promise checks: exactly one kind.",
	f("up", sOf(fAny, "The part is running: {part: <name>}.")),
	f("http", sObject("A URL answers 2xx.",
		f("part", sText("A part with a listen address.")),
		f("path", sText("The path to ask for.")),
		f("url", sText("A whole address, instead of part and path.")),
		f("within", sOf(fDuration, "How long to wait for an answer.")))),
	f("fresh", sObject("A file, or the newest file in a folder, changed within a time.",
		f("file", sOf(fPath, "A path relative to the repository.").required()),
		f("within", sOf(fDuration, "The longest age.").required()))),
	f("silence", sObject("A log had no line matching a pattern for a time.",
		f("file", sOf(fPath, "The log, relative to the repository.").required()),
		f("pattern", sOf(fRegex, "A regular expression; a matching line is the failure.").required()),
		f("within", sOf(fDuration, "How long the log must stay clear of a match.").required()))),
	f("metric", sObject("A number from a command or a URL is within limits.",
		f("run", sText("A command that prints the number, run from the repository root.")),
		f("url", sText("An address whose answer holds the number.")),
		f("min", sOf(fNumber, "The lowest good value.")),
		f("max", sOf(fNumber, "The highest good value.")),
		f("within", sOf(fDuration, "How long the command or request may take.")))),
	f("script", sOf(fAny, "A script that prints {status, summary, facts, action}: the path as a string, "+
		"or {run: <command>} (run from the repository root), or {path: <path>}, with an optional within.")),
	f("every", sOf(fDuration, "How often to check.")),
)

var promiseSpec = sObject("A written health promise with a check.",
	f("says", sText("The promise, in a sentence.").required()),
	f("check", checkSpec.required()),
	f("severity", sEnum("How bad it is when broken.", severities...)),
	f("fail_after", sOf(fInt, "Failures in a row before it breaks (default 2).")),
	f("recover_after", sOf(fInt, "Passes in a row before it recovers (default 2).")),
	f("every", sOf(fDuration, "How often to check (default 60s).")),
)

var unitSpec = sObject("A System, App or Resource in the lab.",
	f("schema", &fspec{Kind: fConst, Desc: "The manifest version.", Enum: []string{unitSchema}, Required: true}),
	f("id", sOf(fULID, "A ULID Bench writes once; it never changes.").required()),
	f("kind", sEnum("What the unit is.", unitKinds...).required()),
	f("stage", sEnum("Where the unit is in its life.", unitStages...).required()),
	f("name", sText("What you say out loud; change it freely.").required()),
	f("purpose", sText("What the unit is for.")),
	f("type", sOf(fTypeRef, "name@version of a type.")),
	f("root", sOf(fPath, "The unit's folder, relative to the repository.")),
	f("area", sText("A group for the home screen, such as Money.")),
	f("inputs", sOf(fAny, "What the type asks each instance for.")),
	f("parts", sMap("The runnable things, by name.", partSpec)),
	f("promises", sMap("The health promises, by name.", promiseSpec)),
	f("uses", sList("Units this one depends on, by slug or id.", sOf(fName, ""))),
	f("apps", sList("Apps this unit opens, by slug or id.", sOf(fName, ""))),
	f("owner", sOf(fName, "The unit this one belongs to, by slug or id.")),
	f("open", sObject("How an App opens.",
		f("mode", sEnum("Where it opens.", openModes...)),
		f("part", sText("The part that serves it.")),
		f("path", sText("The path to open.")),
		f("isolate", sEnum("How much of Bench the App may reach.", isolations...)))),
	f("policy", sOf(fAny, "What actors may do to this unit without asking.")),
	f("secret_files", sList("Paths of secret files, never values.", sOf(fPath, ""))),
	f("runbook", sOf(fPath, "A path to the runbook, relative to the repository.")),
	f("budget", sObject("What the unit may spend; its work sessions are counted against it.",
		f("money_per_day", sOf(fNumber, "Dollars a day, across its sessions.")),
		f("tokens_per_day", sOf(fInt, "Model tokens a day, across its sessions.")))),
	f("operator", sObject("The agent that looks after the unit.",
		f("on", sOf(fBool, "Whether the operator wakes.")),
		f("wake", sList("The events that wake it.", sText(""))))),
)

var typeSpec = sObject("A template for units of one kind.",
	f("schema", &fspec{Kind: fConst, Desc: "The type version.", Enum: []string{typeSchema}, Required: true}),
	f("name", sText("The type's name.").required()),
	f("version", sOf(fInt, "A whole number; a unit asks for name@version.").required()),
	f("kind", sEnum("The kind of unit it makes.", unitKinds...)),
	f("purpose", sText("What the type is for.")),
	f("inputs", sMap("What each instance gives.", sObject("One input.",
		f("says", sText("What it means.")),
		f("required", sOf(fBool, "Whether an instance must give it.")),
		f("default", sOf(fAny, "The value when an instance gives none."))))),
	f("promises", sMap("Promise templates. Each Unit of the type has them unless it declares a promise with the same key. "+
		"Text may hold ${input} to take an input's value.", templateOf(promiseSpec))),
	f("parts", sMap("The parts layout every Unit of the type has, unless it declares a part with the same key. "+
		"Text may hold ${input} to take an input's value.", templateOf(partSpec, "kind"))),
	f("runbook_outline", sList("The parts of a runbook.", sText(""))),
	f("uses", sList("Units every instance uses.", sOf(fName, ""))),
	f("runbook", sOf(fPath, "A path to a runbook.")),
)

// templateOf is the field table of a part or promise inside a type. A template's text may hold
// ${input} placeholders, so a value is checked only once the Unit's inputs fill it in (the
// indexer does that); here only the shape is checked, and only the keys named in keep stay
// required. Enumerations stay enumerations: a placeholder has no place in a kind or a severity.
func templateOf(s *fspec, keep ...string) *fspec {
	c := *s
	c.Required = false
	switch s.Kind {
	case fObject:
		c.Fields = make([]field, len(s.Fields))
		for i, fd := range s.Fields {
			sub := templateOf(fd.Spec)
			if contains(keep, fd.Name) {
				sub.Required = true
			}
			c.Fields[i] = field{fd.Name, sub}
		}
	case fMap, fList:
		c.Elem = templateOf(s.Elem)
	case fEnum:
	default:
		c.Kind = fAny
	}
	return &c
}

func joinPath(base, k string) string {
	if base == "" {
		return k
	}
	return base + "." + k
}

// validateField checks one value against its field and reports each problem at its path.
func validateField(pl *problemList, at string, s *fspec, v any) {
	bad := func(format string, a ...any) { pl.errorf(at, format, a...) }
	switch s.Kind {
	case fAny:
		return
	case fObject:
		o, ok := v.(*Obj)
		if !ok {
			bad("expected a mapping")
			return
		}
		known := map[string]bool{}
		for _, fd := range s.Fields {
			known[fd.Name] = true
			val := o.Get(fd.Name)
			if !o.Has(fd.Name) || val == nil {
				if fd.Spec.Required {
					pl.errorf(joinPath(at, fd.Name), "required")
				}
				continue
			}
			validateField(pl, joinPath(at, fd.Name), fd.Spec, val)
		}
		for _, k := range o.Keys() {
			if !known[k] {
				pl.warnf(joinPath(at, k), "unknown key; Bench keeps it but does not read it")
			}
		}
	case fMap:
		o, ok := v.(*Obj)
		if !ok {
			bad("expected a mapping")
			return
		}
		for _, k := range o.Keys() {
			if !slugRe.MatchString(k) {
				pl.errorf(joinPath(at, k), "a name is lower-case words joined by dashes")
			}
			validateField(pl, joinPath(at, k), s.Elem, o.Get(k))
		}
	case fList:
		l, ok := v.([]any)
		if !ok {
			bad("expected a list")
			return
		}
		for i, x := range l {
			validateField(pl, fmt.Sprintf("%s.%d", at, i), s.Elem, x)
		}
	case fInt:
		n, ok := v.(float64)
		if !ok || n != float64(int(n)) || n < 1 {
			bad("expected a whole number of 1 or more")
		}
	case fBool:
		if _, ok := v.(bool); !ok {
			bad("expected true or false")
		}
	case fNumber:
		n, ok := v.(float64)
		if !ok {
			bad("expected a number")
		} else if n != n || n > 1e308 || n < -1e308 {
			bad("expected a finite number")
		}
	default:
		text, ok := v.(string)
		if !ok {
			bad("expected text")
			return
		}
		if msg := checkText(s, text); msg != "" {
			bad("%s", msg)
		}
	}
}

// checkText is the rule for a field that holds text, "" when the text is fine.
func checkText(s *fspec, text string) string {
	switch s.Kind {
	case fString, fName:
		if strings.TrimSpace(text) == "" {
			return "must not be empty"
		}
	case fConst:
		if text != s.Enum[0] {
			return fmt.Sprintf("expected %s", s.Enum[0])
		}
	case fEnum:
		if !contains(s.Enum, text) {
			return "expected one of " + strings.Join(s.Enum, ", ")
		}
	case fULID:
		if !ulidRe.MatchString(text) {
			return "expected a ULID: 26 characters of 0-9 and A-Z without I, L, O, U"
		}
	case fDuration:
		if _, ok := parseUnitDuration(text); !ok {
			return "expected a duration such as 30s, 10m, 4h or 7d"
		}
	case fCron:
		return cronOK(text)
	case fHostPort:
		_, _, msg := splitListen(text)
		return msg
	case fRegex:
		if _, err := regexp.Compile(text); err != nil {
			return "not a valid regular expression: " + err.Error()
		}
	case fPath:
		if !repoPath(text) {
			return "expected a path inside the repository"
		}
	case fTypeRef:
		if !typeRefRe.MatchString(text) {
			return "expected name@version, such as fx-liquidity-node@1"
		}
	case fSystemd:
		if !systemdRe.MatchString(text) {
			return "not a valid unit name"
		}
	}
	return ""
}

// --- JSON Schema -----------------------------------------------------------------------------

// UnitJSONSchema is the schema of a unit manifest, for agents that validate before they write
// and for forms. Unknown keys are allowed, as Bench keeps them.
func TypeJSONSchema() *Obj {
	s := schemaOf(typeSpec)
	s.Set("$schema", "https://json-schema.org/draft/2020-12/schema")
	s.Set("$id", "bench/type@1")
	s.Set("title", "Bench type manifest")
	return s
}

func UnitJSONSchema() *Obj {
	s := schemaOf(unitSpec)
	s.Set("$schema", "https://json-schema.org/draft/2020-12/schema")
	s.Set("$id", "bench/unit@1")
	s.Set("title", "Bench unit manifest")
	return s
}

var schemaPatterns = map[fieldKind]string{
	fULID:     ulidRe.String(),
	fDuration: durationRe.String(),
	fTypeRef:  typeRefRe.String(),
	fSystemd:  systemdRe.String(),
}

func schemaOf(s *fspec) *Obj {
	o := O()
	typ := func(t string) { o.Set("type", t) }
	switch s.Kind {
	case fAny:
	case fObject:
		typ("object")
		props, required := O(), []any{}
		for _, fd := range s.Fields {
			props.Set(fd.Name, schemaOf(fd.Spec))
			if fd.Spec.Required {
				required = append(required, fd.Name)
			}
		}
		o.Set("properties", props)
		if len(required) > 0 {
			o.Set("required", required)
		}
		o.Set("additionalProperties", true)
	case fMap:
		typ("object")
		o.Set("propertyNames", O("pattern", slugRe.String()))
		o.Set("additionalProperties", schemaOf(s.Elem))
	case fList:
		typ("array")
		o.Set("items", schemaOf(s.Elem))
	case fInt:
		typ("integer")
		o.Set("minimum", 1)
	case fBool:
		typ("boolean")
	case fNumber:
		typ("number")
	case fEnum:
		typ("string")
		o.Set("enum", strs(s.Enum))
	case fConst:
		typ("string")
		o.Set("const", s.Enum[0])
	default:
		typ("string")
		if p, ok := schemaPatterns[s.Kind]; ok {
			o.Set("pattern", p)
		}
		switch s.Kind {
		case fHostPort:
			o.Set("pattern", `^(tailnet|localhost|[0-9a-fA-F:.\[\]]+):[0-9]{1,5}$`)
		case fCron:
			o.Set("pattern", `^\s*\S+(\s+\S+){4}\s*$`)
		case fPath:
			o.Set("description", "A path inside the repository.")
		}
	}
	if s.Desc != "" {
		if _, has := o.Get("description").(string); !has {
			o.Set("description", s.Desc)
		}
	}
	return o
}

var _ = net.ParseIP
