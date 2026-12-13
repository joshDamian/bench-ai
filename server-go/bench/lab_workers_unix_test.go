//go:build !windows

package bench

import "syscall"

var syscallZero = syscall.Signal(0)
