package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/pkg/whisker"
)

// translateProp translates a property as verify does.
func translateProp(t *testing.T, src, name string) (*verify.Verification, error) {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == name {
			return verify.TranslateProperty(prog, info, f)
		}
	}
	t.Fatalf("no property %s", name)
	return nil, nil
}

// put is a store of Some(v) in the array, remove a store of None.
func TestPutAndRemoveAreTranslated(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"get of the key put":          {"fn f(d Dict[Int], k String, x Int) Bool\n  ensures result\n{\n  get(put(d, k, x), k) == Some(x)\n}\n", verify.Proved},
		"get of another key":          {"fn f(d Dict[Int], k String, j String, x Int) Bool\n  requires k != j\n  ensures result\n{\n  get(put(d, k, x), j) == get(d, j)\n}\n", verify.Proved},
		"get of a key that may be it": {"fn f(d Dict[Int], k String, j String, x Int) Bool\n  ensures result\n{\n  get(put(d, k, x), j) == get(d, j)\n}\n", verify.Counterexample},
		"remove then get":             {"fn f(d Dict[Int], k String) Bool\n  ensures result\n{\n  get(remove(d, k), k) == None\n}\n", verify.Proved},
		"remove of another key":       {"fn f(d Dict[Int], k String, j String) Bool\n  requires k != j\n  ensures result\n{\n  get(remove(d, k), j) == get(d, j)\n}\n", verify.Proved},
		"put after remove":            {"fn f(d Dict[Int], k String) Int\n  ensures result == 7\n{\n  put(remove(d, k), k, 7)[k]\n}\n", verify.Proved},
		"the dict given is left":      {"fn f(d Dict[Int], k String) Bool\n  ensures result\n{\n  e := put(d, k, 1)\n  get(d, k) == Some(1)\n}\n", verify.Counterexample},
		"put into an empty literal":   {"fn f(k String) Int\n  ensures result == 2\n{\n  put({}, k, 2)[k]\n}\n", verify.Proved},
		"an empty result of remove":   {"fn f(k String) Dict[Int]\n  ensures get(result, \"a\") == None\n{\n  remove({}, k)\n}\n", verify.Proved},
		"a pipe":                      {"fn f(d Dict[Int]) Bool\n  ensures result\n{\n  e := d |> put(\"a\", 1) |> remove(\"b\")\n  get(e, \"a\") == Some(1) && get(e, \"b\") == None\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := verifyDictSrc(t, tc.src, "f")
			if rep.Status != tc.want {
				t.Fatalf("want %s, got %+v", tc.want, rep)
			}
		})
	}
}

