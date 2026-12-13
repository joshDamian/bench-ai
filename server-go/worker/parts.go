package worker

// Parts the server places on this worker (docs/SYSTEMS.md sections 5 and 14a). The server sends
// the full list (`parts`) on link and on every change; this supervisor applies it with the
// machine's runner (launchd on a Mac, systemd where the user has one, the native runner
// otherwise), reports each part's state (`part_state`), runs the checks of its parts on their
// schedule (`check_result`), and answers a request for a part's log (`part_logs`).
//
// The supervisor outlives a link: parts keep running while the worker reconnects, and a worker
// that restarts takes its native parts back from their pid files instead of starting them twice.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"bench/server-go/partrun"
)

// reportEvery is how often the worker tells the server how its parts are, even with no change.
const reportEvery = 15 * time.Second

// partCheck is one check the server asked this worker to run.
type partCheck struct {
	UnitKey string `json:"unit_key"`
	Slug    string `json:"slug"`
	Promise string `json:"promise"`
	Kind    string `json:"kind"`
	Arg     any    `json:"arg"`
	Every   string `json:"every"`
	Repo    string `json:"repo"`
	Part    string `json:"part"`
	Listen  string `json:"listen"`
}

// Parts is a worker's part supervisor.
type Parts struct {
	runner partrun.Runner

	mu      sync.Mutex
	specs   map[string]*partrun.Spec // by UnitName
	applied map[string]string        // UnitName -> fingerprint+applied last applied
	checks  []partCheck
	lastRun map[string]time.Time // unit_key\x1fpromise -> when it last ran
	cursors map[string]partrun.Cursor
	adopted bool
	send    func(any) error
	// jobsFile keeps which run of each job this worker has started, so a worker that
	// restarts does not run a job a second time (the server sends the same list again).
	jobsFile string
	// jobRunning is set while a job in the list runs, so its end is reported within a second
	// rather than at the next regular report.
	jobRunning bool
}

// NewParts makes the supervisor with the runner this machine should use. want overrides the
// choice ("launchd", "systemd" or "native"); dir holds the native runner's pid and log files.
func NewParts(want, dir string) *Parts {
	var r partrun.Runner
	switch partrun.Choose(runtime.GOOS, want, partrun.SystemdUserWorks) {
	case "launchd":
		r = partrun.NewLaunchd()
	case "systemd":
		r = partrun.Systemd{}
	default:
		r = partrun.NewNative(dir)
	}
	p := newPartsWith(r)
	p.jobsFile = filepath.Join(dir, "jobs.json")
	return p
}

func newPartsWith(r partrun.Runner) *Parts {
	return &Parts{runner: r, specs: map[string]*partrun.Spec{}, applied: map[string]string{},
		lastRun: map[string]time.Time{}, cursors: map[string]partrun.Cursor{}}
}

// RunnerName is what the worker says in its hello.
func (p *Parts) RunnerName() string { return p.runner.Name() }

// attach points the supervisor at the current link.
func (p *Parts) attach(send func(any) error) {
	p.mu.Lock()
	p.send = send
	p.mu.Unlock()
}

// Apply takes the server's full list: parts not in it are stopped, new or changed ones applied.
func (p *Parts) Apply(ctx context.Context, rawParts, rawChecks any) {
	var specs []*partrun.Spec
	remarshal(rawParts, &specs)
	var checks []partCheck
	remarshal(rawChecks, &checks)

	p.mu.Lock()
	if !p.adopted {
		// The first list after a start: take back what the native runner still runs.
		if n, ok := p.runner.(*partrun.Native); ok {
			n.Adopt(specs)
			for _, s := range specs {
				switch n.Status(ctx, s).Status {
				case "up", "done", "failed":
					p.applied[s.UnitName()] = s.Fingerprint + "\x1f" + s.Applied
				}
			}
		}
		for name, run := range p.loadJobs() {
			p.applied[name] = run
		}
		p.adopted = true
	}
	want := map[string]*partrun.Spec{}
	for _, s := range specs {
		want[s.UnitName()] = s
	}
	var stop, apply []*partrun.Spec
	for name, s := range p.specs {
		if want[name] == nil {
			stop = append(stop, s)
			delete(p.applied, name)
		}
	}
	for name, s := range want {
		if p.applied[name] != s.Fingerprint+"\x1f"+s.Applied {
			apply = append(apply, s)
			p.applied[name] = s.Fingerprint + "\x1f" + s.Applied
		}
	}
	p.specs = want
	p.checks = checks
	p.saveJobsLocked()
	p.mu.Unlock()

	for _, s := range stop {
		p.runner.Stop(ctx, s)
	}
	for _, s := range apply {
		p.runner.Apply(ctx, s)
	}
	p.Report(ctx)
}

// Report sends the state of every part.
func (p *Parts) Report(ctx context.Context) {
	p.mu.Lock()
	specs := make([]*partrun.Spec, 0, len(p.specs))
	for _, s := range p.specs {
		specs = append(specs, s)
	}
	send := p.send
	p.mu.Unlock()
	if send == nil || len(specs) == 0 {
		return
	}
	items := []any{}
	running := false
	for _, s := range specs {
		st := p.runner.Status(ctx, s)
		if s.Kind == "job" && st.Status == "up" {
			running = true
		}
		it := map[string]any{"unit_key": s.UnitKey, "part": s.Name, "status": st.Status, "detail": st.Detail,
			"runner": p.runner.Name()}
		if st.Pid != 0 {
			it["pid"] = st.Pid
		}
		if st.Since != "" {
			it["since"] = st.Since
		}
		if st.LastExit != nil {
			it["last_exit"] = *st.LastExit
			if st.Status == "down" || st.Status == "failed" {
				if tail, err := p.runner.Logs(ctx, s, 50, ""); err == nil {
					it["log"] = tail
				}
			}
		}
		items = append(items, it)
	}
	p.mu.Lock()
	p.jobRunning = running
	p.mu.Unlock()
	send(map[string]any{"type": "part_state", "parts": items})
}

