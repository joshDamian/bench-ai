package bench

// The check kinds beyond up and http: fresh, silence, metric and script
// (docs/SYSTEMS.md section 6). Each one answers the same result shape:
//
//	{"status": "ok|warn|fail", "summary": "...", "facts": {}, "action": "..."}
//
// ok means the promise holds, fail means it does not, and warn means Bench could not tell.
// A warn never moves the promise, so a missing tool or an unreadable answer does not page
// anyone; only an answer Bench trusts moves it.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxFolderScan  = 20000            // files looked at for a fresh folder
	maxSilenceRead = 4 << 20          // bytes of a log read in one check
	maxCheckOutput = 1 << 20          // bytes of a command's output kept
	scriptDefault  = 60 * time.Second // a script check that names no within
	scriptMax      = 10 * time.Minute // the longest a script check may take
	metricDefault  = 15 * time.Second // a metric command that names no within
	metricMax      = 5 * time.Minute  // the longest a measurement may take
	httpMax        = 60 * time.Second // an http promise never waits longer
)

// checkBudget bounds one promise check. The check itself enforces the tighter limits it was
// given; this is the outer stop that keeps one bad script from holding a worker slot.
func checkBudget(p *UnitPromise) time.Duration {
	ao, _ := p.Check.Arg.(*Obj)
	within := time.Duration(0)
	if ao != nil {
		if d, ok := parseUnitDuration(ao.Str("within")); ok {
			within = d
		}
	}
	switch p.Check.Kind {
	case "script":
		if within <= 0 {
			within = scriptDefault
		}
		if within > scriptMax {
			within = scriptMax
		}
		return within + 10*time.Second
	case "metric":
		if within <= 0 {
			within = metricDefault
		}
		if within > metricMax {
			within = metricMax
		}
		return within + 10*time.Second
	case "http":
		if within <= 0 || within > httpMax {
			within = httpMax
		}
		return within + 5*time.Second
	}
	return 30 * time.Second
}

// --- fresh ----------------------------------------------------------------------------------

// freshResult checks that a file, or the newest file below a folder, changed within its
// window. A file that has never been written fails: the promise says it changes, not that it
// may or may not exist.
func (r *Registry) freshResult(c *checkItem) *Obj {
	ao, _ := c.promise.Check.Arg.(*Obj)
	if ao == nil {
		return result("warn", "The fresh check has no options.", O(), "")
	}
	rel := ao.Str("file")
	within, ok := parseUnitDuration(ao.Str("within"))
	if !ok || within <= 0 {
		return result("warn", "The fresh check has no usable window.", O("file", rel), "")
	}
	full, ok := repoFullPath(c.repo, rel)
	if !ok {
		return result("warn", "The repository path is not known.", O("file", rel), "")
	}
	facts := O("file", rel, "within_seconds", float64(within/time.Second))
	st, err := os.Stat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result("fail", rel+" has never been written.", facts,
				"Check the writer that should update "+rel+".")
		}
		return result("warn", "Cannot read "+rel+": "+err.Error(), facts, "")
	}
	mod := st.ModTime()
	if st.IsDir() {
		newest, n, err := newestInFolder(full)
		if err != nil {
			return result("warn", "Cannot read the folder "+rel+": "+err.Error(), facts, "")
		}
		facts.Set("files", float64(n))
		if n == 0 {
			return result("fail", rel+" holds no file, so nothing has been written.", facts,
				"Check the writer that should write below "+rel+".")
		}
		mod = newest
	}
	age := time.Since(mod)
	facts.Set("modified_at", isoTime(mod))
	facts.Set("age_seconds", float64(int64(age/time.Second)))
	switch {
	case age <= within:
		return result("ok", rel+" changed "+humanAge(age)+" ago.", facts, "")
	case age < 0:
		// A clock ahead of ours is not a failure; it is not an age Bench can read.
		return result("warn", rel+" has a modification time in the future.", facts, "")
	default:
		return result("fail", rel+" last changed "+humanAge(age)+" ago; the promise allows "+humanDuration(within)+".",
			facts, "Check the writer that should update "+rel+".")
	}
}

// newestInFolder returns the newest modification time below dir, and how many files it read.
// It stops after maxFolderScan entries rather than walking a whole home directory.
func newestInFolder(dir string) (time.Time, int, error) {
	var newest time.Time
	n := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // one unreadable entry does not hide the rest
		}
		if d.IsDir() {
			return nil
		}
		if n >= maxFolderScan {
			return filepath.SkipAll
		}
		n++
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest, n, err
}

// --- silence --------------------------------------------------------------------------------

// checkCursor is how far a silence promise has read its log, and when a matching line was
// last seen. It survives a restart in the check_cursors table, so a match is not lost between
// rounds or missed because the server came back up.
type checkCursor struct {
	path      string
	size      int64
	lastMatch time.Time
}

