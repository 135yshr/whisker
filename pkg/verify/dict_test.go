package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/checker"
	"github.com/135yshr/whisker-site/pkg/dialect"
	"github.com/135yshr/whisker-site/pkg/verify"
	"github.com/135yshr/whisker-site/pkg/whisker"
)

// translateWsk translates a Whisker function with the dialect, so that a reason
// is worded the way a Whisker program is.
func translateWsk(t *testing.T, src, fn string) error {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v", errs)
	}
	info, cerrs := checker.NewWithDialect(dialect.Whisker).Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v", cerrs)
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok && f.Name == fn {
			_, err := verify.Translate(prog, info, f, verify.WithDialect(dialect.Whisker))
			return err
		}
	}
	t.Fatalf("no function %s", fn)
	return nil
}

func verifyDictSrc(t *testing.T, src, fn string) verify.Report {
	t.Helper()
	return solveWith(t, mustTranslate(t, src, fn))
}

// The reproduction of the issue: a function that takes a Dict.
func TestADictParameterIsTranslated(t *testing.T) {
	rep := verifyDictSrc(t, "fn hasKey(d Dict[Int]) Bool\n  ensures result || !result\n{\n  true\n}\n", "hasKey")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestGetReadsADict(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"get of a literal":                      {"fn f(d Dict[Int]) Int\n  ensures result == 1\n{\n  unwrapOr(get({\"a\": 1}, \"a\"), 0)\n}\n", verify.Proved},
		"get after the literal's other key":     {"fn f(x Int) Int\n  ensures result == x\n{\n  unwrapOr(get({\"a\": 1, \"b\": x}, \"b\"), 0)\n}\n", verify.Proved},
		"a missing key is None":                 {"fn f() Bool\n  ensures result\n{\n  get({\"a\": 1}, \"b\") == None\n}\n", verify.Proved},
		"an empty dict has no key":              {"fn f() Dict[Int]\n  ensures get(result, \"a\") == None\n{\n  {}\n}\n", verify.Proved},
		"get of a parameter is not always Some": {"fn f(d Dict[Int]) Bool\n  ensures result\n{\n  get(d, \"a\") != None\n}\n", verify.Counterexample},
		"two keys can differ":                   {"fn f(d Dict[Int]) Int\n  ensures result == unwrapOr(get(d, \"b\"), 0)\n{\n  unwrapOr(get(d, \"a\"), 0)\n}\n", verify.Counterexample},
		"a requires about a key":                {"fn f(d Dict[Int]) Int\n  requires get(d, \"a\") != None\n  ensures result == result\n{\n  d[\"a\"]\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			rep := verifyDictSrc(t, tc.src, "f")
			if rep.Status != tc.want {
				t.Fatalf("want %s, got %+v", tc.want, rep)
			}
		})
	}
}

