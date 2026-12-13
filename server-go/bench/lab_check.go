package bench

// Observed state: a promise's check produces the one result shape every check compiles to
// (docs/SYSTEMS.md section 6), and that result moves the promise through kept, at_risk, broken
// and recovering with hysteresis. Each change is an event. All six kinds are evaluated here:
// up, http, fresh, silence, metric and script.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const checkWorkers = 4

// checkItem is one promise that is due.
type checkItem struct {
	key     string
	unit    *Unit
	promise *UnitPromise
	repo    string
}

// CheckDue runs the observed checks that are due and records what changed. One round runs at
// a time; a round that overruns its interval simply delays the next one.
func (r *Registry) CheckDue() {
	r.mu.Lock()
	if r.checking {
		r.mu.Unlock()
		return
	}
	r.checking = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.checking = false
		r.mu.Unlock()
	}()
	// A panic in one check must not take the server with it, and Meta says so when one happens.
	defer func() {
		if v := recover(); v != nil {
			r.mu.Lock()
			r.checkErr = fmt.Sprint("the checks stopped: ", v)
			r.mu.Unlock()
		}
	}()

	rows := r.svc.Store.all("SELECT key,project_id,project_name,slug,declared FROM units")
	states := r.loadStates()
	// A paused System is not checked: its parts are stopped on purpose, so its promises would
	// only break for the reason the person paused it.
	paused := r.loadPauses()
	repos := map[string]string{}
	for _, p := range r.svc.Store.ListProjects() {
		repos[p.Str("id")] = p.Str("path")
	}
	now := time.Now()

	var due []*checkItem
	// A check kind phase 1 cannot evaluate is marked once, by key and promise name, so a
	// promise that is supported is never mistaken for it.
	unsupported := map[string]*Obj{}
	for _, row := range rows {
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil {
			continue
		}
		u := unitFrom(declared, row.Str("slug"))
		u.ProjectID = row.Str("project_id")
		if u.Stage == "archived" || paused[row.Str("key")] != nil {
			continue
		}
		st := states[row.Str("key")]
		for _, p := range u.Promises {
			last := ""
			if st != nil {
				if ps := st.promises.ObjAt(p.Name); ps != nil {
					last = ps.Str("checked_at")
				}
			}
			// A kind this Bench does not know is marked once, by key and promise name, rather
			// than silently treated as due and never answered.
			if !contains(checkKinds, p.Check.Kind) {
				if last == "" {
					unsupported[row.Str("key")+"\x1e"+p.Name] = O("unit", u, "name", p.Name)
				}
				continue
			}
			if !checkIsDue(last, p, now) {
				continue
			}
			due = append(due, &checkItem{key: row.Str("key"), unit: u, promise: p, repo: repos[row.Str("project_id")]})
		}
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].key != due[j].key {
			return due[i].key < due[j].key
		}
		return due[i].promise.Name < due[j].promise.Name
	})

	// A part is looked up once even when several promises rest on it. Every observed part is
	// looked at on its own timer as well, so a Unit with no promise on a part still shows
	// whether that part runs: a promise is a promise, not the price of being seen.
	partWanted := map[string]*UnitPart{}
	partUnit := map[string]*Unit{}
	for _, c := range due {
		name := partOf(c.promise)
		if name == "" {
			continue
		}
		if pt := c.unit.part(name); pt != nil && pt.Kind == "observed" {
			k := c.key + "\x1f" + name
			partWanted[k], partUnit[k] = pt, c.unit
		}
	}
	for _, row := range rows {
		declared, _ := jsonCol(row.Get("declared")).(*Obj)
		if declared == nil {
			continue
		}
		u := unitFrom(declared, row.Str("slug"))
		u.ProjectID = row.Str("project_id")
		if u.Stage == "archived" || paused[row.Str("key")] != nil {
			continue
		}
		st := states[row.Str("key")]
		for _, p := range u.Parts {
			if p.Kind != "observed" {
				continue
			}
			k := row.Str("key") + "\x1f" + p.Name
			if partWanted[k] != nil {
				continue
			}
			last := ""
			if st != nil {
				if ps := st.parts.ObjAt(p.Name); ps != nil {
					last = ps.Str("checked_at")
				}
			}
			if !partIsDue(last, p, now) {
				continue
			}
			partWanted[k], partUnit[k] = p, u
		}
	}
	partKeys := make([]string, 0, len(partWanted))
	for k := range partWanted {
		partKeys = append(partKeys, k)
	}
	sort.Strings(partKeys)
	partResults := map[string]*Obj{}
	var partMu sync.Mutex
	partSem := make(chan struct{}, checkWorkers)
	var partWg sync.WaitGroup
	for _, k := range partKeys {
		k := k
		pt, u := partWanted[k], partUnit[k]
		partWg.Add(1)
		go func() {
			defer partWg.Done()
			partSem <- struct{}{}
			defer func() { <-partSem }()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			st := r.evaluatePart(ctx, u, pt, repos[u.ProjectID])
			partMu.Lock()
			partResults[k] = st
			partMu.Unlock()
		}()
	}
	partWg.Wait()

	// A promise on a part Bench itself runs reads the state the supervisor wrote: the runner
	// owns that part, and a check must not start a second status read that disagrees with it.
	upParts := map[string]*Obj{}
	for k, v := range partResults {
		upParts[k] = v
	}
	for _, c := range due {
		if c.promise.Check.Kind != "up" {
			continue
		}
		name := partOf(c.promise)
		pt := c.unit.part(name)
		if pt == nil || pt.Kind == "observed" {
			continue
		}
		k := c.key + "\x1f" + name
		if upParts[k] != nil {
			continue
		}
		if st := states[c.key]; st != nil {
			if ps := st.parts.ObjAt(name); ps != nil {
				upParts[k] = ps
			}
		}
	}

	// Promise checks run with the parts already known.
	results := make([]struct {
		c   *checkItem
		ok  bool
		res *Obj
	}, len(due))
	var wg sync.WaitGroup
	sem := make(chan struct{}, checkWorkers)
	for i, c := range due {
		i, c := i, c
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), checkBudget(c.promise))
			defer cancel()
			var res *Obj
			switch c.promise.Check.Kind {
			case "up":
				res = r.upResult(c, upParts[c.key+"\x1f"+partOf(c.promise)])
			case "http":
				res = r.httpResult(ctx, c)
			case "fresh":
				res = r.freshResult(c)
			case "silence":
				res = r.silenceResult(c)
			case "metric":
				res = r.metricResult(ctx, c)
			case "script":
				res = r.scriptResult(ctx, c)
			}
			results[i] = struct {
				c   *checkItem
				ok  bool
				res *Obj
			}{c, true, res}
		}()
	}
	wg.Wait()

	byKey := map[string][]*checkItem{}
	line := map[string]*Obj{}
	for _, x := range results {
		if !x.ok || x.res == nil {
			continue
		}
		byKey[x.c.key] = append(byKey[x.c.key], x.c)
		line[x.c.key+"\x1f"+x.c.promise.Name] = x.res
	}
	byPart := map[string]*Obj{}
	for k, v := range partResults {
		byPart[k] = v
	}

	r.recordChecks(rows, states, byKey, line, byPart, unsupported)
	r.mu.Lock()
	r.checkedAt, r.checkErr = isoNow(), ""
	r.mu.Unlock()
}

