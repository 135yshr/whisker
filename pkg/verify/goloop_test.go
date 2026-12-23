package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// hasAGo is a search loop.
const hasAGo = `func HasA(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == 0x61 {
			return true
		}
	}
	return false
}
`

// A Go loop is said once, at symbols of its own, so it is not said for each
// element where a function is given to map, filter or fold: reached there,
// through a lambda or a named function, it is refused. Said once, it would
// make every element find what the first one finds.
func TestAGoLoopInAFunctionGivenToMapFilterOrFoldIsRefused(t *testing.T) {
	t.Parallel()
	const has = "fn has(s String) Bool { lib.hasA(s) }\n\n"
	for name, body := range map[string]string{
		"map of a lambda":         "ys := map([a, b], fn(s) { lib.hasA(s) })\n  ys == [true, true] || ys == [false, false]",
		"map of a named function": "ys := map([a, b], has)\n  ys == [true, true] || ys == [false, false]",
		"filter":                  "len(filter([a, b], fn(s) { lib.hasA(s) })) != 1",
		"fold":                    "fold([a, b], 0, fn(n, s) { if lib.hasA(s) { n + 1 } else { n } }) != 1",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := has + "fn t(a String, b String) Bool\n  ensures result\n{\n  " + body + "\n}\n"
			_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + hasAGo}, "amd64", src, "t")
			want := "a loop of Go (in lib.HasA, lib/lib.go:4) in a function given to map, filter or fold is not supported"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want %q", err, want)
			}
		})
	}
	// Called once, outside such a function, the loop is read.
	wantProved(t, goRun(t, hasAGo, "fn u(a String) Bool\n  ensures result == lib.hasA(a)\n{\n  lib.hasA(a)\n}\n", "u"))
}

// A loop over integers alone is said with quantifiers too, so the script is
// in a logic that has them, though it has no string, datatype or callee.
func TestASearchLoopOverIntegersAloneIsProved(t *testing.T) {
	t.Parallel()
	const firstOver = "func FirstOver(n int) int {\n\tfor i := 0; i < n; i++ {\n\t\tif i*i > n {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n}\n"
	wantProved(t, goRun(t, firstOver, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result >= -1 && result < n\n{\n  lib.firstOver(n)\n}\n", "f"))
	wantCounterexample(t, goRun(t, firstOver, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result >= 0\n{\n  lib.firstOver(n)\n}\n", "f"), "", "ensures result >= 0")
}

// A loop whose body never returns may still panic in it, dividing by zero
// say: the model of it panics where Go does, at some index in range, and
// returns where Go returns.
func TestALoopThatOnlyMayPanicAgreesWithGo(t *testing.T) {
	t.Parallel()
	const lib = "package lib\n\nfunc DivAll(d, n int8) int {\n\tfor i := int8(1); i < n; i++ {\n\t\t_ = i / d\n\t}\n\treturn 1\n}\n"
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": lib}, "lib.DivAll")
	m, err := verify.DiffGoWithin(funcs[0], run, z3, 7, verify.DefaultGoCases, diffTime)
	if err != nil {
		t.Fatal(err)
	}
	if m != nil {
		t.Errorf("%v", m)
	}
}
