package compiler

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/suggest"
)

// A Go function that never returns ends at the steps a run has, and its
// claims are said not to have been tried. A run the limit on time stops leaves
// the rest of the claims of that function unrun.
// Not parallel: shortens runTime, which every run of the package reads.
func TestTrySuggestionsStopsAFunctionThatHangs(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": "package lib\n\nfunc Spin(n int) int {\n\tfor {\n\t}\n}\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := []byte("import go \"example.com/app/lib\"\n\n" +
		"fn spins(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n\n" +
		"fn spinsAgain(n Int) Int\n  ensures result == n\n{\n  lib.spin(n)\n}\n")
	try := func() *ContractTrials {
		t.Helper()
		got, err := New(nil).TrySuggestions(Suggestions{Path: filepath.Join(dir, "s.wsk"), Source: src, Groups: [][]string{{"spins", "spinsAgain"}}, Seed: 1, Count: 200})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if trial := try().Trials["spins"]; trial.Cases != 0 || trial.Slow == 0 {
		t.Errorf("by the steps: %+v", trial)
	}

	old := runTime
	runTime = time.Millisecond
	defer func() { runTime = old }()
	got := try()
	if got.Interrupted["spins"] == nil || got.Interrupted["spinsAgain"] != got.Interrupted["spins"] {
		t.Errorf("by the time limit: interrupted %v, trials %v", got.Interrupted, got.Trials)
	}
}

// Methods are listed with their type's name, a value of the type is made by a
// function of the package, and what cannot be made says so.
// Not parallel: it reads the package with the go command.
func TestGoFunctionsListsMethodsAndMakers(t *testing.T) {
	short.Skip(t)
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"lib/lib.go": `package lib

type Version struct{ parts string }

func MustParse(s string) *Version       { return &Version{s} }
func Parse(s string) (*Version, error)  { return &Version{s}, nil }
func (v *Version) String() string       { return v.parts }
func (v *Version) LessThan(o *Version) bool { return v.parts < o.parts }

type Opaque struct{ n int }

func (o Opaque) Size() int { return o.n }
`,
		"lib/lib_test.go": "package lib\n\nvar sample = \"1.0.0-rc\"\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := New(nil).GoFunctions(filepath.Join(dir, "s.wsk"), "example.com/app/lib")
	if err != nil {
		t.Fatal(err)
	}
	if got := pkg.Makers["Version"].Name; got != "Parse" {
		t.Errorf("the maker is %q", got)
	}
	left := map[string]suggest.Reason{}
	for _, f := range pkg.Funcs {
		left[f.Key()] = f.LeftOut
	}
	for key, want := range map[string]suggest.Reason{"Version.LessThan": "", "Version.String": "", "Opaque.Size": suggest.NoMaker} {
		if got, ok := left[key]; !ok || got != want {
			t.Errorf("%s: listed %v, left out for %q", key, ok, got)
		}
	}
	if !slices.Contains(pkg.Literals, "1.0.0-rc") {
		t.Errorf("literals %q", pkg.Literals)
	}
}
