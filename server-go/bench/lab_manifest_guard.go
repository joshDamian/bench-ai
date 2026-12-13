package bench

// Manifest writes only through the gate (docs/SYSTEMS.md section 14b). A manifest says what a
// Unit runs, so a change to it is gated, committed as its author, and indexed in one step
// (unit_apply). A session that edited the file directly would skip all three. The tool hook
// (Runtime.beforeTool) therefore denies Write, Edit and MultiEdit of .bench/units/*.yaml and
// .bench/types/*.yaml, and a shell command that writes there as far as its command line shows
// it: a redirection, tee, an in-place edit, a copy or move onto the file, rm, truncate, dd, or
// an inline script that opens it for writing. A command that hides its target (a variable, a
// script file) is not caught; the gate still decides every change Bench itself makes.

import (
	"path/filepath"
	"regexp"
	"strings"
)

const manifestWriteRefusal = "Manifests in .bench/units and .bench/types change only through the gate, so Bench stopped this write. " +
	"Use the unit_apply tool with a patch instead (unit_create for a new unit). It is checked, approved when the unit's policy asks, " +
	"committed and indexed in one step. Do not try another way."

var manifestPathRe = regexp.MustCompile(`(^|/)\.bench/(units|types)/[^/]+\.ya?ml$`)

// isManifestPath says whether a path, as a tool or a shell gives it, names a manifest file.
func isManifestPath(p string) bool {
	p = strings.Trim(strings.TrimSpace(p), `"'`)
	if p == "" {
		return false
	}
	return manifestPathRe.MatchString(filepath.ToSlash(filepath.Clean(p)))
}

// manifestWriteDenied says whether a tool call writes a manifest, and the reason to give.
func manifestWriteDenied(tool string, input *Obj) (bool, string) {
	if input == nil {
		return false, ""
	}
	switch tool {
	case "Write", "Edit", "MultiEdit":
		if isManifestPath(input.Str("file_path")) {
			return true, manifestWriteRefusal
		}
	case "Bash":
		if shellWritesManifest(input.Str("command")) {
			return true, manifestWriteRefusal
		}
	}
	return false, ""
}

var (
	// A redirection and its target: > file, >> file, 2> file, &> file, >| file.
	redirectRe = regexp.MustCompile(`(?:^|[^<>])(?:[0-9]|&)?>>?\|?\s*("[^"]*"|'[^']*'|[^\s;|&<>()]+)`)
	// Where one simple command ends and the next begins.
	commandSepRe = regexp.MustCompile(`&&|\|\||[;|&\n()]|\$\(|` + "`")
	// An inline script that writes: open(..., 'w'), writeFile, write_text and the like.
	scriptWriteRe = regexp.MustCompile(`open\([^)]*['"][wa]b?\+?['"]|writeFile|appendFile|write_text|write_bytes|createWriteStream|File\.write|IO\.write`)
)

// shellWritesManifest reads a command line for a write to a manifest.
func shellWritesManifest(cmd string) bool {
	if !strings.Contains(cmd, ".bench/units/") && !strings.Contains(cmd, ".bench/types/") {
		return false
	}
	if anyManifestIn(cmd) && scriptWriteRe.MatchString(cmd) {
		return true
	}
	for _, m := range redirectRe.FindAllStringSubmatch(cmd, -1) {
		if isManifestPath(m[1]) {
			return true
		}
	}
	for _, part := range commandSepRe.Split(cmd, -1) {
		if simpleCommandWrites(strings.Fields(part)) {
			return true
		}
	}
	return false
}

func simpleCommandWrites(words []string) bool {
	// Skip what only sets up the command: VAR=value, sudo, env, command, nohup, time.
	for len(words) > 0 {
		w := words[0]
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "-") && !strings.ContainsAny(w[:strings.Index(w, "=")], `/"'`) {
			words = words[1:]
			continue
		}
		if w == "sudo" || w == "env" || w == "command" || w == "nohup" || w == "time" || w == "xargs" {
			words = words[1:]
			continue
		}
		break
	}
	if len(words) == 0 {
		return false
	}
	name := filepath.Base(words[0])
	args := words[1:]
	var paths []string
	inPlace := false
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			// -i, -i.bak, --in-place, or -i among short flags (perl -pi -e).
			if strings.HasPrefix(a, "--in-place") || (!strings.HasPrefix(a, "--") && strings.Contains(a, "i")) {
				inPlace = true
			}
			continue
		}
		paths = append(paths, a)
	}
	anyManifest := func(list []string) bool {
		for _, p := range list {
			if isManifestPath(p) || (strings.HasPrefix(p, "of=") && isManifestPath(p[3:])) {
				return true
			}
		}
		return false
	}
	switch name {
	case "tee", "rm", "truncate", "touch", "shred", "unlink", "mv", "dd":
		return anyManifest(paths)
	case "sed", "perl", "ruby", "gsed":
		return inPlace && anyManifest(paths)
	case "cp", "install", "ln", "rsync", "scp":
		return len(paths) > 0 && isManifestPath(paths[len(paths)-1])
	}
	return false
}

// anyManifestIn says whether a manifest path appears anywhere in a text.
var manifestInTextRe = regexp.MustCompile(`\.bench/(units|types)/[^/\s"']+\.ya?ml`)

func anyManifestIn(text string) bool { return manifestInTextRe.MatchString(text) }