func (r *Registry) loadCursor(key, promise string) checkCursor {
	var cur checkCursor
	var size int64
	var last string
	err := r.svc.Store.DB.QueryRow(`SELECT path,size,last_match_at FROM check_cursors WHERE key=? AND promise=?`,
		key, promise).Scan(&cur.path, &size, &last)
	if err != nil {
		return checkCursor{}
	}
	cur.size = size
	if t, ok := parseISO(last); ok {
		cur.lastMatch = t
	}
	return cur
}

func (r *Registry) saveCursor(key, promise string, cur checkCursor) {
	last := ""
	if !cur.lastMatch.IsZero() {
		last = isoTime(cur.lastMatch)
	}
	r.svc.Store.DB.Exec(`INSERT INTO check_cursors(key,promise,path,size,last_match_at,last_scan_at)
		VALUES(?,?,?,?,?,?)
		ON CONFLICT(key,promise) DO UPDATE SET path=excluded.path,size=excluded.size,
		last_match_at=excluded.last_match_at,last_scan_at=excluded.last_scan_at`,
		key, promise, cur.path, cur.size, last, isoNow())
}

// silenceResult checks that no new line of a log matched the pattern within the window. Only
// bytes past the cursor are read, so a match is reported once; last_match_at is the written
// time of the match, not the time the check happened to run.
func (r *Registry) silenceResult(c *checkItem) *Obj {
	ao, _ := c.promise.Check.Arg.(*Obj)
	if ao == nil {
		return result("warn", "The silence check has no options.", O(), "")
	}
	rel, pattern := ao.Str("file"), ao.Str("pattern")
	within, ok := parseUnitDuration(ao.Str("within"))
	if !ok || within <= 0 {
		return result("warn", "The silence check has no usable window.", O("file", rel), "")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return result("warn", "The pattern is not valid: "+err.Error(), O("file", rel, "pattern", pattern), "")
	}
	full, ok := repoFullPath(c.repo, rel)
	if !ok {
		return result("warn", "The repository path is not known.", O("file", rel), "")
	}
	facts := O("file", rel, "pattern", pattern, "within_seconds", float64(within/time.Second))
	cur := r.loadCursor(c.key, c.promise.Name)
	// A different file starts over: a match in the old one says nothing about this one.
	if cur.path != full {
		cur = checkCursor{path: full}
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result("warn", "The log "+rel+" does not exist, so there is nothing to read.", facts, "")
		}
		return result("warn", "Cannot read "+rel+": "+err.Error(), facts, "")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return result("warn", "Cannot read "+rel+": "+err.Error(), facts, "")
	}
	size := st.Size()
	start := cur.size
	if start < 0 || start > size {
		start = 0 // the log was rotated, truncated or replaced
	}
	buf, err := io.ReadAll(io.NewSectionReader(f, start, maxSilenceRead))
	if err != nil {
		return result("warn", "Cannot read new lines of "+rel+": "+err.Error(), facts, "")
	}
	// Read whole lines only. A partial last line is read again next round, when it is whole.
	scan := buf
	if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
		scan = buf[:i+1]
	} else if start > 0 {
		scan = nil
	}
	newSize := start + int64(len(scan))
	matches := 0
	firstLine := ""
	for _, line := range bytes.Split(scan, []byte("\n")) {
		if len(line) == 0 || !re.Match(line) {
			continue
		}
		matches++
		if firstLine == "" {
			firstLine = cut(strings.TrimSpace(string(line)), 200)
		}
	}
	if matches > 0 {
		// The line was written no later than the file's last change. That is a truer time for
		// "when did it match" than now, which would also refresh on a re-read.
		at := st.ModTime()
		if at.After(cur.lastMatch) {
			cur.lastMatch = at
		}
	}
	cur.path, cur.size = full, newSize
	r.saveCursor(c.key, c.promise.Name, cur)
	facts.Set("matches", float64(matches))
	if firstLine != "" {
		facts.Set("last_line", firstLine)
	}
	if !cur.lastMatch.IsZero() {
		facts.Set("last_match_at", isoTime(cur.lastMatch))
	}
	age := time.Since(cur.lastMatch)
	if !cur.lastMatch.IsZero() && age < within {
		facts.Set("age_seconds", float64(int64(age/time.Second)))
		return result("fail", fmt.Sprintf("A line in %s matched %q %s ago: %s", rel, pattern, humanAge(age), firstLine),
			facts, "Look for the cause of the error in "+rel+".")
	}
	if cur.lastMatch.IsZero() {
		return result("ok", fmt.Sprintf("No line in %s has matched %q.", rel, pattern), facts, "")
	}
	facts.Set("age_seconds", float64(int64(age/time.Second)))
	return result("ok", fmt.Sprintf("No line in %s has matched %q for %s.", rel, pattern, humanDuration(age)), facts, "")
}