// partOf is the part a check speaks for: the part field of its argument, or the bare string
// that names the part when the check is written as up: trader.
func partOf(p *UnitPromise) string {
	switch a := p.Check.Arg.(type) {
	case *Obj:
		return a.Str("part")
	case string:
		if p.Check.Kind == "up" {
			return a
		}
	}
	return ""
}

func checkIsDue(last string, p *UnitPromise, now time.Time) bool {
	every := 60 * time.Second
	if s := p.Every; s != "" {
		if d, ok := parseUnitDuration(s); ok {
			every = d
		}
	} else if s := p.Check.Every; s != "" {
		if d, ok := parseUnitDuration(s); ok {
			every = d
		}
	}
	if last == "" {
		return true
	}
	t, ok := parseISO(last)
	if !ok {
		return true
	}
	return now.Sub(t) >= every
}

// partIsDue says whether an observed part should be looked at again: its own every, or a
// minute, which is the pace of the check loop without a promise asking for more.
func partIsDue(last string, p *UnitPart, now time.Time) bool {
	every := 60 * time.Second
	if s := p.Every; s != "" {
		if d, ok := parseUnitDuration(s); ok {
			every = d
		}
	}
	if last == "" {
		return true
	}
	t, ok := parseISO(last)
	if !ok {
		return true
	}
	return now.Sub(t) >= every
}

// --- observed parts -------------------------------------------------------------------------

