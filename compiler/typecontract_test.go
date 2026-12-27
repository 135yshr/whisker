package compiler_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
	"github.com/135yshr/whisker/internal/short"
)

const rangeType = `type Range struct { lo Int, hi Int }
  requires lo <= hi
`

// Every place that makes a value of a type with clauses ends the program when
// one does not hold, with the same report on both backends.
func TestABrokenTypeClauseEndsTheProgram(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, at string }{
		"a constructor call":    {"print(Range(2, 1))\n", "prog.wsk:3:7: "},
		"a call in a function":  {"fn f(a Int) Int { Range(a, 1).lo }\nprint(f(2))\n", "prog.wsk:3:19: "},
		"a pipe":                {"print(2 |> Range(1))\n", "prog.wsk:3:12: "},
		"a constructor value":   {"make := Range\nprint(make(2, 1))\n", "prog.wsk:4:1: "},
		"a partial application": {"make := Range\nlow := make(2)\nprint(low(1))\n", "prog.wsk:5:1: "},
		"a higher-order call":   {"print(map([2], fn(x) { x }))\nmk := Range\nprint(map([0 - 1], mk(0)))\n", "prog.wsk:5:1: "},
		"an update":             {"r := Range(0, 1)\nprint({ r | lo: 2 })\n", "prog.wsk:4:7: "},
		"a top-level binding":   {"r := Range(2, 1)\nprint(r)\n", "prog.wsk:3:6: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := rangeType + tc.src
			_, compiled := runCompiled(t, src)
			_, interpreted := runInterpreted(t, src)
			for backend, got := range map[string]string{"compiled": compiled, "interpreted": interpreted} {
				if !strings.Contains(got, tc.at+"contract violated: Range requires lo <= hi\n") {
					t.Errorf("%s: the report is %q, want it at %s", backend, got, tc.at)
				}
				if !strings.Contains(got, "  lo = ") || !strings.Contains(got, "  hi = ") {
					t.Errorf("%s: the report has no values: %q", backend, got)
				}
			}
		})
	}
}

// The status of a broken type clause is that of any broken contract.
func TestABrokenTypeClauseExitsWithStatus3(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "prog.wsk"), filepath.Join(dir, goenv.Exe("prog"))
	if err := os.WriteFile(src, []byte(rangeType+"print(Range(2, 1))\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := whiskerCompiler().Build(src, bin); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(bin)
	_ = cmd.Run()
	if got := cmd.ProcessState.ExitCode(); got != 3 {
		t.Errorf("status %d, want 3", got)
	}
}

// assertViolates reads a broken type clause as it does a function's, and both
// backends say the same of where it was broken: the name of the constructor
// where a call is written, the brace of an update, and the statement for a call
// through a function value.
func TestAssertViolatesReadsABrokenTypeClause(t *testing.T) {
	t.Parallel()
	out := bothAgree(t, rangeType+`make := Range
one := Range(0, 1)
v1 := assertViolates(fn() { Range(2, 1) })
print(v1.kind, v1.function, v1.clause, v1.position)
print(v1.values)
v2 := assertViolates(fn() { 2 |> Range(1) })
print(v2.kind, v2.function, v2.clause, v2.position)
print(v2.values)
v3 := assertViolates(fn() { { one | lo: 2 } })
print(v3.kind, v3.function, v3.clause, v3.position)
print(v3.values)
v4 := assertViolates(fn() { make(2, 1) })
print(v4.kind, v4.function, v4.clause, v4.position)
print(v4.values)
`)
	for _, at := range []string{"prog.wsk:5:29", "prog.wsk:8:34", "prog.wsk:11:29", "prog.wsk:14:"} {
		if !strings.Contains(out, "requires Range lo <= hi "+at) {
			t.Errorf("no report at %s:\n%s", at, out)
		}
	}
	if got := strings.Count(out, "{hi: 1, lo: 2}"); got != 4 {
		t.Errorf("%d reports with the values, want 4:\n%s", got, out)
	}
}

// A struct's constructor is a function, with clauses or without, and requires
// stays a name after a type declaration.
func TestAStructConstructorIsAValue(t *testing.T) {
	t.Parallel()
	out := bothAgree(t, `type P struct { x Int, y String }
mk := P
print(mk(1, "a"))
print(map(["2"], mk(0)))
type Box struct { v Int }
requires := 4
print(map([requires], Box))
`)
	const want = "P{x: 1, y: a}\n[P{x: 0, y: 2}]\n"
	if !strings.HasSuffix(out, "[Box{v: 4}]\n") {
		t.Errorf("output %q (%q)", out, want)
	}
}

// In a function with a typed signature, a constructor, a function or a builtin
// handed to what takes any value is still a value to build, not a variable.
func TestATypedFunctionHandsOnAConstructorAsAValue(t *testing.T) {
	t.Parallel()
	out := bothAgree(t, `type Box struct { v Int }
type ID Int
fn double(x Int) Int { x * 2 }
effect fn show(x Int) Int {
  print(Box)
  print(ID)
  print(double)
  print(upper)
  x
}
print(show(1))
`)
	if !strings.HasSuffix(out, "1\n") {
		t.Errorf("output %q", out)
	}
}

func TestInputsOfATypeWithClausesMeetThem(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, rangeType+`
type Never struct { n Int }
  requires n > 0 && n < 0

fn width(r Range) Int
  ensures result >= 0
{ if r.lo < 0 { 0 } else { r.hi - r.lo } }

fn narrow(rs List[Range]) Int
  ensures result < 2
{ len(rs) }

fn never(n Never) Int
  ensures result > 0
{ n.n }
`, `fn propOrdered(r Range, rs Dict[(Range, Range)]) {
  assert(r.lo <= r.hi)
}

fn propNever(n Never) { assert(false) }
`)
	for _, want := range []string{
		"PASS: propOrdered (100 cases)",
		"PASS: contract of width (100 cases)",
		// Shrunk, and every value still one that can be made.
		"rs = [Range(0, 0), Range(0, 0)]",
		"SKIP: propNever - too few valid inputs: only 0 of 1000 generated",
		"SKIP: contract of never - too few valid inputs: only 0 of 1000 generated",
		"most were refused by requires n > 0 && n < 0 of Never",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if !failed {
		t.Errorf("the contract of narrow is false:\n%s", out)
	}
}

// A run of one function on an input that no program could make reports the
// type's clause, as a broken requires of the function is reported.
func TestRunCallReportsAnArgumentThatBreaksItsTypesClause(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	path := filepath.Join(t.TempDir(), "a.wsk")
	if err := os.WriteFile(path, []byte(rangeType+"fn width(r Range) Int { r.hi - r.lo }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	said, err := whiskerCompiler().RunCall(path, readSource(t, path), "width", []string{"Range(2, 1)"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said, "contract violated: Range requires lo <= hi") {
		t.Errorf("said %q", said)
	}
}

func TestATypeWithoutClausesHasNoCheck(t *testing.T) {
	t.Parallel()
	const src = "type P struct { x Int }\np := P(1)\nprint({ p | x: 2 })\n"
	code, err := whiskerCompiler().CompileToGo(src, "a.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(code, "__check") {
		t.Errorf("a program with no clauses checks nothing:\n%s", code)
	}
}
