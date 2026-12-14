package partrun

// The launchd runner: on a Mac, a part is a generated plist in
// ~/Library/LaunchAgents/bench.<unit>.<part>.plist, loaded into the person's GUI domain with
// `launchctl bootstrap gui/<uid>`. launchd then starts it, keeps it alive by its restart
// policy, runs a schedule on StartInterval or StartCalendarInterval, and never starts a second
// run of a job while one is going. Output goes to ~/Library/Logs/Bench/<label>.log.
//
// The plist is made by a pure function, so it is tested on any machine; launchctl is behind an
// interface, so the bootstrap and bootout sequence is tested with a fake.

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Launchctl runs launchctl. The real one runs the command; a test records the calls.
type Launchctl interface {
	Run(ctx context.Context, args ...string) (stdout, stderr string, err error)
}

type execLaunchctl struct{}

func (execLaunchctl) Run(ctx context.Context, args ...string) (string, string, error) {
	return runLimited(ctx, "launchctl", args...)
}

// Launchd runs parts as launchd agents of one user.
type Launchd struct {
	Home string           // the user's home folder
	UID  int              // the user's id, for the gui/<uid> domain
	Ctl  Launchctl        // how launchctl is run
	Path string           // PATH for the parts; launchd's own is only the system folders
	Now  func() time.Time // the clock a job's timeout is measured by; time.Now when nil
}

func (l *Launchd) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// A job's run has two small files beside its log: when it was loaded, and, once Bench stopped
// it for running past its timeout, that it did. launchd keeps neither fact.
func launchdStartedPath(home string, s *Spec) string  { return LaunchdLogPath(home, s) + ".started" }
func launchdTimedOutPath(home string, s *Spec) string { return LaunchdLogPath(home, s) + ".timedout" }

// NewLaunchd is the runner for the user this process runs as.
func NewLaunchd() *Launchd {
	home, _ := os.UserHomeDir()
	return &Launchd{Home: home, UID: os.Getuid(), Ctl: execLaunchctl{}, Path: os.Getenv("PATH")}
}

func (l *Launchd) Name() string { return "launchd" }

func (l *Launchd) domain() string { return "gui/" + strconv.Itoa(l.UID) }

// PlistPath is where the part's plist is written.
func (l *Launchd) PlistPath(s *Spec) string {
	return filepath.Join(l.Home, "Library", "LaunchAgents", s.Label()+".plist")
}

// LogPath is where launchd writes the part's output.
func LaunchdLogPath(home string, s *Spec) string {
	return filepath.Join(home, "Library", "Logs", "Bench", s.Label()+".log")
}

func (l *Launchd) Apply(ctx context.Context, s *Spec) State {
	if localRoot(s) == "" && s.Root != "" {
		c := *s
		c.Root = ""
		s = &c
	}
	body, err := Plist(s, l.Home, l.Path)
	if err != nil {
		return st("unknown", err.Error(), 0)
	}
	plist := l.PlistPath(s)
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return st("unknown", "Could not make "+filepath.Dir(plist)+": "+err.Error(), 0)
	}
	if err := os.MkdirAll(filepath.Dir(LaunchdLogPath(l.Home, s)), 0o755); err != nil {
		return st("unknown", "Could not make the log folder: "+err.Error(), 0)
	}
	if err := os.WriteFile(plist, body, 0o644); err != nil {
		return st("unknown", "Could not write "+plist+": "+err.Error(), 0)
	}
	// A job with this label may be loaded from before; replacing it is deliberate. An error
	// here means there was none, which is fine.
	l.Ctl.Run(ctx, "bootout", l.domain()+"/"+s.Label())
	os.Remove(launchdTimedOutPath(l.Home, s))
	if s.Kind == "job" {
		os.WriteFile(launchdStartedPath(l.Home, s), []byte(l.now().UTC().Format(time.RFC3339Nano)), 0o644)
	}
	if _, errOut, err := l.Ctl.Run(ctx, "bootstrap", l.domain(), plist); err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return st("unknown", "launchctl did not load the part: "+msg, 0)
	}
	// launchd starts a RunAtLoad job at once; give it a moment so the state is the truth.
	var got State
	for i := 0; i < 10; i++ {
		got = l.Status(ctx, s)
		if got.Status == "up" || got.Status == "done" || got.Status == "failed" || s.Kind == "schedule" {
			return got
		}
		select {
		case <-ctx.Done():
			return got
		case <-time.After(100 * time.Millisecond):
		}
	}
	return got
}

func (l *Launchd) Stop(ctx context.Context, s *Spec) State {
	l.Ctl.Run(ctx, "bootout", l.domain()+"/"+s.Label())
	os.Remove(launchdStartedPath(l.Home, s))
	os.Remove(launchdTimedOutPath(l.Home, s))
	os.Remove(l.PlistPath(s))
	return st("down", "Stopped.", 0)
}

