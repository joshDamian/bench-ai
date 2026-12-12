package bench

// The runners: how a part is started on a machine (docs/SYSTEMS.md section 5). A runner is a
// small plugin with one contract: Apply, Stop, Status, Logs. Phase 2 ships the systemd runner
// for this server. The launchd and native runners come in phase 5.
//
// A part is never a child of Bench. It is handed to the machine's init system, so a Bench
// restart or upgrade does not stop a trading service, and the OS gives it a cgroup, a restart
// policy and a log.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// PartSpec is everything a runner needs for one part. It is built from the manifest and the
// project's folder, and its fingerprint says whether the manifest changed.
type PartSpec struct {
	UnitKey, UnitID, Slug, Name, Kind string
	Run, Root, Restart, Every, Cron   string
	Fingerprint                       string
}

// unitName is the systemd unit name for the part: stable, and derived from names a person can
// read. It is also how a part is found again after Bench restarts.
func (s *PartSpec) unitName() string {
	name := "bench-" + s.Slug + "-" + s.Name
	out := make([]rune, 0, len(name))
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == ':' {
			out = append(out, c)
		} else {
			out = append(out, '-')
		}
	}
	return string(out)
}

// PartRunner runs parts of one kind on one machine.
type PartRunner interface {
	Name() string
	Apply(ctx context.Context, s *PartSpec) *Obj
	Stop(ctx context.Context, s *PartSpec) *Obj
	Status(ctx context.Context, s *PartSpec) *Obj
	Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error)
}

// --- systemd ---------------------------------------------------------------------------------

type systemdRunner struct{}

func newSystemdRunner() PartRunner { return systemdRunner{} }

func (systemdRunner) Name() string { return "systemd" }

// Apply makes the part run as declared. A service is restarted only when the caller decided it
// must be (the supervisor calls Apply for a first run, a changed fingerprint, or a part that
// stopped). A schedule becomes a transient timer that repeats.
func (systemdRunner) Apply(ctx context.Context, s *PartSpec) *Obj {
	name := s.unitName()
	// A unit with the same name may be running from before; replacing it is deliberate.
	stopSystemd(ctx, name)
	args := []string{
		"--user",
		"--unit=" + name,
		"--working-directory=" + s.Root,
		"--property=Restart=" + systemdRestart(s.Restart),
		"--property=RestartSec=5s",
		// Never give up: a service that crashes for an hour must still be there when its cause
		// is fixed.
		"--property=StartLimitIntervalSec=0",
		"--property=TimeoutStopSec=15s",
	}
	if s.Kind == "schedule" {
		if s.Cron != "" {
			cal, err := calendarFromCron(s.Cron)
			if err != nil {
				return partState("unknown", fmt.Sprintf("The schedule's cron expression cannot be given to systemd: %s", err), nil)
			}
			args = append(args, "--on-calendar="+cal, "--timer-property=AccuracySec=1s")
		} else {
			if _, ok := parseUnitDuration(s.Every); !ok {
				return partState("unknown", "The schedule has no usable every or cron.", nil)
			}
			// Run once right away, then every interval: a part taken over from cron should not
			// wait a whole interval before its first run.
			args = append(args, "--on-active=1s", "--on-unit-active="+s.Every, "--timer-property=AccuracySec=1s")
		}
		args = append(args, "--collect", "/bin/sh", "-lc", s.Run)
	} else {
		args = append(args, "/bin/sh", "-lc", s.Run)
	}
	out, errOut, err := runLimited(ctx, "systemd-run", args...)
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(errOut, "Failed to connect to bus") {
			msg = "systemd is not running for this user."
		}
		return partState("unknown", "systemd-run did not start the part: "+msg, nil)
	}
	_ = out
	// Give systemd a moment to settle, so the status written now is the truth and not "activating".
	for i := 0; i < 20; i++ {
		st := systemdRunner{}.Status(ctx, s)
		if st.Str("status") != "unknown" {
			return st
		}
		select {
		case <-ctx.Done():
			return st
		case <-time.After(100 * time.Millisecond):
		}
	}
	return systemdRunner{}.Status(ctx, s)
}

func (systemdRunner) Stop(ctx context.Context, s *PartSpec) *Obj {
	stopSystemd(ctx, s.unitName())
	return partState("down", "Stopped.", nil)
}

func stopSystemd(ctx context.Context, name string) {
	for _, unit := range []string{name + ".timer", name + ".service", name} {
		runLimited(ctx, "systemctl", "--user", "stop", unit)
	}
	runLimited(ctx, "systemctl", "--user", "reset-failed", name)
}

