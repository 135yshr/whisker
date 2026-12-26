//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// killTree makes a canceled cmd end with all it started: whisker's z3 would
// go on otherwise, and take the processor from what is timed next.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
