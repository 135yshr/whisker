package verify

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// The facts that are said of a quotient and a remainder hold of every pair of
// numbers of 8 bits, those that are negative and zero too.
func TestTheFactsOfADivisionHold(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	for _, signed := range []bool{true, false} {
		s := sort{bits: 8, signed: signed}
		script := fmt.Sprintf("(set-logic QF_BV)\n(declare-const x %[1]s)\n(declare-const y %[1]s)\n", s.smt())
		verdict, _, _, err := solve(z3, finish(script, not(dividedFact(s, "x", "y"))), nil, nil, Limit{})
		if err != nil || verdict != "unsat" {
			t.Errorf("signed %v: %s, %v", signed, verdict, err)
		}
	}
}

// Which order is taken is a guess, and nothing is to rest on it: functions
// that never end on some input, and promise what only that could keep, are not
// proved on any order of two components, whichever is guessed.
func TestNoOrderProvesAFunctionThatDoesNotEnd(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const bounds = "\n  requires a >= 0 && b >= 0\n  ensures result == 7\n{\n  if a == 3 && b == 4 { 7 } else { "
	for name, call := range map[string]string{
		"the same":           "f(a, b)",
		"in turns":           "f(b, a)",
		"one up, one down":   "if a > b { f(b, a) } else { f(a, b) }",
		"kept at the end":    "if b > 0 { f(a, b - 1) } else { f(a, b) }",
		"nested":             "f(f(a, b), 0)",
		"on its own result":  "if f(a, b) == 7 { 7 } else { 8 }",
		"up, then down":      "if a % 2 == 0 && a < 1000 { f(a + 1, b) } else { if a > 0 { f(a - 1, b) } else { f(a, b) } }",
		"in what fold gives": "fold([1, 2], 7, fn(acc, x) { f(a, b) })",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, info, fn := parsed(t, "fn f(a Int, b Int) Int"+bounds+call+" }\n}\n")
			on := func(order []component) (*Verification, error) {
				return translateOn(prog, info, fn, 0, nil, order, false)
			}
			var all []component
			for at := range 2 {
				all = append(all, component{at, false}, component{at, true})
			}
			orders := [][]component{}
			for _, c := range all {
				orders = append(orders, []component{c})
				for _, d := range all {
					if c != d {
						orders = append(orders, []component{c, d})
					}
				}
			}
			for _, order := range orders {
				x, err := on(order)
				if err != nil {
					t.Fatal(err)
				}
				rep, err := run(x, z3, Limit{Steps: 2_000_000})
				if err != nil {
					t.Fatal(err)
				}
				if rep.Status == Proved || x.fell() {
					t.Errorf("order %v: %+v, fell %v", order, rep, x.fell())
				}
			}
			v, err := Translate(prog, info, fn)
			if err != nil {
				return // no parameter changes: there is nothing to look for
			}
			if rep, err := Run(v, z3, Limit{Steps: 2_000_000}); err != nil || rep.Status == Proved {
				t.Errorf("Run: %+v, %v", rep, err)
			}
		})
	}
}

// A length has no end to rise to, so no order says that one rises.
func TestNoOrderIsOfALengthThatRises(t *testing.T) {
	t.Parallel()
	prog, info, fn := parsed(t, "fn f(s String) Int\n  ensures result == 7\n{\n  if len(s) == 1 { 7 } else { f(s + \"x\") }\n}\n")
	if x, err := translateOn(prog, info, fn, 0, nil, []component{{0, true}}, false); err == nil {
		t.Errorf("translated: %v", x.Obligations)
	}
}

// parsed is the function f of src.
func parsed(t *testing.T, src string) (*ast.Program, *checker.TypeInfo, *ast.FuncStmt) {
	t.Helper()
	prog, errs := whisker.Parse(src, "t.wsk")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	info, errs2 := checker.New().Check(prog)
	if len(errs2) > 0 {
		t.Fatal(errs2)
	}
	for _, s := range prog.Stmts {
		if fn, ok := s.(*ast.FuncStmt); ok && fn.Name == "f" {
			return prog, info, fn
		}
	}
	t.Fatal("no function f")
	return nil, nil, nil
}

// A z3 that is interrupted while the members of a group are asked on the
// measure found leaves the group undecided: what the first measure gave would
// be the answer of a machine that was short of something.
func TestAnInterruptedGroupIsUndecided(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the solver that stands in is a shell script")
	}
	// Not parallel: it runs a script it has just written, which a fork by a parallel test can leave busy (ETXTBSY).
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const body = "(a Int, b Int) Int\n  requires a >= 0 && b >= 0\n  ensures result >= 0\n{\n  if b == 0 { a } else { "
	src := "fn f" + body + "g(b, a % b) }\n}\nfn g" + body + "f(b, a % b) }\n}\n"
	group := func(src string) []*Verification {
		prog, info, _ := parsed(t, src)
		var fns []*ast.FuncStmt
		for _, s := range prog.Stmts {
			if fn, ok := s.(*ast.FuncStmt); ok && (fn.Name == "f" || fn.Name == "g") {
				fns = append(fns, fn)
			}
		}
		vs, err := TranslateGroup(prog, info, fns)
		if err != nil {
			t.Fatal(err)
		}
		return vs
	}
	killed := filepath.Join(t.TempDir(), "z3")
	script := "#!/bin/sh\nin=$(cat)\ncase \"$in\" in\n*'decreases b'*) kill -9 $$;;\nesac\nprintf '%s\\n' \"$in\" | '" + z3 + "' \"$@\"\n"
	if err := os.WriteFile(killed, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]Status{z3: Proved, killed: Undecided} {
		reps, err := RunGroup(group(src), path, Limit{})
		if err != nil {
			t.Fatal(err)
		}
		for _, rep := range reps {
			if rep.Status != want {
				t.Errorf("%s: got %+v, want %s", path, rep, want)
			}
		}
	}
	// One whose sum overflows does so whatever the measure is: it is said
	// too where it is asked again on the measure found, and z3 is killed or
	// does not decide it.
	looking := filepath.Join(filepath.Dir(killed), "looking")
	broken := strings.Replace(src, "{ a }", "{ a + 1 }", 1)
	for _, end := range []string{"kill -9 $$", "echo unknown; exit 0"} {
		script = "#!/bin/sh\nin=$(cat)\ncase \"$in\" in\n'; f: the call g(b, a % b)\n'*) echo >'" + looking + "';;\n'; f: a + 1 does not overflow'*) if [ -s '" + looking + "' ]; then " + end + "; fi;;\nesac\nprintf '%s\\n' \"$in\" | '" + z3 + "' \"$@\"\n"
		if err := os.WriteFile(killed, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(looking, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		reps, err := RunGroup(group(broken), killed, Limit{})
		if err != nil {
			t.Fatal(err)
		}
		if asked, err := os.ReadFile(looking); err != nil || len(asked) == 0 {
			t.Errorf("%s: no other measure was looked for: %v", end, err)
		}
		if reps[0].Status != Counterexample {
			t.Errorf("%s: got %+v, want a counterexample of f", end, reps[0])
		}
	}
}
