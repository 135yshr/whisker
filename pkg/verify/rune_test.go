package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

func verifyRuneSrc(t *testing.T, src, fn string) verify.Report {
	t.Helper()
	return solveWith(t, mustTranslate(t, src, fn))
}

// A Rune is a 32-bit vector read as unsigned, and a parameter of the type is a
// code point: in range, and not a surrogate.
func TestARuneIsAnUnsignedBitVectorOfACodePoint(t *testing.T) {
	v := mustTranslate(t, "fn isLower(c Rune) Bool\n  ensures result == (c >= 'a' && c <= 'z')\n{\n  c >= 'a' && c <= 'z'\n}\n", "isLower")
	if len(v.Params) != 1 || v.Params[0].Bits != 32 || v.Params[0].Signed {
		t.Errorf("params %+v, want one unsigned 32-bit", v.Params)
	}
	s := script(v)
	for _, want := range []string{"(_ BitVec 32)", "bvuge", "bvule", "(_ bv97 32)", "(_ bv1114111 32)", "(_ bv55296 32)", "(_ bv57343 32)"} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q:\n%s", want, s)
		}
	}
	for _, not := range []string{"bvslt", "bvsge", "bvsle"} {
		if strings.Contains(s, not) {
			t.Errorf("script has the signed %q:\n%s", not, s)
		}
	}
}

func TestRuneComparisonsAreProved(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"literal compare":          {"fn f(c Rune) Bool\n  ensures result == (c == 'a')\n{\n  c == 'a'\n}\n", verify.Proved},
		"lower is not upper":       {"fn f(c Rune) Bool\n  requires c >= 'a' && c <= 'z'\n  ensures result == false\n{\n  c >= 'A' && c <= 'Z'\n}\n", verify.Proved},
		"wrong bound":              {"fn f(c Rune) Bool\n  ensures result\n{\n  c < 'z'\n}\n", verify.Counterexample},
		"not equal":                {"fn f(a Rune, b Rune) Bool\n  requires a < b\n  ensures result\n{\n  a != b\n}\n", verify.Proved},
		"a code point is in range": {"fn f(c Rune) Bool\n  ensures result\n{\n  runeToInt(c) <= 1114111\n}\n", verify.Proved},
		"never a surrogate":        {"fn f(c Rune) Bool\n  ensures result\n{\n  runeToInt(c) < 55296 || runeToInt(c) > 57343\n}\n", verify.Proved},
		"never negative":           {"fn f(c Rune) Bool\n  ensures result\n{\n  runeToInt(c) >= 0\n}\n", verify.Proved},
		"the last one":             {"fn f(c Rune) Bool\n  ensures result\n{\n  runeToInt(c) < 1114111\n}\n", verify.Counterexample},
		"a literal's code":         {"fn f(c Rune) Bool\n  ensures result\n{\n  runeToInt('あ') == 12354\n}\n", verify.Proved},
	} {
		if rep := verifyRuneSrc(t, tc.src, "f"); rep.Status != tc.want {
			t.Errorf("%s: want %s, got %+v", name, tc.want, rep)
		}
	}
}

func TestIntToRuneAnswersAnOption(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"the letter":             {"fn f(n Int) Bool\n  requires n == 97\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => c == 'a'\n    None => false\n  }\n}\n", verify.Proved},
		"a surrogate is none":    {"fn f(n Int) Bool\n  requires n >= 55296 && n <= 57343\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => false\n    None => true\n  }\n}\n", verify.Proved},
		"negative is none":       {"fn f(n Int) Bool\n  requires n < 0\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => false\n    None => true\n  }\n}\n", verify.Proved},
		"above the last is none": {"fn f(n Int) Bool\n  requires n > 1114111\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => false\n    None => true\n  }\n}\n", verify.Proved},
		"the round trip":         {"fn f(n Int) Bool\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => runeToInt(c) == n\n    None => true\n  }\n}\n", verify.Proved},
		"every int is a rune":    {"fn f(n Int) Bool\n  ensures result\n{\n  match intToRune(n) {\n    Some(c) => true\n    None => false\n  }\n}\n", verify.Counterexample},
		"and back":               {"fn f(c Rune) Bool\n  ensures result\n{\n  intToRune(runeToInt(c)) == Some(c)\n}\n", verify.Proved},
	} {
		if rep := verifyRuneSrc(t, tc.src, "f"); rep.Status != tc.want {
			t.Errorf("%s: want %s, got %+v", name, tc.want, rep)
		}
	}
}

