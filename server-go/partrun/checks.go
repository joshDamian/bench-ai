package partrun

// The promise check kinds (docs/SYSTEMS.md section 6): up, http, fresh, silence, metric and
// script. Each one answers the same result shape:
//
//	{"status": "ok|warn|fail", "summary": "...", "facts": {}, "action": "..."}
//
// ok means the promise holds, fail means it does not, and warn means Bench could not tell. A
// warn never moves the promise, so a missing tool or an unreadable answer does not page
// anyone; only an answer Bench trusts moves it.
//
// The server and the worker run the same functions: checks run where the part runs.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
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

// CheckKinds are the kinds this package evaluates.
var CheckKinds = []string{"up", "http", "fresh", "silence", "metric", "script"}

// Args is a check's options. The server passes its manifest objects; the worker passes the
// options as they came over the link (MapArgs).
type Args interface {
	Str(k string) string
	Get(k string) any
}

// MapArgs is options decoded from JSON.
type MapArgs map[string]any

func (m MapArgs) Get(k string) any { return m[k] }

func (m MapArgs) Str(k string) string { s, _ := m[k].(string); return s }

// ArgsOf reads a check's argument as options, or nil when it is a bare string.
func ArgsOf(arg any) Args {
	switch x := arg.(type) {
	case Args:
		return x
	case map[string]any:
		return MapArgs(x)
	}
	return nil
}

// --- the result ---------------------------------------------------------------------------

// Result is what every check answers.
type Result struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Facts   *Facts `json:"facts"`
	Action  string `json:"action"`
}

func result(status, summary string, facts *Facts, action string) Result {
	if facts == nil {
		facts = NewFacts()
	}
	return Result{Status: status, Summary: summary, Facts: facts, Action: action}
}

// Facts is an object that keeps the order its keys were set in, so a result reads the same
// on every machine and in every client.
type Facts struct {
	keys []string
	vals map[string]any
}

// NewFacts builds facts from alternating keys and values.
func NewFacts(kv ...any) *Facts {
	f := &Facts{vals: map[string]any{}}
	for i := 0; i+1 < len(kv); i += 2 {
		f.Set(kv[i].(string), kv[i+1])
	}
	return f
}

func (f *Facts) Set(k string, v any) *Facts {
	if f.vals == nil {
		f.vals = map[string]any{}
	}
	if _, ok := f.vals[k]; !ok {
		f.keys = append(f.keys, k)
	}
	f.vals[k] = v
	return f
}

func (f *Facts) Get(k string) any {
	if f == nil {
		return nil
	}
	return f.vals[k]
}

// Keys is the keys in the order they were set.
func (f *Facts) Keys() []string {
	if f == nil {
		return nil
	}
	return f.keys
}

func (f *Facts) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range f.Keys() {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(f.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (f *Facts) UnmarshalJSON(raw []byte) error {
	v, err := ParseOrdered(raw)
	if err != nil {
		return err
	}
	g, ok := v.(*Facts)
	if !ok {
		return fmt.Errorf("facts must be an object")
	}
	*f = *g
	return nil
}

func (f *Facts) clone() *Facts {
	out := NewFacts()
	for _, k := range f.Keys() {
		out.Set(k, f.vals[k])
	}
	return out
}

// ParseOrdered decodes JSON keeping the order of object keys: objects become *Facts, arrays
// []any, numbers float64.
func ParseOrdered(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("more than one value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			f := NewFacts()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				f.Set(k, v)
			}
			_, err := dec.Token()
			return f, err
		case '[':
			out := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
			_, err := dec.Token()
			return out, err
		}
		return nil, fmt.Errorf("unexpected %v", t)
	default:
		return t, nil
	}
}

// --- up -----------------------------------------------------------------------------------------

