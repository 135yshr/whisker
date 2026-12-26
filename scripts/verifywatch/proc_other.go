//go:build !unix

package main

import "os/exec"

// killTree leaves cmd as it is: the watch runs on Linux.
func killTree(*exec.Cmd) {}
