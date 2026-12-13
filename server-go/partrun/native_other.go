//go:build !unix

package partrun

import "os/exec"

// The native runner needs process groups. On a machine without them it starts the command
// but cannot stop what the command started, and cannot find a part again after a restart.

func newGroup(cmd *exec.Cmd) {}

func alive(pid, pgid int) bool { return false }

func groupAlive(pgid int) bool { return false }

func signalGroup(pgid int, kill bool) {}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}