func TestDictIndexIsAnObligation(t *testing.T) {
	rep := verifyDictSrc(t, "fn f(d Dict[Int]) Int\n  ensures result == result\n{\n  d[\"a\"]\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, `d["a"]`) {
		t.Fatalf("want the index to be refuted, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn f(d Dict[Int]) Int\n  requires get(d, \"a\") != None\n  ensures result == unwrapOr(get(d, \"a\"), 0)\n{\n  d[\"a\"]\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
	// What a dict literal holds is there to be indexed.
	rep = verifyDictSrc(t, "fn f(x Int) Int\n  ensures result == x\n{\n  {\"a\": x}[\"a\"]\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestADictCounterexampleIsShownReadably(t *testing.T) {
	rep := verifyDictSrc(t, "fn f(d Dict[Int]) Bool\n  ensures get(d, \"a\") == None\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.HasPrefix(rep.Detail, `d = {"a": `) {
		t.Fatalf("want a counterexample that shows the dict, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn f(d Dict[Int]) Bool\n  ensures get(d, \"a\") != None\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || rep.Detail != "d = {}" {
		t.Fatalf("want the empty dict, got %+v", rep)
	}
}

func TestADictResultIsTranslated(t *testing.T) {
	rep := verifyDictSrc(t, "fn one(x Int) Dict[Int]\n  ensures get(result, \"k\") == Some(x)\n{\n  {\"k\": x}\n}\n", "one")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn one(x Int) Dict[Int]\n  ensures get(result, \"j\") != None\n{\n  {\"k\": x}\n}\n", "one")
	if rep.Status != verify.Counterexample {
		t.Fatalf("want a counterexample, got %+v", rep)
	}
}

func TestADictBindingAndACallee(t *testing.T) {
	rep := verifyDictSrc(t, "fn one(x Int) Dict[Int]\n  ensures get(result, \"k\") == Some(x)\n{\n  {\"k\": x}\n}\nfn f(x Int) Int\n  ensures result == x\n{\n  d := one(x)\n  d[\"k\"]\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestDictsInAConditional(t *testing.T) {
	rep := verifyDictSrc(t, "fn pick(b Bool, x Int) Int\n  ensures result == x\n{\n  d := if b { {\"k\": x} } else { {\"k\": x, \"j\": 0} }\n  d[\"k\"]\n}\n", "pick")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestDictsInATuple(t *testing.T) {
	rep := verifyDictSrc(t, "fn f(p (Dict[Int], Int)) Bool\n  ensures result || !result\n{\n  true\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestDictValuesOfOtherSorts(t *testing.T) {
	rep := verifyDictSrc(t, "fn f(d Dict[String]) Bool\n  ensures result\n{\n  unwrapOr(get(d, \"a\"), \"x\") + \"\" == unwrapOr(get(d, \"a\"), \"x\")\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
	rep = verifyDictSrc(t, "fn f(d Dict[List[Int]]) Bool\n  ensures result\n{\n  get(d, \"a\") == None\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Detail, `"a": [`) {
		t.Fatalf("want a dict of lists shown, got %+v", rep)
	}
}

func TestDictSizeAndKeysAndEqualityAreRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want string
	}{
		"len":            {"fn f(d Dict[Int]) Int\n  ensures result >= 0\n{\n  len(d)\n}\n", "the length of a Dict (len(d)) is not supported"},
		"keys":           {"fn f(d Dict[Int]) List[String]\n  ensures result == result\n{\n  keys(d)\n}\n", "keys of a Dict is not supported"},
		"equality":       {"fn f(a Dict[Int], b Dict[Int]) Bool\n  ensures result || !result\n{\n  a == b\n}\n", "comparing a Dict with a == b is not supported"},
		"inequality":     {"fn f(a Dict[Int], b Dict[Int]) Bool\n  ensures result || !result\n{\n  a != b\n}\n", "comparing a Dict with a != b is not supported"},
		"tuple holding":  {"fn f(a (Dict[Int], Int), b (Dict[Int], Int)) Bool\n  ensures result || !result\n{\n  a == b\n}\n", "comparing a Dict with a == b is not supported"},
		"list of dicts":  {"fn f(a List[Dict[Int]]) Bool\n  ensures result || !result\n{\n  true\n}\n", "a list of dicts (Dict[Int]) is not something a contract can say yet"},
		"dict of dicts":  {"fn f(a Dict[Dict[Int]]) Bool\n  ensures result || !result\n{\n  true\n}\n", "a dict of dicts is not something a contract can say yet"},
		"dict of floats": {"fn f(a Dict[Float]) Bool\n  ensures result || !result\n{\n  true\n}\n", "a dict of Floats is not something a contract can say yet"},
		"struct field":   {"type Box struct { d Dict[Int] }\nfn f(a Box) Bool\n  ensures result || !result\n{\n  true\n}\n", "a dict (Dict[Int]) is not something a field can hold yet"},
	} {
		t.Run(name, func(t *testing.T) {
			err := translateWsk(t, tc.src, "f")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal with %q, got %v", tc.want, err)
			}
		})
	}
}

func TestDictRefusalsNameTheMeowWords(t *testing.T) {
	_, err := translate(t, "meow f(d basket[int]) int\n  vow prey >= 0\n{\n  len(d)\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "the length of a basket (dict) (len(d)) is not supported") {
		t.Fatalf("want the meow words, got %v", err)
	}
	_, err = translate(t, "meow f(d basket[int]) litter[string]\n  vow prey == prey\n{\n  scent(d)\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "scent of a basket (dict) is not supported") {
		t.Fatalf("want the meow words, got %v", err)
	}
}

func TestADictInMeow(t *testing.T) {
	v := mustTranslate(t, "meow f(d basket[int]) int\n  vow prey == 1\n{\n  settle(snag({\"a\": 1}, \"a\"), 0)\n}\n", "f")
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}