var (
	launchdState = regexp.MustCompile(`(?m)^\s*state = (.+)$`)
	launchdPid   = regexp.MustCompile(`(?m)^\s*pid = ([0-9]+)$`)
	launchdExit  = regexp.MustCompile(`(?m)^\s*last exit code = (-?[0-9]+)`)
)

// Status reads `launchctl print`. A service is up while launchd says it is running; a
// schedule is up while launchd holds it, and shows the pid of a run in progress.
func (l *Launchd) Status(ctx context.Context, s *Spec) State {
	if s.Kind == "job" {
		return l.jobStatus(ctx, s)
	}
	return l.status(ctx, s)
}

// jobStatus is a job's state, and the place its timeout is kept: launchd has no limit on how
// long a run may take, so a run looked at past its timeout is booted out and has failed.
func (l *Launchd) jobStatus(ctx context.Context, s *Spec) State {
	timeout, hasTimeout := ParseDuration(s.Timeout)
	if raw, err := os.ReadFile(launchdTimedOutPath(l.Home, s)); err == nil {
		return st("failed", "Timed out after "+strings.TrimSpace(string(raw))+": Bench stopped it.", 0)
	}
	got := l.status(ctx, s)
	if got.Status != "up" || !hasTimeout || timeout <= 0 {
		return got
	}
	raw, err := os.ReadFile(launchdStartedPath(l.Home, s))
	if err != nil {
		return got
	}
	started, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(raw)))
	if err != nil || l.now().Sub(started) <= timeout {
		return got
	}
	l.Ctl.Run(ctx, "bootout", l.domain()+"/"+s.Label())
	os.WriteFile(launchdTimedOutPath(l.Home, s), []byte(s.Timeout), 0o644)
	return st("failed", "Timed out after "+s.Timeout+": Bench stopped it.", 0)
}

func (l *Launchd) status(ctx context.Context, s *Spec) State {
	out, errOut, err := l.Ctl.Run(ctx, "print", l.domain()+"/"+s.Label())
	if err != nil {
		if strings.Contains(errOut+out, "Could not find service") || strings.Contains(err.Error(), "113") {
			return st("down", "launchd does not hold "+s.Label()+".", 0)
		}
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return st("unknown", "launchctl did not answer: "+msg, 0)
	}
	state := ""
	if m := launchdState.FindStringSubmatch(out); m != nil {
		state = strings.TrimSpace(m[1])
	}
	pid := 0
	if m := launchdPid.FindStringSubmatch(out); m != nil {
		pid, _ = strconv.Atoi(m[1])
	}
	var last *int
	if m := launchdExit.FindStringSubmatch(out); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			last = &n
		}
	}
	var got State
	switch {
	case s.Kind == "job" && state == "running":
		got = st("up", "launchd job "+s.Label()+" is running.", pid)
	case s.Kind == "job" && last != nil && *last == 0:
		got = st("done", "Finished with exit code 0.", 0)
	case s.Kind == "job" && last != nil:
		got = st("failed", "Exited with code "+strconv.Itoa(*last)+".", 0)
	case s.Kind == "schedule" && pid == 0 && last != nil && *last != 0:
		got = st("failed", "The last run exited with code "+strconv.Itoa(*last)+"; launchd could not run it.", 0)
	case s.Kind == "schedule":
		detail := "launchd holds the schedule."
		if pid != 0 {
			detail = "A run is in progress (process " + strconv.Itoa(pid) + "). " + detail
		}
		got = st("up", detail, pid)
	case state == "running":
		got = st("up", "launchd job "+s.Label()+" is running.", pid)
	default:
		detail := "launchd job " + s.Label() + " is " + dash(state) + "."
		if last != nil {
			detail += " Its last exit code was " + strconv.Itoa(*last) + "."
		}
		got = st("down", detail, 0)
	}
	got.LastExit = last
	return got
}

func (l *Launchd) Logs(ctx context.Context, s *Spec, lines int, since string) (string, error) {
	return TailFile(LaunchdLogPath(l.Home, s), lines)
}

// --- the plist ---------------------------------------------------------------------------------

