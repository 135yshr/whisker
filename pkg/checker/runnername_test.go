package checker_test

import (
	"strings"
	"testing"
)

// A helper with a name the test runner keeps has side effects in any file, and
// the message says that it is the name that does it.
func TestCallOfAFunctionNamedForTheRunnerSaysWhy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, src, want string }{
		{"a call", "fn propHolds(n Int) Bool {\n  n == n\n}\nfn use(n Int) Bool {\n  propHolds(n)\n}\n",
			"cannot call propHolds, which its name makes a property: a name that starts with prop is kept"},
		{"a callback", "fn exampleOne(n Int) Int {\n  n\n}\nfn use(ns List[Int]) List[Int] {\n  map(ns, exampleOne)\n}\n",
			"cannot call map with exampleOne, which its name makes an example"},
		{"not kept", "fn property(n Int) Bool {\n  n == n\n}\nfn use(n Int) Bool {\n  property(n)\n}\n", ""},
		{"marked", "effect fn propSay(n Int) {\n  print(n)\n}\nfn use(n Int) {\n  propSay(n)\n}\n", "cannot call propSay, which has side effects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := effectErrs(t, tc.src)
			if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
				t.Errorf("errors %q, want %q", got, tc.want)
			}
		})
	}
}
