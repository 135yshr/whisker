package verify_test

import (
	"os"
	"os/exec"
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
	if _, err := exec.LookPath("go"); err != nil {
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
	run, err := verify.BuildGoRunner(goBuildAt(root), funcs)
	if err != nil {
		t.Fatal(err)
	}
	return z3, funcs, run
}

// goBuildAt builds in the module at root, with no network.
func goBuildAt(root string) verify.GoBuild {
	return verify.GoBuild{Dir: root, Go: func(dir string, args ...string) *exec.Cmd {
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
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": diffLib}, "lib.Max", "lib.Div", "lib.Shl", "lib.Check", "lib.Both")
	for _, f := range funcs {
		m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
		if err != nil {
			t.Fatalf("%s: %v", f.Qualified, err)
		}
		if m != nil {
			t.Errorf("%v", m)
		}
	}
	if len(funcs) != 6 || funcs[1].Name != "bigger" {
		t.Errorf("read %d functions", len(funcs))
	}
}

// The comparison program runs what Go does: a division by zero, a negative
// shift and a call of panic each stop it the way they stop Go.
func TestTheComparisonProgramRunsGo(t *testing.T) {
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

// A Go function that differs from its model is found, the input it differs on
// made as small as it still differs on, and the seed said.
func TestAMismatchIsShrunkAndNamesTheSeed(t *testing.T) {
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
	want := "lib.Div (lib/lib.go:14) differs from its model on a = 11, b = 1: Go returns 111, the model returns 11 (seed 42)"
	if m.Error() != want {
		t.Errorf("got  %s\nwant %s", m.Error(), want)
	}
}
