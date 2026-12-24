package verify_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// An integer literal is an Int in a run, and one with u a UInt, whatever stands
// beside it. Where the checker does not know the type, as of unwrapOr with a
// literal default over an Option[UInt], a run stops on each of these, so none of
// them is translated, let alone proved.
func TestAnIntLiteralIsNotReadAsAUInt(t *testing.T) {
	t.Parallel()
	const types = "type Box struct { n UInt }\ntype W struct { Wrap(n UInt), Empty }\n" +
		"fn id(x UInt) UInt { x }\nfn one(x UInt) UInt { 1u }\n"
	// f(o) with o == None, so that the literal is what unwrapOr gives.
	body := func(body string) string {
		return types + "fn f(o Option[UInt]) Bool\n  requires o == None\n  ensures result\n{\n  " + body + "\n}\n"
	}
	const u = "unwrapOr(o, 1)"
	for name, src := range map[string]string{
		"left of +":            body(u + " + 1u == 2u"),
		"right of +":           body("1u + " + u + " == 2u"),
		"==":                   body(u + " == 1u"),
		"!=":                   body("!(" + u + " != 1u)"),
		"<":                    body(u + " < 2u"),
		"a binding":            body("x := " + u + "\n  x + 1u == 2u"),
		"a typed binding":      body("x UInt := " + u + "\n  x == 1u"),
		"an argument":          body("id(" + u + ") == 1u"),
		"an argument unused":   body("one(" + u + ") == 1u"),
		"a pipe":               body("(" + u + " |> id) == 1u"),
		"a lambda":             body("g := fn(x UInt) { x + 1u }\n  g(" + u + ") == 2u"),
		"a struct field":       body("Box(" + u + ").n == 1u"),
		"a struct compared":    body("Box(" + u + ") == Box(1u)"),
		"a variant field":      body("match Wrap(" + u + ") {\n    Wrap(n) => n == 1u\n    Empty => false\n  }"),
		"Some":                 body("Some(" + u + ") == Some(1u)"),
		"a record update":      body("b := Box(2u)\n  { b | n: " + u + " }.n == 1u"),
		"a list":               body("[" + u + ", 1u] == [1u, 1u]"),
		"a list, second":       body("[1u, " + u + "] == [1u, 1u]"),
		"a tuple":              body("(" + u + ", 2u) == (1u, 2u)"),
		"a branch of an if":    body("x := if true { " + u + " } else { 2u }\n  x == 1u"),
		"a negative literal":   body("unwrapOr(o, -1) != 1u"),
		"arithmetic":           body("unwrapOr(o, 1 + 1) == 2u"),
		"an if as the default": body("unwrapOr(o, if true { 1 } else { 2 }) == 1u"),
		"a requires":           "fn f(o Option[UInt]) Bool\n  requires unwrapOr(o, 1) == 1u && o == None\n  ensures result\n{\n  true\n}\n",
		"an ensures":           "fn f(o Option[UInt]) Bool\n  requires o == None\n  ensures unwrapOr(o, 1) == 1u\n{\n  true\n}\n",
		"a returned value": "fn f(o Option[UInt]) UInt\n  requires o == None\n  ensures result == 1u\n{\n" +
			"  unwrapOr(o, 1)\n}\n",
		"a u literal for an Int": "fn f(o Option[Int]) Bool\n  requires o == None\n  ensures result\n{\n" +
			"  unwrapOr(o, 1u) + 1 == 2\n}\n",
		"a value of a dict literal": "fn f(n UInt) Bool\n  ensures result\n{\n" +
			"  d := {\"a\": 1u}\n  v := d[\"a\"]\n  v == 1\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refused(t, src, "in a run")
		})
	}
}