// evaluatePart finds one observed part on this machine. It never starts or stops anything.
func (r *Registry) evaluatePart(ctx context.Context, u *Unit, p *UnitPart, repo string) *Obj {
	at := isoNow()
	if p.Match == nil {
		return O("status", "unknown", "detail", "The part has no matcher.", "pid", nil, "since", "", "checked_at", at)
	}
	switch {
	case p.Match.Systemd != "":
		return r.systemdPart(ctx, p, at)
	case p.Match.Cron != "":
		text, err := r.crontabText(ctx)
		if err != nil {
			return O("status", "unknown", "detail", "Could not read the crontab: "+err.Error(), "pid", nil, "since", "", "checked_at", at)
		}
		if strings.Contains(text, p.Match.Cron) {
			return O("status", "up", "detail", "Cron has the line "+strconv.Quote(p.Match.Cron), "pid", nil, "since", "", "checked_at", at)
		}
		return O("status", "down", "detail", "No crontab line contains "+strconv.Quote(p.Match.Cron), "pid", nil, "since", "", "checked_at", at)
	case p.Match.Process != "":
		re, err := regexp.Compile(p.Match.Process)
		if err != nil {
			return O("status", "unknown", "detail", "The process pattern is not valid: "+err.Error(), "pid", nil, "since", "", "checked_at", at)
		}
		cwd := ""
		if p.Match.Cwd != "" && repo != "" {
			cwd = repo + "/" + strings.TrimPrefix(p.Match.Cwd, "./")
			cwd = strings.TrimSuffix(cwd, "/")
		}
		pid, cmd, err := findProcess(re, cwd)
		if err != nil {
			return O("status", "unknown", "detail", err.Error(), "pid", nil, "since", "", "checked_at", at)
		}
		if pid == 0 {
			return O("status", "down", "detail", "No process matches "+strconv.Quote(p.Match.Process), "pid", nil, "since", "", "checked_at", at)
		}
		return O("status", "up", "detail", "Process "+strconv.Itoa(pid)+": "+cut(cmd, 200), "pid", float64(pid), "since", "", "checked_at", at)
	}
	return O("status", "unknown", "detail", "The matcher names nothing to find.", "pid", nil, "since", "", "checked_at", at)
}

func (r *Registry) systemdPart(ctx context.Context, p *UnitPart, at string) *Obj {
	name := p.Match.Systemd
	out, errOut, err := runLimited(ctx, "systemctl", "--user", "is-active", name)
	state := strings.TrimSpace(firstLine(out))
	if err != nil && state == "" {
		state = strings.TrimSpace(firstLine(errOut))
	}
	if strings.Contains(errOut, "Failed to connect to bus") || strings.Contains(errOut, "System has not been booted") ||
		strings.Contains(errOut, "No medium found") {
		return O("status", "unknown", "detail", "systemd is not running for this user.", "pid", nil, "since", "", "checked_at", at)
	}
	switch state {
	case "active", "reloading":
		pid := 0
		if v, _, e := runLimited(ctx, "systemctl", "--user", "show", "-p", "MainPID", "--value", name); e == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(v))
		}
		var pidVal any
		if pid > 0 {
			pidVal = float64(pid)
		}
		return O("status", "up", "detail", "systemd unit "+name+" is "+state, "pid", pidVal, "since", "", "checked_at", at)
	case "activating", "deactivating":
		return O("status", "unknown", "detail", "systemd unit "+name+" is "+state, "pid", nil, "since", "", "checked_at", at)
	case "inactive", "failed":
		return O("status", "down", "detail", "systemd unit "+name+" is "+state, "pid", nil, "since", "", "checked_at", at)
	case "unknown", "not-found":
		return O("status", "down", "detail", "systemd does not know the unit "+name, "pid", nil, "since", "", "checked_at", at)
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return O("status", "unknown", "detail", "systemctl is not installed.", "pid", nil, "since", "", "checked_at", at)
		}
		return O("status", "unknown", "detail", "systemctl did not answer: "+firstLine(errOut), "pid", nil, "since", "", "checked_at", at)
	}
	return O("status", "down", "detail", "systemd says "+strconv.Quote(state), "pid", nil, "since", "", "checked_at", at)
}

