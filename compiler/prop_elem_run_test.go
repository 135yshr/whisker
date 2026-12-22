package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A List[String] parameter is given lists of strings, and a failing input
// shrinks to a list of one empty string, written [""], not to a list of ints.
func TestPropListOfStringIsRunOnStrings(t *testing.T) {
	t.Parallel()
	out, failed := runProps(t, "fn propA(xs List[String]) {\n  print(xs)\n  assert(true)\n}\n", "WHISKER_PROP_SEED=3")
	if failed || !strings.Contains(out, `"`) {
		t.Fatalf("should pass and print strings:\n%s", out)
	}
	if strings.Contains(out, "9223372036854775807") {
		t.Fatalf("an Int was generated:\n%s", out)
	}
	out, failed = runProps(t, "fn propB(xs List[String]) {\n  assert(len(xs) == 0)\n}\n", "WHISKER_PROP_SEED=3")
	if !failed || !strings.Contains(out, `xs = [""]`+"\n") {
		t.Fatalf("should fail and shrink to one empty string:\n%s", out)
	}
}

func TestPropListOfOtherElementTypes(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	cases := map[string]struct{ src, want string }{
		"uint":  {"fn propA(xs List[UInt]) {\n  print(xs)\n  assert(true)\n}\n", "18446744073709551615"},
		"float": {"fn propA(xs List[Float]) {\n  print(xs)\n  assert(true)\n}\n", "."},
		"bool":  {"fn propA(xs List[Bool]) {\n  print(xs)\n  assert(true)\n}\n", "true"},
		"nest":  {"fn propA(xs List[List[Int]]) {\n  print(xs)\n  assert(true)\n}\n", "[["},
		"bare":  {"fn propA(xs List) {\n  print(xs)\n  assert(true)\n}\n", "9223372036854775807"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, failed := runProps(t, tc.src, "WHISKER_PROP_SEED=1")
			if failed || !strings.Contains(out, tc.want) {
				t.Fatalf("want output containing %q:\n%s", tc.want, out)
			}
		})
	}
}

func TestPropWhiskerListOfUInt(t *testing.T) {
	t.Parallel()
	out, failed := runPropsWith(t, whiskerCompiler(), "p_test.wsk",
		"fn propA(xs List[UInt]) {\n  print(xs)\n  assert(true)\n}\n", "WHISKER_PROP_SEED=1")
	if failed || !strings.Contains(out, "18446744073709551615") {
		t.Fatalf("should reach the largest UInt in a list:\n%s", out)
	}
}

// The contract check of a function uses the same generators.
func TestContractOfListOfStringParam(t *testing.T) {
	t.Parallel()
	out, failed := runWithCompanion(t, `
fn same(xs List[String]) List[String]
  ensures len(result) == 0
{
  xs
}
`, anyTest, "WHISKER_PROP_SEED=3")
	if !failed || !strings.Contains(out, `xs = [""]`) {
		t.Errorf("failed=%v, want a counter-example [\"\"]:\n%s", failed, out)
	}
}
