package verify_test

import (
	"os/exec"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// A function whose requires no input meets is not proved: nothing was shown of
// anything. The clauses named are a set that conflicts.
func TestNoInputMeetsTheRequires(t *testing.T) {
	t.Parallel()
	const callees = "fn positive(x Int) Int\n  requires x > 0\n  ensures result > 0\n{ x }\n" +
		"fn small(x Int) Bool { x < 5 }\n" +
		"fn count(xs List[Int]) Int\n  ensures result >= 0 && result <= 100\n{\n" +
		"  match xs {\n    [_, ..rest] => if count(rest) < 100 { count(rest) + 1 } else { 100 },\n    _ => 0\n  }\n}\n"
	for name, tc := range map[string]struct{ fn, unmet string }{
		"one clause": {
			"fn f(x Int) Int\n  requires x > x\n  ensures result == 999\n{ x }\n",
			"no input meets requires x > x",
		},
		"two that conflict": {
			"fn f(x Int) Int\n  requires x > 10\n  requires x < 5\n  ensures result == 999\n{ x }\n",
			"no input meets requires x > 10 and requires x < 5",
		},
		"two of three, with a requirement ID, and two obligations": {
			"fn f(x Int, y Int) Int\n  requires y > 0\n  requires x > 10\n  requires \"THREE-3\": x < 5\n  ensures result == 999\n  ensures result == 1000\n{ x }\n",
			"no input meets requires x > 10 and THREE-3 (requires x < 5)",
		},
		"no ensures": {
			"fn f(x Int) Int\n  requires x > 10\n  requires x < 5\n{ x }\n",
			"no input meets requires x > 10 and requires x < 5",
		},
		// A clause that can stop says to the ones after it that it did not, so
		// all are named.
		"a clause that divides": {
			"fn f(x Int, y Int) Int\n  requires y > 0\n  requires x / y > 5\n  requires x < 0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires y > 0 and requires x / y > 5 and requires x < 0",
		},
		"a callee with a contract": {
			"fn f(x Int) Int\n  requires x > 0\n  requires positive(x) < 0\n  ensures result == 999\n{ x }\n",
			"no input meets requires x > 0 and requires positive(x) < 0",
		},
		"a callee expanded": {
			"fn f(x Int) Int\n  requires small(x)\n  requires x > 10\n  ensures result == 999\n{ x }\n",
			"no input meets requires small(x) and requires x > 10",
		},
		"a recursive callee": {
			"fn f(xs List[Int]) Int\n  requires count(xs) < 0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires count(xs) < 0",
		},
		"lists": {
			"fn f(xs List[Int]) Int\n  requires len(xs) > 2\n  requires len(xs) < 1\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires len(xs) > 2 and requires len(xs) < 1",
		},
		"strings": {
			"fn f(s String) Int\n  requires s == \"a\"\n  requires len(s) > 3\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires s == \"a\" and requires len(s) > 3",
		},
		"dicts": {
			"fn f(d Dict[Int]) Int\n  requires get(d, \"a\") == Some(1)\n  requires get(d, \"a\") == None\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires get(d, \"a\") == Some(1) and requires get(d, \"a\") == None",
		},
		"floats": {
			"fn f(x Float) Int\n  requires x > 1.0\n  requires x < 0.0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires x > 1.0 and requires x < 0.0",
		},
		"the bound of a UInt": {
			"fn f(u UInt) Int\n  requires u < 0u\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires u < 0u",
		},
		"by induction": {
			"fn f(xs List[Int]) Int\n  requires len(xs) < 0\n  ensures result == 999\n{\n  match xs {\n    [_, ..rest] => f(rest),\n    _ => 0\n  }\n}\n",
			"no input meets requires len(xs) < 0",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, callees+tc.fn, "f")
			want := tc.unmet + ", so there is nothing to prove of it"
			if rep.Status != verify.Unknown || !rep.NoInput || rep.Detail != want {
				t.Errorf("want unknown, %q, got %+v", want, rep)
			}
		})
	}
}