// findProcess looks in /proc for a command line that matches. A cwd, when given, must be the
// process's folder or above it. It returns 0 when nothing matches.
func findProcess(re *regexp.Regexp, cwd string) (int, string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, "", errors.New("This machine cannot list processes.")
	}
	self, parent := os.Getpid(), os.Getppid()
	type match struct {
		pid int
		cmd string
	}
	var found []match
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self || pid == parent {
			continue
		}
		raw, err := os.ReadFile("/proc/" + e.Name() + "/cmdline")
		if err != nil || len(raw) == 0 {
			continue
		}
		cmd := strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", " "))
		if !re.MatchString(cmd) {
			continue
		}
		if cwd != "" {
			link, err := os.Readlink("/proc/" + e.Name() + "/cwd")
			if err != nil {
				continue
			}
			link = strings.TrimSuffix(link, "/")
			if link != cwd && !strings.HasPrefix(link, cwd+"/") {
				continue
			}
		}
		found = append(found, match{pid, cmd})
	}
	if len(found) == 0 {
		return 0, "", nil
	}
	sort.Slice(found, func(i, j int) bool { return found[i].pid < found[j].pid })
	return found[0].pid, found[0].cmd, nil
}

// crontabText reads the user's crontab, and holds it for a minute: several parts can ask.
func (r *Registry) crontabText(ctx context.Context) (string, error) {
	r.mu.Lock()
	fresh := time.Since(r.crontabAt) < time.Minute
	text, errText := r.crontab, r.crontabErr
	r.mu.Unlock()
	if fresh {
		if errText != "" {
			return "", errors.New(errText)
		}
		return text, nil
	}
	out, errOut, err := runLimited(ctx, "crontab", "-l")
	if err != nil && strings.TrimSpace(out) == "" {
		// A person with no crontab gets exit 1 and "no crontab for <user>"; that is empty, not
		// a failure to look.
		if strings.Contains(strings.ToLower(errOut), "no crontab") {
			out, err = "", nil
		} else if errors.Is(err, exec.ErrNotFound) {
			errOut = "crontab is not installed"
		}
	}
	newErr := ""
	if err != nil {
		newErr = strings.TrimSpace(firstLine(errOut))
		if newErr == "" {
			newErr = err.Error()
		}
	}
	r.mu.Lock()
	r.crontab, r.crontabAt, r.crontabErr = out, time.Now(), newErr
	r.mu.Unlock()
	if err != nil {
		return "", errors.New(newErr)
	}
	return out, nil
}

// --- promise checks -------------------------------------------------------------------------

func (r *Registry) upResult(c *checkItem, part *Obj) *Obj {
	name := partOf(c.promise)
	if part == nil {
		if pt := c.unit.part(name); pt != nil && pt.Kind != "observed" {
			return result("warn", fmt.Sprintf("Bench has not started the %s part %s yet.", pt.Kind, name),
				O("part", name, "kind", pt.Kind), "Check that the unit is live and the supervisor runs.")
		}
		return result("warn", "There is no observed part named "+name+" to look at.", O("part", name), "")
	}
	status := part.Str("status")
	facts := O("part", name, "part_status", status, "detail", part.Str("detail"))
	if pid := part.Get("pid"); pid != nil {
		facts.Set("pid", pid)
	}
	switch status {
	case "up":
		return result("ok", name+" is running.", facts, "")
	case "down":
		return result("fail", name+" is not running.", facts, "Start "+name+".")
	}
	return result("warn", part.Str("detail"), facts, "")
}