// Status says whether the part runs. A schedule is "up" when its timer is armed. Neither reads
// the part's own logs: a promise does that.
func (systemdRunner) Status(ctx context.Context, s *PartSpec) *Obj {
	name := s.unitName()
	unit := name
	detail := ""
	if s.Kind == "schedule" {
		unit = name + ".timer"
		detail = "The timer is armed."
	}
	out, errOut, err := runLimited(ctx, "systemctl", "--user", "is-active", unit)
	state := strings.TrimSpace(firstLine(out))
	if err != nil && state == "" {
		state = strings.TrimSpace(firstLine(errOut))
	}
	if busDown(errOut) {
		return partState("unknown", "systemd is not running for this user.", nil)
	}
	switch state {
	case "active", "reloading":
		var pid any
		if s.Kind != "schedule" {
			if v, _, e := runLimited(ctx, "systemctl", "--user", "show", "-p", "MainPID", "--value", name); e == nil {
				if n, _ := strconv.Atoi(strings.TrimSpace(v)); n > 0 {
					pid = float64(n)
				}
			}
		}
		if detail == "" {
			detail = "systemd unit " + name + " is " + state
		}
		return partState("up", detail, pid)
	case "activating", "deactivating", "":
		if err != nil && err.Error() != "" && state == "" {
			return partState("unknown", "systemctl did not answer: "+strings.TrimSpace(firstLine(errOut)), nil)
		}
		return partState("unknown", "systemd unit "+unit+" is "+dash(state)+".", nil)
	case "failed":
		return partState("down", "systemd unit "+unit+" failed.", nil)
	default:
		return partState("down", "systemd unit "+unit+" is "+state+".", nil)
	}
}

func (systemdRunner) Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error) {
	if lines <= 0 {
		lines = 50
	}
	if lines > 2000 {
		lines = 2000
	}
	args := []string{"--user", "--unit=" + s.unitName(), "--no-pager", "-o", "short-iso", "-n", strconv.Itoa(lines)}
	if since != "" {
		args = append(args, "--since", since)
	}
	out, errOut, err := runLimited(ctx, "journalctl", args...)
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return out, nil
}

func systemdRestart(restart string) string {
	switch restart {
	case "always":
		return "always"
	case "never":
		return "no"
	}
	return "on-failure"
}

func busDown(errText string) bool {
	return strings.Contains(errText, "Failed to connect to bus") ||
		strings.Contains(errText, "System has not been booted") ||
		strings.Contains(errText, "No medium found")
}

// partState is the one shape every part's observed state has.
func partState(status, detail string, pid any) *Obj {
	return O("status", status, "detail", detail, "pid", pid, "since", "", "checked_at", isoNow())
}

// --- cron to a systemd calendar ---------------------------------------------------------------

// calendarFromCron turns a five-field cron expression into the systemd calendar syntax. The
// common forms are translated exactly: *, a number, a range, a list, a range with a step, and
// */step. A field that cannot be translated is an error, never a guess.
func calendarFromCron(expr string) (string, error) {
	f := strings.Fields(expr)
	if len(f) != 5 {
		return "", fmt.Errorf("expected 5 fields, found %d", len(f))
	}
	minute, err := calendarField(f[0], 0, 59, 1, false)
	if err != nil {
		return "", fmt.Errorf("minute: %s", err)
	}
	hour, err := calendarField(f[1], 0, 23, 1, false)
	if err != nil {
		return "", fmt.Errorf("hour: %s", err)
	}
	dom, err := calendarField(f[2], 1, 31, 1, false)
	if err != nil {
		return "", fmt.Errorf("day of month: %s", err)
	}
	month, err := calendarField(f[3], 1, 12, 1, false)
	if err != nil {
		return "", fmt.Errorf("month: %s", err)
	}
	dow, err := calendarField(f[4], 0, 7, 1, true)
	if err != nil {
		return "", fmt.Errorf("weekday: %s", err)
	}
	date := "*-*-*"
	if month != "*" || dom != "*" {
		date = "*-" + month + "-" + dom
	}
	clock := hour + ":" + minute + ":00"
	if dow != "*" {
		return dow + " " + date + " " + clock, nil
	}
	return date + " " + clock, nil
}