// A match is not written out, so its line says which clause it is.
func TestNoInputNamesTheLineOfAMatch(t *testing.T) {
	t.Parallel()
	rep := run(t, "fn f(x Int) Int\n  requires match x { 1 => true, _ => false }\n  requires x > 1\n  ensures result == 999\n{ x }\n", "f")
	const want = "no input meets requires … at line 2 and requires x > 1, so there is nothing to prove of it"
	if rep.Status != verify.Unknown || rep.Detail != want {
		t.Errorf("want unknown, %q, got %+v", want, rep)
	}
}

// The clauses of the types of the parameters are part of what an input meets.
func TestNoInputMeetsTheClausesOfTheTypes(t *testing.T) {
	t.Parallel()
	const types = "type Range struct { lo Int, hi Int }\n  requires lo <= hi\n" +
		"type Empty struct { a Int }\n  requires a > 0\n  requires a < 0\n" +
		"type Holder struct { e Empty }\n" +
		"type Pick struct {\n  Boxed(e Empty)\n  Dot\n}\n"
	const nothing = ", so there is nothing to prove of it"
	const noEmpty = "no input can be made, as no value meets the clauses of Empty"
	for name, tc := range map[string]struct{ fn, unmet string }{
		"a requires against a clause of the type": {
			"fn f(r Range) Int\n  requires r.lo > r.hi\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires r.lo > r.hi with the clauses of Range",
		},
		"two requires against it": {
			"fn f(r Range) Int\n  requires r.lo > 0\n  requires r.hi < 0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires r.lo > 0 and requires r.hi < 0 with the clauses of Range",
		},
		"two requires that conflict by themselves": {
			"fn f(r Range) Int\n  requires r.lo > 0\n  requires r.lo < 0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires r.lo > 0 and requires r.lo < 0",
		},
		"a type that plays no part is not named": {
			"fn f(r Range, x Int) Int\n  requires r.lo > 0\n  requires x > x\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires x > x",
		},
		"a parameter never read":  {"fn f(e Empty) Int\n  ensures result == 999\n{ 1 }\n", noEmpty},
		"a parameter read":        {"fn f(e Empty) Int\n  ensures result == 999\n{ e.a }\n", noEmpty},
		"no contract":             {"fn f(e Empty) Int { e.a }\n", noEmpty},
		"a field of a field":      {"fn f(h Holder) Int\n  ensures result == 999\n{ 1 }\n", noEmpty},
		"an element of a tuple":   {"fn f(p (Int, Empty)) Int\n  ensures result == 999\n{ 1 }\n", noEmpty},
		"a variant that is asked": {"fn f(p Pick) Int\n  requires p != Dot\n  ensures result == 999\n{ 1 }\n", "no input meets requires p != Dot with the clauses of Empty"},
		"an element of a list that is asked": {
			"fn f(es List[Empty]) Int\n  requires len(es) > 0\n  ensures result == 999\n{ 1 }\n",
			"no input meets requires len(es) > 0 with the clauses of Empty",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, types+tc.fn, "f")
			if rep.Status != verify.Unknown || !rep.NoInput || rep.Detail != tc.unmet+nothing {
				t.Errorf("want unknown, %q, got %+v", tc.unmet+nothing, rep)
			}
		})
	}
	for name, fn := range map[string]string{
		"another variant":       "fn f(p Pick) Int\n  ensures result == 1\n{ 1 }\n",
		"the empty list":        "fn f(es List[Empty]) Int\n  ensures result == 0\n{ len(es) }\n",
		"a range that there is": "fn f(r Range) Bool\n  requires r.lo > 0\n  ensures result\n{ r.hi > 0 }\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, types+fn, "f"); rep.Status != verify.Proved || rep.NoInput {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

// Where the solver cannot tell whether an input exists, the proof stands.
func TestAnInputTheSolverDoesNotFindLeavesTheProof(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	const src = "fn f(xs List[Int]) Int\n  requires len(xs) > 40\n  ensures result == 1\n{ 1 }\n"
	v, err := translateIn(t, src, "f")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := verify.Run(v, z3, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != verify.Proved || rep.NoInput {
		t.Errorf("got %+v", rep)
	}
}
