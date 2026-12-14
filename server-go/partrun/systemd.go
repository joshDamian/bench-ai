package partrun

// The systemd runner: a part is a transient user unit (`systemd-run --user`), and a schedule
// is a transient timer. A part is never a child of Bench, so a Bench restart or upgrade does
// not stop it, and the OS gives it a cgroup, a restart policy and a log.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Systemd runs parts as systemd user units.
type Systemd struct{}

func (Systemd) Name() string { return "systemd" }

// Apply makes the part run as declared. A service is restarted only when the caller decided it
// must be (a first run, a changed fingerprint, or a part that stopped). A schedule becomes a
// transient timer that repeats.
func (Systemd) Apply(ctx context.Context, s *Spec) State {
	name := s.UnitName()
	// A unit with the same name may be running from before; replacing it is deliberate.
	stopSystemd(ctx, name)
	args := []string{
		"--user",
		"--unit=" + name,
		"--property=Restart=" + systemdRestart(s.Restart),
		"--property=RestartSec=5s",
		// Never give up: a service that crashes for an hour must still be there when its cause
		// is fixed.
		"--property=StartLimitIntervalSec=0",
		"--property=TimeoutStopSec=15s",
	}
	if dir := localRoot(s); dir != "" {
		args = append(args, "--working-directory="+dir)
	}
	for _, k := range sortedKeys(s.Env) {
		args = append(args, "--setenv="+k+"="+s.Env[k])
	}
	if s.Kind == "job" {
		// One run, never restarted. RemainAfterExit keeps a run that ended well as
		// active (exited), and without --collect a failed run stays failed, so how the job
		// ended can still be read after Bench restarts.
		args = []string{"--user", "--unit=" + name,
			"--property=Restart=no", "--property=RemainAfterExit=yes", "--property=TimeoutStopSec=15s"}
		if dir := localRoot(s); dir != "" {
			args = append(args, "--working-directory="+dir)
		}
		for _, k := range sortedKeys(s.Env) {
			args = append(args, "--setenv="+k+"="+s.Env[k])
		}
		if d, ok := ParseDuration(s.Timeout); ok && d > 0 {
			args = append(args, "--property=RuntimeMaxSec="+strconv.Itoa(int(d/time.Second)))
		}
		args = append(args, "/bin/sh", "-lc", s.Run)
	} else if s.Kind == "schedule" {
		if s.Cron != "" {
			cal, err := CalendarFromCron(s.Cron)
			if err != nil {
				return st("unknown", fmt.Sprintf("The schedule's cron expression cannot be given to systemd: %s", err), 0)
			}
			args = append(args, "--on-calendar="+cal, "--timer-property=AccuracySec=1s")
		} else {
			if _, ok := ParseDuration(s.Every); !ok {
				return st("unknown", "The schedule has no usable every or cron.", 0)
			}
			// Run once right away, then every interval: a part taken over from cron should not
			// wait a whole interval before its first run.
			args = append(args, "--on-active=1s", "--on-unit-active="+s.Every, "--timer-property=AccuracySec=1s")
		}
		if d, ok := ParseDuration(s.Timeout); ok && d > 0 {
			args = append(args, "--property=RuntimeMaxSec="+strconv.Itoa(int(d/time.Second)))
		}
		args = append(args, "--collect", "/bin/sh", "-lc", s.Run)
	} else {
		args = append(args, "/bin/sh", "-lc", s.Run)
	}
	_, errOut, err := runLimited(ctx, "systemd-run", args...)
	if err != nil {
		msg := strings.TrimSpace(firstLine(errOut))
		if msg == "" {
			msg = err.Error()
		}
		if strings.Contains(errOut, "Failed to connect to bus") {
			msg = "systemd is not running for this user."
		}
		return st("unknown", "systemd-run did not start the part: "+msg, 0)
	}
	// Give systemd a moment to settle, so the status written now is the truth and not "activating".
	for i := 0; i < 20; i++ {
		got := Systemd{}.Status(ctx, s)
		if got.Status != "unknown" {
			return got
		}
		select {
		case <-ctx.Done():
			return got
		case <-time.After(100 * time.Millisecond):
		}
	}
	return Systemd{}.Status(ctx, s)
}

