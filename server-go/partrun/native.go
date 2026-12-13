package partrun

// The native runner: a small supervisor for machines without an init system Bench can use
// (docs/SYSTEMS.md section 14a). Each part runs in its own process group. A service is started
// again by its restart policy, with a wait that doubles from MinBackoff to MaxBackoff. A
// schedule runs on `every` or `cron`, never two runs at once, and a run that takes longer than
// its timeout is stopped. A job runs once, to the end or its timeout, and is never started
// again by the runner: it ends done (exit 0) or failed. Output goes to one log file per part.
//
// A pid file per part records what runs, so when Bench or the worker restarts, the next
// Status takes the live process back instead of starting a second one. The file exists only
// while the part is meant to run: Stop removes it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxLogSize     = 10 << 20 // a log larger than this is moved aside before the next start
	defaultTimeout = time.Hour
)

// Native runs parts as process groups of this process.
type Native struct {
	Dir        string        // pid files and logs
	MinBackoff time.Duration // the first wait before a restart; 1s
	MaxBackoff time.Duration // the longest wait; 60s. A run this long resets the wait.
	StopGrace  time.Duration // how long a stop waits after SIGTERM before SIGKILL; 10s
	Poll       time.Duration // how often a taken-back process is looked at; 1s

	mu    sync.Mutex
	parts map[string]*nativePart
	seq   int // each start of a part gets its own number, so a late message from an older one is ignored
}

// NewNative keeps its pid files and logs in dir.
func NewNative(dir string) *Native {
	return &Native{Dir: dir, MinBackoff: time.Second, MaxBackoff: 60 * time.Second,
		StopGrace: 10 * time.Second, Poll: time.Second, parts: map[string]*nativePart{}}
}

func (n *Native) Name() string { return "native" }

type nativePart struct {
	spec      Spec
	gen       int
	stop      chan struct{} // closed when this part's goroutines must end
	pid, pgid int
	adopted   bool
	startedAt time.Time
	lastExit  *int
	exitAt    time.Time
	backoff   time.Duration
	retryAt   time.Time
	restarts  int
	failed    string
	// schedules
	cron     *Cron
	every    time.Duration
	timeout  time.Duration
	lastTick time.Time
	nextRun  time.Time
	skipped  int
	timedOut bool
}

// nativeFile is the pid file. It is the part's record across a restart of its host.
type nativeFile struct {
	Unit        string `json:"unit"`
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint"`
	Applied     string `json:"applied,omitempty"`
	Pid         int    `json:"pid"`
	Pgid        int    `json:"pgid"`
	StartedAt   string `json:"started_at,omitempty"`
	LastTick    string `json:"last_tick,omitempty"`
	LastExit    *int   `json:"last_exit,omitempty"`
}

func (n *Native) pidPath(name string) string { return filepath.Join(n.Dir, name+".json") }

// LogPath is where a part's output goes.
func (n *Native) LogPath(s *Spec) string { return filepath.Join(n.Dir, s.UnitName()+".log") }

// Apply makes the part run as declared, replacing whatever ran under its name.
func (n *Native) Apply(ctx context.Context, s *Spec) State {
	name := s.UnitName()
	n.mu.Lock()
	n.init()
	pgid := n.endLocked(name)
	n.mu.Unlock()
	n.killGroup(pgid)

	n.mu.Lock()
	defer n.mu.Unlock()
	n.seq++
	p := &nativePart{spec: *s, stop: make(chan struct{}), gen: n.seq}
	if err := n.prepare(p); err != "" {
		return st("unknown", err, 0)
	}
	n.parts[name] = p
	switch s.Kind {
	case "schedule":
		n.saveLocked(p)
		go n.scheduleLoop(name, p.gen, p.stop)
	case "job":
		n.startJobLocked(p)
	default:
		n.startLocked(p)
	}
	return n.stateLocked(p)
}

