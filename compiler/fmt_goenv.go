package compiler

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/pkg/gopkg"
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
// process's own, or the one SetEnv gave, without GOROOT (see package goenv),
// made offline while formatting.
func (c *Compiler) goCommandEnv() []string {
	env := goenv.Environ(c.environ())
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
	cmd := c.goExec(args...)
	cmd.Dir = dir
	cmd.Env = c.buildSiteEnv()
	switch {
	case c.goStderr != nil:
		cmd.Stderr = c.goStderr
	case c.offline:
		cmd.Stderr = io.Discard
	default:
		cmd.Stderr = c.errStream()
	}
	return cmd
}

// goExec is exec.Command of the go command with args. With the environment
// SetEnv gave, the go command is the one on that environment's PATH, as a
// shell started in it would find it, rather than the one on the process's.
func (c *Compiler) goExec(args ...string) *exec.Cmd {
	cmd := exec.Command("go", args...)
	if c.env == nil {
		return cmd
	}
	if path, err := lookPathIn("go", c.env); err != nil {
		cmd.Err = &exec.Error{Name: "go", Err: err}
	} else {
		cmd.Path, cmd.Err = path, nil
	}
	return cmd
}

// lookPathIn is exec.LookPath of file on the PATH of env, the last PATH
// setting of env being the one that counts. A directory of the PATH that is
// not absolute is passed over: exec.LookPath refuses what it finds there too.
func lookPathIn(file string, env []string) (string, error) {
	path := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if found, err := exec.LookPath(filepath.Join(dir, file)); err == nil {
			return found, nil
		}
	}
	return "", exec.ErrNotFound
}

// goList is gopkg.GoListEnv with the go command found as goExec finds it:
// the Lister that runs `go list -json -e` in dir, in env without GOROOT.
func (c *Compiler) goList(dir string, env []string) gopkg.Lister {
	env = goenv.Environ(env)
	return func(paths ...string) ([]byte, error) {
		cmd := c.goExec(append([]string{"list", "-json", "-e"}, paths...)...)
		cmd.Dir = dir
		cmd.Env = env
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				return nil, fmt.Errorf("%w: %s", err, msg)
			}
			return nil, err
		}
		return out, nil
	}
}
