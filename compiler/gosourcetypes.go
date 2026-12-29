package compiler

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"path/filepath"

	"github.com/135yshr/whisker/pkg/gopkg"
)

// sourceTypes reads the types of packages from their source, without the bodies
// of their functions, as go list named the files.
type sourceTypes struct {
	fset *token.FileSet
	// infos are the packages go list has named, by import path.
	infos map[string]gopkg.Info
	read  map[string]typesResult
}

func newSourceTypes() *sourceTypes {
	return &sourceTypes{fset: token.NewFileSet(), infos: map[string]gopkg.Info{}, read: map[string]typesResult{}}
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
	files := make([]*ast.File, len(info.GoFiles))
	for i, name := range info.GoFiles {
		f, err := parser.ParseFile(s.fset, filepath.Join(info.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files[i] = f
	}
	conf := gotypes.Config{
		Importer:         mappedImporter{s, info.ImportMap},
		IgnoreFuncBodies: true,
		FakeImportC:      true,
		Sizes:            gotypes.SizesFor("gc", build.Default.GOARCH),
	}
	return conf.Check(path, s.fset, files, nil)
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
