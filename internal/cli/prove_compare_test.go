package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/internal/short"
	"github.com/135yshr/whisker/pkg/leandiff"
	"github.com/135yshr/whisker/pkg/leanprove"
)

// countingAI answers with proof and counts how many times it was asked.
func countingAI(proof string) (ai leanprove.AI, calls *int) {
	calls = new(int)
	ai = func(context.Context, string) (string, error) {
		*calls++
		return proof, nil
	}
	return ai, calls
}

// withPlant has the Lean model changed by plant before it is compared, for
// one test: a model with a bug the export never writes.
func withPlant(t *testing.T, plant func(string) string) {
	t.Helper()
	setEnv(t).plant = plant
}

// replaced is a plant that replaces old with with in the model, once, and
// fails the test when the model has no old.
func replaced(t *testing.T, old, with string) func(string) string {
	return func(src string) string {
		if !strings.Contains(src, old) {
			t.Errorf("no %q in the model:\n%s", old, src)
		}
		return strings.Replace(src, old, with, 1)
	}
}

// [AC1, AC5] Before the AI is asked, each definition is evaluated in Lean and
// run in Go on the inputs of the seed given, edges first; with no difference
// prove goes on as before, and says how many inputs each was compared on.
func TestProveComparesTheModelWithGoBeforeAskingTheAI(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	ai, calls := countingAI(halfProof)
	withAI(t, ai)
	setenv(t, "WHISKER_PROP_COUNT", "40")
	out, errOut, code := proveFile(t, "fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n", "-tries=1", "-seed", "5")
	if code != 0 || *calls != 1 || !strings.Contains(out, "theorem half_ensures_1") {
		t.Fatalf("code %d after %d calls:\n%s", code, *calls, errOut)
	}
	// y > 0 refuses the edges 0 and -1 of y and the half of the rest that
	// is not above 0: those are not compared.
	compared := strings.Index(errOut, "compared with Go: half on ")
	asked := strings.Index(errOut, "asking the AI")
	if compared < 0 || asked < compared || !strings.Contains(errOut, " of 40 inputs (") ||
		!strings.Contains(errOut, " refused by its requires) (seed 5)\n") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// [AC2] A model that differs from Go on some input stops prove with status 1
// before the AI is asked: the report names the function and where it is, the
// smallest input it differs on, what each gave, and the seed, as verify does.
func TestProveStopsWhereTheModelDiffersFromGo(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	ai, calls := countingAI("### proof scale_ensures_1\nsimp\n")
	withAI(t, ai)
	// The planted bug: Lean's scale gives x where Go's gives x * 10.
	withPlant(t, replaced(t, "pure (x * 10)", "pure x"))
	setenv(t, "WHISKER_PROP_COUNT", "50")
	src := "fn scale(x Int) Int\n  ensures true\n{\n  if x > 10 { x * 10 } else { x }\n}\n"
	out, errOut, code := proveFile(t, src, "-seed=5")
	if code != 1 || out != "" || *calls != 0 {
		t.Fatalf("code %d, stdout %q, %d calls:\n%s", code, out, *calls, errOut)
	}
	// Shrinking goes toward 0 by halves, and 11 is the smallest x on which
	// the two differ.
	if !strings.Contains(errOut, "error: The Lean model does not do what the program does, so no proof is asked for:\n") ||
		!strings.Contains(errOut, "  differs from Go: scale (") ||
		!strings.Contains(errOut, "f.wsk:1) on x = 11: Go returns 110, Lean returns 11 (seed 5)\n") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

// [AC3] Where the program stops on a defect, the model must give .error of
// the same kind: a model that says .overflow where Go divides by zero
// differs, and so does one that returns there.
func TestProveHoldsTheModelToTheDefectGoStopsOn(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "fn inverse(y Int) Int\n  ensures true\n{\n  100 / y\n}\n"
	for _, c := range []struct {
		name, old, new, want string
	}{
		{"another kind", "then .error .divByZero", "then .error .overflow",
			"on y = 0: Go stops with .divByZero (Division by zero), Lean gives .error .overflow (seed 3)\n"},
		{"a value", "then .error .divByZero", "then pure 0",
			"on y = 0: Go stops with .divByZero (Division by zero), Lean returns 0 (seed 3)\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ai, calls := countingAI("")
			withAI(t, ai)
			withPlant(t, replaced(t, c.old, c.new))
			setenv(t, "WHISKER_PROP_COUNT", "10")
			_, errOut, code := proveFile(t, src, "-seed", "3")
			if code != 1 || *calls != 0 || !strings.Contains(errOut, "  differs from Go: inverse (") || !strings.Contains(errOut, c.want) {
				t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut)
			}
		})
	}
}

