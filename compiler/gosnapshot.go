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
)

// GoSnapshot is what a build of a program reads of the Go the user writes, as
// it was at one time: the files of the module the program sits in, and of each
// module its go.mod replaces with a local directory. A module from the module
// cache does not change, and go.work is not read.
type GoSnapshot struct {
	roots []string
	files map[string]goFileState
}

// goFileState is a file as it was: what is in it, and when it was written, so
// that an edit taken back again is seen too.
type goFileState struct {
	sum     [sha256.Size]byte
	written int64
}

// SnapshotGoSources takes a snapshot of the Go sources of the program at
// srcPath. A program in no Go module has none.
func (c *Compiler) SnapshotGoSources(srcPath string) (*GoSnapshot, error) {
	dir := findUserModuleDir(srcPath)
	if dir == "" {
		return &GoSnapshot{}, nil
	}
	tmp, err := os.MkdirTemp("", "whisker-snapshot-*")
	if err != nil {
		return nil, fmt.Errorf("error: Cannot create a directory to read go.mod in: %w", err)
	}
	defer os.RemoveAll(tmp)
	um, err := c.readUserModule(tmp, dir)
	if err != nil {
		return nil, err
	}
	s := &GoSnapshot{roots: []string{dir}}
	for _, r := range um.replaces {
		if r.newVersion != "" {
			continue
		}
		root := filepath.FromSlash(r.newPath)
		if !filepath.IsAbs(root) {
			root = filepath.Join(dir, root)
		}
		if !slices.Contains(s.roots, root) {
			s.roots = append(s.roots, root)
		}
	}
	s.files, err = readGoSources(s.roots)
	if err != nil {
		return nil, err
	}
	return s, nil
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
		if rel, err := filepath.Rel(s.roots[0], path); err == nil {
			path = filepath.ToSlash(rel)
		}
		out = append(out, path)
	}
	return out, nil
}

// readGoSources reads the files a build reads under each of roots. A module
// inside one, which is built only when it is a root of its own, is left out.
// A root that is not there holds none.
func readGoSources(roots []string) (map[string]goFileState, error) {
	files := map[string]goFileState{}
	add := func(path string) error {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = goFileState{sum: sha256.Sum256(data), written: info.ModTime().UnixNano()}
		if strings.HasSuffix(path, ".go") {
			return addEmbedded(files, filepath.Dir(path), data)
		}
		return nil
	}
	for _, root := range roots {
		if resolved, err := filepath.EvalSymlinks(root); err == nil && resolved != root {
			root = resolved
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			hidden := strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
			if d.IsDir() {
				if path == root {
					return nil
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); hidden || err == nil {
					return filepath.SkipDir
				}
				return nil
			}
			if hidden || !isBuildInput(name) {
				return nil
			}
			return add(path)
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("error: Cannot read the Go sources in %s: %w", root, err)
		}
	}
	return files, nil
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
		patterns, ok := strings.CutPrefix(strings.TrimSpace(line), "//go:embed ")
		if !ok {
			continue
		}
		for _, pattern := range embedPatterns(patterns) {
			matches, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(pattern, "all:"))))
			if err != nil {
				continue // a pattern go build refuses too
			}
			for _, match := range matches {
				err := filepath.WalkDir(match, func(path string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					info, err := os.Stat(path)
					if err != nil || !info.Mode().IsRegular() {
						return err
					}
					data, err := os.ReadFile(path)
					if err != nil {
						return err
					}
					files[path] = goFileState{sum: sha256.Sum256(data), written: info.ModTime().UnixNano()}
					return nil
				})
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}
