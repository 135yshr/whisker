package verify_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

const rangeTypes = `type Range struct { lo Int, hi Int }
  requires lo <= hi
type Holder struct { r Range }
type Shape struct {
  Boxed(r Range)
  Dot
}
`

// Every way of making a value is something to prove, and reading the value
// back, out of whatever it was put in, proves nothing of its own making.
func TestMakingABadValueIsNeverProved(t *testing.T) {
	t.Parallel()
	const call = "the call Range(2, 1) satisfies requires lo <= hi of Range"
	for name, tc := range map[string]struct{ fn, breaks string }{
		"read back from a tuple":   {"fn f(a Int) Int\n  ensures result == a\n{\n  (r, _) := (Range(2, 1), 0)\n  _ := r.lo\n  a\n}\n", call},
		"read back from a list":    {"fn f(a Int) Int {\n  match [Range(2, 1)] {\n    [r, ..rest] => r.lo,\n    _ => a\n  }\n}\n", call},
		"read back by an index":    {"fn f(a Int) Int\n  ensures result == a\n{\n  rs := [Range(2, 1)]\n  r := rs[0]\n  _ := r.lo\n  a\n}\n", call},
		"read back from an option": {"fn f(a Int) Int {\n  match Some(Range(2, 1)) {\n    Some(r) => r.lo,\n    None => a\n  }\n}\n", call},
		"read back from a struct":  {"fn f(a Int) Int\n  ensures result == a\n{\n  h := Holder(Range(2, 1))\n  _ := h.r.lo\n  a\n}\n", call},
		"taken apart in a pattern": {"fn f(a Int) Range {\n  match Boxed(Range(2, 1)) {\n    Boxed(Range(lo, hi)) => Range(lo, hi),\n    Dot => Range(0, 0)\n  }\n}\n", call},
		"read back from a dict":    {"fn f(a Int) Range {\n  d := put({}, \"k\", Range(2, 1))\n  d[\"k\"]\n}\n", call},
		"a pipe":                   {"fn f(a Int) Int {\n  r := a |> Range(0)\n  r.lo\n}\n", "the call a |> Range(0) satisfies requires lo <= hi of Range"},
		"an update":                {"fn f(r Range, x Int) Range {\n  { r | lo: x }\n}\n", "the update { r | lo: x } satisfies requires lo <= hi of Range"},
		"a constructor as a value": {"fn f(a Int) Int {\n  mk := Range\n  r := mk(a, 0)\n  r.lo\n}\n", "the call mk(a, 0) satisfies requires lo <= hi of Range"},
		"in a lambda of map":       {"fn f(xs List[Int]) List[Range] {\n  map(xs, fn(x) { Range(x, 0) })\n}\n", "the call Range(x, 0) satisfies requires lo <= hi of Range"},
		"in a requires":            {"fn f(a Int) Int\n  requires Range(a, 0).lo == a\n  ensures result == a\n{ a }\n", "the call Range(a, 0) satisfies requires lo <= hi of Range"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := run(t, rangeTypes+tc.fn, "f")
			if rep.Status != verify.Counterexample || rep.Violates != tc.breaks {
				t.Errorf("want a counterexample that breaks %q, got %+v", tc.breaks, rep)
			}
		})
	}
}

