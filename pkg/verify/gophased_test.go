package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// convertedGo hands what it holds to what writes through it, and converts
// what that gives.
const convertedGo = `import "strings"

type Tag string

func cut(s *string, sep string) (after string) {
	parts := strings.SplitN(*s, sep, 2)
	if len(parts) == 2 {
		*s = parts[0]
		after = parts[1]
	}
	return after
}

func Parts(s string) string {
	meta := cut(&s, "+")
	pre := Tag(cut(&s, "-"))
	return s + "|" + string(pre) + "|" + meta
}

func next(n *int) int {
	*n += 100
	return *n * 3
}

func Narrow(a int) int {
	x := int8(next(&a))
	var y = uint8((next(&a)))
	return int(x)*1000000 + int(y)*1000 + a
}

func Returned(a int) (int8, bool) {
	return int8(next(&a)), true
}
`

// theModelAgreesWithGo compares each of the functions names of src, and of
// those they call, with its model on generated inputs.
func theModelAgreesWithGo(t *testing.T, src string, names ...string) {
	t.Helper()
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + src}, names...)
	seen := map[string]bool{}
	for _, f := range funcs {
		if seen[f.Qualified] {
			continue
		}
		seen[f.Qualified] = true
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}

// provedAndNot is a contract of call that holds, and one that does not.
type provedAndNot struct{ params, call, typ, requires, holds, broken string }

// isProvedAndNot checks of each of cases that the contract of what calls src
// that holds is proved, and that the other one has a counterexample.
func isProvedAndNot(t *testing.T, src string, cases map[string]provedAndNot) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			wantProved(t, goRun(t, src, strings.Replace(s, "%", c.holds, 1), "f"))
			if r := goRun(t, src, strings.Replace(s, "%", c.broken, 1), "f"); r.Status != verify.Counterexample {
				t.Errorf("%s: %s (%s)", c.broken, r.Status, r.Detail)
			}
		})
	}
}

func TestAConvertedCallThatWritesThroughAPointer(t *testing.T) {
	t.Parallel()
	theModelAgreesWithGo(t, convertedGo, "lib.Parts", "lib.Narrow", "lib.Returned")
	isProvedAndNot(t, convertedGo, map[string]provedAndNot{
		"named":  {"", `lib.parts("1.2.3-rc+b")`, "String", "true", `result == "1.2.3|rc|b"`, `result == "1.2.3|b|rc"`},
		"narrow": {"", `lib.narrow(0)`, "Int", "true", "result == 44088200", "result == 300600200"},
	})
}
