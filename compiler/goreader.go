package compiler

import (
	"fmt"
	gotypes "go/types"
	"path/filepath"
	"strings"

	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
)

// newModuleReader makes the reader of the user's module, which is at dir and
// has the module path module. The files of a package are found with go list in
// the build module, where the user's module is a replace; the packages it
// imports from outside are read as types, from the same loader the checker
// uses. Nothing is written.
func newModuleReader(module, dir string, lister gopkg.Lister, load func(string) (*gotypes.Package, error)) *goreader.Reader {
	return goreader.New(goreader.Config{
		Module: module,
		Locate: func(importPath string) (goreader.Files, error) {
			infos, err := gopkg.Load(lister, importPath)
			if err != nil {
				return goreader.Files{}, err
			}
			info, ok := infos[importPath]
			if !ok || info.Err != "" {
				return goreader.Files{}, fmt.Errorf("cannot list %s: %s", importPath, info.Err)
			}
			// A package under a go.mod of its own is another module.
			if rel, err := filepath.Rel(dir, info.Dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return goreader.Files{}, fmt.Errorf("%s is not in the module at %s", importPath, dir)
			}
			return goreader.Files{Dir: info.Dir, Names: info.GoFiles}, nil
		},
		Import: load,
	})
}