// A counterexample shows a Rune as it is written in a program, and as a
// literal in the arguments a confirming run is given.
func TestARuneCounterexampleIsAnRuneLiteral(t *testing.T) {
	rep := verifyRuneSrc(t, "fn f(c Rune) Bool\n  requires c >= 'a'\n  ensures c != 'b'\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || rep.Detail != "c = 'b'" {
		t.Fatalf("want c = 'b', got %+v", rep)
	}
	if len(rep.Args) != 1 || rep.Args[0] != "'b'" {
		t.Errorf("args = %q, want 'b'", rep.Args)
	}
	rep = verifyRuneSrc(t, "fn f(c Rune) Bool\n  requires c > '\\u{D7FF}'\n  ensures c == 'a'\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.HasPrefix(rep.Detail, "c = '") {
		t.Fatalf("got %+v", rep)
	}
	// What the solver may pick is always a code point.
	if strings.Contains(rep.Detail, `\u{d8`) || strings.Contains(rep.Detail, `\u{d9`) || strings.Contains(rep.Detail, `\u{da`) || strings.Contains(rep.Detail, `\u{db`) || strings.Contains(rep.Detail, `\u{dc`) || strings.Contains(rep.Detail, `\u{dd`) || strings.Contains(rep.Detail, `\u{de`) || strings.Contains(rep.Detail, `\u{df`) {
		t.Errorf("a surrogate: %s", rep.Detail)
	}
}

func TestARuneInATupleParameter(t *testing.T) {
	rep := verifyRuneSrc(t, "fn f(p (Rune, Int)) Bool\n  ensures result\n{\n  match p {\n    (c, n) => runeToInt(c) >= 0\n  }\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Errorf("want proved, got %+v", rep)
	}
}

// A Rune in a list, a struct or a type of its own, or in a function type, is
// not read yet: it would have to be made a code point at each element.
func TestARuneInsideOtherTypesIsRefused(t *testing.T) {
	for name, src := range map[string]string{
		"list":   "fn f(cs List[Rune]) Bool\n  ensures result\n{\n  true\n}\n",
		"option": "fn f(c Option[Rune]) Bool\n  ensures result\n{\n  true\n}\n",
		"struct": "type P struct { c Rune }\nfn f(p P) Bool\n  ensures result\n{\n  true\n}\n",
		"fn":     "fn f(g fn(Rune) Bool) Bool\n  ensures result\n{\n  true\n}\n",
		"dict":   "fn f(d Dict[Rune]) Bool\n  ensures result\n{\n  true\n}\n",
	} {
		_, err := translate(t, src, "f")
		if err == nil || !strings.Contains(err.Error(), "a Rune inside") {
			t.Errorf("%s: err = %v, want a refusal that says a Rune inside is not read yet", name, err)
		}
	}
}

// toRunes and runesToString take UTF-8 apart and put it together, which is a
// later stage: they are refused with the reason.
func TestToRunesAndRunesToStringAreRefused(t *testing.T) {
	for name, src := range map[string]string{
		"toRunes":       "fn f(s String) Bool\n  ensures result\n{\n  len(toRunes(s)) >= 0\n}\n",
		"runesToString": "fn f(c Rune) Bool\n  ensures result\n{\n  len(runesToString([c])) >= 0\n}\n",
	} {
		_, err := translate(t, src, "f")
		if err == nil || !strings.Contains(err.Error(), "UTF-8") || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v, want a refusal that names it and says UTF-8 is not read yet", name, err)
		}
	}
}
