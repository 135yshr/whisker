package compiler

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
)

// GoSnapshot is what a build of a program reads of the Go the user writes, as
// it was at one time: the files of the module the program sits in, and of each
// module its go.mod replaces with a local directory. A module from the module
// cache does not change, and go.work is not read.
type GoSnapshot struct {
	// module is the path of the module the program sits in, as its go.mod had
	// it.
	module string
	// replaced are the modules its go.mod replaces with a local directory.
	replaced []string
	roots    []string
	files    map[string]goFileState
}

// goFileState is a file as it was: what is in it, and when it was written, so
// that an edit taken back again is seen too.
type goFileState struct {
	sum     [sha256.Size]byte
	written int64
}

// SnapshotGoSources takes a snapshot of the Go sources of the program at
// srcPath. A program in no Go module has none. The snapshot answered with an
// error says only whether a program imports the module (see ImportedBy).
func (c *Compiler) SnapshotGoSources(srcPath string) (*GoSnapshot, error) {
	dir := findUserModuleDir(srcPath)
	if dir == "" {
		return &GoSnapshot{}, nil
	}
	s := &GoSnapshot{roots: []string{dir}}
	if text, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil {
		s.module = modulePath(string(text))
	}
	tmp, err := os.MkdirTemp("", "whisker-snapshot-*")
	if err != nil {
		return s, fmt.Errorf("error: Cannot create a directory to read go.mod in: %w", err)
	}
	defer os.RemoveAll(tmp)
	um, err := c.readUserModule(tmp, dir)
	if err != nil {
		return s, err
	}
	for _, r := range um.replaces {
		if r.newVersion != "" {
			continue
		}
		s.replaced = append(s.replaced, r.oldPath)
		root := filepath.FromSlash(r.newPath)
		if !filepath.IsAbs(root) {
			root = filepath.Join(dir, root)
		}
		if !slices.Contains(s.roots, root) {
			s.roots = append(s.roots, root)
		}
	}
	s.files, err = readGoSources(s.roots)
	return s, err
}

// resolved is dir with no link in its path, or dir as it is when it cannot be
// read. The files under a root are named from this path, and so has to be the
// root they are named against.
func resolved(dir string) string {
	if to, err := filepath.EvalSymlinks(dir); err == nil {
		return to
	}
	return dir
}

// ImportedBy says whether prog, the program the snapshot was taken for, imports
// a package of the module it sat in then, or of a module that one replaced with
// a local directory: what is in the snapshot is then built into it.
func (s *GoSnapshot) ImportedBy(prog *ast.Program) bool {
	paths := goImportPaths(prog)
	return s.module != "" && slices.ContainsFunc(append([]string{s.module}, s.replaced...), func(m string) bool {
		return importsModule(paths, m)
	})
}

// Changed answers the files that are not as they were when the snapshot was
// taken, added, removed or written again, each as a path from the program's
// module, in order.
func (s *GoSnapshot) Changed() ([]string, error) {
	if len(s.roots) == 0 {
		return nil, nil
	}
	now, err := readGoSources(s.roots)
	if err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for path, was := range s.files {
		if is, ok := now[path]; !ok || is != was {
			changed[path] = true
		}
	}
	for path := range now {
		if _, ok := s.files[path]; !ok {
			changed[path] = true
		}
	}
	var out []string
	for _, path := range slices.Sorted(maps.Keys(changed)) {
		if rel, err := filepath.Rel(resolved(s.roots[0]), path); err == nil {
			path = filepath.ToSlash(rel)
		}
		out = append(out, path)
	}
	return out, nil
}