func (r *Registry) httpResult(ctx context.Context, c *checkItem) *Obj {
	ao, _ := c.promise.Check.Arg.(*Obj)
	raw := ""
	if ao != nil {
		raw = ao.Str("url")
	}
	facts := O()
	if raw == "" {
		if ao == nil {
			return result("warn", "The http check has no address.", facts, "")
		}
		pt := c.unit.part(ao.Str("part"))
		if pt == nil {
			return result("warn", "There is no part named "+ao.Str("part")+" to read an address from.", facts, "")
		}
		host, port, msg := splitListen(pt.Listen)
		if msg != "" {
			return result("warn", "The part's listen address is not usable: "+msg, facts, "")
		}
		switch host {
		case "localhost":
			host = "127.0.0.1"
		case "tailnet":
			ip, err := r.tailnetAddress(ctx)
			if err != nil {
				return result("warn", "The tailnet address is not known: "+err.Error(), facts, "")
			}
			host = ip
		default:
			if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
				host = "[" + host + "]"
			}
		}
		p := ao.Str("path")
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
	if ao != nil {
		if d, ok := parseUnitDuration(ao.Str("within")); ok {
			within = d
		}
	}
	if within > 60*time.Second {
		within = 60 * time.Second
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

func result(status, summary string, facts *Obj, action string) *Obj {
	if facts == nil {
		facts = O()
	}
	return O("status", status, "summary", summary, "facts", facts, "action", action)
}

// tailnetAddress is this machine's tailnet IPv4, held for five minutes.
func (r *Registry) tailnetAddress(ctx context.Context) (string, error) {
	r.mu.Lock()
	ip, at := r.tailnet, r.tailnetAt
	r.mu.Unlock()
	if ip != "" && time.Since(at) < 5*time.Minute {
		return ip, nil
	}
	out, errOut, err := runLimited(ctx, "tailscale", "ip", "-4")
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	ip = strings.TrimSpace(firstLine(out))
	if net.ParseIP(ip) == nil {
		return "", errors.New("tailscale did not give an IP address")
	}
	r.mu.Lock()
	r.tailnet, r.tailnetAt = ip, time.Now()
	r.mu.Unlock()
	return ip, nil
}

// --- moving the state -----------------------------------------------------------------------

// recordChecks stores the parts and promise states one round produced, with hysteresis, and
// writes an event for each change. It runs in one transaction.
func (r *Registry) recordChecks(rows []*Obj, states map[string]*unitStateRow, byKey map[string][]*checkItem,
	line map[string]*Obj, parts map[string]*Obj, unsupported map[string]*Obj) {
	if len(byKey) == 0 && len(parts) == 0 && len(unsupported) == 0 {
		return
	}
	// One read-modify-write of unit_state at a time, so a supervisor round and a check round do
	// not lose each other's parts.
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	db := r.svc.Store.DB
	tx, err := db.Begin()
	if err != nil {
		return
	}
	now := isoNow()
	var events []*Obj

	declaredByKey := map[string]*Unit{}
	for _, row := range rows {
		if declared, _ := jsonCol(row.Get("declared")).(*Obj); declared != nil {
			u := unitFrom(declared, row.Str("slug"))
			u.ProjectID = row.Str("project_id")
			declaredByKey[row.Str("key")] = u
		}
	}
	keySet := map[string]bool{}
	for k := range byKey {
		keySet[k] = true
	}
	// A part looked at on its own timer brings its Unit in, even with no promise due.
	for k := range parts {
		if i := strings.LastIndexByte(k, '\x1f'); i >= 0 {
			keySet[k[:i]] = true
		}
	}
	for k := range unsupported {
		if i := strings.IndexByte(k, '\x1e'); i >= 0 {
			keySet[k[:i]] = true
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, key := range keys {
		u := declaredByKey[key]
		if u == nil {
			continue
		}
		st := states[key]
		// Both objects are rebuilt from the declared manifest, so a part or promise removed from
		// it leaves no state behind; what was not checked this round is carried over as it was.
		partsObj := O()
		promisesObj := O()
		var oldParts, oldPromises *Obj = O(), O()
		if st != nil {
			oldParts, oldPromises = st.parts, st.promises
		}
		// Parts: only the ones checked this round, and only a real change makes an event.
		for _, p := range u.Parts {
			next := parts[key+"\x1f"+p.Name]
			prev := oldParts.ObjAt(p.Name)
			if next == nil {
				if prev != nil {
					partsObj.Set(p.Name, prev)
				}
				continue
			}
			next.Set("since", now)
			if prev != nil {
				if prev.Str("status") == next.Str("status") {
					next.Set("since", prev.Str("since"))
				}
				was, is := prev.Str("status"), next.Str("status")
				if was != is && was != "unknown" && is != "unknown" {
					kind, summary := "part.started", p.Name+" started"
					if is == "down" {
						kind, summary = "part.crashed", p.Name+" stopped"
					}
					event := newEvent(unitEventID(u, key), p.Name, kind, "supervisor", "checks", summary,
						O("from", was, "to", is, "detail", next.Str("detail")))
					if id, e := insertEvent(db, tx, event); e == nil {
						event.Set("id", float64(id))
						events = append(events, event)
					}
				}
			}
			partsObj.Set(p.Name, next)
		}
		// Promises: start from the declared list, so a promise removed from the manifest leaves
		// no state behind.
		for _, p := range u.Promises {
			prev := oldPromises.ObjAt(p.Name)
			if prev == nil {
				prev = O("state", "unknown", "since", "", "checked_at", "", "passes", 0, "failures", 0,
					"result", O("status", "", "summary", "Not checked yet.", "facts", O(), "action", ""))
			}
			var next *Obj
			event := ""
			if res := line[key+"\x1f"+p.Name]; res != nil {
				next, event = advance(prev, p, res, now)
			} else if _, ok := unsupported[key+"\x1e"+p.Name]; ok && prev.Str("checked_at") == "" {
				copyObj := prev.Clone()
				copyObj.Set("checked_at", now)
				copyObj.Set("result", result("", "This Bench does not evaluate this check kind.", O(), ""))
				next = copyObj
			}
			if next == nil {
				promisesObj.Set(p.Name, prev)
				continue
			}
			if event != "" {
				summary := eventSummary(event, prev.Str("state"), p.Says)
				data := O("promise", p.Name, "says", p.Says, "severity", p.Severity,
					"from", prev.Str("state"), "to", next.Str("state"), "result", next.ObjAt("result"))
				ev := newEvent(unitEventID(u, key), "", event, "supervisor", "checks", summary, data)
				if id, e := insertEvent(db, tx, ev); e == nil {
					ev.Set("id", float64(id))
					events = append(events, ev)
				}
			}
			promisesObj.Set(p.Name, next)
		}
		health := "unknown"
		for _, name := range []string{"broken", "at_risk", "recovering", "unknown", "kept"} {
			hit := false
			for _, p := range u.Promises {
				if s := promisesObj.ObjAt(p.Name); s != nil && s.Str("state") == name {
					hit = true
					break
				}
			}
			if hit {
				health = name
				break
			}
		}
		_, err = tx.Exec(`INSERT INTO unit_state(key,health,parts,promises,checked_at) VALUES(?,?,?,?,?)
			ON CONFLICT(key) DO UPDATE SET health=excluded.health,parts=excluded.parts,
			promises=excluded.promises,checked_at=excluded.checked_at`,
			key, health, string(ToJSON(partsObj)), string(ToJSON(promisesObj)), now)
		if err != nil {
			tx.Rollback()
			return
		}
	}
	if err := tx.Commit(); err != nil {
		return
	}
	for _, ev := range events {
		r.publish(ev)
	}
}

func unitEventID(u *Unit, key string) string {
	if u.ID != "" {
		return u.ID
	}
	return key
}

// advance is the promise state machine. A status of warn changes nothing but the result: it is
// an answer Bench cannot trust either way.
func advance(prev *Obj, p *UnitPromise, res *Obj, now string) (next *Obj, event string) {
	state := prev.Str("state")
	if state == "" {
		state = "unknown"
	}
	passes, failures := int(prev.Num("passes")), int(prev.Num("failures"))
	failAfter, recoverAfter := p.FailAfter, p.RecoverAfter
	if failAfter < 1 {
		failAfter = 2
	}
	if recoverAfter < 1 {
		recoverAfter = 2
	}
	to := state
	switch res.Str("status") {
	case "ok":
		passes++
		failures = 0
		switch state {
		case "unknown", "kept":
			to = "kept"
		case "at_risk":
			to, event = "kept", "promise.kept"
		case "recovering":
			if passes >= recoverAfter {
				to, event = "kept", "promise.kept"
			}
		case "broken":
			if passes >= recoverAfter {
				to, event = "kept", "promise.kept"
			} else {
				to, event = "recovering", "promise.recovering"
			}
		}
	case "fail":
		failures++
		passes = 0
		switch state {
		case "unknown", "kept", "at_risk":
			if failures >= failAfter {
				to, event = "broken", "promise.broken"
			} else {
				to = "at_risk"
				if state != "at_risk" {
					event = "promise.at_risk"
				}
			}
		case "recovering":
			to, event = "broken", "promise.broken"
		case "broken":
			to = "broken"
		}
	default: // warn
		to = state
	}
	since := prev.Str("since")
	if to != state {
		since = now
	}
	if to != state && event == "" {
		switch to {
		case "broken":
			event = "promise.broken"
		case "at_risk":
			event = "promise.at_risk"
		case "kept":
			event = "promise.kept"
		case "recovering":
			event = "promise.recovering"
		}
	}
	return O("state", to, "since", since, "checked_at", now, "passes", float64(passes), "failures", float64(failures),
		"result", res), event
}

func eventSummary(kind, from, says string) string {
	switch kind {
	case "promise.broken":
		return "Broken: " + says
	case "promise.at_risk":
		return "At risk: " + says
	case "promise.recovering":
		return "Recovering: " + says
	case "promise.kept":
		// A promise first seen to hold was never at risk, so "again" would be a lie.
		if from == "" || from == "unknown" || from == "kept" {
			return "Kept: " + says
		}
		return "Kept again: " + says
	}
	return says
}

// --- small helpers --------------------------------------------------------------------------

// runLimited runs a command, captures both streams, and never outlives ctx.
func runLimited(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
