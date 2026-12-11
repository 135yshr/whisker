package compiler

import (
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/135yshr/whisker/internal/goenv"
)

// offlineGoEnv is the environment the Go commands of `whisker fmt` run in, taken
// from environ. Formatting a file must not fetch modules or a toolchain, so
// what the module cache holds is all that is read:
//
//   - GOPROXY=off fetches no module from the network;
//   - GOSUMDB=off looks up no checksum: with GOPROXY=off the checksum database
//     would be asked directly for a cached module go.sum does not list;
//   - GOTOOLCHAIN=local downloads no toolchain;
//   - -mod=mod in GOFLAGS lets go.mod be settled from the cached modules. A
//     GOFLAGS the user set stays, with -mod=mod after it, where it wins.
//
// The entries come last, so they override the same names already in environ.
func offlineGoEnv(environ []string) []string {
	flags := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, "GOFLAGS="); ok {
			flags = v
		}
	}
	flags = strings.TrimSpace(flags + " -mod=mod")
	out := make([]string, 0, len(environ)+4)
	out = append(out, environ...)
	return append(out, "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOFLAGS="+flags)
}

// goCommandEnv is the environment for the Go commands the compiler starts: the
// process's own without GOROOT (see package goenv), made offline while
// formatting.
func (c *Compiler) goCommandEnv() []string {
	env := goenv.Current()
	if c.offline {
		env = offlineGoEnv(env)
	}
	return env
}

// buildSiteEnv is goCommandEnv for a Go command run in a temporary build
// directory. GOWORK=off keeps a go.work file from changing what the build
// module resolves: the build directory is its own module, and the modules it
// needs are named in its go.mod. Transpiling, which has no build directory,
// reads the packages where it is run, a go.work included.
func (c *Compiler) buildSiteEnv() []string {
	return append(c.goCommandEnv(), "GOWORK=off")
}

// goCommand makes a go command to run in dir, a temporary build directory. A
// build lets the command say what it has to on the screen; formatting is
// quiet, since a package it cannot read only means a source left as it was.
func (c *Compiler) goCommand(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = c.buildSiteEnv()
	switch {
	case c.goStderr != nil:
		cmd.Stderr = c.goStderr
	case c.offline:
		cmd.Stderr = io.Discard
	default:
		cmd.Stderr = os.Stderr
	}
	return cmd
}
