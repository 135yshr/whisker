package checker_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/whisker"
)

func wskCheck(t *testing.T, src string) []*checker.TypeError {
	t.Helper()
	prog, perrs := whisker.Parse(src, "t.wsk")
	if len(perrs) > 0 {
		t.Fatal(perrs)
	}
	_, errs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	return errs
}

func messages(errs []*checker.TypeError) string {
	var b strings.Builder
	for _, e := range errs {
		b.WriteString(e.Message + "\n")
	}
	return b.String()
}

func TestTupleTypesAreChecked(t *testing.T) {
	for name, src := range map[string]string{
		"literal against its type": "p (Int, String) := (1, \"a\")\n",
		"result":                   "fn f() (Int, String) { (1, \"a\") }\n(a, b) := f()\nprint(a + 1, b + \"x\")\n",
		"in a list":                "xs List[(Int, Int)] := [(1, 2)]\n",
		"generic":                  "fn first[A, B](p (A, B)) A { match p { (a, _) => a } }\nprint(first((1, \"x\")) + 1)\n",
		"equality":                 "print((1, \"a\") == (1, \"a\"))\n",
		"Unit is not a tuple":      "u := ()\n",
	} {
		if _, errs := check(t, src); len(errs) > 0 {
			t.Errorf("%s: unexpected errors %v", name, errs)
		}
	}
	for name, tc := range map[string]struct{ src, want string }{
		"wrong element":  {"p (Int, String) := (1, 2)\n", "declared as (Int, String) but assigned (Int, Int)"},
		"wrong size":     {"p (Int, Int) := (1, 2, 3)\n", "declared as (Int, Int) but assigned (Int, Int, Int)"},
		"compare shapes": {"print((1, 2) == (1, \"a\"))\n", "Cannot compare (Int, Int) and (Int, String)"},
		"element types":  {"(a, b) := (1, \"x\")\nprint(a + b)\n", "Cannot add Int and String"},
		"not a tuple":    {"(a, b) := 3\n", "a tuple pattern can never match a value of type Int"},
		"arity":          {"(a, b, c) := (1, 2)\n", "a tuple pattern of 3 elements can never match a value of type (Int, Int), which has 2"},
		"bound twice":    {"(a, a) := (1, 2)\n", "already declared in this scope"},
		"result type":    {"fn f() (Int, String) { (1, 2) }\n", ""},
	} {
		_, errs := check(t, tc.src)
		if tc.want == "" {
			if len(errs) == 0 {
				t.Errorf("%s: want an error", name)
			}
			continue
		}
		if !strings.Contains(messages(errs), tc.want) {
			t.Errorf("%s: want %q, got %q", name, tc.want, messages(errs))
		}
	}
}

func TestBindingTypesComeFromTheTuple(t *testing.T) {
	info, errs := check(t, "(n, s) := (1, \"a\")\n")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, ok := info.VarTypes["n"].(types.IntType); !ok {
		t.Errorf("n is %v, want int", info.VarTypes["n"])
	}
	if _, ok := info.VarTypes["s"].(types.StringType); !ok {
		t.Errorf("s is %v, want string", info.VarTypes["s"])
	}
}

// resultPair is the four ways two results can come out.
const resultPair = "type E struct { A, B }\nfn f(a Result[Int, E], b Result[String, E]) Int {\n  match (a, b) {\n%s\n  }\n}\n"

func TestTuplePatternsThatCoverEveryCase(t *testing.T) {
	for _, arms := range []string{
		"(Ok(x), Ok(y)) => 1, (Err(e), Ok(_)) => 2, (Ok(_), Err(e)) => 3, (Err(e1), Err(e2)) => 4",
		"(Ok(x), _) => 1, (Err(_), _) => 2",
		"(Ok(x), Ok(y)) => 1, _ => 2",
		"(a, b) => 1",
		"(Ok(_), Ok(_)) => 1, (Err(A), _) => 2, (Err(B), _) => 3, (Ok(_), Err(_)) => 4",
	} {
		_, errs := check(t, strings.Replace(resultPair, "%s", arms, 1))
		if len(errs) > 0 {
			t.Errorf("%s: unexpected errors %v", arms, errs)
		}
	}
}

func TestTuplePatternsThatMissAShape(t *testing.T) {
	for arms, missing := range map[string]string{
		// Each of the four arms dropped in turn.
		"(Err(e), Ok(_)) => 2, (Ok(_), Err(e)) => 3, (Err(e1), Err(e2)) => 4": "(Ok(_), Ok(_))",
		"(Ok(x), Ok(y)) => 1, (Ok(_), Err(e)) => 3, (Err(e1), Err(e2)) => 4":  "(Err(_), Ok(_))",
		"(Ok(x), Ok(y)) => 1, (Err(e), Ok(_)) => 2, (Err(e1), Err(e2)) => 4":  "(Ok(_), Err(_))",
		"(Ok(x), Ok(y)) => 1, (Err(e), Ok(_)) => 2, (Ok(_), Err(e)) => 3":     "(Err(_), Err(_))",
		"(Ok(x), _) => 1": "(Err(_), _)",
		"(Ok(x), Ok(y)) if x > 0 => 1, (Err(_), _) => 2, (Ok(_), Err(_)) => 3": "(Ok(_), Ok(_))",
		"(Ok(_), Ok(_)) => 1, (Err(A), _) => 2, (Ok(_), Err(_)) => 4":          "(Err(B), _)",
	} {
		_, errs := check(t, strings.Replace(resultPair, "%s", arms, 1))
		if len(errs) != 1 || !strings.Contains(errs[0].Message, "does not cover "+missing+";") {
			t.Errorf("%s: want an error naming %s, got %v", arms, missing, errs)
		}
	}
}

