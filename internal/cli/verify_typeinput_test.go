package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// nilAtGo breaks on one number, which no generated input is.
const nilAtGo = `package lib

type S struct{ X int }

func Make(n int) *S {
	if n == 918273645 {
		return nil
	}
	return &S{X: n}
}

func GetX(p *S) int { return p.X }
`

// An input that could not be shown to be one a program can make is still kept,
// so that a run of the function can decide it.
func TestTheInputOfAnUnknownWithAClauseParameterIsRun(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+rangeType+
		"\nfn read(r Range, n Int) Int\n  ensures true\n{\n  lib.getX(lib.make(n))\n}\n\nprint(read(Range(1, 2), 1))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", nilAtGo)
	out, errs, code := verifyIn(t, path)
	if code != 1 || !strings.Contains(out, "counterexample: read (") || !strings.Contains(out, "n = 918273645") {
		t.Errorf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// Such an input whose arguments cannot be made, since one breaks a clause of
// its type, is no counterexample: nothing gives the function that value.
func TestAnInputThatBreaksATypesClauseIsNoCounterexample(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	// The function never reads r, so the solver's r is any pair, and it
	// prefers two zeros, which break lo < hi.
	const strict = "type Range struct { lo Int, hi Int }\n  requires lo < hi\n"
	for name, src := range map[string]string{
		"a function": strict + "\nfn read(r Range, n Int) Int\n  ensures true\n{\n  lib.getX(lib.make(n))\n}\n",
		"a property": strict + "\nfn propRead(r Range, n Int) {\n  assert(lib.getX(lib.make(n)) == n)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := goApp(t, "import go \"example.com/app/lib\"\n\n"+src)
			writeGuardFile(t, filepath.Dir(path), "lib/lib.go", nilAtGo)
			out, errs, _ := verifyIn(t, path)
			if !strings.Contains(out, "unknown: ") || strings.Contains(out, "counterexample: read") ||
				strings.Contains(out, "counterexample: property") {
				t.Errorf("stdout:\n%s\nstderr:\n%s", out, errs)
			}
		})
	}
}

// A body that breaks the same clause on arguments that can be made is a
// counterexample all the same.
func TestABodyThatBreaksTheClauseOfItsParametersTypeIsACounterexample(t *testing.T) {
	t.Parallel()
	needZ3(t)
	// What g returns is taken from its contract, since its body is not
	// expanded, so the solver's input is one only a run can confirm.
	out, _ := verifyFile(t, dialect.Whisker, rangeType+
		"fn g(n Int) Int\n  ensures result == n\n{\n  _ := toString([n])\n  n\n}\n"+
		"fn flip(r Range) Range { Range(g(r.hi), r.lo) }\n")
	if !strings.Contains(out, "counterexample: flip (r = Range(") || !strings.Contains(out, "Range requires lo <= hi") {
		t.Errorf("got:\n%s", out)
	}
}
