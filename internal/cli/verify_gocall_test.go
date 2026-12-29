package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// calcGo is a package of the user's module with a function that is right, and
// three with a planted bug each: a wrong comparison, an overflow, and a
// division that can be by zero.
const calcGo = `package calc

// Max is the larger of a and b.
func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// BadMax compares the wrong way round.
func BadMax(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Inc wraps past 127.
func Inc(n int8) int8 {
	return n + 1
}

// Ratio divides by whatever it is given.
func Ratio(a, b int) int {
	return a / b
}
`

// calcApp is pureGoApp with calc/calc.go.
func calcApp(t *testing.T, mainWsk string) string {
	t.Helper()
	path := pureGoApp(t, "import go \"example.com/app/calc\"\n\n"+mainWsk)
	writeGuardFile(t, filepath.Dir(path), "calc/calc.go", calcGo)
	return path
}

func verifyIn(t *testing.T, args ...string) (out, errs string, code int) {
	t.Helper()
	var o, e strings.Builder
	code = runVerify(envOf(t), args, &o, &e)
	return o.String(), e.String(), code
}

// check proves a theorem about a loop-free Go function, and writes nothing in
// the module.
func TestCheckProvesATheoremAboutAGoFunction(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := calcApp(t, "fn biggest(a Int, b Int) Int\n  ensures result >= a && result >= b\n  ensures result == a || result == b\n{\n  calc.max(a, b)\n}\n")
	before := snapshot(t, filepath.Dir(path))
	out, errs, code := checkIn(t, path)
	if code != 0 || !strings.Contains(out, "proved: biggest\n  reads Go: calc.Max (calc/calc.go:4)\n") || !strings.Contains(out, "All checks passed") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	unchanged(t, filepath.Dir(path), before)
}

// Each planted bug is a counterexample that names the Go file and line.
func TestAPlantedBugInGoIsACounterexampleAtItsLine(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	for _, c := range []struct {
		name, wsk string
		want      []string
	}{
		{"wrong comparison", "fn biggest(a Int, b Int) Int\n  ensures result >= a && result >= b\n{\n  calc.badMax(a, b)\n}\n",
			[]string{"counterexample: biggest (", "  breaks: ensures result >= a && result >= b\n", "  in Go: calc.BadMax returned at calc/calc.go:", "  reads Go: calc.BadMax (calc/calc.go:12)\n"}},
		{"overflow", "fn next(n Int) Int\n  requires n >= 0 && n <= 127\n  ensures result > n\n{\n  calc.inc(n)\n}\n",
			[]string{"counterexample: next (n = 127)\n", "  breaks: ensures result > n\n", "  in Go: calc.Inc returned at calc/calc.go:21\n", "  reads Go: calc.Inc (calc/calc.go:20)\n"}},
		{"argument out of range", "fn next(n Int) Int\n  ensures true\n{\n  calc.inc(n)\n}\n",
			[]string{"  breaks: the argument n fits in int8, the type of parameter n of calc.Inc (calc/calc.go:20)\n"}},
		{"division by zero", "fn ratio(a Int, b Int) Int\n  ensures true\n{\n  calc.ratio(a, b)\n}\n",
			[]string{"counterexample: ratio (", "b = 0)", "  breaks: the divisor at calc/calc.go:26 is not zero (in calc.Ratio)\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := calcApp(t, c.wsk)
			out, errs, code := verifyIn(t, path)
			if code != 1 {
				t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in:\n%s", w, out)
				}
			}
		})
	}
}

// The contract over a Go function the reader refuses is not proved, and
// verify -strict names the construct and its Go file and line. Untried, it
// fails.
func TestVerifyStrictDoesNotProveAGoFunctionThatIsNotRead(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := pureGoApp(t, "import go \"example.com/app/loop\"\n\nfn total(n Int) Int\n  requires n <= 1000\n  ensures result >= 0\n{\n  loop.sum(n)\n}\n")
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 0 || !strings.HasPrefix(out, "not proved: total (") {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	if !strings.Contains(out, "loop/loop.go:5: a loop whose condition is not i < a bound that does not change is not read") {
		t.Errorf("the construct and where it is should be named:\n%s", out)
	}
	if out, errs, code = verifyIn(t, "-strict", "-no-try", path); code != 1 || !strings.HasPrefix(out, "skipped: total (") {
		t.Errorf("-no-try: code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
}

// -strict proves a pure function with no contract that calls Go too: what
// would make the Go function panic is still an obligation.
func TestVerifyStrictProvesWhatAGoCallDoesWithoutAContract(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := calcApp(t, "fn ratio(a Int, b Int) Int {\n  calc.ratio(a, b)\n}\n\nfn safe(a Int) Int {\n  calc.ratio(a, 2)\n}\n")
	out, errs, code := verifyIn(t, "-strict", path)
	if code != 1 {
		t.Fatalf("code %d\nstdout:\n%s\nstderr:\n%s", code, out, errs)
	}
	for _, w := range []string{"  breaks: the divisor at calc/calc.go:26 is not zero (in calc.Ratio)\n", "proved: safe\n  reads Go: calc.Ratio (calc/calc.go:25)\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
}
