package compiler

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"maps"
	"path/filepath"
	"strings"

	"github.com/135yshr/whisker/pkg/gopkg"
)

// sourceTypes reads the types of packages from their source, without the bodies
// of their functions. The files are those the compiler is given, so that what
// cgo makes of a C constant has its type and its value.
type sourceTypes struct {
	lister gopkg.Lister
	// target is the build's, asked for when the first package is read.
	target func() goTarget
	fset   *token.FileSet
	// infos are the packages go list -compiled has named, by import path.
	infos map[string]gopkg.Info
	read  map[string]typesResult
}

func newSourceTypes(lister gopkg.Lister, target func() goTarget) *sourceTypes {
	return &sourceTypes{lister: lister, target: target, fset: token.NewFileSet(), infos: map[string]gopkg.Info{}, read: map[string]typesResult{}}
}

// load reads the package at path and all it needs.
func (s *sourceTypes) load(path string) (*gotypes.Package, error) {
	target := s.target()
	switch {
	case target.arch == "":
		return nil, errors.New("the architecture of the build is not known")
	case target.overlay:
		return nil, errors.New("the build uses an overlay (-overlay in GOFLAGS), so the files it compiles may not be the ones on disk, which are what is read")
	}
	if _, ok := s.infos[path]; !ok {
		infos, err := gopkg.Load(s.lister, "-deps", "-compiled", path)
		if err != nil {
			return nil, err
		}
		maps.Copy(s.infos, infos)
	}
	return s.Import(path)
}

// Import implements go/types.Importer.
func (s *sourceTypes) Import(path string) (*gotypes.Package, error) {
	if path == "unsafe" {
		return gotypes.Unsafe, nil
	}
	if r, ok := s.read[path]; ok {
		return r.pkg, r.err
	}
	// go list refuses a package that imports itself, and this ends on one.
	s.read[path] = typesResult{err: fmt.Errorf("%s imports itself", path)}
	pkg, err := s.check(path)
	s.read[path] = typesResult{pkg, err}
	return pkg, err
}

func (s *sourceTypes) check(path string) (*gotypes.Package, error) {
	info, ok := s.infos[path]
	if !ok {
		return nil, fmt.Errorf("go list did not name %s", path)
	}
	if info.Err != "" {
		return nil, fmt.Errorf("%s: %s", path, info.Err)
	}
	if len(info.CompiledGoFiles) == 0 {
		return nil, noFiles(path, info)
	}
	var files []*ast.File
	for _, name := range info.CompiledGoFiles {
		// The files of a package that uses cgo can be named with its assembly.
		if filepath.Ext(name) == ".s" {
			continue
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(info.Dir, name)
		}
		f, err := parser.ParseFile(s.fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	conf := gotypes.Config{
		Importer:         mappedImporter{s, info.ImportMap},
		IgnoreFuncBodies: true,
		Sizes:            gotypes.SizesFor("gc", s.target().arch),
	}
	return conf.Check(path, s.fset, files, nil)
}

// noFiles says that go list named no files of the package at path, and why, as
// far as go list said: the reason can be that of a package it needs.
func noFiles(path string, info gopkg.Info) error {
	if len(info.DepsErrs) == 0 {
		return fmt.Errorf("go list named no files of %s", path)
	}
	return fmt.Errorf("go list named no files of %s: %s", path, strings.TrimSpace(strings.Join(info.DepsErrs, "\n")))
}

// mappedImporter is an importer for the files of one package, whose imports may
// stand for other paths.
type mappedImporter struct {
	from *sourceTypes
	by   map[string]string
}

func (m mappedImporter) Import(path string) (*gotypes.Package, error) {
	if to, ok := m.by[path]; ok {
		path = to
	}
	return m.from.Import(path)
}