// The model of a Float division stops where the run does, on 0.0 and on -0.0
// (#256): zeros are among the inputs drawn, and none differs. A model that gives
// IEEE 754's infinity there does.
func TestProveComparesAFloatDividedByZero(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	src := "fn inverse(x Float) Float\n  ensures true\n{\n  1.0 / x\n}\n"
	for _, c := range []struct {
		name   string
		plant  bool
		want   string
		differ bool
	}{
		{"as written", false, "compared with Go: inverse on 50 inputs (seed 3)\n", false},
		{"a model that does not stop", true, "Go stops with .divByZero (Division by zero), Lean returns ", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ai, _ := countingAI("")
			withAI(t, ai)
			if c.plant {
				withPlant(t, replaced(t, "then .error .divByZero", "then pure ()"))
			}
			setenv(t, "WHISKER_PROP_COUNT", "50")
			_, errOut, _ := proveFile(t, src, "-seed", "3")
			if !strings.Contains(errOut, c.want) || strings.Contains(errOut, "differs from Go: inverse") != c.differ {
				t.Errorf("stderr:\n%s", errOut)
			}
		})
	}
}

// [AC4] A definition Lean does not evaluate on an input in the time it is
// given is not passed: prove stops with status 1 and names it and the input.
// Lean would count for days, so that prove ends at all shows that it was stopped:
// how long prove takes in all is the machine's, and is not held to anything. Where
// Lean is not stopped, the -timeout of go test ends the test.
func TestProveStopsWhereLeanDoesNotEvaluateInTime(t *testing.T) {
	// Not parallel: gives Lean 2s an input, which the inputs that end can take under the load of other tests.
	short.Skip(t)
	ai, calls := countingAI("")
	withAI(t, ai)
	setEnv(t).perInput = 2 * time.Second
	// On n = 1, the third edge, Lean counts to two thousand million million first.
	withPlant(t, replaced(t, "def big (n : Int) : Int := n",
		"def big (n : Int) : Int := if n == 1 then Id.run do\n    let mut a : Nat := 0\n    for i in [0:2000000000000000] do\n      a := a + i\n    return n + (a - a)\n  else n"))
	setenv(t, "WHISKER_PROP_COUNT", "10")
	_, errOut, code := proveFile(t, "fn big(n Int) Int\n  ensures true\n{\n  n\n}\n", "-seed", "1")
	if code != 1 || *calls != 0 || !strings.Contains(errOut, "  not evaluated by Lean: big (") ||
		!strings.Contains(errOut, "on n = 1 did not end within 2s, so it is not compared with Go (seed 1)\n") {
		t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut)
	}
}

// [AC1, AC2] A Go function the file writes is run compiled on the inputs
// verify draws for it, and held to its model as a Whisker function is: a
// model of lib.Clamp that gives lo where Go gives hi differs, and the report
// names it as verify names a Go function, with its file and line.
func TestProveHoldsTheModelOfAGoFunctionToGo(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn clamp(x Int) Int\n  requires x >= 0 && x < 1000\n  ensures result >= 10 && result <= 20\n{\n  lib.clamp(x, 10, 20)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Clamp(x, lo, hi int32) int32 {\n\tif x < lo {\n\t\treturn lo\n\t}\n\tif x > hi {\n\t\treturn hi\n\t}\n\treturn x\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "30")

	// As it is, the model agrees with Go. The two runs read the program and
	// write nothing beside it: they run side by side.
	t.Run("the model agrees", func(t *testing.T) {
		t.Parallel()
		agreeing, agreed := countingAI("")
		withAI(t, agreeing)
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "9", "-tries", "1"}, io.Discard, &errOut)
		if code != 1 || *agreed != 1 || !strings.Contains(errOut.String(), "compared with Go: lib.Clamp on 30 inputs, clamp on ") {
			t.Fatalf("code %d, %d calls:\n%s", code, *agreed, errOut.String())
		}
	})

	// With hi turned to lo, it does not, and the AI is not asked.
	t.Run("a model with a bug", func(t *testing.T) {
		t.Parallel()
		ai, calls := countingAI("")
		withAI(t, ai)
		withPlant(t, replaced(t, "    if x > hi then\n      hi\n", "    if x > hi then\n      lo\n"))
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "9"}, io.Discard, &errOut)
		if code != 1 || *calls != 0 || !strings.Contains(errOut.String(), "  differs from Go: lib.Clamp (lib/lib.go:3) on x = ") ||
			!strings.Contains(errOut.String(), " (seed 9)\n") {
			t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut.String())
		}
	})
}

