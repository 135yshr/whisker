package compiler

import (
	"errors"
	gotypes "go/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/gopkg"
)

// hostTarget is a build for the machine the tests run on.
func hostTarget() goTarget { return goTarget{arch: runtime.GOARCH} }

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
	load := newTypesLoader(gopkg.GoList(""), hostTarget)
	later := &exportLoader{lister: gopkg.GoList(""), files: map[string]string{}, source: newSourceTypes(gopkg.GoList(""), hostTarget), imp: laterExport{}}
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

// unsafe is known without export data, so to have read it says nothing of how
// the next package can be read.
func TestUnsafeFirstStillLeavesSource(t *testing.T) {
	t.Parallel()
	l := &exportLoader{lister: gopkg.GoList(""), files: map[string]string{}, source: newSourceTypes(gopkg.GoList(""), hostTarget), imp: laterExceptUnsafe{}}
	for _, path := range []string{"unsafe", "strings"} {
		if _, err := l.load(path); err != nil {
			t.Fatal(err)
		}
	}
}

type laterExceptUnsafe struct{ laterExport }

func (i laterExceptUnsafe) Import(path string) (*gotypes.Package, error) {
	if path == "unsafe" {
		return gotypes.Unsafe, nil
	}
	return i.laterExport.Import(path)
}

// What is read from source is what the build compiles: the constants of C, and
// the sizes of the architecture built for. With an overlay it cannot be told.
func TestTypesFromSourceAreTheBuilds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/c\n\ngo 1.27\n",
		"c.go":   "package c\n\n// #define ANSWER 42\nimport \"C\"\n\nconst Answer = C.ANSWER\n",
		"w/w.go": "package w\n\nimport \"unsafe\"\n\nconst Word = unsafe.Sizeof(uintptr(0))\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	constant := func(target goTarget, path, name string) string {
		t.Helper()
		pkg, err := newSourceTypes(gopkg.GoList(dir), func() goTarget { return target }).load(path)
		if err != nil {
			t.Fatal(err)
		}
		return pkg.Scope().Lookup(name).(*gotypes.Const).Val().String()
	}
	if got := constant(goTarget{arch: "386"}, "example.com/c/w", "Word"); got != "4" {
		t.Errorf("a word of 386 is %s bytes", got)
	}
	if got := constant(goTarget{arch: "amd64"}, "example.com/c/w", "Word"); got != "8" {
		t.Errorf("a word of amd64 is %s bytes", got)
	}
	for _, target := range []goTarget{{}, {arch: "amd64", overlay: true}} {
		if _, err := newSourceTypes(gopkg.GoList(dir), func() goTarget { return target }).load("example.com/c/w"); err == nil {
			t.Errorf("%+v: read", target)
		}
	}
	if out, err := buildTrivialCgo(t); err != nil {
		// The runners of GitHub have a C compiler: a skip there would hide
		// that the job set up a wrong one.
		if os.Getenv("GITHUB_ACTIONS") == "true" && runtime.GOOS == "darwin" {
			t.Fatalf("cgo does not build here: %v\n%s", err, out)
		}
		t.Skipf("cgo cannot build a package here: %v\n%s", err, out)
	}
	if got := constant(hostTarget(), "example.com/c", "Answer"); got != "42" {
		t.Errorf("the constant of C is %s", got)
	}
}

// buildTrivialCgo builds a package that only imports C, which says whether cgo
// works here: CGO_ENABLED says only that it is asked for.
func buildTrivialCgo(t *testing.T) ([]byte, error) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/trivial\n\ngo 1.27\n",
		"t.go":   "package trivial\n\nimport \"C\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "build", ".")
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

// go list leaves a package that uses cgo without files, and without a word of
// its own, when a package it needs does not build: the reason is that one's.
func TestNoFilesSaysWhatStoppedGoList(t *testing.T) {
	t.Parallel()
	lister := func(...string) ([]byte, error) {
		return []byte(`{"ImportPath":"runtime/cgo","Error":{"Err":"# runtime/cgo\nno stdio.h\n"}}
{"ImportPath":"example.com/c","DepsErrors":[{"Err":"# runtime/cgo\nno stdio.h\n"}]}`), nil
	}
	_, err := newSourceTypes(lister, hostTarget).load("example.com/c")
	want := "go list named no files of example.com/c: # runtime/cgo\nno stdio.h"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
}
