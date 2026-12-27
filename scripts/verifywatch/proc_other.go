//go:build !unix

package main

import (
	"os/exec"
	"strconv"
)

// killTree makes a canceled cmd end with all it started, on Windows: whisker's
// z3 would go on otherwise, and take the processor from what is asked next.
func killTree(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}