// Go slices a []rune past its length where it has room, and there the model
// gives .error .index: such an input is left out, and prove goes on.
func TestProveLeavesOutASliceIntoGosSpareRoom(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn head(s String) String\n  ensures true\n{\n  lib.head(s)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Head(s string) string {\n\tr := []rune(s)\n\treturn string(r[0:1])\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "30")
	ai, calls := countingAI("")
	withAI(t, ai)
	var errOut bytes.Buffer
	runProve(envOf(t), []string{path, "-seed", "9", "-tries", "1"}, io.Discard, &errOut)
	if *calls != 1 || !strings.Contains(errOut.String(), "compared with Go: lib.Head on ") || !strings.Contains(errOut.String(), leandiff.SkipSpare) {
		t.Fatalf("%d calls:\n%s", *calls, errOut.String())
	}
}

// A Go function with a loop is compared with Go as a whole: the definition its
// loop is written as stays in the model, and is held to Go through it.
func TestProveComparesAGoFunctionWithALoop(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn printable(s String) Bool\n  ensures result || !result\n{\n  lib.printable(s)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Printable(s string) bool {\n\tfor i := 0; i < len(s); i++ {\n\t\tif s[i] < 0x21 || s[i] > 0x7e {\n\t\t\treturn false\n\t\t}\n\t}\n\treturn true\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "30")

	// The two runs read the program and write nothing beside it: they run
	// side by side.
	t.Run("the loop agrees", func(t *testing.T) {
		t.Parallel()
		ai, calls := countingAI("")
		withAI(t, ai)
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "4", "-tries", "1"}, io.Discard, &errOut)
		if code != 1 || *calls != 1 || !strings.Contains(errOut.String(), "compared with Go: lib.Printable on 30 inputs, printable on 30 inputs (seed 4)\n") ||
			strings.Contains(errOut.String(), "not compared") {
			t.Fatalf("code %d, %d calls:\n%s", code, *calls, errOut.String())
		}
	})

	// A loop that goes on past a byte that is not printable differs.
	t.Run("a loop with a bug", func(t *testing.T) {
		t.Parallel()
		ai, calls := countingAI("")
		withAI(t, ai)
		withPlant(t, replaced(t, "      pure (some false)\n", "      lib.Printable.loop1 s hi (k + 1)\n"))
		var errOut bytes.Buffer
		code := runProve(envOf(t), []string{path, "-seed", "4"}, io.Discard, &errOut)
		if code != 1 || *calls != 0 || !strings.Contains(errOut.String(), "  differs from Go: lib.Printable (lib/lib.go:3) on s = ") {
			t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut.String())
		}
	})
}

// A Go function is given each input with a time and a stack of its own: an
// input on which it recurses past its stack is left out and counted, and the
// rest are compared.
func TestProveLeavesOutAnInputThatRunsAGoFunctionOutOfStack(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn down(n Int) Int\n  ensures true\n{\n  lib.down(n)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\nfunc Down(n int) int {\n\tif n <= 0 {\n\t\treturn 0\n\t}\n\tvar held [64]int\n\theld[n%64] = 1\n\treturn Down(n-1) + held[n%64]\n}\n")
	setenv(t, "WHISKER_PROP_COUNT", "5")
	ai, calls := countingAI("")
	withAI(t, ai)
	var errOut bytes.Buffer
	code := runProve(envOf(t), []string{path, "-seed", "2", "-tries", "1"}, io.Discard, &errOut)
	if code != 1 || *calls != 1 || !strings.Contains(errOut.String(), "compared with Go: lib.Down on ") ||
		!strings.Contains(errOut.String(), " of 5 inputs (") || !strings.Contains(errOut.String(), " ran out of stack in Go)") {
		t.Errorf("code %d, %d calls:\n%s", code, *calls, errOut.String())
	}
}

// A Whisker function that takes a struct of Go is not compared: it is left
// out, with why, and the plain function beside it is compared, and the AI
// asked.
func TestProveLeavesOutAFunctionOfAGoStructAndComparesTheRest(t *testing.T) {
	short.Skip(t)
	t.Parallel()
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\nfn firstOf(p lib.Point) Int {\n  lib.first(p)\n}\n\n"+
		"fn half(x Int, y Int) Int\n  requires y > 0\n  ensures result == x / y\n{\n  x / y\n}\n\n"+
		"fn origin(n Int) lib.Point {\n  lib.at(n)\n}\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go",
		"package lib\n\ntype Point struct{ X, Y int }\n\nfunc First(p Point) int { return p.X }\n\nfunc At(n int) Point { return Point{n, 0} }\n")
	setenv(t, "WHISKER_PROP_COUNT", "20")
	ai, calls := countingAI(halfProof)
	withAI(t, ai)
	var out, errOut bytes.Buffer
	code := runProve(envOf(t), []string{path, "-tries=1", "-seed", "5"}, &out, &errOut)
	said := errOut.String()
	if code != 0 || *calls != 1 || !strings.Contains(out.String(), "theorem half_ensures_1") {
		t.Fatalf("code %d after %d calls:\n%s", code, *calls, said)
	}
	if !strings.Contains(said, "compared with Go: lib.First on 20 inputs, lib.At on 20 inputs, half on ") ||
		!strings.Contains(said, "not compared with Go: firstOf (") || !strings.Contains(said, ":3), as its parameter p is of the type lib.Point, which the comparison does not draw yet\n") ||
		!strings.Contains(said, "not compared with Go: origin (") || !strings.Contains(said, "as its result is of the type lib.Point, which the comparison does not read yet\n") {
		t.Errorf("stderr:\n%s", said)
	}
}

