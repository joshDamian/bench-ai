//go:build unix

package partrun

import (
	"errors"
	"os/exec"
	"syscall"
)

// newGroup makes the command the leader of its own process group, so a stop reaches every
// process the part started, and a signal to the worker's terminal does not reach the part.
func newGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// alive says whether pid still runs as the leader of group pgid. A pid that the OS gave to
// another program since has another group, so it is not mistaken for the part.
func alive(pid, pgid int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	g, err := syscall.Getpgid(pid)
	if err != nil {
		return false
	}
	return pgid <= 0 || g == pgid
}

// groupAlive says whether any process of the group is left.
func groupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func signalGroup(pgid int, kill bool) {
	if pgid <= 0 {
		return
	}
	sig := syscall.SIGTERM
	if kill {
		sig = syscall.SIGKILL
	}
	syscall.Kill(-pgid, sig)
}

// exitCode is how a run ended: its exit status, or 128 plus the signal that ended it, as a
// shell reports it. -1 means it could not be told.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	return -1
}