// --- metric ---------------------------------------------------------------------------------

var numberRe = regexp.MustCompile(`[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?`)

// metricResult reads one number from a command's output or an address's answer, and holds it
// against the bounds. A command that prints no number, or an address that does not answer 2xx,
// is a warn: Bench could not measure, and an unmeasured number is not a failure of the promise.
func (r *Registry) metricResult(ctx context.Context, c *checkItem) *Obj {
	ao, _ := c.promise.Check.Arg.(*Obj)
	if ao == nil {
		return result("warn", "The metric check has no options.", O(), "")
	}
	within := metricDefault
	if d, ok := parseUnitDuration(ao.Str("within")); ok && d > 0 {
		within = d
	}
	if within > metricMax {
		within = metricMax
	}
	min, hasMin := numberValue(ao.Get("min"))
	max, hasMax := numberValue(ao.Get("max"))
	facts := O()
	if hasMin {
		facts.Set("min", min)
	}
	if hasMax {
		facts.Set("max", max)
	}

	var text string
	if addr := ao.Str("url"); addr != "" {
		facts.Set("url", addr)
		mctx, cancel := context.WithTimeout(ctx, within)
		defer cancel()
		req, err := http.NewRequestWithContext(mctx, "GET", addr, nil)
		if err != nil {
			return result("fail", "The address is not usable: "+err.Error(), facts, "")
		}
		client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: within}
		resp, err := client.Do(req)
		if err != nil {
			msg := err.Error()
			if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") {
				msg = "no answer within " + humanDuration(within)
			}
			return result("warn", "Could not measure "+addr+": "+msg, facts, "")
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		facts.Set("status_code", float64(resp.StatusCode))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return result("warn", fmt.Sprintf("%s answered %d, so there is no number to read.", addr, resp.StatusCode), facts, "")
		}
		text = string(body)
	} else {
		run := ao.Str("run")
		facts.Set("run", run)
		out, errOut, code, err := runCheckCommand(ctx, c.repo, run, within)
		facts.Set("exit_code", float64(code))
		if err == nil || strings.TrimSpace(out) != "" {
			text = out
		} else {
			msg := strings.TrimSpace(firstLine(errOut))
			if msg == "" {
				msg = err.Error()
			}
			return result("warn", "The command did not give a number: "+msg, facts, "")
		}
	}
	v, ok := firstNumber(text)
	if !ok {
		return result("warn", "The answer holds no number.", facts, "")
	}
	facts.Set("number", v)
	shown := strconv.FormatFloat(v, 'f', -1, 64)
	switch {
	case hasMin && v < min:
		return result("fail", fmt.Sprintf("%s is below the lowest good value %s.", shown, strconv.FormatFloat(min, 'f', -1, 64)),
			facts, "Bring the value back above its floor.")
	case hasMax && v > max:
		return result("fail", fmt.Sprintf("%s is above the highest good value %s.", shown, strconv.FormatFloat(max, 'f', -1, 64)),
			facts, "Bring the value back below its ceiling.")
	}
	return result("ok", shown+" is within limits.", facts, "")
}