// prepare reads the schedule's timing once, so a bad expression is said at Apply.
func (n *Native) prepare(p *nativePart) string {
	if p.spec.Kind == "job" {
		// A job has no timeout unless it names one: the 7-day recorder must not be stopped
		// after an hour.
		if d, ok := ParseDuration(p.spec.Timeout); ok && d > 0 {
			p.timeout = d
		}
		return ""
	}
	if p.spec.Kind != "schedule" {
		return ""
	}
	if p.spec.Cron != "" {
		c, err := ParseCron(p.spec.Cron)
		if err != nil {
			return "The schedule's cron expression is not usable: " + err.Error()
		}
		p.cron = c
	} else {
		d, ok := ParseDuration(p.spec.Every)
		if !ok || d <= 0 {
			return "The schedule has no usable every or cron."
		}
		p.every = d
	}
	p.timeout = defaultTimeout
	if d, ok := ParseDuration(p.spec.Timeout); ok && d > 0 {
		p.timeout = d
	}
	return ""
}

func (n *Native) init() {
	if n.parts == nil {
		n.parts = map[string]*nativePart{}
	}
	if n.MinBackoff <= 0 {
		n.MinBackoff = time.Second
	}
	if n.MaxBackoff < n.MinBackoff {
		n.MaxBackoff = 60 * time.Second
	}
	if n.StopGrace <= 0 {
		n.StopGrace = 10 * time.Second
	}
	if n.Poll <= 0 {
		n.Poll = time.Second
	}
}

// endLocked forgets a part and says which process group to stop. It reads the pid file when
// the part is not known in memory, so a part from before a restart is stopped as well.
func (n *Native) endLocked(name string) int {
	pgid := 0
	if p := n.parts[name]; p != nil {
		close(p.stop)
		p.gen = -1
		pgid = p.pgid
		if p.pid == 0 {
			pgid = 0
		}
		delete(n.parts, name)
	} else if f := n.readFile(name); f != nil && alive(f.Pid, f.Pgid) {
		pgid = f.Pgid
	}
	os.Remove(n.pidPath(name))
	return pgid
}

