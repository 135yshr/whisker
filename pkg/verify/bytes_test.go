package verify_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// A string is a sequence of bytes: the script says so first, before the logic.
func TestAScriptWithStringsSetsTheByteAlphabet(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn f(s String) Bool\n  ensures result == (s == \"x\")\n{\n  s == \"x\"\n}\n", "f")
	if s := script(v); !strings.Contains(s, "(set-option :encoding ascii)\n(set-logic ALL)") {
		t.Errorf("the encoding option is not set before the logic:\n%s", s)
	}
	v = mustTranslate(t, "fn f(n Int) Bool\n  ensures result\n{\n  n == n\n}\n", "f")
	if s := script(v); strings.Contains(s, "set-option") {
		t.Errorf("a script without strings sets the encoding:\n%s", s)
	}
}

// A literal is its UTF-8 bytes, each one character of the solver's.
func TestAStringLiteralIsItsBytes(t *testing.T) {
	t.Parallel()
	v := mustTranslate(t, "fn f(s String) Bool\n  ensures result == (s == \"x\")\n{\n  s == \"é\"\n}\n", "f")
	if s := script(v); !strings.Contains(s, `"\u{c3}\u{a9}"`) {
		t.Errorf("literal is not its bytes:\n%s", s)
	}
}

func TestTheLengthOfAStringIsItsBytes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"literal":       {"fn f(s String) Bool\n  ensures result\n{\n  len(\"ab\") == 2\n}\n", verify.Proved},
		"concatenation": {"fn f(a String, b String) Bool\n  ensures result\n{\n  len(a + b) == len(a) + len(b)\n}\n", verify.Proved},
		"not negative":  {"fn f(s String) Int\n  ensures result >= 0\n{\n  len(s)\n}\n", verify.Proved},
		"two bytes":     {"fn f(s String) Bool\n  ensures result\n{\n  len(\"é\") == 1\n}\n", verify.Counterexample},
		"two bytes ok":  {"fn f(s String) Bool\n  ensures result\n{\n  len(\"é\") == 2\n}\n", verify.Proved},
		"wrong length":  {"fn f(s String) Bool\n  ensures result\n{\n  len(s) == 3\n}\n", verify.Counterexample},
	} {
		if rep := verifyStringSrc(t, tc.src, "f"); rep.Status != tc.want {
			t.Errorf("%s: want %s, got %+v", name, tc.want, rep)
		}
	}
}

// A string of bytes that are not UTF-8 is shown as Go shows it, and written
// for the confirming run as a placeholder that stands for the bytes: Whisker
// has no escape for a byte.
func TestAStringOfBytesThatAreNotUTF8(t *testing.T) {
	t.Parallel()
	rep := verifyStringSrc(t, "fn f(s String) Bool\n  requires len(s) == 1\n  ensures toBytes(s)[0] < 128\n{\n  true\n}\n", "f")
	if rep.Status != verify.Counterexample {
		t.Fatalf("want a counterexample, got %+v", rep)
	}
	if !strings.HasPrefix(rep.Detail, `s = "\x`) {
		t.Errorf("want the bytes shown as Go does, got %q", rep.Detail)
	}
	if len(rep.Args) != 1 || len(rep.Raw) != 1 {
		t.Fatalf("want one argument standing for one raw string, got %q and %q", rep.Args, rep.Raw)
	}
	raw, ok := rep.Raw[strings.Trim(rep.Args[0], `"`)]
	if !ok || len(raw) != 1 || raw[0] < 0x80 {
		t.Errorf("the placeholder %s does not stand for the bytes: %q", rep.Args[0], rep.Raw)
	}
}

// A string that is valid UTF-8 is written as source and needs no placeholder.
// A string of the model's that is valid UTF-8 never reads as a placeholder,
// even one that is written as the placeholders are named.
func TestAPlaceholderIsNoOtherArgument(t *testing.T) {
	t.Parallel()
	src := "fn f(a String, b String) Bool\n  requires a == \"whisker-raw-bytes-0\" && toBytes(b) == [255]\n  ensures result\n{\n  false\n}\n"
	rep := verifyStringSrc(t, src, "f")
	if rep.Status != verify.Counterexample || len(rep.Args) != 2 || len(rep.Raw) != 1 {
		t.Fatalf("want a counterexample with one raw string, got %+v", rep)
	}
	all := strings.Join(rep.Args, " ")
	for placeholder := range rep.Raw {
		if n := strings.Count(all, strconv.Quote(placeholder)); n != 1 {
			t.Errorf("the placeholder %s is in the arguments %d times: %q", placeholder, n, rep.Args)
		}
	}
}

func TestAStringOfUTF8NeedsNoPlaceholder(t *testing.T) {
	t.Parallel()
	rep := verifyStringSrc(t, "fn f(s String) Bool\n  ensures result == false\n{\n  s == \"é\"\n}\n", "f")
	if rep.Status != verify.Counterexample || len(rep.Raw) != 0 || len(rep.Args) != 1 || rep.Args[0] != `"é"` {
		t.Fatalf("got %+v", rep)
	}
}