// RunDueChecks runs every check whose time has come and sends the results.
func (p *Parts) RunDueChecks(ctx context.Context, now time.Time) {
	p.mu.Lock()
	var due []partCheck
	for _, c := range p.checks {
		every := time.Minute
		if d, ok := partrun.ParseDuration(c.Every); ok && d > 0 {
			every = d
		}
		key := c.UnitKey + "\x1f" + c.Promise
		if last, ok := p.lastRun[key]; !ok || now.Sub(last) >= every {
			p.lastRun[key] = now
			due = append(due, c)
		}
	}
	send := p.send
	p.mu.Unlock()
	if send == nil || len(due) == 0 {
		return
	}
	results := []any{}
	for _, c := range due {
		res := p.runCheck(ctx, c)
		results = append(results, map[string]any{"unit_key": c.UnitKey, "promise": c.Promise, "result": res})
	}
	send(map[string]any{"type": "check_result", "results": results})
}

func (p *Parts) runCheck(parent context.Context, c partCheck) partrun.Result {
	args := partrun.ArgsOf(c.Arg)
	ctx, cancel := context.WithTimeout(parent, partrun.Budget(c.Kind, args))
	defer cancel()
	switch c.Kind {
	case "up":
		p.mu.Lock()
		var spec *partrun.Spec
		kind := ""
		for _, s := range p.specs {
			if s.UnitKey == c.UnitKey && s.Name == c.Part {
				spec, kind = s, s.Kind
			}
		}
		p.mu.Unlock()
		if spec == nil {
			return partrun.Up(c.Part, "", nil)
		}
		st := p.runner.Status(ctx, spec)
		return partrun.Up(c.Part, kind, &st)
	case "http":
		listenOf := func(part string) (string, bool) {
			if part == c.Part && c.Listen != "" {
				return c.Listen, true
			}
			return "", false
		}
		return partrun.HTTP(ctx, args, listenOf, partrun.TailnetAddress)
	case "fresh":
		return partrun.Fresh(c.Repo, args)
	case "silence":
		key := c.UnitKey + "\x1f" + c.Promise
		p.mu.Lock()
		cur := p.cursors[key]
		p.mu.Unlock()
		res, next, save := partrun.Silence(c.Repo, args, cur)
		if save {
			p.mu.Lock()
			p.cursors[key] = next
			p.mu.Unlock()
		}
		return res
	case "metric":
		return partrun.Metric(ctx, c.Repo, args)
	case "script":
		return partrun.Script(ctx, c.Repo, c.Arg)
	}
	return partrun.Result{Status: "warn", Summary: "This worker does not know the check kind " + c.Kind + "."}
}

// Logs answers the server's request for the tail of a part's log.
func (p *Parts) Logs(ctx context.Context, unitKey, part string, lines int, since string) (string, string) {
	p.mu.Lock()
	var spec *partrun.Spec
	for _, s := range p.specs {
		if s.UnitKey == unitKey && s.Name == part {
			spec = s
		}
	}
	p.mu.Unlock()
	if spec == nil {
		return "", "This worker does not run that part."
	}
	text, err := p.runner.Logs(ctx, spec, lines, since)
	if err != nil {
		return "", err.Error()
	}
	return text, ""
}

// loop reports and runs checks while a link is up.
func (p *Parts) loop(ctx context.Context) {
	report := time.NewTicker(reportEvery)
	checks := time.NewTicker(5 * time.Second)
	jobs := time.NewTicker(time.Second)
	defer report.Stop()
	defer checks.Stop()
	defer jobs.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-jobs.C:
			p.mu.Lock()
			running := p.jobRunning
			p.mu.Unlock()
			if running {
				p.Report(ctx)
			}
		case <-report.C:
			p.Report(ctx)
		case now := <-checks.C:
			p.RunDueChecks(ctx, now)
		}
	}
}

func remarshal(in any, out any) {
	raw, err := json.Marshal(in)
	if err != nil {
		return
	}
	_ = json.Unmarshal(raw, out)
}

// partsDir is where the native runner keeps its files for this worker.
func partsDir(cache string) string {
	if cache == "" {
		if d, err := os.UserCacheDir(); err == nil {
			cache = filepath.Join(d, "bench-worker")
		} else {
			cache = filepath.Join(os.TempDir(), "bench-worker")
		}
	}
	return filepath.Join(cache, "parts")
}

// NewPartsWith makes the supervisor with a given runner (a test's, or a worker's choice made
// elsewhere).
func NewPartsWith(r partrun.Runner) *Parts { return newPartsWith(r) }

// loadJobs reads which run of each job this worker started before it restarted.
func (p *Parts) loadJobs() map[string]string {
	out := map[string]string{}
	if p.jobsFile == "" {
		return out
	}
	if raw, err := os.ReadFile(p.jobsFile); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// saveJobsLocked writes which run of each job in the list this worker has started.
func (p *Parts) saveJobsLocked() {
	if p.jobsFile == "" {
		return
	}
	jobs := map[string]string{}
	for name, s := range p.specs {
		if s.Kind == "job" && p.applied[name] != "" {
			jobs[name] = p.applied[name]
		}
	}
	raw, _ := json.Marshal(jobs)
	if err := os.MkdirAll(filepath.Dir(p.jobsFile), 0o700); err == nil {
		os.WriteFile(p.jobsFile, raw, 0o600)
	}
}