func numberValue(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

// firstNumber finds the first number in text, ignoring anything that is not a number.
func firstNumber(text string) (float64, bool) {
	for _, loc := range numberRe.FindAllStringIndex(text, 16) {
		if v, err := strconv.ParseFloat(text[loc[0]:loc[1]], 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

// --- script ---------------------------------------------------------------------------------

// scriptResult runs a check in the research manager's contract: the last line of stdout is
// one JSON object with status, summary, facts and action. It is the contract the manager
// already uses, so its checks move into a promise unchanged.
func (r *Registry) scriptResult(ctx context.Context, c *checkItem) *Obj {
	ao, _ := c.promise.Check.Arg.(*Obj)
	command := scriptCommand(c.promise.Check.Arg)
	if command == "" {
		return result("warn", "The script check names no command.", O(), "")
	}
	run := scriptRun(c.promise.Check.Arg)
	within := scriptDefault
	if ao != nil {
		if d, ok := parseUnitDuration(ao.Str("within")); ok && d > 0 {
			within = d
		}
	}
	if within > scriptMax {
		within = scriptMax
	}
	out, errOut, code, err := runCheckCommand(ctx, c.repo, command, within)
	facts := O("run", run, "exit_code", float64(code))
	last := lastJSONLine(out)
	if last == "" {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = strings.TrimSpace(firstLine(out))
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = "The command printed nothing."
		}
		if err != nil {
			return result("warn", "The check could not run: "+msg, facts, "Make the script print one JSON object.")
		}
		return result("fail", "The check did not print the contract: "+msg, facts,
			"Make the script print one JSON object with status, summary, facts and action.")
	}
	obj, ok := ParseJSON(last).(*Obj)
	if !ok {
		return result("fail", "The check's last line is not a JSON object: "+cut(last, 200), facts,
			"Make the script print one JSON object with status, summary, facts and action.")
	}
	status := obj.Str("status")
	if status != "ok" && status != "warn" && status != "fail" {
		return result("fail", "The check printed no usable status: "+cut(last, 200), facts,
			"Make the script print status as ok, warn or fail.")
	}
	summary := obj.Str("summary")
	if strings.TrimSpace(summary) == "" {
		summary = "The check gave no summary."
	}
	action := obj.Str("action")
	scriptFacts := obj.ObjAt("facts")
	if scriptFacts == nil {
		scriptFacts = O()
	}
	scriptFacts = scriptFacts.Clone()
	scriptFacts.Set("run", run)
	scriptFacts.Set("exit_code", float64(code))
	if msg := strings.TrimSpace(firstLine(errOut)); msg != "" {
		scriptFacts.Set("stderr", cut(msg, 200))
	}
	return result(status, summary, scriptFacts, action)
}

// scriptCommand is what the shell runs for a script check. A bare path is a file in the
// repository, and the manager's checks are Python files that are not marked executable, so a
// .py path runs under python3 exactly as the manager runs it. A {run: ...} is a command and
// is run as written.
func scriptCommand(arg any) string {
	switch x := arg.(type) {
	case string:
		return pathCommand(strings.TrimSpace(x))
	case *Obj:
		if run := strings.TrimSpace(x.Str("run")); run != "" {
			return run
		}
		return pathCommand(strings.TrimSpace(x.Str("path")))
	}
	return ""
}

func pathCommand(p string) string {
	if p == "" {
		return ""
	}
	q := "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	switch {
	case strings.HasSuffix(p, ".py"):
		return "python3 -I " + q
	case strings.HasSuffix(p, ".sh"):
		return "/bin/sh " + q
	default:
		return "./" + q
	}
}

// lastJSONLine returns the last non-empty line of output, which is where the manager's checks
// print their result.
func lastJSONLine(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// --- running a check command ----------------------------------------------------------------

// runCheckCommand runs a check's command through the shell in the repository root, with the
// unit's facts in the environment. Only the tail of a large output is kept: a check's last
// line is its answer, and a runaway printer must not exhaust this process's memory.
func runCheckCommand(parent context.Context, repo, run string, within time.Duration) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(parent, within)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", run)
	if repo != "" {
		cmd.Dir = repo
	}
	outW := &tailWriter{max: maxCheckOutput}
	errW := &tailWriter{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = outW, errW
	cmd.Env = append(os.Environ(), "BENCH_CHECK=1", "BENCH_REPO="+repo)
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("the command did not finish within %s", humanDuration(within))
	}
	return outW.String(), errW.String(), code, err
}

// tailWriter keeps the last max bytes written.
type tailWriter struct {
	max int
	buf []byte
}

func (w *tailWriter) Write(p []byte) (int, error) {
	n := len(p)
	if n >= w.max {
		w.buf = append(w.buf[:0], p[n-w.max:]...)
		return n, nil
	}
	w.buf = append(w.buf, p...)
	if over := len(w.buf) - w.max; over > 0 {
		copy(w.buf, w.buf[over:])
		w.buf = w.buf[:w.max]
	}
	return n, nil
}

func (w *tailWriter) String() string { return string(w.buf) }

// --- small helpers --------------------------------------------------------------------------

// repoFullPath joins a manifest path to the repository, refusing anything that leaves it or
// a repository that is not known.
func repoFullPath(repo, rel string) (string, bool) {
	if repo == "" || !repoPath(rel) {
		return "", false
	}
	return filepath.Join(repo, filepath.FromSlash(path.Clean(rel))), true
}

// humanAge says an age the way a person says it: seconds under a minute, then minutes, hours
// and days, with one decimal place until a day.
func humanAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return trimZero(fmt.Sprintf("%.1f", d.Minutes())) + "m"
	case d < 48*time.Hour:
		return trimZero(fmt.Sprintf("%.1f", d.Hours())) + "h"
	default:
		return trimZero(fmt.Sprintf("%.1f", d.Hours()/24)) + "d"
	}
}

// humanDuration says a window as the manifest wrote it: a whole number of the largest unit.
func humanDuration(d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	case d >= time.Hour && d%time.Hour == 0:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d >= time.Minute && d%time.Minute == 0:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	default:
		return strconv.Itoa(int(d/time.Second)) + "s"
	}
}

func trimZero(s string) string {
	s = strings.TrimSuffix(s, ".0")
	return s
}