// What toBytes gives is tied to the string: a string the solver knows is not
// given other bytes, so the counterexamples are real ones.
func TestToBytesIsTiedToTheString(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"one byte":      {"fn h(s String) Bool\n  requires s == \"A\"\n  ensures toBytes(s) == [65]\n{\n  true\n}\n", verify.Proved},
		"wrong byte":    {"fn h(s String) Bool\n  requires s == \"A\"\n  ensures toBytes(s) == [66]\n{\n  true\n}\n", verify.Counterexample},
		"several bytes": {"fn h(s String) Bool\n  requires s == \"abc\"\n  ensures toBytes(s) == [97, 98, 99]\n{\n  true\n}\n", verify.Proved},
		"printable":     {"fn allUsable(s String) Bool\n  requires s == \"abc\"\n  ensures result\n{\n  filter(toBytes(s), fn(b) { b < 33 || b > 126 }) == []\n}\n", verify.Proved},
		"concatenated":  {"fn h(a String) Bool\n  requires a == \"x\"\n  ensures toBytes(a + \"y\") == [120, 121]\n{\n  true\n}\n", verify.Proved},
	} {
		fn := "h"
		if name == "printable" {
			fn = "allUsable"
		}
		rep := verifyStringSrc(t, tc.src, fn)
		if rep.Status != tc.want {
			t.Errorf("%s: want %s, got %+v", name, tc.want, rep)
		}
		if tc.want == verify.Counterexample && rep.Detail != `s = "A"` {
			t.Errorf("%s: got %q", name, rep.Detail)
		}
	}
}

// A string longer than the solver is told the bytes of may be given bytes that
// are not its own, and what it found is then not reported as a counterexample.
// toBytes in a function given to filter is said of the element the function
// is translated with, not of each element, so a model that rests on it is
// not a counterexample.
func TestBytesInAFunctionGivenToFilterAreNotAnAnswer(t *testing.T) {
	t.Parallel()
	rep := verifyStringSrc(t, "fn g(xs List[String]) Int\n  ensures result == 0\n{\n  len(filter(xs, fn(x) { x == \"aaaaaA\" && toBytes(x)[5] != 65 }))\n}\n", "g")
	if rep.Status != verify.Unknown || !strings.Contains(rep.Detail, "function given to map, filter or fold") {
		t.Fatalf("want unknown for the bytes, got %+v", rep)
	}
}

// A callee opened to confirm a counterexample may take bytes the function
// did not: they are checked in that model too.
func TestBytesOfAnOpenedCalleeAreChecked(t *testing.T) {
	t.Parallel()
	src := "fn helper(s String) Bool\n  requires len(s) == 5\n  ensures true\n{\n  toBytes(s)[4] == 111\n}\n\nfn f(s String) Bool\n  requires s == \"hello\"\n  ensures result\n{\n  helper(s)\n}\n"
	rep := verifyStringSrc(t, src, "f")
	if rep.Status != verify.Unknown {
		t.Fatalf("want unknown, got %+v", rep)
	}
}

func TestBytesTheSolverDoesNotKnowAreNotAnAnswer(t *testing.T) {
	t.Parallel()
	rep := verifyStringSrc(t, "fn h(s String) Bool\n  requires s == \"hello\"\n  ensures toBytes(s) == [104, 101, 108, 108, 111]\n{\n  true\n}\n", "h")
	if rep.Status != verify.Unknown || !strings.Contains(rep.Detail, "bytes of a string did not match the string") {
		t.Fatalf("want unknown for the bytes, got %+v", rep)
	}
}

func TestToBytesIsVerified(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want verify.Status
	}{
		"length": {"fn f(s String) Bool\n  ensures result\n{\n  len(toBytes(s)) == len(s)\n}\n", verify.Proved},
		"range":  {"fn f(s String) Bool\n  ensures result\n{\n  filter(toBytes(s), fn(b) { b < 0 || b > 255 }) == []\n}\n", verify.Proved},
		"usable": {"fn f(s String) Bool\n  ensures result\n{\n  filter(toBytes(\"abc\"), fn(b) { b < 33 || b > 126 }) == []\n}\n", verify.Proved},
		"space":  {"fn f(s String) Bool\n  ensures result\n{\n  filter(toBytes(\"a b\"), fn(b) { b < 33 || b > 126 }) != []\n}\n", verify.Proved},
		"false":  {"fn f(s String) Bool\n  ensures result\n{\n  toBytes(s) == []\n}\n", verify.Counterexample},
		"accent": {"fn f(s String) Bool\n  ensures result\n{\n  toBytes(\"é\") == [195, 169]\n}\n", verify.Proved},
		"first":  {"fn f(s String) Bool\n  requires s != \"\"\n  ensures result\n{\n  toBytes(s)[0] < 256\n}\n", verify.Proved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if rep := verifyStringSrc(t, tc.src, "f"); rep.Status != tc.want {
				t.Errorf("want %s, got %+v", tc.want, rep)
			}
		})
	}
}
