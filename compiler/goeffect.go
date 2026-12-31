package compiler

import (
	"errors"
	gotypes "go/types"
	"strings"

	"github.com/135yshr/whisker/pkg/goeffect"
	"github.com/135yshr/whisker/pkg/gopkg"
)

// newEffects makes the judge of the Go functions of a build (see package
// goeffect), whose packages are those paths imports. module is the path of the
// user's module, whose files are named from its root, and those of another by
// their import path. The rest is as for newModuleReader.
func newEffects(module string, paths []string, target goTarget, lister gopkg.Lister, load func(string) (*gotypes.Package, error)) *goeffect.Analyzer {
	return goeffect.New(goeffect.Config{
		GOARCH: target.arch,
		Import: load,
		Packages: func() (map[string]goeffect.Package, error) {
			if target.overlay {
				return nil, errors.New("the build uses an overlay (-overlay in GOFLAGS), so the files it compiles may not be the ones on disk, which are what is read")
			}
			if target.arch == "" {
				return nil, errors.New("what the build is for is not known")
			}
			infos, err := gopkg.Load(lister, append([]string{"-deps"}, paths...)...)
			if err != nil {
				return nil, err
			}
			pkgs := make(map[string]goeffect.Package, len(infos))
			for path, info := range infos {
				shown := path
				if info.Module == module && module != "" {
					shown = strings.TrimPrefix(strings.TrimPrefix(path, module), "/")
				}
				pkgs[path] = goeffect.Package{Dir: info.Dir, Files: info.GoFiles, Std: info.Module == "", Cgo: info.Cgo, Assembly: info.Assembly, Headers: info.Headers, Shown: shown, Err: info.Err, GoVersion: info.GoVersion}
			}
			return pkgs, nil
		},
	})
}
