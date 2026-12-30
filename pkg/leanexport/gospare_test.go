package leanexport_test

import (
	"strings"
	"testing"
)

// spareGo stops in the model where Go does not: a slice has room past its
// length, and make allocates more than the longest slice the model allows.
const spareGo = `func Fits(s string, b int) bool {
	r := []rune(s)
	return len(r[:b]) == b
}

func Tail(xs []int, b int) int { return len(xs[1:b]) }

func Loop(xs []int, b int) bool {
	n := 0
	for i := 0; i < 2; i++ {
		n += len(xs[:b])
	}
	return n >= 0
}

func Made(n int) bool { return len(make([]int, n)) == n }

func Head(s string, b int) string { return s[:b] }
`

// No theorem is written whose hypotheses reach a place where the model stops
// and Go may not, which would leave out inputs the program accepts. A body or
// an ensures that reaches one is stated as before, and so is a requires that
// slices a string, past whose length Go stops too.
func TestNoHypothesisReachesWhereOnlyTheModelStops(t *testing.T) {
	t.Parallel()
	r := exportGo(t, spareGo,
		"fn direct(s String, b Int) Int\n  requires lib.fits(s, b)\n  ensures result == 0\n{ 0 }\n\n"+
			"fn through(xs List[Int], b Int) Bool { lib.tail(xs, b) > 0 }\n\n"+
			"fn deep(xs List[Int], b Int) Int\n  requires through(xs, b)\n  ensures result == 0\n{ 0 }\n\n"+
			"fn looped(s List[Int], b Int) Int\n  requires lib.loop(s, b)\n  ensures result == 0\n{ 0 }\n\n"+
			"fn made(n Int) Int\n  requires lib.made(n)\n  ensures result == 0\n{ 0 }\n\n"+
			"fn asked(n Int) Int\n  requires n > 0\n  ensures lib.made(n)\n{ 0 }\n\n"+
			"fn callee(n Int) Int\n  requires lib.made(n)\n  ensures result == n\n{ n }\n\n"+
			"fn caller(n Int) Int\n  ensures result == n\n{ callee(n) }\n\n"+
			"fn text(s String, b Int) Int\n  requires lib.head(s, b) == \"a\"\n  ensures result == 0\n{ 0 }\n")
	written := map[string]bool{}
	for _, thm := range r.Theorems {
		written[thm.Func.Name] = true
	}
	for _, fn := range []string{"direct", "deep", "looped", "made", "callee", "caller"} {
		if written[fn] {
			t.Errorf("a theorem of %s is written:\n%s", fn, r.Source)
		}
		why := skippedFor(r, fn+"'s contract")
		if !strings.Contains(why, "where the model stops and Go may not") && !strings.Contains(why, "it rests on the ensures of callee") {
			t.Errorf("%s: %q", fn, why)
		}
	}
	for _, fn := range []string{"asked", "text"} {
		if !written[fn] {
			t.Errorf("no theorem of %s: %v", fn, r.Skipped)
		}
	}
}