// [AC7] export lean needs no Lean and compares nothing.
func TestExportLeanComparesNothing(t *testing.T) {
	// Not parallel: sets PATH, which the lookups of go, z3 and lean in every test read.
	setEnv(t).compare = func(model, io.Writer) bool {
		t.Error("export lean compared the model with Go")
		return false
	}
	path := filepath.Join(t.TempDir(), "f.wsk")
	if err := os.WriteFile(path, []byte(sumToWhisker), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	var out, errOut bytes.Buffer
	if code := runExport([]string{"lean", path}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "def sumTo") {
		t.Errorf("code %d:\n%s", code, errOut.String())
	}
}

// An index of a list out of its range stops the program with Whisker's own
// defect, "Index 0 out of range", and the model with .error .index: the two
// agree, and the AI is asked (#196, #198). -no-try leaves out the search for
// a counterexample, which the defect would refuse the theorem on (#208).
func TestProveTakesAListIndexOutOfRangeAsTheSameDefect(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	ai, calls := countingAI("### proof pick_ensures_1\nsimp\n")
	withAI(t, ai)
	setenv(t, "WHISKER_PROP_COUNT", "40")
	src := "fn pick(xs List[Int], i Int) Int\n  ensures true\n{\n  xs[i]\n}\n"
	_, errOut, _ := proveFile(t, src, "-seed=5", "-tries=1", "-no-try")
	if *calls != 1 || !strings.Contains(errOut, "compared with Go: pick on 40 inputs (seed 5)\n") {
		t.Errorf("asked %d times:\n%s", *calls, errOut)
	}
}

// An `if` that is a value, and an arm of a match that is a block, stop where
// the run does, only where they are taken, on the same defect.
func TestProveComparesAnIfAndABlockThatAreValues(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	for name, src := range map[string]string{
		"if":  "fn f(x Int, y Int) Int\n  ensures true\n{\n  x / y + (if x > 0 { x * 1000000000000 } else if x == 0 { 1 / x } else { y - 1 })\n}\n",
		"arm": "fn f(x Int, y Int) Int\n  ensures true\n{\n  match x {\n    0 => {\n      z := 1 / y\n      z\n    },\n    1..100 => {\n      x := x - 1\n      if x > 5 { y / x } else { y % x }\n    },\n    _ => 7\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ai, _ := countingAI("### proof f_ensures_1\nsimp\n")
			withAI(t, ai)
			setenv(t, "WHISKER_PROP_COUNT", "200")
			_, errOut, _ := proveFile(t, src, "-seed=5", "-tries=1", "-no-try")
			if !strings.Contains(errOut, "compared with Go: f on 200 inputs (seed 5)\n") {
				t.Errorf("stderr:\n%s", errOut)
			}
		})
	}
}

func TestProveTurnsAwayABadSeed(t *testing.T) {
	t.Parallel()
	withProvers(t, nil, nil)
	_, errOut, code := proveFile(t, sumToWhisker, "-seed", "-1")
	if code != 1 || !strings.Contains(errOut, "error: -seed must be a non-negative whole number") {
		t.Errorf("code %d:\n%s", code, errOut)
	}
}
