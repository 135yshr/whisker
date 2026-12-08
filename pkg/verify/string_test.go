package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

func verifyStringSrc(t *testing.T, src, fn string) verify.Report {
	t.Helper()
	return solveWith(t, mustTranslate(t, src, fn))
}

// The reproduction of the issue: a function that decides on a String.
func TestAStringEqualityIsProved(t *testing.T) {
	rep := verifyStringSrc(t, "fn isActive(status String) Bool\n  ensures result == (status == \"active\")\n{\n  status == \"active\"\n}\n", "isActive")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved, got %+v", rep)
	}
}

func TestAStringCounterexampleIsShownReadably(t *testing.T) {
	rep := verifyStringSrc(t, "fn isActive(status String) Bool\n  ensures result\n{\n  status == \"active\"\n}\n", "isActive")
	if rep.Status != verify.Counterexample || !strings.HasPrefix(rep.Detail, `status = "`) {
		t.Fatalf("want a counterexample with a quoted string, got %+v", rep)
	}
	rep = verifyStringSrc(t, "fn f(s String) Bool\n  ensures result == false\n{\n  s == \"say \\\"hi\\\"é\"\n}\n", "f")
	if rep.Status != verify.Counterexample || rep.Detail != `s = "say \"hi\"é"` {
		t.Fatalf("want the literal quoted back, got %+v", rep)
	}
}

func TestStringConcatenation(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"concat is not commutative": {"fn f(a String, b String) Bool\n  ensures result\n{\n  a + b == b + a\n}\n", verify.Counterexample},
		"concat empty":              {"fn f(a String) Bool\n  ensures result\n{\n  a + \"\" == a\n}\n", verify.Proved},
		"associative":               {"fn f(a String, b String, c String) Bool\n  ensures result\n{\n  (a + b) + c == a + (b + c)\n}\n", verify.Proved},
		"not equal":                 {"fn f(a String) Bool\n  ensures result == !(a == \"x\")\n{\n  a != \"x\"\n}\n", verify.Proved},
	} {
		if rep := verifyStringSrc(t, tc.src, "f"); rep.Status != tc.want {
			t.Errorf("%s: want %s, got %+v", name, tc.want, rep)
		}
	}
}

func TestStringResultIfAndMatch(t *testing.T) {
	src := "fn label(n Int) String\n  ensures result == \"neg\" || result == \"nonneg\"\n{\n  if n < 0 { \"neg\" } else { \"nonneg\" }\n}\n"
	if rep := verifyStringSrc(t, src, "label"); rep.Status != verify.Proved {
		t.Errorf("if: %+v", rep)
	}
	src = "fn code(s String) Int\n  ensures result >= 0 && result <= 2\n{\n  match s {\n    \"a\" => 0,\n    \"b\" => 1,\n    _ => 2\n  }\n}\n"
	if rep := verifyStringSrc(t, src, "code"); rep.Status != verify.Proved {
		t.Errorf("match: %+v", rep)
	}
	src = "fn greet(name String) String\n  ensures result != \"\"\n{\n  g := \"hi \"\n  g + name\n}\n"
	if rep := verifyStringSrc(t, src, "greet"); rep.Status != verify.Proved {
		t.Errorf("local: %+v", rep)
	}
}

func TestStringLiteralsAreEscaped(t *testing.T) {
	v := mustTranslate(t, "fn f(s String) Bool\n  ensures result == (s == \"x\")\n{\n  s == \"a\\\\u{41}\\\"\\n\"\n}\n", "f")
	if s := script(v); !strings.Contains(s, `"a\u{5c}u{41}""\u{a}"`) {
		t.Errorf("literal not escaped for SMT-LIB:\n%s", s)
	}
}

// len counts bytes in a program and characters in the solver: not translated.
func TestTheLengthOfAStringIsNotTranslated(t *testing.T) {
	_, err := translate(t, "fn f(s String) Int\n  ensures result >= 0\n{\n  len(s)\n}\n", "f")
	if err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("want a refusal naming bytes, got %v", err)
	}
}

// A top-level binding of a string is a constant, as one of a number is: the
// name stands for its value, a concatenation of constants included.
func TestAStringConstantIsRead(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"equal":         {"active := \"active\"\n\nfn f(s String) Bool\n  ensures result == (s == active)\n{\n  s == \"active\"\n}\n", verify.Proved},
		"not equal":     {"active := \"active\"\n\nfn f(s String) Bool\n  ensures result == (s != active)\n{\n  s == \"active\"\n}\n", verify.Counterexample},
		"concatenation": {"greeting := \"hello, \" + \"world\"\n\nfn f(s String) Bool\n  ensures result == (s == \"hello, world\")\n{\n  s == greeting\n}\n", verify.Proved},
		"compared":      {"a := \"x\"\nsame := a == \"x\"\n\nfn f(n Int) Bool\n  ensures result\n{\n  same\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			if rep := verifyStringSrc(t, tc.src, "f"); rep.Status != tc.want {
				t.Fatalf("want %v, got %+v", tc.want, rep)
			}
		})
	}
	// A character past U+2FFFF is not something the solver's strings hold.
	refused(t, "bad := \"\U000E0001\"\n\nfn f(s String) Bool\n  ensures result || !result\n{\n  s == bad\n}\n", "is not a parameter or a local")
}

// A string parameter is never the measure of a recursion: an integer that
// decreases is, wherever it is among the parameters.
func TestAStringIsNotARecursionMeasure(t *testing.T) {
	rep := verifyStringSrc(t, "fn f(s String, n Int) Int\n  requires n >= 0\n  ensures result >= 0\n{\n  if n == 0 { 0 } else { f(s + \"x\", n - 1) }\n}\n", "f")
	if rep.Status != verify.Proved {
		t.Fatalf("want proved on n, got %+v", rep)
	}
	refused(t, "fn f(s String) Int\n  ensures result >= 0\n{\n  if s == \"\" { 0 } else { f(\"\") }\n}\n", "it calls itself (recursion)")
}