// killGroup asks the group to end, and makes it end when it does not within the grace.
func (n *Native) killGroup(pgid int) {
	if pgid <= 0 || !groupAlive(pgid) {
		return
	}
	signalGroup(pgid, false)
	deadline := time.Now().Add(n.StopGrace)
	for time.Now().Before(deadline) {
		if !groupAlive(pgid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	signalGroup(pgid, true)
	for i := 0; i < 40 && groupAlive(pgid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
}

// spawn starts the part's command in its own group, with its output appended to its log.
func (n *Native) spawn(p *nativePart) (*exec.Cmd, error) {
	if err := os.MkdirAll(n.Dir, 0o700); err != nil {
		return nil, err
	}
	if p.spec.Root != "" {
		if fi, err := os.Stat(p.spec.Root); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("the folder %s is not on this machine", p.spec.Root)
		}
	}
	logPath := n.LogPath(&p.spec)
	if fi, err := os.Stat(logPath); err == nil && fi.Size() > maxLogSize {
		os.Rename(logPath, logPath+".1")
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if p.spec.Kind == "job" {
		// A job's log is its one run, so the last lines of a failure are that run's lines.
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	logf, err := os.OpenFile(logPath, flags, 0o600)
	if err != nil {
		return nil, err
	}
	defer logf.Close() // the child holds its own copy
	cmd := exec.Command("/bin/sh", "-c", p.spec.Run)
	if p.spec.Kind == "job" {
		// The job writes its own exit code to a file as it ends, so a job that ends while
		// Bench or the worker is restarting still says how it ended.
		exitPath := n.exitPath(p.spec.UnitName())
		os.Remove(exitPath)
		cmd = exec.Command("/bin/sh", "-c", `/bin/sh -c "$1"; c=$?; printf '%s' "$c" > "$2"; exit "$c"`,
			"sh", p.spec.Run, exitPath)
	}
	cmd.Dir = p.spec.Root
	env := os.Environ()
	for _, k := range sortedKeys(p.spec.Env) {
		env = append(env, k+"="+p.spec.Env[k])
	}
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = logf, logf
	newGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

// startLocked starts a service. A start that fails is treated as a run that failed at once, so
// the restart policy and its wait apply to it too.
func (n *Native) startLocked(p *nativePart) {
	name, gen := p.spec.UnitName(), p.gen
	cmd, err := n.spawn(p)
	p.startedAt = time.Now()
	p.adopted = false
	if err != nil {
		p.failed = "Could not start: " + err.Error()
		p.pid, p.pgid = 0, 0
		n.saveLocked(p)
		n.afterExitLocked(p, -1)
		return
	}
	p.failed = ""
	p.pid, p.pgid = cmd.Process.Pid, cmd.Process.Pid
	n.saveLocked(p)
	go func() {
		code := exitCode(cmd.Wait())
		n.exited(name, gen, cmd.Process.Pid, code)
	}()
}

// exited records the end of a process this runner knew, and starts a service again when its
// policy says so. A message about an older start of the part is ignored.
func (n *Native) exited(name string, gen, pid, code int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.parts[name]
	if p == nil || p.gen != gen || p.pid != pid {
		return
	}
	p.pid, p.pgid = 0, 0
	if code == -1 && p.spec.Kind == "job" {
		// A job taken back after a restart is not this runner's child; its code is in its file.
		if c, ok := n.readExit(name); ok {
			code = c
		}
	}
	c := code
	p.lastExit = &c
	p.exitAt = time.Now()
	n.saveLocked(p)
	if p.spec.Kind == "schedule" || p.spec.Kind == "job" {
		return
	}
	n.afterExitLocked(p, code)
}

// shouldRestart reads the restart policy. A code of -1 is an end Bench could not see, which
// counts as a failure.
func shouldRestart(policy string, code int) bool {
	switch policy {
	case "always":
		return true
	case "never":
		return false
	}
	return code != 0
}

// NextBackoff is the wait before the next restart: MinBackoff at first, then double the last
// wait, never more than MaxBackoff. A run that lasted at least MaxBackoff starts over at
// MinBackoff, so a service that crashes once a day does not wait a minute.
func NextBackoff(last, ran, min, max time.Duration) time.Duration {
	if last <= 0 || ran >= max {
		return min
	}
	next := last * 2
	if next > max {
		next = max
	}
	return next
}

func (n *Native) afterExitLocked(p *nativePart, code int) {
	if !shouldRestart(p.spec.Restart, code) {
		p.retryAt = time.Time{}
		return
	}
	ran := time.Duration(0)
	if !p.startedAt.IsZero() {
		ran = time.Since(p.startedAt)
	}
	if p.adopted {
		ran = 0 // a process taken back has no start time Bench can trust
	}
	p.backoff = NextBackoff(p.backoff, ran, n.MinBackoff, n.MaxBackoff)
	wait := p.backoff
	p.retryAt = time.Now().Add(wait)
	name, gen, stop := p.spec.UnitName(), p.gen, p.stop
	go func() {
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		q := n.parts[name]
		if q == nil || q.gen != gen || q.pid != 0 {
			return
		}
		q.restarts++
		q.retryAt = time.Time{}
		n.startLocked(q)
	}()
}

// --- schedules ------------------------------------------------------------------------------

// nextRunLocked is when a schedule runs next. An `every` schedule runs at once the first time,
// as the systemd runner does, then each interval after the last tick.
func (n *Native) nextRunLocked(p *nativePart, now time.Time) time.Time {
	if p.cron != nil {
		return p.cron.Next(now)
	}
	if p.lastTick.IsZero() {
		return now
	}
	next := p.lastTick.Add(p.every)
	if next.Before(now) {
		return now
	}
	return next
}

func (n *Native) scheduleLoop(name string, gen int, stop chan struct{}) {
	for {
		n.mu.Lock()
		p := n.parts[name]
		if p == nil || p.gen != gen {
			n.mu.Unlock()
			return
		}
		next := n.nextRunLocked(p, time.Now())
		p.nextRun = next
		n.mu.Unlock()
		if next.IsZero() {
			return
		}
		select {
		case <-stop:
			return
		case <-time.After(time.Until(next)):
		}
		n.mu.Lock()
		p = n.parts[name]
		if p == nil || p.gen != gen {
			n.mu.Unlock()
			return
		}
		p.lastTick = time.Now()
		if p.pid != 0 {
			// The last run has not finished. Runs never overlap: this one is skipped.
			p.skipped++
			n.saveLocked(p)
		} else {
			n.runOnceLocked(p)
		}
		n.mu.Unlock()
	}
}

// runOnceLocked starts one run of a schedule, and stops it when it outlives its timeout.
func (n *Native) runOnceLocked(p *nativePart) {
	name, gen := p.spec.UnitName(), p.gen
	cmd, err := n.spawn(p)
	if err != nil {
		p.failed = "Could not start a run: " + err.Error()
		c := -1
		p.lastExit = &c
		n.saveLocked(p)
		return
	}
	p.failed, p.timedOut = "", false
	p.startedAt = time.Now()
	p.pid, p.pgid = cmd.Process.Pid, cmd.Process.Pid
	n.saveLocked(p)
	pid, timeout := cmd.Process.Pid, p.timeout
	done := make(chan struct{})
	go func() {
		code := exitCode(cmd.Wait())
		close(done)
		n.exited(name, gen, pid, code)
	}()
	go func() {
		select {
		case <-done:
		case <-time.After(timeout):
			n.mu.Lock()
			if q := n.parts[name]; q != nil && q.gen == gen && q.pid == pid {
				q.timedOut = true
			}
			n.mu.Unlock()
			n.killGroup(pid)
		}
	}()
}

// --- stop, status, logs ---------------------------------------------------------------------

func (n *Native) Stop(ctx context.Context, s *Spec) State {
	n.mu.Lock()
	n.init()
	pgid := n.endLocked(s.UnitName())
	n.mu.Unlock()
	os.Remove(n.exitPath(s.UnitName()))
	n.killGroup(pgid)
	return st("down", "Stopped.", 0)
}

// Status says whether the part runs. A part this runner does not know in memory but has a pid
// file for is taken back: its live process is watched again, a schedule is armed again, and a
// service whose process ended while nothing watched it is started by its restart policy.
func (n *Native) Status(ctx context.Context, s *Spec) State {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.init()
	p := n.parts[s.UnitName()]
	if p == nil {
		p = n.adoptLocked(s)
	}
	if p == nil {
		return st("down", "Not started.", 0)
	}
	return n.stateLocked(p)
}

// Adopt takes back every part this runner has a pid file for, as Status would one at a time.
// specs gives each part's declaration; a pid file with no spec is left alone.
func (n *Native) Adopt(specs []*Spec) {
	for _, s := range specs {
		n.Status(context.Background(), s)
	}
}

func (n *Native) adoptLocked(s *Spec) *nativePart {
	name := s.UnitName()
	f := n.readFile(name)
	if f == nil {
		return nil
	}
	if s.Kind == "job" && (f.Fingerprint != s.Fingerprint || f.Applied != s.Applied) {
		// The record is of another run of the job; this one has not started.
		return nil
	}
	n.seq++
	p := &nativePart{spec: *s, stop: make(chan struct{}), lastExit: f.LastExit, adopted: true, gen: n.seq}
	if err := n.prepare(p); err != "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, f.LastTick); err == nil {
		p.lastTick = t
	}
	if t, err := time.Parse(time.RFC3339Nano, f.StartedAt); err == nil {
		p.startedAt = t
	}
	n.parts[name] = p
	if alive(f.Pid, f.Pgid) {
		p.pid, p.pgid = f.Pid, f.Pgid
		go n.watch(name, p.gen, f.Pid, f.Pgid, p.stop)
	} else if s.Kind == "job" {
		// It ended while nothing watched it; its file says how, when it had time to write it.
		if p.lastExit == nil && f.Pid != 0 {
			c := -1
			if code, ok := n.readExit(name); ok {
				c = code
			}
			p.lastExit = &c
		}
	} else if s.Kind != "schedule" {
		// It ended while nothing watched it; its exit code is not known.
		n.afterExitLocked(p, -1)
	}
	if s.Kind == "schedule" {
		go n.scheduleLoop(name, p.gen, p.stop)
	}
	n.saveLocked(p)
	return p
}

// watch looks at a process that is not this runner's child, until it ends.
func (n *Native) watch(name string, gen, pid, pgid int, stop chan struct{}) {
	t := time.NewTicker(n.Poll)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if !alive(pid, pgid) {
			n.exited(name, gen, pid, -1)
			return
		}
	}
}

func (n *Native) stateLocked(p *nativePart) State {
	var out State
	out.LastExit = p.lastExit
	switch {
	case p.spec.Kind == "job":
		return jobState(p)
	case p.spec.Kind == "schedule":
		detail := "The schedule is armed"
		if !p.nextRun.IsZero() {
			detail += "; next run at " + isoTime(p.nextRun)
		}
		detail += "."
		if p.pid != 0 {
			detail = "A run is in progress (process " + strconv.Itoa(p.pid) + "). " + detail
		}
		if p.lastExit != nil {
			detail += " The last run ended with code " + strconv.Itoa(*p.lastExit) + "."
		}
		if p.timedOut {
			detail += " The last run took longer than its timeout and was stopped."
		}
		if p.skipped > 0 {
			detail += fmt.Sprintf(" %d run(s) were skipped because the one before had not finished.", p.skipped)
		}
		out.Status, out.Detail, out.Pid = "up", detail, p.pid
	case p.pid != 0:
		detail := "Running as process " + strconv.Itoa(p.pid) + "."
		if p.adopted {
			detail = "Running as process " + strconv.Itoa(p.pid) + ", taken back after a restart."
		}
		if p.restarts > 0 {
			detail += fmt.Sprintf(" Started again %d time(s).", p.restarts)
		}
		out.Status, out.Detail, out.Pid = "up", detail, p.pid
	default:
		detail := "Not running."
		if p.failed != "" {
			detail = p.failed + "."
		} else if p.lastExit != nil {
			detail = "Exited with code " + strconv.Itoa(*p.lastExit) + "."
			if *p.lastExit == -1 {
				detail = "Ended while Bench was not watching it."
			}
		}
		if !p.retryAt.IsZero() {
			wait := time.Until(p.retryAt).Round(100 * time.Millisecond)
			if wait < 0 {
				wait = 0
			}
			detail += " Starting again in " + wait.String() + "."
		}
		out.Status, out.Detail = "down", detail
	}
	return out
}

func (n *Native) saveLocked(p *nativePart) {
	f := nativeFile{Unit: p.spec.UnitName(), Kind: p.spec.Kind, Fingerprint: p.spec.Fingerprint,
		Applied: p.spec.Applied, Pid: p.pid, Pgid: p.pgid, LastExit: p.lastExit}
	if !p.startedAt.IsZero() {
		f.StartedAt = p.startedAt.Format(time.RFC3339Nano)
	}
	if !p.lastTick.IsZero() {
		f.LastTick = p.lastTick.Format(time.RFC3339Nano)
	}
	raw, _ := json.Marshal(f)
	if err := os.MkdirAll(n.Dir, 0o700); err != nil {
		return
	}
	tmp := n.pidPath(f.Unit) + ".tmp"
	if os.WriteFile(tmp, raw, 0o600) == nil {
		os.Rename(tmp, n.pidPath(f.Unit))
	}
}

func (n *Native) readFile(name string) *nativeFile {
	raw, err := os.ReadFile(n.pidPath(name))
	if err != nil {
		return nil
	}
	var f nativeFile
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return &f
}

// Logs is the tail of the part's log file. The file holds the part's own lines with no time
// on them, so since is not used; lines bounds the answer.
func (n *Native) Logs(ctx context.Context, s *Spec, lines int, since string) (string, error) {
	return TailFile(n.LogPath(s), lines)
}

// TailFile reads the last lines of a file, reading at most the last megabyte.
func TailFile(path string, lines int) (string, error) {
	if lines <= 0 {
		lines = 50
	}
	if lines > 2000 {
		lines = 2000
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	start := fi.Size() - 1<<20
	if start < 0 {
		start = 0
	}
	buf, err := io.ReadAll(io.NewSectionReader(f, start, fi.Size()-start))
	if err != nil {
		return "", err
	}
	buf = bytes.TrimRight(buf, "\n")
	if len(buf) == 0 {
		return "", nil
	}
	all := strings.Split(string(buf), "\n")
	if start > 0 && len(all) > 1 {
		all = all[1:] // the first line was cut by the read
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n") + "\n", nil
}

// Close lets go of every part without stopping it, as a host that exits does: the processes
// keep running, and the next Native on the same folder takes them back.
func (n *Native) Close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for name, p := range n.parts {
		close(p.stop)
		p.gen = -1
		delete(n.parts, name)
	}
}

// --- jobs -----------------------------------------------------------------------------------

func (n *Native) exitPath(name string) string { return filepath.Join(n.Dir, name+".exit") }

// readExit reads the exit code a job wrote as it ended.
func (n *Native) readExit(name string) (int, bool) {
	raw, err := os.ReadFile(n.exitPath(name))
	if err != nil {
		return 0, false
	}
	c, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	return c, err == nil
}

// startJobLocked starts the one run of a job, and stops it when it outlives its timeout. A job
// that cannot start has failed; the runner never starts it again by itself.
func (n *Native) startJobLocked(p *nativePart) {
	name, gen := p.spec.UnitName(), p.gen
	cmd, err := n.spawn(p)
	p.startedAt = time.Now()
	if err != nil {
		p.failed = "Could not start: " + err.Error()
		c := -1
		p.lastExit = &c
		n.saveLocked(p)
		return
	}
	p.failed, p.timedOut = "", false
	pid := cmd.Process.Pid
	p.pid, p.pgid = pid, pid
	n.saveLocked(p)
	done := make(chan struct{})
	go func() {
		code := exitCode(cmd.Wait())
		close(done)
		n.exited(name, gen, pid, code)
	}()
	if p.timeout > 0 {
		timeout := p.timeout
		go func() {
			select {
			case <-done:
			case <-time.After(timeout):
				n.mu.Lock()
				if q := n.parts[name]; q != nil && q.gen == gen && q.pid == pid {
					q.timedOut = true
				}
				n.mu.Unlock()
				n.killGroup(pid)
			}
		}()
	}
}

// jobState says how a job's one run stands: up while it runs, then done or failed.
func jobState(p *nativePart) State {
	out := State{LastExit: p.lastExit, Pid: p.pid}
	switch {
	case p.pid != 0:
		out.Status, out.Detail = "up", "Running as process "+strconv.Itoa(p.pid)+"."
		if p.adopted {
			out.Detail = "Running as process " + strconv.Itoa(p.pid) + ", taken back after a restart."
		}
	case p.failed != "":
		out.Status, out.Detail = "failed", p.failed+"."
	case p.lastExit == nil:
		out.Status, out.Detail = "down", "Not started."
	case *p.lastExit == 0:
		out.Status, out.Detail = "done", "Finished with exit code 0."
	case *p.lastExit == -1:
		out.Status, out.Detail = "failed", "Ended while Bench was not watching it, so how it ended is not known."
	default:
		out.Status, out.Detail = "failed", "Exited with code "+strconv.Itoa(*p.lastExit)+"."
		if p.timedOut {
			out.Detail = "It ran longer than its timeout and was stopped (code " + strconv.Itoa(*p.lastExit) + ")."
		}
	}
	return out
}