func (Systemd) Stop(ctx context.Context, s *Spec) State {
	stopSystemd(ctx, s.UnitName())
	return st("down", "Stopped.", 0)
}

func stopSystemd(ctx context.Context, name string) {
	for _, unit := range []string{name + ".timer", name + ".service", name} {
		runLimited(ctx, "systemctl", "--user", "stop", unit)
	}
	runLimited(ctx, "systemctl", "--user", "reset-failed", name)
}

// Status says whether the part runs. A schedule is "up" when its timer is armed. Neither reads
// the part's own logs: a promise does that.
func (Systemd) Status(ctx context.Context, s *Spec) State {
	if s.Kind == "job" {
		return systemdJobStatus(ctx, s)
	}
	name := s.UnitName()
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
		return st("unknown", "systemd is not running for this user.", 0)
	}
	switch state {
	case "active", "reloading":
		pid := 0
		if s.Kind != "schedule" {
			if v, _, e := runLimited(ctx, "systemctl", "--user", "show", "-p", "MainPID", "--value", name); e == nil {
				if n, _ := strconv.Atoi(strings.TrimSpace(v)); n > 0 {
					pid = n
				}
			}
		}
		if detail == "" {
			detail = "systemd unit " + name + " is " + state
		}
		return st("up", detail, pid)
	case "activating", "deactivating", "":
		if err != nil && err.Error() != "" && state == "" {
			return st("unknown", "systemctl did not answer: "+strings.TrimSpace(firstLine(errOut)), 0)
		}
		return st("unknown", "systemd unit "+unit+" is "+dash(state)+".", 0)
	case "failed":
		return st("down", "systemd unit "+unit+" failed.", 0)
	default:
		return st("down", "systemd unit "+unit+" is "+state+".", 0)
	}
}

func (Systemd) Logs(ctx context.Context, s *Spec, lines int, since string) (string, error) {
	if lines <= 0 {
		lines = 50
	}
	if lines > 2000 {
		lines = 2000
	}
	args := []string{"--user", "--unit=" + s.UnitName(), "--no-pager", "-o", "short-iso", "-n", strconv.Itoa(lines)}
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

// systemdJobStatus reads how a job's one run stands from systemd's own record of the unit.
func systemdJobStatus(ctx context.Context, s *Spec) State {
	name := s.UnitName()
	out, errOut, err := runLimited(ctx, "systemctl", "--user", "show", "-p", "LoadState", "-p", "ActiveState",
		"-p", "SubState", "-p", "Result", "-p", "ExecMainStatus", "-p", "ExecMainCode", "-p", "MainPID", name)
	if busDown(errOut) {
		return st("unknown", "systemd is not running for this user.", 0)
	}
	if err != nil {
		return st("unknown", "systemctl did not answer: "+strings.TrimSpace(firstLine(errOut)), 0)
	}
	props := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	code, _ := strconv.Atoi(props["ExecMainStatus"])
	pid, _ := strconv.Atoi(props["MainPID"])
	switch {
	case props["LoadState"] == "not-found":
		return st("down", "systemd does not know the unit "+name+".", 0)
	case props["ActiveState"] == "active" && props["SubState"] == "exited":
		c := code
		got := st("done", "Finished with exit code "+strconv.Itoa(code)+".", 0)
		got.LastExit = &c
		return got
	case props["ActiveState"] == "active" || props["ActiveState"] == "activating" || props["ActiveState"] == "reloading":
		return st("up", "systemd unit "+name+" is running.", pid)
	case props["ActiveState"] == "failed":
		c := code
		detail := "Exited with code " + strconv.Itoa(code) + "."
		switch props["Result"] {
		case "timeout":
			detail = "It ran longer than its timeout and was stopped."
		case "signal", "core-dump":
			detail = "It was ended by a signal (" + props["ExecMainCode"] + ", status " + strconv.Itoa(code) + ")."
		}
		got := st("failed", detail, 0)
		got.LastExit = &c
		return got
	}
	return st("down", "systemd unit "+name+" is "+dash(props["ActiveState"])+".", 0)
}