// Up says whether a part runs, from the state its runner gave. part is nil when there is no
// state yet; kind is the part's declared kind, or "" when the unit declares no such part.
func Up(name, kind string, part *State) Result {
	if part == nil {
		if kind != "" && kind != "observed" {
			return result("warn", fmt.Sprintf("Bench has not started the %s part %s yet.", kind, name),
				NewFacts("part", name, "kind", kind), "Check that the unit is live and the supervisor runs.")
		}
		return result("warn", "There is no observed part named "+name+" to look at.", NewFacts("part", name), "")
	}
	facts := NewFacts("part", name, "part_status", part.Status, "detail", part.Detail)
	if part.Pid != 0 {
		facts.Set("pid", float64(part.Pid))
	}
	switch part.Status {
	case "up":
		return result("ok", name+" is running.", facts, "")
	case "down":
		return result("fail", name+" is not running.", facts, "Start "+name+".")
	case "done":
		return result("ok", name+" ran to the end.", facts, "")
	case "idle":
		return result("ok", name+" waits for its next run.", facts, "")
	case "failed":
		return result("fail", name+" failed: "+part.Detail, facts, "Read its log, fix the cause, then start "+name+" again.")
	}
	return result("warn", part.Detail, facts, "")
}

// --- http ---------------------------------------------------------------------------------------

// HTTP checks that an address answers 2xx within its time. listenOf gives a part's listen
// address, and found false when the unit has no such part; tailnet gives this machine's
// tailnet address, for a part that listens on tailnet.
func HTTP(ctx context.Context, args Args, listenOf func(part string) (string, bool), tailnet func(context.Context) (string, error)) Result {
	raw := ""
	if args != nil {
		raw = args.Str("url")
	}
	facts := NewFacts()
	if raw == "" {
		if args == nil {
			return result("warn", "The http check has no address.", facts, "")
		}
		listen, found := "", false
		if listenOf != nil {
			listen, found = listenOf(args.Str("part"))
		}
		if !found {
			return result("warn", "There is no part named "+args.Str("part")+" to read an address from.", facts, "")
		}
		host, port, msg := SplitListen(listen)
		if msg != "" {
			return result("warn", "The part's listen address is not usable: "+msg, facts, "")
		}
		switch host {
		case "localhost":
			host = "127.0.0.1"
		case "tailnet":
			if tailnet == nil {
				return result("warn", "The tailnet address is not known: this machine cannot read it.", facts, "")
			}
			ip, err := tailnet(ctx)
			if err != nil {
				return result("warn", "The tailnet address is not known: "+err.Error(), facts, "")
			}
			host = ip
		default:
			if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
				host = "[" + host + "]"
			}
		}
		p := args.Str("path")
		if p == "" {
			p = "/"
		} else if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		raw = "http://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)) + p
		if strings.HasPrefix(host, "[") {
			raw = "http://" + host + ":" + strconv.Itoa(port) + p
		}
	}
	facts.Set("url", raw)
	within := 5 * time.Second
	if args != nil {
		if d, ok := ParseDuration(args.Str("within")); ok {
			within = d
		}
	}
	if within > httpMax {
		within = httpMax
	}
	start := time.Now()
	reqCtx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "GET", raw, nil)
	if err != nil {
		return result("fail", "The address is not usable: "+err.Error(), facts, "")
	}
	// The promise says the URL answers 2xx. A redirect is a different answer, so it is not
	// followed: following it would mark a URL that answers 302 as kept.
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		Timeout:       within,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	ms := time.Since(start).Milliseconds()
	facts.Set("ms", float64(ms))
	if err != nil {
		msg := err.Error()
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") {
			msg = fmt.Sprintf("No answer within %s.", within)
		}
		return result("fail", "No answer from "+raw+": "+msg, facts, "Check that the part is running and listening.")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	facts.Set("status_code", float64(resp.StatusCode))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return result("ok", fmt.Sprintf("%s answered %d in %dms.", raw, resp.StatusCode, ms), facts, "")
	}
	return result("fail", fmt.Sprintf("%s answered %d.", raw, resp.StatusCode), facts, "")
}