// The checker lets a value of another type into a dict where it does not know
// the type of the value, as of one read out of another dict. It is not
// translated.
func TestAValueOfAnotherTypeIsRefused(t *testing.T) {
	t.Parallel()
	const box = "type Box struct { d Dict[Int] }\n"
	for name, tc := range map[string]struct{ src, want string }{
		"put":           {"fn f(d Dict[Int], u Dict[String]) Dict[Int] {\n  put(d, \"a\", u[\"a\"])\n}\n", "is not of the type the dict holds"},
		"put a UInt":    {"fn f(d Dict[Int], u Dict[UInt]) Dict[Int] {\n  put(d, \"a\", u[\"a\"])\n}\n", "is not of the type the dict holds"},
		"put an Int":    {"fn f(d Dict[UInt], u Dict[Int]) Dict[UInt] {\n  put(d, \"a\", u[\"a\"])\n}\n", "is not of the type the dict holds"},
		"put Some UInt": {"fn f(d Dict[Option[Int]], u Dict[Option[UInt]]) Dict[Option[Int]] {\n  put(d, \"a\", u[\"a\"])\n}\n", "is not of the type the dict holds"},
		"a mixed one":   {"fn f(u Dict[UInt]) Dict[Int]\n  ensures true\n{\n  {\"a\": 1, \"b\": u[\"a\"]}\n}\n", "is not of the type the dict holds"},
		"a literal":     {"fn f(u Dict[Int]) Dict[UInt]\n  ensures true\n{\n  {\"a\": u[\"a\"]}\n}\n", "is not of the type the dict holds"},
		"a field":       {box + "fn f(u Dict[String]) Box {\n  Box({\"a\": u[\"a\"]})\n}\n", "is not of the type the dict holds"},
		"a result":      {"fn f() Dict[Int] {\n  d := {\"a\": \"x\"}\n  d\n}\n", "another type"},
		"an argument":   {"fn g(d Dict[Int]) Bool\n  ensures result\n{\n  true\n}\nfn f() Bool {\n  d := {\"a\": \"x\"}\n  g(d)\n}\n", "another type"},
		"a match arm":   {"fn f(b Bool, d Dict[Int]) Dict[Int] {\n  e := {\"a\": \"x\"}\n  match b {\n    true => d\n    _ => e\n  }\n}\n", "of different types"},
		"a key":         {"fn f(d Dict[Int], k Dynamic) Dict[Int] {\n  remove(d, k)\n}\n", "is not a string"},
		"no type":       {"fn f(k String) Bool {\n  get(remove({}, k), k) == None\n}\n", "is not known"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := translateWsk(t, tc.src, "f")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

const storeTypes = "type Event struct { owner String, title String }\ntype Store struct { events Dict[Event], n Int }\n"

const sumT = "type T struct {\n  Has(d Dict[Int])\n  Nothing\n}\n"

func TestADictInARecordIsTranslated(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"a field read":             {storeTypes + "fn f(s Store, k String) Bool\n  requires get(s.events, k) != None\n  ensures result\n{\n  s.events[k] == s.events[k]\n}\n", verify.Proved},
		"an update":                {storeTypes + "fn f(s Store, k String, e Event) Store\n  ensures get(result.events, k) == Some(e)\n  ensures result.n == s.n\n{\n  { s | events: put(s.events, k, e) }\n}\n", verify.Proved},
		"a constructor":            {storeTypes + "fn f(k String, e Event) Bool\n  ensures result\n{\n  s := Store(put({}, k, e), 1)\n  get(s.events, k) == Some(e)\n}\n", verify.Proved},
		"a variant taken apart":    {sumT + "fn f(t T) Int\n  ensures result >= 0 || result < 0\n{\n  match t {\n    Has(d) => unwrapOr(get(put(d, \"a\", 1), \"a\"), 0)\n    Nothing => 0\n  }\n}\n", verify.Proved},
		"an option of a dict":      {"fn f(o Option[Dict[Int]]) Bool\n  ensures result\n{\n  match o {\n    Some(d) => get(remove(d, \"a\"), \"a\") == None\n    None => true\n  }\n}\n", verify.Proved},
		"a false contract":         {storeTypes + "fn f(s Store) Bool\n  ensures get(s.events, \"a\") == None\n{\n  true\n}\n", verify.Counterexample},
		"a callee with a contract": {storeTypes + "fn add(s Store, k String, e Event) Store\n  ensures get(result.events, k) == Some(e)\n{\n  { s | events: put(s.events, k, e) }\n}\nfn f(s Store, e Event) Bool\n  ensures result\n{\n  get(add(s, \"a\", e).events, \"a\") == Some(e)\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := verifyDictSrc(t, tc.src, "f")
			if rep.Status != tc.want {
				t.Fatalf("want %s, got %+v", tc.want, rep)
			}
		})
	}
}

// A counterexample shows the record and its dict, and writes its arguments as
// a program constructs them.
func TestARecordWithADictInACounterexample(t *testing.T) {
	t.Parallel()
	rep := verifyDictSrc(t, storeTypes+"fn f(s Store) Bool\n  requires s.n == 2\n  ensures get(s.events, \"a\") == None\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.HasPrefix(rep.Detail, `s = Store{events: {"a": Event{owner: `) || !strings.HasSuffix(rep.Detail, "n: 2}") {
		t.Fatalf("want the record shown, got %+v", rep)
	}
	if len(rep.Args) != 1 || !strings.HasPrefix(rep.Args[0], `Store({"a": Event(`) {
		t.Fatalf("want the record written as it is constructed, got %+v", rep.Args)
	}
}

func TestAPropertyOverARecordWithADict(t *testing.T) {
	t.Parallel()
	v, err := translateProp(t, storeTypes+"fn propPut(s Store, k String, e Event) {\n  assert(get(put(s.events, k, e), k) == Some(e))\n}\n", "propPut")
	if err != nil {
		t.Fatal(err)
	}
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestWhatHoldsADictIsNotCompared(t *testing.T) {
	t.Parallel()
	const types = storeTypes + "type W struct { s Store }\n" + sumT
	for name, tc := range map[string]struct{ params, expr string }{
		"a record":            {"a Store, b Store", "a == b"},
		"a record, unequal":   {"a Store, b Store", "a != b"},
		"a record in another": {"a W, b W", "a == b"},
		"a variant":           {"a T, b T", "a == b"},
		"a constant variant":  {"a T", "a == Nothing"},
		"an option":           {"a Store, b Store", "Some(a) == Some(b)"},
		"an option of a dict": {"a Option[Dict[Int]]", "a == None"},
		"a tuple":             {"a Store", "(a, 1) == (a, 1)"},
		"a field":             {"a Store, b Store", "a.events == b.events"},
		"a dict put":          {"a Store", "put(a.events, \"a\", Event(\"\", \"\")) == a.events"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := translateWsk(t, types+"fn f("+tc.params+") Bool {\n  "+tc.expr+"\n}\n", "f")
			if err == nil || !strings.Contains(err.Error(), "comparing a Dict") {
				t.Fatalf("want the comparison refused, got %v", err)
			}
		})
	}
	t.Run("assertEq", func(t *testing.T) {
		t.Parallel()
		_, err := translateProp(t, types+"fn propSame(a Store) {\n  assertEq(a, a)\n}\n", "propSame")
		if err == nil || !strings.Contains(err.Error(), "holds a Dict") {
			t.Fatalf("want assertEq refused, got %v", err)
		}
	})
}

