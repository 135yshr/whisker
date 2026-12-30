package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	gotypes "go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
)

// newModuleReader makes the reader of the user's module, which is at dir and
// has the module path module, for a program with the Go imports imports. The
// files of a package are found with go list in the build module, where the
// user's module is a replace; the packages it imports from outside are read
// as types, from the same loader the checker uses. Nothing is written.
//
// With an overlay, the build compiles files that are not the ones on disk, and
// the reader reads the files on disk: then no package of the module is read.
func newModuleReader(module, dir string, imports []string, target goTarget, lister gopkg.Lister, load func(string) (*gotypes.Package, error)) *goreader.Reader {
	return goreader.New(goreader.Config{
		Module:       module,
		GOARCH:       target.arch,
		GOOS:         target.os,
		GoVersion:    target.version,
		GOEXPERIMENT: target.experiment,
		Locate: func(importPath string) (goreader.Files, error) {
			if target.overlay {
				return goreader.Files{}, errors.New("the build uses an overlay (-overlay in GOFLAGS), so the files it compiles may not be the ones on disk, which are what is read")
			}
			infos, err := gopkg.Load(lister, importPath)
			if err != nil {
				return goreader.Files{}, err
			}
			info, ok := infos[importPath]
			if !ok || info.Err != "" {
				return goreader.Files{}, fmt.Errorf("cannot list %s: %s", importPath, info.Err)
			}
			// A package under a go.mod of its own is another module, whatever
			// its path says: it is type checked from its export data, and
			// none of its functions is read.
			if info.Module != module {
				return goreader.Files{}, fmt.Errorf("%w: %s is in the module %q, not in %s", goreader.ErrOtherModule, importPath, info.Module, module)
			}
			// And a package outside the directory is not the module's.
			if rel, err := filepath.Rel(dir, info.Dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return goreader.Files{}, fmt.Errorf("%s is not in the module at %s", importPath, dir)
			}
			return goreader.Files{Dir: info.Dir, Names: info.GoFiles}, nil
		},
		Std: func(importPath string) (goreader.Files, error) {
			if target.overlay {
				return goreader.Files{}, errors.New("the build uses an overlay (-overlay in GOFLAGS), so the files it compiles may not be the ones on disk, which are what is read")
			}
			infos, err := gopkg.Load(lister, importPath)
			if err != nil {
				return goreader.Files{}, err
			}
			info, ok := infos[importPath]
			// The standard library is in no module.
			if !ok || info.Err != "" || info.Module != "" || info.Dir == "" {
				return goreader.Files{}, fmt.Errorf("%s is not a package of the standard library that go list finds", importPath)
			}
			return goreader.Files{Dir: info.Dir, Names: info.GoFiles}, nil
		},
		Packages: func() ([]string, error) {
			if target.overlay {
				return nil, errors.New("the build uses an overlay (-overlay in GOFLAGS)")
			}
			// module/... leaves out the packages under testdata, and those
			// whose path starts with _ or a dot, but such a package is built
			// into the program when a package of the module, or the program,
			// imports it: so what they import is listed too.
			infos, err := gopkg.Load(lister, append([]string{"-deps", module + "/..."}, imports...)...)
			if err != nil {
				return nil, err
			}
			var paths []string
			for _, p := range slices.Sorted(maps.Keys(infos)) {
				info := infos[p]
				ours := info.Module == module || p == module || strings.HasPrefix(p, module+"/")
				if info.Err != "" && info.Dir == "" && ours {
					return nil, fmt.Errorf("cannot list %s: %s", p, info.Err)
				}
				if info.Module == module {
					paths = append(paths, p)
				}
			}
			return paths, nil
		},
		Import: load,
	})
}

// goTarget is what the reader needs to know of a build: the architecture it
// targets, "" when it cannot be told, which leaves the width of int unknown;
// and whether GOFLAGS gives it an overlay.
type goTarget struct {
	arch string
	// os is the operating system it targets.
	os      string
	overlay bool
	// version is the Go toolchain's, as go env GOVERSION says it.
	version string
	// experiment is the build's GOEXPERIMENT, which can turn the jsonv2
	// experiment off and with it the encoding/json the model follows.
	experiment string
}

// goTargetOf asks the go command about a build in dir, in the build's
// environment, with GOFLAGS as go env settles it. The values are read as JSON:
// GOFLAGS may hold a newline, which the go command takes as a separator.
func (c *Compiler) goTargetOf(dir string) goTarget {
	cmd := c.goCommand(dir, "env", "-json", "GOARCH", "GOOS", "GOFLAGS", "GOVERSION", "GOEXPERIMENT")
	var out bytes.Buffer
	cmd.Stdout = &out
	var env struct{ GOARCH, GOOS, GOFLAGS, GOVERSION, GOEXPERIMENT string }
	if err := cmd.Run(); err != nil || json.Unmarshal(out.Bytes(), &env) != nil {
		// The width of int is unknown, so nothing is read.
		return goTarget{}
	}
	return goTarget{arch: env.GOARCH, os: env.GOOS, overlay: hasOverlay(env.GOFLAGS), version: env.GOVERSION, experiment: env.GOEXPERIMENT}
}

// hasOverlay reports whether a GOFLAGS value sets -overlay, with one dash or
// two, and with or without a value. The fields are split as the go command
// splits them, so a quoted flag counts too. A value the go command could not
// split counts as one: whether it holds an overlay is not known.
func hasOverlay(goflags string) bool {
	fields, ok := splitQuoted(goflags)
	if !ok {
		return true
	}
	for _, f := range fields {
		name, _, _ := strings.Cut(strings.TrimLeft(f, "-"), "=")
		if strings.HasPrefix(f, "-") && name == "overlay" {
			return true
		}
	}
	return false
}

// splitQuoted splits s the way the go command splits GOFLAGS: fields are
// separated by spaces, and a field may be wrapped whole in single or double
// quotes, with nothing unescaped inside. ok is false for a quote left open.
func splitQuoted(s string) (fields []string, ok bool) {
	isSpace := func(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }
	for s != "" {
		for s != "" && isSpace(s[0]) {
			s = s[1:]
		}
		if s == "" {
			break
		}
		if q := s[0]; q == '"' || q == '\'' {
			end := strings.IndexByte(s[1:], q)
			if end < 0 {
				return nil, false
			}
			fields = append(fields, s[1:1+end])
			s = s[2+end:]
			continue
		}
		end := 0
		for end < len(s) && !isSpace(s[end]) {
			end++
		}
		fields = append(fields, s[:end])
		s = s[end:]
	}
	return fields, true
}