func TestWhatIsProvedOfTypesWithClauses(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]string{
		"a parameter meets them":    "fn f(r Range) Bool\n  ensures result\n{ r.lo <= r.hi }\n",
		"a field of a field":        "fn f(h Holder) Bool\n  ensures result\n{ h.r.lo <= h.r.hi }\n",
		"a variant of a sum type":   "fn f(s Shape) Bool\n  ensures result\n{\n  match s {\n    Boxed(r) => r.lo <= r.hi,\n    Dot => true\n  }\n}\n",
		"an element of a list":      "fn f(rs List[Range]) Bool\n  ensures result\n{\n  match rs {\n    [Range(lo, hi), ..rest] => lo <= hi,\n    _ => true\n  }\n}\n",
		"the result of a callee":    "fn g(a Int) Range { Range(a, a) }\nfn f(a Int) Bool\n  ensures result\n{ g(a).lo <= g(a).hi }\n",
		"an update that keeps them": "fn f(r Range) Range\n  ensures result.lo == r.lo\n{ { r | hi: r.lo } }\n",
		"a lambda over values":      "fn f(rs List[Range]) List[Range] {\n  map(rs, fn(r) { Range(r.lo, r.hi) })\n}\n",
		"a recursion":               "fn f(n Int) Range\n  requires n >= 0 && n < 100\n{\n  if n == 0 {\n    Range(0, 0)\n  } else {\n    r := f(n - 1)\n    Range(r.lo, r.hi)\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, rangeTypes+fn, "f"); rep.Status != verify.Proved {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

// A parameter holds only values a program can make, the ones the function
// never reads too.
func TestACounterexampleHoldsOnlyValuesAProgramCanMake(t *testing.T) {
	t.Parallel()
	rep := run(t, rangeTypes+"fn f(rs List[Range]) Int\n  ensures result == 0\n{ len(rs) }\n", "f")
	if rep.Status != verify.Counterexample || strings.Contains(rep.Detail, "lo: 1, hi: 0") {
		t.Errorf("got %+v", rep)
	}
	rep = run(t, rangeTypes+"fn f(rs List[Range]) Int\n  ensures result == 0\n{ len(filter(rs, fn(r) { r.lo > r.hi })) }\n", "f")
	if rep.Status == verify.Counterexample {
		t.Errorf("no program makes the input of %+v", rep)
	}
}

func TestEveryClauseIsAskedInOrder(t *testing.T) {
	t.Parallel()
	const two = "type Two struct { a Int, b Int }\n  requires a > 0\n  requires b / a >= 1\n"
	rep := run(t, two+"fn f(x Int) Two { Two(x, x) }\n", "f")
	if rep.Status != verify.Counterexample || rep.Violates != "the call Two(x, x) satisfies requires a > 0 of Two" {
		t.Errorf("got %+v", rep)
	}
	rep = run(t, two+"fn f(x Int) Two\n  requires x > 0\n{ Two(x, x) }\n", "f")
	if rep.Status != verify.Proved {
		t.Errorf("got %+v", rep)
	}
}

func TestAClauseOfAFieldsTypeAndOfAGenericType(t *testing.T) {
	t.Parallel()
	const types = `type Inner struct { n Int }
  requires n > 0
type Outer struct { i Inner, m Int }
  requires m >= i.n
type Pair[T ordered] struct { lo T, hi T }
  requires lo <= hi
`
	for name, tc := range map[string]struct {
		fn   string
		want verify.Status
	}{
		"nested":                {"fn f(o Outer) Bool\n  ensures result\n{ o.m > 0 }\n", verify.Proved},
		"nested, made":          {"fn f(i Inner) Outer { Outer(i, i.n) }\n", verify.Proved},
		"nested, made below":    {"fn f(i Inner) Outer { Outer(i, 0) }\n", verify.Counterexample},
		"generic":               {"fn f(a Int, b Int) Pair[Int] {\n  if a <= b { Pair(a, b) } else { Pair(b, a) }\n}\n", verify.Proved},
		"generic, out of order": {"fn f(a Int, b Int) Pair[Int] { Pair(a, b) }\n", verify.Counterexample},
		"generic, a parameter":  {"fn f(p Pair[Int]) Bool\n  ensures result\n{ p.lo <= p.hi }\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, types+tc.fn, "f"); rep.Status != tc.want {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

const clauseStore = `type Event struct { owner String }

fn known(events Dict[Event], users Dict[Bool], id String) Bool {
  match get(events, id) {
    Some(event) => match get(users, event.owner) {
      Some(_) => true,
      None => false
    },
    None => true
  }
}

fn ownersKnown(events Dict[Event], users Dict[Bool]) Bool {
  filter(keys(events), fn(id) { !known(events, users, id) }) == []
}

type Store struct { events Dict[Event], users Dict[Bool] }
  requires ownersKnown(events, users)
`

func TestTheStore(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fn   string
		want verify.Status
	}{
		"add a user":             {"fn f(s Store, id String) Store {\n  { s | users: put(s.users, id, true) }\n}\n", verify.Proved},
		"add an event":           {"fn f(s Store, id String, owner String) Store {\n  match get(s.users, owner) {\n    Some(_) => ({ s | events: put(s.events, id, Event(owner)) }),\n    None => s\n  }\n}\n", verify.Proved},
		"add an event unchecked": {"fn f(s Store, id String, owner String) Store {\n  { s | events: put(s.events, id, Event(owner)) }\n}\n", verify.Counterexample},
		"remove an event":        {"fn f(s Store, id String) Store {\n  { s | events: remove(s.events, id) }\n}\n", verify.Proved},
		"remove a user":          {"fn f(s Store, id String) Store {\n  { s | users: remove(s.users, id) }\n}\n", verify.Counterexample},
		"!= with sides swapped":  {"fn f(d Dict[Int]) Bool\n  requires [] == filter(keys(d), fn(k) { d[k] == 0 })\n  ensures result\n{\n  match get(d, \"a\") {\n    Some(v) => v != 0,\n    None => true\n  }\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := run(t, clauseStore+tc.fn, "f"); rep.Status != tc.want {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

func TestKeysAreStillRefusedOtherwise(t *testing.T) {
	t.Parallel()
	for name, fn := range map[string]string{
		"keys":               "fn f(d Dict[Int]) List[String] { keys(d) }\n",
		"compared to a list": "fn f(d Dict[Int]) Bool { keys(d) == [] }\n",
		"a bound filter":     "fn f(d Dict[Int]) Bool {\n  xs := filter(keys(d), fn(k) { true })\n  xs == []\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := translateIn(t, fn, "f")
			if err == nil || !strings.Contains(err.Error(), "needs the size of a dict") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestTheClausesOfATypeByThemselves(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"nothing stops":                   {"type T struct { a Int }\n  requires a > 0\n  requires 10 / a >= 0\n", verify.Proved},
		"an overflow":                     {"type T struct { a Int }\n  requires a + 1 > a\n", verify.Counterexample},
		"a division":                      {"type T struct { a Int }\n  requires 10 / a >= 0\n", verify.Counterexample},
		"a callee's requires":             {"fn pos(x Int) Bool\n  requires x > 0\n{ true }\ntype T struct { a Int }\n  requires pos(a)\n", verify.Counterexample},
		"a callee's requires in a filter": {"fn pos(x Int) Bool\n  requires x > 0\n{ true }\ntype T struct { a Dict[Int] }\n  requires filter(keys(a), fn(k) { !pos(a[k]) }) == []\n", verify.Counterexample},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog, errs := whisker.Parse(tc.src, "p.wsk")
			if len(errs) > 0 {
				t.Fatalf("parse: %v", errs)
			}
			info, cerrs := checker.New().Check(prog)
			if len(cerrs) > 0 {
				t.Fatalf("check: %v", cerrs)
			}
			ct, why := verify.ClauseTypeNamed(info, "T")
			if why != "" {
				t.Fatal(why)
			}
			v, err := verify.TranslateClauses(prog, info, ct)
			if err != nil {
				t.Fatal(err)
			}
			rep, err := verify.Run(v, z3, verify.Limit{})
			if err != nil {
				t.Fatal(err)
			}
			if rep.Status != tc.want {
				t.Errorf("got %+v", rep)
			}
		})
	}
}

func TestAPropertyTakesValuesThatMeetTheClauses(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	v, err := translateProp(t, rangeTypes+"fn propSpan(r Range) {\n  assert(r.lo <= r.hi)\n}\n", "propSpan")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := verify.Run(v, z3, verify.Limit{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != verify.Proved {
		t.Errorf("got %+v", rep)
	}
}