// A named function held in a name is called too, and its arguments are asked
// their types as those of a call are.
func TestAFunctionUsedAsAValueIsNotGivenAnotherDict(t *testing.T) {
	t.Parallel()
	err := translateWsk(t, "fn g(d Dict[Int]) Int\n  ensures true\n{\n  0\n}\nfn f() Bool\n  ensures result\n{\n  e := {\"a\": \"x\"}\n  h := g\n  r := h(e)\n  true\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "another type") {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// The solver is free to give a dict in a record a value under every key, which
// none has: it is asked again for one of finitely many keys, in a variant too,
// and a counterexample that rests on what a callee promises is confirmed with
// the record fixed.
func TestADictInARecordIsCutToTheKeysRead(t *testing.T) {
	t.Parallel()
	const count = "fn count(s Store) Int\n  ensures result >= 0\n{\n  0\n}\n"
	for name, src := range map[string]string{
		"a record":  storeTypes + "fn f(s Store) Bool\n  requires get(s.events, \"z\") != None\n  ensures s.n == 0\n{\n  true\n}\n",
		"a variant": sumT + "fn f(t T) Bool\n  ensures result\n{\n  match t {\n    Has(d) => get(d, \"z\") == None\n    Nothing => true\n  }\n}\n",
		"a callee":  storeTypes + count + "fn f(s Store) Bool\n  requires get(s.events, \"z\") != None\n  ensures result\n{\n  count(s) == 1\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rep := verifyDictSrc(t, src, "f")
			if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, `"z": `) || strings.Contains(rep.Detail, "every other key") {
				t.Fatalf("want a counterexample with a dict of the keys read, got %+v", rep)
			}
		})
	}
}

func TestWhatStillCannotHoldADict(t *testing.T) {
	t.Parallel()
	const none = "  ensures true\n{\n  true\n}\n"
	for name, tc := range map[string]struct{ src, want string }{
		"len of a field":         {storeTypes + "fn f(s Store) Int {\n  len(s.events)\n}\n", "the length of a Dict"},
		"keys of a field":        {storeTypes + "fn f(s Store) List[String] {\n  keys(s.events)\n}\n", "keys of a Dict"},
		"a list of records":      {storeTypes + "fn f(a List[Store]) Bool\n" + none, "a list of values that hold a dict"},
		"a list of options":      {"fn f(a List[Option[Dict[Int]]]) Bool\n" + none, "a list of values that hold a dict"},
		"a list made":            {storeTypes + "fn f(s Store) Int {\n  len([s])\n}\n", "the type of the list [s] is not known"},
		"a list mapped":          {storeTypes + "fn f(xs List[Int], s Store) Int {\n  len(map(xs, fn(x) { s }))\n}\n", "holds a dict"},
		"a dict of records":      {storeTypes + "fn f(a Dict[Store]) Bool\n" + none, "a dict of values that hold a dict"},
		"a field of a list":      {"type B struct { l List[Dict[Int]] }\nfn f(a B) Bool\n" + none, "a list of dicts"},
		"a field of dicts":       {"type B struct { d Dict[Dict[Int]] }\nfn f(a B) Bool\n" + none, "a dict of dicts"},
		"a tree":                 {"type Tree struct {\n  Leaf\n  Node(d Dict[Int], t Tree)\n}\nfn f(a Tree) Bool\n" + none, "contains itself"},
		"a tree through a dict":  {"type Tree struct { kids Dict[Tree] }\nfn f(a Tree) Bool\n" + none, "contains itself"},
		"a tree through a list":  {"type Tree struct {\n  Leaf(d Dict[Int])\n  Node(l List[Tree])\n}\nfn f(a Tree) Bool\n" + none, "hold a dict"},
		"a tree through a box":   {"type Tree struct {\n  Leaf\n  Node(b Box)\n}\ntype Box struct { t Tree, d Dict[Int] }\nfn f(a Box) Bool\n" + none, "contains itself"},
		"a list of a tree's box": {"type Tree struct {\n  Leaf\n  Node(l List[Box])\n}\ntype Box struct { t Tree, d Dict[Int] }\nfn f(a Tree) Bool\n" + none, "hold a dict"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := translateWsk(t, tc.src, "f")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}