// calendarField translates one cron field. A step or range is written with `..` and `/`, as
// systemd expects. Cron counts weekdays from Sunday 0 (and also 7); systemd names them.
func calendarField(field string, min, max, stepCheck int, weekday bool) (string, error) {
	_ = stepCheck
	parts := strings.Split(field, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", fmt.Errorf("empty value")
		}
		if part == "*" {
			out = append(out, "*")
			continue
		}
		step := 1
		if i := strings.IndexByte(part, '/'); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n < 1 {
				return "", fmt.Errorf("bad step in %q", part)
			}
			step = n
			part = part[:i]
			if part == "" {
				return "", fmt.Errorf("bad step in %q", field)
			}
		}
		lo, hi := 0, 0
		star := false
		switch {
		case part == "*":
			lo, hi, star = min, max, true
		case strings.Contains(part, "-"):
			ab := strings.SplitN(part, "-", 2)
			a, e1 := strconv.Atoi(ab[0])
			b, e2 := strconv.Atoi(ab[1])
			if e1 != nil || e2 != nil {
				return "", fmt.Errorf("bad range in %q", part)
			}
			lo, hi = a, b
		default:
			n, err := strconv.Atoi(part)
			if err != nil {
				return "", fmt.Errorf("bad number in %q", part)
			}
			lo, hi = n, n
		}
		if lo < min || hi > max || lo > hi {
			return "", fmt.Errorf("%q is outside %d to %d", part, min, max)
		}
		if step != 1 && lo == hi {
			return "", fmt.Errorf("a step needs a range or *: %q", field)
		}
		if weekday {
			names, err := weekdayNames(lo, hi, step)
			if err != nil {
				return "", err
			}
			out = append(out, strings.Join(names, ","))
			continue
		}
		text := fmt.Sprintf("%02d", lo)
		if star && step != 1 {
			// A */3 step is every three from the start, written 00/3.
			text += "/" + strconv.Itoa(step)
		} else if lo != hi {
			text += ".." + fmt.Sprintf("%02d", hi)
			if step != 1 {
				text += "/" + strconv.Itoa(step)
			}
		} else if step != 1 {
			text += "/" + strconv.Itoa(step)
		}
		out = append(out, text)
	}
	return strings.Join(out, ","), nil
}

var weekdayName = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func weekdayNames(lo, hi, step int) ([]string, error) {
	if hi == 7 {
		hi = 0
	}
	// A range that crosses Sunday (5-0) is written as two ranges by systemd's own syntax.
	if lo > hi {
		if lo > 7 || hi > 6 {
			return nil, fmt.Errorf("bad weekday range")
		}
	}
	var out []string
	if lo <= hi {
		for d := lo; d <= hi; d += step {
			out = append(out, weekdayName[d%7])
		}
		return out, nil
	}
	// Fri-Sun and the like: systemd takes one range, so name each day.
	for d := lo; d <= 7; d++ {
		if (d-lo)%step != 0 {
			continue
		}
		out = append(out, weekdayName[d%7])
	}
	return out, nil
}

// --- a runner for tests -----------------------------------------------------------------------

// fakeRunner records what it was asked to do. It is never used by the server.
type fakeRunner struct {
	applied    map[string]*PartSpec
	count      map[string]int
	stopped    map[string]bool
	status     map[string]string
	logs       string
	applyState string // when set, Apply answers with it instead of up
	applyNote  string
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{applied: map[string]*PartSpec{}, count: map[string]int{}, stopped: map[string]bool{}, status: map[string]string{}}
}

func (f *fakeRunner) Name() string { return "fake" }

func (f *fakeRunner) Apply(ctx context.Context, s *PartSpec) *Obj {
	f.applied[s.unitName()] = s
	f.count[s.unitName()]++
	f.stopped[s.unitName()] = false
	if f.applyState != "" && f.applyState != "up" {
		f.status[s.unitName()] = f.applyState
		return partState(f.applyState, f.applyNote, nil)
	}
	f.status[s.unitName()] = "up"
	return partState("up", "Started by the fake runner.", nil)
}

func (f *fakeRunner) Stop(ctx context.Context, s *PartSpec) *Obj {
	f.stopped[s.unitName()] = true
	f.status[s.unitName()] = "down"
	return partState("down", "Stopped by the fake runner.", nil)
}

func (f *fakeRunner) Status(ctx context.Context, s *PartSpec) *Obj {
	status := f.status[s.unitName()]
	if status == "" {
		status = "down"
	}
	return partState(status, "The fake runner says "+status+".", nil)
}

func (f *fakeRunner) Logs(ctx context.Context, s *PartSpec, lines int, since string) (string, error) {
	return f.logs, nil
}
