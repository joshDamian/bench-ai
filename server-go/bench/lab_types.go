package bench

// Types (docs/SYSTEMS.md sections 3 and 14a). A Unit that names a type, `type: name@version`,
// has the type's promises and parts unless it declares one with the same key, which replaces
// the type's. Text in a template may hold ${input}, filled from the Unit's inputs or the
// type's defaults.
//
// Inheritance happens when the lab is indexed: the index keeps the effective manifest, so the
// registry, the checks, the supervisor and the gate all read the same thing, and each
// inherited part or promise carries `from_type` so a client can tell it from the Unit's own.
// The manifest file is never rewritten. The type is found by its exact name and version, so a
// new version of a type changes no Unit until the Unit names it.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// placeholderRe is one ${input} in a template's text.
var placeholderRe = regexp.MustCompile(`\$\{([A-Za-z0-9_-]+)\}`)

// typeInputValues is what each input of the type is for this Unit: the value the Unit gives,
// else the type's default. An input with neither has no entry.
func typeInputValues(u *Unit, t *UnitType) map[string]any {
	vals := map[string]any{}
	for _, in := range t.Inputs {
		if in.Default != nil {
			vals[in.Name] = in.Default
		}
	}
	if u.Inputs != nil {
		for _, k := range u.Inputs.Keys() {
			if v := u.Inputs.Get(k); v != nil {
				vals[k] = v
			}
		}
	}
	return vals
}

// fillTemplate copies a template value with every ${input} filled. Text that is exactly one
// placeholder takes the input's value as it is, so `band: ${band}` stays a list; a placeholder
// inside longer text takes the value as text. A placeholder with no value is left as written
// and its name is added to missing.
func fillTemplate(v any, vals map[string]any, missing map[string]bool) any {
	switch x := v.(type) {
	case *Obj:
		o := O()
		for _, k := range x.Keys() {
			o.Set(k, fillTemplate(x.Get(k), vals, missing))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = fillTemplate(e, vals, missing)
		}
		return out
	case string:
		if m := placeholderRe.FindStringSubmatch(x); m != nil && m[0] == x {
			if val, ok := vals[m[1]]; ok {
				return copyValue(val)
			}
			missing[m[1]] = true
			return x
		}
		return placeholderRe.ReplaceAllStringFunc(x, func(ph string) string {
			name := ph[2 : len(ph)-1]
			val, ok := vals[name]
			if !ok {
				missing[name] = true
				return ph
			}
			return inputText(val)
		})
	}
	return v
}

// copyValue is a deep copy of a value from a manifest tree, so the effective manifest never
// shares a mapping or a list with the Unit's inputs.
func copyValue(v any) any {
	switch x := v.(type) {
	case *Obj:
		o := O()
		for _, k := range x.Keys() {
			o.Set(k, copyValue(x.Get(k)))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = copyValue(e)
		}
		return out
	}
	return v
}

// inputText is an input's value written into longer text.
func inputText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// inherited is one part or promise a Unit takes from its type.
type inherited struct {
	section, name string
	missing       []string
}

// inheritType gives the Unit its type's promises and parts. It returns the effective Unit (the
// same Unit when the type gives nothing) and puts its problems in pl: the rules that cross
// fields are checked again on the effective Unit, because a promise of the Unit's own may rest
// on a part that only the type declares.
func inheritType(u *Unit, t *UnitType, pl *problemList) *Unit {
	if u == nil || u.Raw == nil || t == nil || t.Raw == nil {
		return u
	}
	ref := t.ref()
	vals := typeInputValues(u, t)
	eff := u.Raw.Clone()
	var got []inherited
	for _, section := range []string{"parts", "promises"} {
		tmpl := t.Raw.ObjAt(section)
		if tmpl == nil || tmpl.Len() == 0 {
			continue
		}
		own := u.Raw.ObjAt(section)
		merged := O()
		if own != nil {
			for _, k := range own.Keys() {
				merged.Set(k, own.Get(k))
			}
		}
		for _, k := range tmpl.Keys() {
			item := tmpl.ObjAt(k)
			if item == nil || (own != nil && own.Has(k)) {
				continue
			}
			if section == "promises" && item.ObjAt("check") == nil {
				continue // the type itself is warned about this; there is nothing to check
			}
			missing := map[string]bool{}
			filled := fillTemplate(item, vals, missing).(*Obj)
			filled.Set("from_type", ref)
			merged.Set(k, filled)
			got = append(got, inherited{section: section, name: k, missing: missingNames(missing)})
		}
		if merged.Len() > 0 {
			eff.Set(section, merged)
		}
	}
	if len(got) == 0 {
		return u
	}

	next := unitFrom(eff, u.Slug)
	next.ProjectID, next.Path, next.GitHash = u.ProjectID, u.Path, u.GitHash

	// Take back the cross-field problems the file alone gave, and check the effective Unit.
	before := &problemList{}
	validateUnitRules(before, u)
	drop := map[string]bool{}
	for _, p := range before.list {
		drop[p.Level+"\x1f"+p.Path+"\x1f"+p.Message] = true
	}
	kept := pl.list[:0:0]
	for _, p := range pl.list {
		if !drop[p.Level+"\x1f"+p.Path+"\x1f"+p.Message] {
			kept = append(kept, p)
		}
	}
	pl.list = kept

	after := &problemList{}
	unfilled := map[string]bool{}
	for _, it := range got {
		at := it.section + "." + it.name
		if len(it.missing) > 0 {
			// A template that is not filled in cannot be judged; say once what it lacks.
			unfilled[at] = true
			after.errorf(at, "comes from %s and needs %s, which has no value: give it in inputs", ref,
				plainList(it.missing))
			continue
		}
		spec := partSpec
		if it.section == "promises" {
			spec = promiseSpec
		}
		item := eff.ObjAt(it.section).ObjAt(it.name).Clone()
		item.Delete("from_type")
		validateField(after, at, spec, item)
	}
	validateUnitRules(after, next)
	for _, p := range after.list {
		if under(p.Path, unfilled) && !strings.Contains(p.Message, "which has no value") {
			continue
		}
		if fromType(p.Path, got) && !strings.Contains(p.Message, ref) {
			p.Message = "(from " + ref + ") " + p.Message
		}
		pl.list = append(pl.list, p)
	}
	return next
}

// under says whether a problem's path is inside one of the given items.
func under(path string, items map[string]bool) bool {
	for at := range items {
		if path == at || strings.HasPrefix(path, at+".") {
			return true
		}
	}
	return false
}

// fromType says whether a problem's path is inside an inherited part or promise.
func fromType(path string, got []inherited) bool {
	for _, it := range got {
		at := it.section + "." + it.name
		if path == at || strings.HasPrefix(path, at+".") {
			return true
		}
	}
	return false
}

func missingNames(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return sortedUnique(out)
}

// plainList writes names as "a", "a and b" or "a, b and c".
func plainList(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
