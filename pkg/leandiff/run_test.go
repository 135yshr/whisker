package leandiff

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/whisker"
	"github.com/135yshr/whisker/runtime/rt"
)

// runGoLib holds a loop inside a loop with only a condition, one of which
// stops the program on an index, and a loop that does not end where its
// argument is negative.
const runGoLib = `package lib

func Sum(n int) int {
	n %= 10
	s := 0
	for n > 0 {
		for i := range n {
			s += i
		}
		if n == 7 {
			var xs []int
			return xs[n]
		}
		n--
	}
	return s
}

func Spin(n int) int {
	for n != 0 {
		for n > 0 {
			n--
		}
	}
	return n
}
`

// exportedGo is exported of a program that imports lib, a package holding
// runGoLib.
func exportedGo(t *testing.T, src string) (*leanprove.File, []leanexport.Def) {
	t.Helper()
	res := exportedLib(t, runGoLib, src)
	f, err := leanprove.Read(res.Source)
	if err != nil {
		t.Fatal(err)
	}
	return f, res.Defs
}

// exportedLib is what export lean writes of a program that imports lib, a
// package holding libGo.
func exportedLib(t *testing.T, libGo, src string) *leanexport.Result {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	root := t.TempDir()
	src = "import go \"example.com/app/lib\"\n\n" + src
	for name, text := range map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n", "lib/lib.go": libGo, "main.wsk": src,
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "main.wsk")
	prog, perrs := whisker.Parse(src, path)
	if len(perrs) > 0 {
		t.Fatalf("parse: %v", perrs)
	}
	c := compiler.New(nil)
	gp, release, err := c.GoPackages(prog, path)
	if err != nil {
		t.Fatalf("go packages: %v", err)
	}
	t.Cleanup(release)
	info, cerrs := checker.New(checker.WithGoPackages(gp), checker.WithGoMemberErrors()).Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	res := leanexport.Export(prog, info, leanexport.Options{Theorems: true})
	if len(res.Skipped) > 0 {
		t.Fatalf("skipped: %v", res.Skipped)
	}
	return res
}

// sumRun answers as the program compiled does: what Sum of runGoLib gives.
func sumRun(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
	out := make([]Outcome, len(cases))
	for i, c := range cases {
		n := c[0].(*rt.Int).Val % 10
		if n >= 7 {
			out[i] = Outcome{Stopped: true, Kind: "index", Message: "error: index out of range"}
			continue
		}
		s := int64(0)
		for ; n > 0; n-- {
			s += n * (n - 1) / 2
		}
		out[i] = Outcome{Value: strconv.FormatInt(s, 10)}
	}
	return out, nil
}

// A definition of a Run is compared with Go as the others are: what it gives,
// and what stops it. An input it does not end on is reported as one Lean did
// not evaluate in time.
func TestARunIsComparedWithGo(t *testing.T) {
	t.Parallel()
	eval := needLean(t)
	f, defs := exportedGo(t, "fn sum(n Int) Int\n  requires n < 40\n  ensures true\n{\n  lib.sum(n)\n}\n")
	rep, err := Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 40, Run: sumRun, Eval: eval})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Failed() || !strings.Contains(rep.Summary(), "lib.Sum on ") || !strings.Contains(rep.Summary(), "sum on ") {
		t.Errorf("%s\n%v", rep.Summary(), rep.Problems())
	}

	f, defs = exportedGo(t, "fn spin(n Int) Int\n  ensures true\n{\n  lib.spin(n)\n}\n")
	zero := func(_ *leanexport.Def, cases [][]rt.Value) ([]Outcome, error) {
		out := make([]Outcome, len(cases))
		for i := range cases {
			out[i] = Outcome{Value: "0"}
		}
		return out, nil
	}
	rep, err = Compare(context.Background(), Config{File: f, Defs: defs, Seed: 5, Count: 40, Run: zero, Eval: eval, PerInput: stuckAfter})
	if err != nil {
		t.Fatal(err)
	}
	if p := rep.Problems(); len(p) != 1 || !strings.HasPrefix(p[0], "not evaluated by Lean: lib.Spin ") || !strings.Contains(p[0], "did not end within 3s") {
		t.Errorf("problems %q", p)
	}
}