// SplitListen reads host:port. The host is an IP, localhost or tailnet.
func SplitListen(s string) (host string, port int, msg string) {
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

// TailnetAddress asks tailscale for this machine's tailnet IPv4.
func TailnetAddress(ctx context.Context) (string, error) {
	out, errOut, err := runLimited(ctx, "tailscale", "ip", "-4")
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	ip := strings.TrimSpace(firstLine(out))
	if net.ParseIP(ip) == nil {
		return "", errors.New("tailscale did not give an IP address")
	}
	return ip, nil
}

// --- budget -------------------------------------------------------------------------------------

// Budget bounds one promise check. The check itself enforces the tighter limits it was given;
// this is the outer stop that keeps one bad script from holding a slot.
func Budget(kind string, args Args) time.Duration {
	within := time.Duration(0)
	if args != nil {
		if d, ok := ParseDuration(args.Str("within")); ok {
			within = d
		}
	}
	switch kind {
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

// --- fresh --------------------------------------------------------------------------------------

// Fresh checks that a file, or the newest file below a folder, changed within its window. A
// file that has never been written fails: the promise says it changes, not that it may or may
// not exist.
func Fresh(repo string, args Args) Result {
	if args == nil {
		return result("warn", "The fresh check has no options.", NewFacts(), "")
	}
	rel := args.Str("file")
	within, ok := ParseDuration(args.Str("within"))
	if !ok || within <= 0 {
		return result("warn", "The fresh check has no usable window.", NewFacts("file", rel), "")
	}
	full, ok := RepoFullPath(repo, rel)
	if !ok {
		return result("warn", "The repository path is not known.", NewFacts("file", rel), "")
	}
	facts := NewFacts("file", rel, "within_seconds", float64(within/time.Second))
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
		return result("ok", rel+" changed "+HumanAge(age)+" ago.", facts, "")
	case age < 0:
		// A clock ahead of ours is not a failure; it is not an age Bench can read.
		return result("warn", rel+" has a modification time in the future.", facts, "")
	default:
		return result("fail", rel+" last changed "+HumanAge(age)+" ago; the promise allows "+HumanDuration(within)+".",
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

// --- silence ------------------------------------------------------------------------------------

// Cursor is how far a silence promise has read its log, and when a matching line was last
// seen. The caller keeps it between checks, so each byte is read once.
type Cursor struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	LastMatch time.Time `json:"last_match"`
}

// Silence checks that no new line of a log matched the pattern within the window. Only bytes
// past the cursor are read, so a match is reported once; the last match time is the written
// time of the match, not the time the check happened to run. It returns the cursor to keep;
// when it returns save false, the cursor did not move and need not be written.
func Silence(repo string, args Args, cur Cursor) (res Result, next Cursor, save bool) {
	if args == nil {
		return result("warn", "The silence check has no options.", NewFacts(), ""), cur, false
	}
	rel, pattern := args.Str("file"), args.Str("pattern")
	within, ok := ParseDuration(args.Str("within"))
	if !ok || within <= 0 {
		return result("warn", "The silence check has no usable window.", NewFacts("file", rel), ""), cur, false
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return result("warn", "The pattern is not valid: "+err.Error(), NewFacts("file", rel, "pattern", pattern), ""), cur, false
	}
	full, ok := RepoFullPath(repo, rel)
	if !ok {
		return result("warn", "The repository path is not known.", NewFacts("file", rel), ""), cur, false
	}
	facts := NewFacts("file", rel, "pattern", pattern, "within_seconds", float64(within/time.Second))
	// A different file starts over: a match in the old one says nothing about this one.
	if cur.Path != full {
		cur = Cursor{Path: full}
	}
	f, err := os.Open(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result("warn", "The log "+rel+" does not exist, so there is nothing to read.", facts, ""), cur, false
		}
		return result("warn", "Cannot read "+rel+": "+err.Error(), facts, ""), cur, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return result("warn", "Cannot read "+rel+": "+err.Error(), facts, ""), cur, false
	}
	size := st.Size()
	start := cur.Size
	if start < 0 || start > size {
		start = 0 // the log was rotated, truncated or replaced
	}
	buf, err := io.ReadAll(io.NewSectionReader(f, start, maxSilenceRead))
	if err != nil {
		return result("warn", "Cannot read new lines of "+rel+": "+err.Error(), facts, ""), cur, false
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
	first := ""
	for _, line := range bytes.Split(scan, []byte("\n")) {
		if len(line) == 0 || !re.Match(line) {
			continue
		}
		matches++
		if first == "" {
			first = Cut(strings.TrimSpace(string(line)), 200)
		}
	}
	if matches > 0 {
		// The line was written no later than the file's last change. That is a truer time for
		// "when did it match" than now, which would also refresh on a re-read.
		at := st.ModTime()
		if at.After(cur.LastMatch) {
			cur.LastMatch = at
		}
	}
	cur.Path, cur.Size = full, newSize
	facts.Set("matches", float64(matches))
	if first != "" {
		facts.Set("last_line", first)
	}
	if !cur.LastMatch.IsZero() {
		facts.Set("last_match_at", isoTime(cur.LastMatch))
	}
	age := time.Since(cur.LastMatch)
	if !cur.LastMatch.IsZero() && age < within {
		facts.Set("age_seconds", float64(int64(age/time.Second)))
		return result("fail", fmt.Sprintf("A line in %s matched %q %s ago: %s", rel, pattern, HumanAge(age), first),
			facts, "Look for the cause of the error in "+rel+"."), cur, true
	}
	if cur.LastMatch.IsZero() {
		return result("ok", fmt.Sprintf("No line in %s has matched %q.", rel, pattern), facts, ""), cur, true
	}
	facts.Set("age_seconds", float64(int64(age/time.Second)))
	return result("ok", fmt.Sprintf("No line in %s has matched %q for %s.", rel, pattern, HumanDuration(age)), facts, ""), cur, true
}

// --- metric -------------------------------------------------------------------------------------

var numberRe = regexp.MustCompile(`[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?`)

// Metric reads one number from a command's output or an address's answer, and holds it against
// the bounds. A command that prints no number, or an address that does not answer 2xx, is a
// warn: Bench could not measure, and an unmeasured number is not a failure of the promise.
func Metric(ctx context.Context, repo string, args Args) Result {
	if args == nil {
		return result("warn", "The metric check has no options.", NewFacts(), "")
	}
	within := metricDefault
	if d, ok := ParseDuration(args.Str("within")); ok && d > 0 {
		within = d
	}
	if within > metricMax {
		within = metricMax
	}
	min, hasMin := numberValue(args.Get("min"))
	max, hasMax := numberValue(args.Get("max"))
	facts := NewFacts()
	if hasMin {
		facts.Set("min", min)
	}
	if hasMax {
		facts.Set("max", max)
	}

	var text string
	if addr := args.Str("url"); addr != "" {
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
				msg = "no answer within " + HumanDuration(within)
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
		run := args.Str("run")
		facts.Set("run", run)
		out, errOut, code, err := RunCheckCommand(ctx, repo, run, within)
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

// --- script -------------------------------------------------------------------------------------

// Script runs a check in the research manager's contract: the last line of stdout is one JSON
// object with status, summary, facts and action. It is the contract the manager already uses,
// so its checks move into a promise unchanged. arg is a path, or options with run or path.
func Script(ctx context.Context, repo string, arg any) Result {
	args := ArgsOf(arg)
	command := ScriptCommand(arg)
	if command == "" {
		return result("warn", "The script check names no command.", NewFacts(), "")
	}
	run := ScriptRun(arg)
	within := scriptDefault
	if args != nil {
		if d, ok := ParseDuration(args.Str("within")); ok && d > 0 {
			within = d
		}
	}
	if within > scriptMax {
		within = scriptMax
	}
	out, errOut, code, err := RunCheckCommand(ctx, repo, command, within)
	facts := NewFacts("run", run, "exit_code", float64(code))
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
	parsed, perr := ParseOrdered([]byte(last))
	obj, ok := parsed.(*Facts)
	if perr != nil || !ok {
		return result("fail", "The check's last line is not a JSON object: "+Cut(last, 200), facts,
			"Make the script print one JSON object with status, summary, facts and action.")
	}
	str := func(k string) string { s, _ := obj.Get(k).(string); return s }
	status := str("status")
	if status != "ok" && status != "warn" && status != "fail" {
		return result("fail", "The check printed no usable status: "+Cut(last, 200), facts,
			"Make the script print status as ok, warn or fail.")
	}
	summary := str("summary")
	if strings.TrimSpace(summary) == "" {
		summary = "The check gave no summary."
	}
	action := str("action")
	scriptFacts, _ := obj.Get("facts").(*Facts)
	if scriptFacts == nil {
		scriptFacts = NewFacts()
	}
	scriptFacts = scriptFacts.clone()
	scriptFacts.Set("run", run)
	scriptFacts.Set("exit_code", float64(code))
	if msg := strings.TrimSpace(firstLine(errOut)); msg != "" {
		scriptFacts.Set("stderr", Cut(msg, 200))
	}
	return result(status, summary, scriptFacts, action)
}

// ScriptRun is what a script check names: its run command, or its path.
func ScriptRun(arg any) string {
	if s, ok := arg.(string); ok {
		return strings.TrimSpace(s)
	}
	if a := ArgsOf(arg); a != nil {
		if run := strings.TrimSpace(a.Str("run")); run != "" {
			return run
		}
		return strings.TrimSpace(a.Str("path"))
	}
	return ""
}

// ScriptCommand is what the shell runs for a script check. A bare path is a file in the
// repository, and the manager's checks are Python files that are not marked executable, so a
// .py path runs under python3 exactly as the manager runs it. A {run: ...} is a command and
// is run as written.
func ScriptCommand(arg any) string {
	if s, ok := arg.(string); ok {
		return pathCommand(strings.TrimSpace(s))
	}
	if a := ArgsOf(arg); a != nil {
		if run := strings.TrimSpace(a.Str("run")); run != "" {
			return run
		}
		return pathCommand(strings.TrimSpace(a.Str("path")))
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

// --- running a check command --------------------------------------------------------------------

// RunCheckCommand runs a check's command through the shell in the repository root, with the
// unit's facts in the environment. Only the tail of a large output is kept: a check's last
// line is its answer, and a runaway printer must not exhaust this process's memory.
func RunCheckCommand(parent context.Context, repo, run string, within time.Duration) (string, string, int, error) {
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
		err = fmt.Errorf("the command did not finish within %s", HumanDuration(within))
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

// --- small helpers ------------------------------------------------------------------------------

// RepoPath says whether p stays inside the repository: not absolute, no `..` out of it.
func RepoPath(p string) bool {
	if p == "" || path.IsAbs(p) || strings.HasPrefix(p, "~") {
		return false
	}
	c := path.Clean(p)
	return c != ".." && !strings.HasPrefix(c, "../")
}

// RepoFullPath joins a manifest path to the repository, refusing anything that leaves it or a
// repository that is not known.
func RepoFullPath(repo, rel string) (string, bool) {
	if repo == "" || !RepoPath(rel) {
		return "", false
	}
	return filepath.Join(repo, filepath.FromSlash(path.Clean(rel))), true
}

// HumanAge says an age the way a person says it: seconds under a minute, then minutes, hours
// and days, with one decimal place until a day.
func HumanAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", d.Minutes()), ".0") + "m"
	case d < 48*time.Hour:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", d.Hours()), ".0") + "h"
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", d.Hours()/24), ".0") + "d"
	}
}

// HumanDuration says a window as the manifest wrote it: a whole number of the largest unit.
func HumanDuration(d time.Duration) string {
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

// Cut shortens s to n characters, counted as JavaScript counts them, ending with an ellipsis.
func Cut(s string, n int) string {
	if jsLen(s) <= n {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if count+w > n-1 {
			break
		}
		b.WriteRune(r)
		count += w
	}
	return b.String() + "…"
}

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}