// A value whose type the checker does not know, as of what a dict literal holds,
// is refused where one of the other kind of integer is declared or stands beside
// it: a run of each of these stops, but for the ones of two arms or branches,
// which give an Int on one path and a UInt on the other.
func TestAValueOfTheOtherKindOfIntegerIsRefused(t *testing.T) {
	t.Parallel()
	body := func(body string) string {
		return "fn one(x UInt) UInt { 1u }\nfn f(n UInt) Bool\n  requires n == 1u\n  ensures result\n{\n  d := {\"a\": 1}\n  " + body + "\n}\n"
	}
	for name, c := range map[string][2]string{
		"a returned value": {"fn f(n UInt) UInt\n  requires n == 1u\n  ensures result == 1u\n{\n  d := {\"a\": 1}\n  d[\"a\"]\n}\n",
			"its result is of another type"},
		"an argument": {body("one(d[\"a\"]) == 1u"), "parameter x of one is given a value of another type"},
		"an arm of a match": {body("v := match n {\n    1u => d[\"a\"]\n    _ => n\n  }\n  v == n"),
			"the arms of a match give values of different types"},
		"a branch of an if": {body("v := if n == 1u { d[\"a\"] } else { n }\n  v == n"),
			"the branches of an if give values of different types"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refused(t, c[0], c[1])
		})
	}
}

// A pattern of the other kind of integer matches nothing in a run, which goes
// on to the next arm: each of these returns false there.
func TestAPatternOfTheOtherKindOfIntegerNeverMatches(t *testing.T) {
	t.Parallel()
	f := func(param, requires, subject, pattern string) string {
		return "type W struct { Wrap(n UInt), Empty }\nfn f(" + param + ") Bool\n  requires " + requires +
			"\n  ensures result\n{\n  match " + subject + " {\n    " + pattern + " => true\n    _ => false\n  }\n}\n"
	}
	for name, src := range map[string]string{
		"Int on a UInt":      f("n UInt", "n == 1u", "n", "1"),
		"negative on a UInt": f("n UInt", "n == 1u", "n", "-1"),
		"a range on a UInt":  f("n UInt", "n == 1u", "n", "1..3"),
		"UInt on an Int":     f("n Int", "n == 1", "n", "1u"),
		"a UInt range":       f("n Int", "n == 1", "n", "1u..3u"),
		"in Some":            f("o Option[UInt]", "o == Some(1u)", "o", "Some(1)"),
		"in a list":          f("xs List[UInt]", "xs == [1u]", "xs", "[1]"),
		"in a tuple":         f("n UInt", "n == 1u", "(n, n)", "(1, _)"),
		"in a variant":       f("w W", "w == Wrap(1u)", "w", "Wrap(1)"),
		"on a dict's value": "fn f(n UInt) Bool\n  ensures result\n{\n  d := {\"a\": 1u}\n  v := d[\"a\"]\n" +
			"  match v {\n    1 => true\n    _ => false\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, src, "f"); rep.Status != verify.Counterexample {
				t.Errorf("want a counterexample, got %+v\n%s", rep, src)
			}
		})
	}
}

// A literal of the kind that is wanted is read as before.
func TestALiteralOfTheWantedKindIsStillProved(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a u default": "fn f(o Option[UInt]) Bool\n  requires o == None\n  ensures result\n{\n  unwrapOr(o, 1u) + 1u == 2u\n}\n",
		"an Int default": "fn f(o Option[Int]) Bool\n  requires o == None\n  ensures result\n{\n" +
			"  unwrapOr(o, -1) + 2 == 1\n}\n",
		"a u pattern":     "fn f(n UInt) Bool\n  requires n == 1u\n  ensures result\n{\n  match n {\n    1u => true\n    _ => false\n  }\n}\n",
		"a u range":       "fn f(n UInt) Bool\n  requires n == 1u\n  ensures result\n{\n  match n {\n    0u..3u => true\n    _ => false\n  }\n}\n",
		"a u beside UInt": "fn f(n UInt) Bool\n  requires n < 9u\n  ensures result\n{\n  n + 1u > 0u\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, src, "f"); rep.Status != verify.Proved {
				t.Errorf("want proved, got %+v\n%s", rep, src)
			}
		})
	}
}

// assertEq compares what the two sides print, which is the same for 1 and 1u,
// so a literal it compares takes the kind of the other side, in a tuple too.
func TestAnAssertEqLiteralTakesTheKindOfTheOtherSide(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a literal": "fn propF(n UInt) {\n  assertEq(n, 1)\n}\n",
		"a tuple":   "fn propF(n UInt) {\n  assertEq((n, n), (1, 1))\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := translateProp(t, src, "propF"); err != nil {
				t.Errorf("want it translated, got %v\n%s", err, src)
			}
		})
	}
}