// Plist is the launchd agent for a part. home is the user's home folder, path is the PATH the
// part runs with (empty leaves launchd's own). It is a pure function of its arguments.
func Plist(s *Spec, home, path string) ([]byte, error) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	key := func(indent, k string) { b.WriteString(indent + "<key>" + esc(k) + "</key>\n") }
	str := func(indent, v string) { b.WriteString(indent + "<string>" + esc(v) + "</string>\n") }
	integer := func(indent string, v int) { b.WriteString(indent + "<integer>" + strconv.Itoa(v) + "</integer>\n") }
	boolean := func(indent string, v bool) {
		if v {
			b.WriteString(indent + "<true/>\n")
		} else {
			b.WriteString(indent + "<false/>\n")
		}
	}
	t := "\t"
	key(t, "Label")
	str(t, s.Label())
	key(t, "ProgramArguments")
	b.WriteString(t + "<array>\n")
	for _, a := range []string{"/bin/sh", "-lc", s.Run} {
		str(t+t, a)
	}
	b.WriteString(t + "</array>\n")
	if s.Root != "" {
		key(t, "WorkingDirectory")
		str(t, s.Root)
	}
	env := map[string]string{}
	for k, v := range s.Env {
		env[k] = v
	}
	if _, ok := env["PATH"]; !ok && path != "" {
		env["PATH"] = path
	}
	if len(env) > 0 {
		key(t, "EnvironmentVariables")
		b.WriteString(t + "<dict>\n")
		for _, k := range sortedKeys(env) {
			key(t+t, k)
			str(t+t, env[k])
		}
		b.WriteString(t + "</dict>\n")
	}
	logPath := LaunchdLogPath(home, s)
	key(t, "StandardOutPath")
	str(t, logPath)
	key(t, "StandardErrorPath")
	str(t, logPath)
	// Run once when loaded, as the systemd runner does: a part taken over from cron should not
	// wait a whole interval before its first run.
	key(t, "RunAtLoad")
	boolean(t, true)
	switch s.Kind {
	case "schedule":
		if s.Cron != "" {
			cal, err := LaunchdCalendar(s.Cron)
			if err != nil {
				return nil, fmt.Errorf("The schedule's cron expression cannot be given to launchd: %s", err)
			}
			key(t, "StartCalendarInterval")
			b.WriteString(t + "<array>\n")
			for _, d := range cal {
				b.WriteString(t + t + "<dict>\n")
				for _, f := range calendarKeys {
					if v, ok := d[f]; ok {
						key(t+t+t, f)
						integer(t+t+t, v)
					}
				}
				b.WriteString(t + t + "</dict>\n")
			}
			b.WriteString(t + "</array>\n")
		} else {
			d, ok := ParseDuration(s.Every)
			if !ok || d < time.Second {
				return nil, fmt.Errorf("The schedule has no usable every or cron.")
			}
			key(t, "StartInterval")
			integer(t, int(d/time.Second))
		}
	case "job":
		// One run when it is loaded, never started again: a job ends on its own.
		key(t, "KeepAlive")
		boolean(t, false)
	default:
		key(t, "KeepAlive")
		switch s.Restart {
		case "always":
			boolean(t, true)
		case "never":
			boolean(t, false)
		default: // on-failure: start it again only when it did not exit cleanly
			b.WriteString(t + "<dict>\n")
			key(t+t, "SuccessfulExit")
			boolean(t+t, false)
			b.WriteString(t + "</dict>\n")
		}
		if s.Restart != "never" {
			// The same pause between restarts as the systemd runner.
			key(t, "ThrottleInterval")
			integer(t, 5)
		}
	}
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String()), nil
}

func esc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

var calendarKeys = []string{"Minute", "Hour", "Day", "Weekday", "Month"}

// maxCalendar bounds how many entries one cron expression may become.
const maxCalendar = 300

// LaunchdCalendar turns a cron expression into StartCalendarInterval entries. launchd matches
// every key of one entry and any one entry of the list, so a field with several values becomes
// several entries. When both the day of the month and the weekday are given, cron runs on
// either; that becomes the day entries plus the weekday entries.
func LaunchdCalendar(expr string) ([]map[string]int, error) {
	c, err := ParseCron(expr)
	if err != nil {
		return nil, err
	}
	base := []map[string]int{{}}
	base = expand(base, "Minute", c.Minute)
	base = expand(base, "Hour", c.Hour)
	base = expand(base, "Month", c.Month)
	var out []map[string]int
	switch {
	case c.Day != nil && c.Weekday != nil:
		out = append(expand(base, "Day", c.Day), expand(base, "Weekday", c.Weekday)...)
	default:
		out = expand(expand(base, "Day", c.Day), "Weekday", c.Weekday)
	}
	if len(out) > maxCalendar {
		return nil, fmt.Errorf("it becomes %d calendar entries, more than the %d launchd is given", len(out), maxCalendar)
	}
	return out, nil
}

func expand(in []map[string]int, key string, values []int) []map[string]int {
	if values == nil {
		return in
	}
	out := make([]map[string]int, 0, len(in)*len(values))
	for _, d := range in {
		for _, v := range values {
			c := make(map[string]int, len(d)+1)
			for k, x := range d {
				c[k] = x
			}
			c[key] = v
			out = append(out, c)
		}
	}
	return out
}

// localRoot is the unit's folder when it exists on this machine, else "". A part sent to a
// worker carries the server's path, which the worker's machine usually does not have.
func localRoot(s *Spec) string {
	if s.Root == "" {
		return ""
	}
	if fi, err := os.Stat(s.Root); err != nil || !fi.IsDir() {
		return ""
	}
	return s.Root
}
