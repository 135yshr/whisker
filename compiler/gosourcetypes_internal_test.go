package compiler

import (
	"errors"
	gotypes "go/types"
	"regexp"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/gopkg"
)

// laterExport is an importer that meets export data of a later version of Go,
// as go/importer does.
type laterExport struct{}

func (laterExport) Import(path string) (*gotypes.Package, error) {
	panic(`cannot decode "` + path + `", export data version 99 is greater than maximum supported version 4`)
}

// A whisker built with a Go older than the one on the PATH reads the same types
// from source as it does from export data it knows.
func TestTypesOfALaterGoAreReadFromSource(t *testing.T) {
	t.Parallel()
	load := newTypesLoader(gopkg.GoList(""))
	later := &exportLoader{lister: gopkg.GoList(""), files: map[string]string{}, source: newSourceTypes(), imp: laterExport{}}
	unnamed := regexp.MustCompile(`#rv\d+ `)
	// net and os/user use cgo, and net/http imports vendored packages.
	for _, path := range []string{"net/http", "os/user", "net", "encoding/json", "slices", "time", "math", "unsafe"} {
		want, err := load(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := later.load(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range want.Scope().Names() {
			o := want.Scope().Lookup(name)
			if !o.Exported() {
				continue
			}
			say := func(o gotypes.Object) string {
				if o == nil {
					return "nothing"
				}
				s := gotypes.ObjectString(o, nil)
				if n, ok := o.Type().(*gotypes.Named); ok {
					set := gotypes.NewMethodSet(gotypes.NewPointer(n))
					for m := range set.Methods() {
						if m.Obj().Exported() {
							s += "\n" + m.Obj().Name() + " " + gotypes.TypeString(m.Type(), nil)
						}
					}
				}
				// Some export data names the results that have no name.
				return unnamed.ReplaceAllString(s, "")
			}
			if w, g := say(o), say(got.Scope().Lookup(name)); w != g {
				t.Errorf("%s.%s: from source\n%s\nfrom export data\n%s", path, name, g, w)
			}
		}
	}
	if !later.fromSource {
		t.Error("nothing was read from source")
	}
	if _, err := later.load("example.invalid/nope"); err == nil || strings.Contains(err.Error(), "version") {
		t.Errorf("a package that is not there: %v", err)
	}
	if _, err := importExport(laterExport{}, "fmt"); !errors.Is(err, errExportVersion) {
		t.Errorf("got %v", err)
	}
}