// readGoSources reads the files a build reads under each of roots. A module
// inside one, which is built only when it is a root of its own, is left out. A
// directory Go passes over is not: a package in it is built when it is imported.
// A root that is not there holds none, and what is gone or is a link that leads
// nowhere is passed over: the rest is read all the same.
func readGoSources(roots []string) (map[string]goFileState, error) {
	files := map[string]goFileState{}
	add := func(path string) error {
		data, err := addFile(files, path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".go") {
			return addEmbedded(files, filepath.Dir(path), data)
		}
		return nil
	}
	for _, root := range roots {
		// Resolved at each read: a link pointed elsewhere since the snapshot
		// holds other files.
		root = resolved(root)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return unlessGone(err)
			}
			name := d.Name()
			if d.IsDir() {
				if path == root {
					return nil
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); name == ".git" || err == nil {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if info, err := os.Stat(path); err == nil && info.IsDir() {
					return addLinked(path, add)
				}
			}
			if isHidden(name) || !isBuildInput(name) {
				return nil
			}
			return add(path)
		})
		if err != nil {
			return nil, fmt.Errorf("error: Cannot read the Go sources in %s: %w", root, err)
		}
	}
	return files, nil
}

// addFile adds the file at path, unless it is gone or no regular file, and
// answers what is in it.
func addFile(files map[string]goFileState, path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, unlessGone(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, unlessGone(err)
	}
	files[path] = goFileState{sum: sha256.Sum256(data), written: info.ModTime().UnixNano()}
	return data, nil
}

// unlessGone is err, or nil when it says that a file is not there.
func unlessGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// addLinked adds the files of the package in dir, a symbolic link to a
// directory. What is in the directories under it is not looked for: the link
// may lead anywhere.
func addLinked(dir string, add func(string) error) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return unlessGone(err)
	}
	for _, e := range entries {
		if e.IsDir() || isHidden(e.Name()) || !isBuildInput(e.Name()) {
			continue
		}
		if err := add(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// isHidden says whether Go passes over a file of this name, and over a
// directory of it unless something imports the package in it.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// isBuildInput says whether go build may read a file of this name in a
// package's directory, or for the module.
func isBuildInput(name string) bool {
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	switch filepath.Ext(name) {
	case ".go", ".s", ".S", ".sx", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx",
		".m", ".f", ".F", ".for", ".f90", ".swig", ".swigcxx", ".syso":
		return true
	}
	return name == "go.mod" || name == "go.sum" || name == "modules.txt"
}

// embedPatterns reads the patterns of a go:embed line as Go does: words, or Go
// strings, which may hold spaces. What follows a string that does not end is
// left out, as go build refuses the line.
func embedPatterns(line string) []string {
	var patterns []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
		if line[0] == '"' || line[0] == '`' {
			quoted, err := strconv.QuotedPrefix(line)
			if err != nil {
				break
			}
			pattern, err := strconv.Unquote(quoted)
			if err != nil {
				break
			}
			patterns, line = append(patterns, pattern), line[len(quoted):]
			continue
		}
		end := strings.IndexFunc(line, unicode.IsSpace)
		if end < 0 {
			end = len(line)
		}
		patterns, line = append(patterns, line[:end]), line[end:]
	}
	return patterns
}

// addEmbedded adds the files the go:embed lines of src, a Go file in dir,
// name: what is in them is built into the program.
func addEmbedded(files map[string]goFileState, dir string, src []byte) error {
	for line := range strings.SplitSeq(string(src), "\n") {
		patterns, ok := strings.CutPrefix(strings.TrimSpace(line), "//go:embed")
		if !ok || patterns == strings.TrimSpace(patterns) {
			continue // not the directive, which a space or a tab follows
		}
		for _, written := range embedPatterns(patterns) {
			pattern, all := strings.CutPrefix(written, "all:")
			matches, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
			if err != nil {
				continue // a pattern go build refuses too
			}
			for _, match := range matches {
				err := filepath.WalkDir(match, func(path string, d fs.DirEntry, err error) error {
					if err != nil {
						return unlessGone(err)
					}
					// Of a directory, what is hidden is embedded with all: alone;
					// what the pattern itself matches always is.
					if path != match && !all && isHidden(d.Name()) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					if d.IsDir() {
						return nil
					}
					_, err = addFile(files, path)
					return err
				})
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}
