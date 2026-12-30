package verify_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
)

// goDiffModule writes the files into a module, reads the functions named, and
// builds the comparison program for them. It skips without z3 or go.
func goDiffModule(t *testing.T, files map[string]string, names ...string) (string, []*goreader.Func, *verify.GoRunner) {
	t.Helper()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	if _, err = exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root, r := goModuleAt(t, files, runtime.GOARCH)
	var funcs []*goreader.Func
	for _, n := range names {
		path, name, _ := strings.Cut(n, ".")
		f, rej := r.Read(goModule+"/"+path, name)
		if rej != nil {
			t.Fatalf("%s: %v", n, rej)
		}
		funcs = append(funcs, f)
		funcs = append(funcs, f.Reached()...)
	}
	run, err := verify.BuildGoRunner(goBuildAt(t, root), funcs)
	if err != nil {
		t.Fatal(err)
	}
	return z3, funcs, run
}

// goBuildAt is a build module of its own, as a check makes one, that requires
// the module at root: the place the comparison program is built from, with
// no network.
func goBuildAt(t *testing.T, root string) verify.GoBuild {
	t.Helper()
	site := t.TempDir()
	mod := fmt.Sprintf("module %s/whisker_build\n\ngo 1.27\n\nrequire %s v0.0.0\n\nreplace %s => %q\n", goModule, goModule, goModule, root)
	if err := os.WriteFile(filepath.Join(site, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	return verify.GoBuild{Dir: site, Go: func(dir string, args ...string) *exec.Cmd {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOTOOLCHAIN=local")
		return cmd
	}}
}

const diffLib = `package lib

type small int8

func Max(a, b int) int {
	if bigger(small(a), small(b)) {
		return a
	}
	return b
}

func bigger(a, b small) bool { return a > b }

func Div(a, b int) int { return a / b }

func Shl(n int16, k int) int16 { return n << k }

func Check(n uint8) uint8 {
	if n > 200 {
		panic("too big")
	}
	return n + 100
}

func Both(a int32, ok bool) (int32, bool) { return -a, !ok }
`

// A Go function and its model agree on every input: what it returns, how it
// wraps, and how it panics. An unexported function, of an unexported type, is
// compared too.
func TestAGoFunctionAgreesWithItsModel(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": diffLib}, "lib.Max", "lib.Div", "lib.Shl", "lib.Check", "lib.Both")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
	if len(funcs) != 6 || funcs[1].Name != "bigger" {
		t.Errorf("read %d functions", len(funcs))
	}
}

// A string of many different characters takes z3 no more steps to evaluate a
// model on than it is given: the inputs of this seed hold one that took it
// nine times as many.
func TestAModelOfALoopOverALongStringIsEvaluated(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../internal/cli/testdata/password/password.go")
	if err != nil {
		t.Fatal(err)
	}
	z3, funcs, run := goDiffModule(t, map[string]string{"password/password.go": string(src)}, "password.NewPassword")
	m, err := verify.DiffGo(funcs[0], run, z3, 1798312407469841589, verify.DefaultGoCases)
	if err != nil || m != nil {
		t.Errorf("mismatch %v, error %v", m, err)
	}
}

// The comparison program runs what Go does: a division by zero, a negative
// shift and a call of panic each stop it the way they stop Go.
func TestTheComparisonProgramRunsGo(t *testing.T) {
	t.Parallel()
	_, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": diffLib}, "lib.Div", "lib.Shl", "lib.Check", "lib.Both")
	for _, c := range []struct {
		f    *goreader.Func
		args []rt.Value
		want string
	}{
		{funcs[0], []rt.Value{rt.NewInt(7), rt.NewInt(2)}, "returns 3"},
		{funcs[0], []rt.Value{rt.NewInt(7), rt.NewInt(0)}, "panics: runtime error: integer divide by zero"},
		{funcs[1], []rt.Value{rt.NewInt(1), rt.NewInt(15)}, "returns -32768"},
		{funcs[1], []rt.Value{rt.NewInt(1), rt.NewInt(-1)}, "panics: runtime error: negative shift amount"},
		{funcs[2], []rt.Value{rt.NewInt(201)}, "panics: too big"},
		{funcs[2], []rt.Value{rt.NewInt(200)}, "returns 44"},
		{funcs[3], []rt.Value{rt.NewInt(-2147483648), rt.NewBool(true)}, "returns (-2147483648, false)"},
	} {
		out, err := run.Run(c.f, [][]rt.Value{c.args})
		if err != nil {
			t.Fatal(err)
		}
		if out[0].String() != c.want {
			t.Errorf("%s%v: got %q, want %q", c.f.Qualified, c.args, out[0], c.want)
		}
	}
}

// lyingRun is Go with a bug planted in what it returns: one more than Go does
// when the first argument is past 10.
type lyingRun struct{ run verify.GoRun }

func (l lyingRun) Run(f *goreader.Func, cases [][]rt.Value) ([]verify.GoOutcome, error) {
	out, err := l.run.Run(f, cases)
	if err != nil {
		return nil, err
	}
	for i, c := range cases {
		if n, ok := c[0].(*rt.Int); ok && n.Val > 10 && out[i].Panic == "" {
			out[i].Results[0] += "1"
		}
	}
	return out, nil
}

// A function behind an internal boundary deeper than the module's root, and
// one behind another boundary beside it, are run too: the comparison program
// is built where Go lets it import them.
func TestAGoFunctionBehindAnInternalBoundaryIsCompared(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"calc/calc.go":                   "package calc\n\nimport \"" + goModule + "/calc/internal/helper\"\n\nfunc Twice(a int8) int8 { return helper.Double(a) }\n",
		"calc/internal/helper/helper.go": "package helper\n\nfunc Double(a int8) int8 { return a + a }\n",
		"other/internal/deep/deep.go":    "package deep\n\nfunc Neg(a int16) int16 { return -a }\n",
		"plain/plain.go":                 "package plain\n\nfunc Inc(a uint8) uint8 { return a + 1 }\n",
	}
	z3, funcs, run := goDiffModule(t, files, "calc.Twice", "other/internal/deep.Neg", "plain.Inc")
	if len(funcs) != 4 {
		t.Fatalf("read %d functions", len(funcs))
	}
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// The table the comparison program reads a package's functions from is given
// a name the package does not declare, and does not rest on the names any or
// string, which a package may declare for itself.
func TestAPackageThatDeclaresTheTableNameIsCompared(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go":   diffLib,
		"lib/names.go": "package lib\n\ntype any int\n\ntype string int\n\nvar WhiskerGoDiffFuncs any = 1\n\nconst WhiskerGoDiffFuncs1 = 2\n",
		// The table of the errors is named after it.
		"lib/errs.go": "package lib\n\nimport \"errors\"\n\nvar ErrNone = errors.New(\"none\")\n\nconst WhiskerGoDiffFuncs2Errors = 3\n\nfunc NotZero(n int) error {\n\tif n == 0 {\n\t\treturn ErrNone\n\t}\n\treturn nil\n}\n",
	}
	z3, funcs, run := goDiffModule(t, files, "lib.Max", "lib.NotZero")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// An import a file takes without a name of its own is named for the package it
// imports, which need not be the last element of its path: the table is not
// named for it either.
func TestAPackageThatImportsAPackageNamedForTheTableIsCompared(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"lib/lib.go": diffLib,
		"lib/uses.go": "package lib\n\nimport \"" + goModule + "/dep\"\n\n" +
			"func one() int { return WhiskerGoDiffFuncs.One() }\n",
		"dep/dep.go": "package WhiskerGoDiffFuncs\n\nfunc One() int { return 1 }\n",
	}
	z3, funcs, run := goDiffModule(t, files, "lib.Max")
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// The comparison program's module path is one no module the build's go.mod
// requires or replaces has, as it is one no directory has: a package the
// program builds may import a package of that module.
func TestTheComparisonProgramTakesAModulePathNoModuleHas(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	if _, err = exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	// The program for a package behind calc's boundary would take
	// calc/whiskergodiff, then calc/whiskergodiff1: each is a module the
	// build requires, kept elsewhere, and the package imports from both.
	helper := "package helper\n\nimport (\n\t\"" + goModule + "/calc/whiskergodiff/util\"\n\tutil1 \"" + goModule + "/calc/whiskergodiff1/util\"\n)\n\n" +
		"func Double(a int8) int8 { return a + a }\n\nfunc ones() int { return util.One() + util1.One() }\n"
	const util = "package util\n\nfunc One() int { return 1 }\n"
	elems := []string{"whiskergodiff", "whiskergodiff1"}
	files := map[string]string{"calc/internal/helper/helper.go": helper}
	for _, elem := range elems {
		files["calc/"+elem+"/go.mod"] = "module " + goModule + "/calc/" + elem + "\n\ngo 1.27\n"
		files["calc/"+elem+"/util/util.go"] = util
	}
	root, r := goModuleAt(t, files, runtime.GOARCH)
	f, rej := r.Read(goModule+"/calc/internal/helper", "Double")
	if rej != nil {
		t.Fatal(rej)
	}
	b := goBuildAt(t, root)
	gomod, err := os.ReadFile(filepath.Join(b.Dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(gomod)
	// Once the package is read, the modules are moved out of the module's
	// directory: no directory there has their names.
	for _, elem := range elems {
		path := goModule + "/calc/" + elem
		dir := filepath.Join(t.TempDir(), elem)
		if err = os.Rename(filepath.Join(root, "calc", elem), dir); err != nil {
			t.Fatal(err)
		}
		text += fmt.Sprintf("\nrequire %s v0.0.0\n\nreplace %s => %q\n", path, path, dir)
	}
	if err = os.WriteFile(filepath.Join(b.Dir, "go.mod"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	run, err := verify.BuildGoRunner(b, []*goreader.Func{f})
	if err != nil {
		t.Fatal(err)
	}
	m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
	if err != nil || m != nil {
		t.Errorf("mismatch %v, error %v", m, err)
	}
}

// A package whose directory has a tab in its name is compared as any other.
func TestAGoFunctionInADirectoryWithATabIsCompared(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not allow a tab in the name of a directory")
	}
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	if _, err = exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root, r := goModuleAt(t, map[string]string{"lib/lib.go": diffLib}, runtime.GOARCH)
	f, rej := r.Read(goModule+"/lib", "Div")
	if rej != nil {
		t.Fatal(rej)
	}
	// The module is moved once the function is read: the build takes it from
	// a directory with a tab in its name.
	moved := filepath.Join(t.TempDir(), "with"+"\t"+"tab")
	if err = os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	run, err := verify.BuildGoRunner(goBuildAt(t, moved), []*goreader.Func{f})
	if err != nil {
		t.Fatal(err)
	}
	m, err := verify.DiffGo(f, run, z3, 3, verify.DefaultGoCases)
	if err != nil || m != nil {
		t.Errorf("mismatch %v, error %v", m, err)
	}
}

// A Go function that differs from its model is found, the input it differs on
// made as small as it still differs on, and the seed said.
func TestAMismatchIsShrunkAndNamesTheSeed(t *testing.T) {
	t.Parallel()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": diffLib}, "lib.Div")
	m, err := verify.DiffGo(funcs[0], lyingRun{run}, z3, 42, verify.DefaultGoCases)
	if err != nil {
		t.Fatal(err)
	}
	if m == nil {
		t.Fatal("the planted bug was not found")
	}
	if m.Input != "a = 11, b = 1" || m.Seed != 42 || m.Go != "returns 111" || m.Model != "returns 11" {
		t.Fatalf("%+v", m)
	}
	want := "lib.Div (lib/lib.go:14) on a = 11, b = 1: Go returns 111, the model returns 11 (seed 42)"
	if m.String() != want {
		t.Errorf("got  %s\nwant %s", m.String(), want)
	}
}

// A struct whose fields repeat a value is written by the solver with let, to
// share it: the model's result is read through the let, and agrees with Go.
func TestAStructTheSolverWritesWithLetAgreesWithGo(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\ntype A struct{ X, Y int }\n\ntype B struct{ L, R A }\n\ntype C struct{ L, R B }\n\ntype D struct{ L, R C }\n\n" +
		"func Build(n int) D {\n\ta := A{X: n, Y: n + 1}\n\tb := B{L: a, R: a}\n\tc := C{L: b, R: b}\n\treturn D{L: c, R: c}\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": lib}, "lib.Build")
	m, err := verify.DiffGo(funcs[0], run, z3, 7, 10)
	if err != nil {
		t.Fatal(err)
	}
	if m != nil {
		t.Errorf("%v", m)
	}
}
