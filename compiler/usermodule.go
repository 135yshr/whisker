package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// userModule is the Go module a .wsk file sits in: the one a program may import
// packages of with `import go`.
type userModule struct {
	path     string // the module path, from its go.mod
	dir      string // the directory holding its go.mod, absolute
	replaces []userReplace
}

// userReplace is one replace directive of the user's go.mod.
type userReplace struct {
	oldPath, oldVersion string
	newPath, newVersion string
}

// findUserModuleDir walks up from the directory of srcPath and answers the
// directory of the first go.mod it meets, or "" when there is none. The whisker
// source tree is not the user's module: it is linked by findModuleRoot, as it
// always was, so it answers "" too.
func findUserModuleDir(srcPath string) string {
	abs, err := filepath.Abs(srcPath)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(abs)
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			if isWhiskerModuleRoot(dir) {
				return ""
			}
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// importsModule reports whether any of the import paths is the module path or
// lies below it.
func importsModule(paths []string, module string) bool {
	for _, p := range paths {
		if p == module || strings.HasPrefix(p, module+"/") {
			return true
		}
	}
	return false
}

// readUserModule reads the go.mod in dir with `go mod edit -json`, which only
// reads.
func (c *Compiler) readUserModule(dir string) (*userModule, error) {
	cmd := c.goCommand(dir, "mod", "edit", "-json")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: Cannot read %s: %w", filepath.Join(dir, "go.mod"), err)
	}
	var mod struct {
		Module  struct{ Path string }
		Replace []struct {
			Old struct{ Path, Version string }
			New struct{ Path, Version string }
		}
	}
	if err := json.Unmarshal(out.Bytes(), &mod); err != nil {
		return nil, fmt.Errorf("error: Cannot read %s: %w", filepath.Join(dir, "go.mod"), err)
	}
	um := &userModule{path: mod.Module.Path, dir: dir}
	for _, r := range mod.Replace {
		um.replaces = append(um.replaces, userReplace{r.Old.Path, r.Old.Version, r.New.Path, r.New.Version})
	}
	return um, nil
}

// goModAddition is what is added to the build module's go.mod so that the
// user's module can be imported: a require, a replace to its directory, and the
// user's own replace directives, which Go does not read from a module that is
// not the main one. A directory path is made absolute against the user's
// module.
//
// A replace of the user's module itself, or of the whisker runtime when that
// is already replaced, would be a second replacement of one module, so it is
// left out.
func (um *userModule) goModAddition(skip ...string) (string, error) {
	for _, s := range []string{um.path, um.dir} {
		if strings.ContainsAny(s, "\n\r") {
			return "", fmt.Errorf("error: module path contains invalid characters")
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nrequire %s v0.0.0\n\nreplace %s => %s\n", um.path, um.path, strconv.Quote(um.dir))
	for _, r := range um.replaces {
		if r.oldPath == um.path || slices.Contains(skip, r.oldPath) {
			continue
		}
		target := r.newPath
		if r.newVersion == "" {
			if !filepath.IsAbs(target) {
				target = filepath.Join(um.dir, filepath.FromSlash(target))
			}
			target = strconv.Quote(target)
		}
		old := r.oldPath
		if r.oldVersion != "" {
			old += " " + r.oldVersion
		}
		if r.newVersion != "" {
			target += " " + r.newVersion
		}
		fmt.Fprintf(&b, "replace %s => %s\n", old, target)
	}
	return b.String(), nil
}

// goWorkNear answers the go.work file found in dir or above it, or "".
func goWorkNear(dir string) string {
	for {
		path := filepath.Join(dir, "go.work")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// withGoWorkNote adds to a failed build in the user's module a word on go.work
// when one exists above the module: it is not read, so what it names has to
// be reached with replace in go.mod.
func (s *buildSite) withGoWorkNote(err error) error {
	if err == nil || s == nil || s.userDir == "" {
		return err
	}
	work := goWorkNear(s.userDir)
	if work == "" {
		return err
	}
	return fmt.Errorf("%w\nnote: %s exists, but go.work is not read; point at the modules this one needs with replace in go.mod", err, work)
}
