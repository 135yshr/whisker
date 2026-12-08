// Package goenv is the environment whisker starts the go command in.
//
// The go command works out where its own standard library and compiler are
// from where its executable lives, unless GOROOT says otherwise. A GOROOT set by
// hand outlives the installation it was written for: after an upgrade it names
// the old one, and the go command on PATH then runs a compiler of another
// version, which refuses with "compile: version ... does not match go tool
// version ...". The same happens when several Go installations sit side by side
// and GOROOT names one that is not first on PATH.
//
// So GOROOT is not passed on. Without it the go command always pairs with its
// own tools, whichever Go is first on PATH and however many are installed. A
// toolchain the go command switches to (GOTOOLCHAIN) is still found: the go
// command sets GOROOT itself for the toolchain it starts.
package goenv

import (
	"os"
	"strings"
)

// Environ is environ without GOROOT, for a go command to start in.
func Environ(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); isGoroot(name) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Current is the process's own environment without GOROOT.
func Current() []string { return Environ(os.Environ()) }