func TestTuplePatternsOverLiterals(t *testing.T) {
	_, errs := check(t, "fn f(p (Int, Int)) Int { match p { (0, _) => 0, (_, 0) => 1 } }\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "does not cover (_, _)") {
		t.Errorf("got %v", errs)
	}
	_, errs = check(t, "fn f(p (Int, Int)) Int { match p { (0, _) => 0, (_, 0) => 1, (_, _) => 2 } }\n")
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}

func TestNestedAndListPatternsInATuple(t *testing.T) {
	_, errs := check(t, "fn f(p ((Int, Int), List[Int])) Int { match p { ((a, b), []) => 0, ((a, b), [_, .._]) => 1 } }\n")
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	_, errs = check(t, "fn f(p ((Int, Int), List[Int])) Int { match p { ((a, b), []) => 0 } }\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "does not cover ((_, _), [_, .._])") {
		t.Errorf("got %v", errs)
	}
}

func TestTuplePatternBindingTypes(t *testing.T) {
	_, errs := check(t, "fn f(p (Int, String)) Int { match p { (a, b) => b } }\n")
	if len(errs) != 0 {
		// The arm gives a string where the function says int.
		if !strings.Contains(messages(errs), "String") {
			t.Errorf("got %v", errs)
		}
	} else {
		t.Error("want b to be a string, so the arm is not an int")
	}
	_, errs = check(t, "fn f(p (Int, String)) Int { match p { (a, b) => a + len(b) } }\n")
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	_, errs = check(t, "fn f(p (Int, Int)) Int { match p { (a, a) => a } }\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "a is bound twice") {
		t.Errorf("got %v", errs)
	}
}

func TestTuplePatternNeverMatches(t *testing.T) {
	for name, src := range map[string]string{
		"an int":      "fn f(n Int) Int { match n { (a, b) => 1, _ => 0 } }\n",
		"a list":      "fn f(n List[Int]) Int { match n { (a, b) => 1, _ => 0 } }\n",
		"other arity": "fn f(n (Int, Int, Int)) Int { match n { (a, b) => 1, _ => 0 } }\n",
	} {
		_, errs := check(t, src)
		if !strings.Contains(messages(errs), "can never match") {
			t.Errorf("%s: got %v", name, errs)
		}
	}
	// A value of no known type is checked when the program runs.
	if _, errs := check(t, "f := fn(x) { match x { (a, b) => a, _ => 0 } }\n"); len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}

func TestSiftIsTypedFromTheResults(t *testing.T) {
	_, errs := check(t, `rs List[Result[Int, String]] := [Ok(1), Err("x")]
(oks, errs) := partition(rs)
print(len(oks) + 1, len(errs) + 1)
total := match oks { [x, .._] => x + 1, _ => 0 }
msg := match errs { [e, .._] => e + "!", _ => "" }
`)
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	_, errs = check(t, "rs List[Result[Int, String]] := []\n(oks, errs) := partition(rs)\nprint(oks[0] + errs[0])\n")
	if !strings.Contains(messages(errs), "Cannot add") {
		// oks holds ints and errs strings: they cannot be added.
		t.Errorf("want the element types told apart, got %v", errs)
	}
	for src, want := range map[string]string{
		"print(partition())":              "partition",
		"print(partition([1, 2], 3))":     "partition",
		"(a, b, c) := partition([Ok(1)])": "can never match",
	} {
		if _, errs := check(t, src+"\n"); !strings.Contains(messages(errs), want) {
			t.Errorf("%s: got %v", src, errs)
		}
	}
}

func TestSiftIsPartitionInWhisker(t *testing.T) {
	if errs := wskCheck(t, "rs List[Result[Int, String]] := [Ok(1), Err(\"x\")]\n(oks, errs) := partition(rs)\nprint(oks, errs)\n"); len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
	if errs := wskCheck(t, "print(sift([]))\n"); len(errs) == 0 {
		t.Error("sift is not a Whisker name: Whisker writes partition")
	}
}

func TestSiftIsPure(t *testing.T) {
	_, errs := check(t, "fn f(rs List[Result[Int, String]]) Int {\n  (oks, errs) := partition(rs)\n  len(oks)\n}\nprint(f([]))\n")
	if len(errs) > 0 {
		t.Errorf("unexpected errors %v", errs)
	}
}
