package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

// A seed of the wrong type used to reach the Go compiler as a build error
// (`mismatched type in call to (*testing.F).Add`), and only under `-fuzz`. It
// is a compile error now, found by `whisker test` as well, that says how to write
// the number the parameter wants.
func TestASeedOfAnotherNumberTypeIsACompileErrorWithoutFuzz(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"uint gets int":  {"fn fuzzA(x UInt) {\n  seed(7)\n}\n", "write 7u"},
		"int gets uint":  {"fn fuzzA(x Int) {\n  seed(7u)\n}\n", "write 7"},
		"float gets int": {"fn fuzzA(x Float) {\n  seed(7)\n}\n", "write 7.0"},
		"int gets float": {"fn fuzzA(x Int) {\n  seed(7.0)\n}\n", "write 7"},
		"prop uint":      {"fn propA(x UInt) {\n  seed(7)\n  assert(true)\n}\n", "write 7u"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := whiskerCompiler().CompileTestToGo(tc.src, "s_test.wsk")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CompileTestToGo: got %v, want %q", err, tc.want)
			}
			if said := dialect.Whisker.Say(err.Error()); !strings.Contains(said, "s_test.wsk:2:") || !strings.Contains(said, "error:") {
				t.Errorf("error %q should carry its position and open with error:", said)
			}
			if strings.HasPrefix(tc.src, "fn fuzz") {
				if _, _, _, err := whiskerCompiler().CompileFuzzToGo(tc.src, "s_fuzz.wsk"); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("CompileFuzzToGo: got %v, want %q", err, tc.want)
				}
			}
		})
	}
}

func TestWhiskerSeedErrorsAreInWhiskersVoice(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"uint gets int":  {"fn fuzzA(x UInt) {\n  seed(7)\n}\n", "write 7u"},
		"float gets int": {"fn fuzzA(x Float) {\n  seed(7)\n}\n", "write 7.0"},
		"not a literal":  {"fn fuzzA(x Int) {\n  seed(1 + 2)\n}\n", "must be a literal"},
		"litter":         {"fn fuzzA(xs List[Int]) {\n  assert(true)\n}\n", "cannot be fuzzed"},
		"count":          {"fn propA(x Int) {\n  seed(1, 2)\n  assert(true)\n}\n", "seed 1 has 2 values"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := whiskerCompiler().CompileTestToGo(tc.src, "s_test.wsk")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			said := dialect.Whisker.Say(err.Error())
			if !strings.Contains(said, "s_test.wsk:") || !strings.Contains(said, "error:") || strings.Contains(said, "Hiss!") {
				t.Errorf("said %q, want Whisker's error: with a position", said)
			}
		})
	}
}

// A fuzz seed that is not a literal used to become 0 without a word.
func TestAFuzzSeedThatIsNotALiteralIsACompileError(t *testing.T) {
	for name, src := range map[string]string{
		"a name":     "x := 1\nfn fuzzA(n Int) {\n  seed(x)\n}\n",
		"arithmetic": "fn fuzzA(n Int) {\n  seed(1 + 2)\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, _, err := whiskerCompiler().CompileFuzzToGo(src, "s_fuzz.wsk"); err == nil || !strings.Contains(err.Error(), "must be a literal") {
				t.Errorf("got %v", err)
			}
		})
	}
}

// A prop seed may be an expression, as it always could.
func TestAPropSeedMayStillBeAnExpression(t *testing.T) {
	src := "fn propA(x Int) {\n  seed(1 + 2)\n  assert(true)\n}\n"
	if _, err := whiskerCompiler().CompileTestToGo(src, "s_test.wsk"); err != nil {
		t.Errorf("got %v", err)
	}
}

// Seeds of the right types give the Go fuzz corpus entries of the right Go types.
func TestFuzzSeedsOfTheRightTypesBecomeCorpusEntries(t *testing.T) {
	src := "fn fuzzA(i Int, u UInt, f Float, s String, b Bool) {\n  seed(-3, 7u, 1.5, \"a\", true)\n  assert(true)\n}\n"
	_, tests, _, err := whiskerCompiler().CompileFuzzToGo(src, "s_fuzz.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if want := `f.Add(int64(-3), uint64(7), float64(1.5), "a", true)`; !strings.Contains(tests, want) {
		t.Errorf("generated Go has no %s:\n%s", want, tests)
	}
}
