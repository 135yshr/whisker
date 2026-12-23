package verify_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/135yshr/whisker/pkg/verify"
)

// helpers writes h0 to hn, functions without contracts that each give back
// n: h0 itself, and each other one through h of the one before it, once, or
// twice, on the two branches of an if.
func helpers(n int, twice bool) string {
	var b strings.Builder
	b.WriteString("fn h0(n Int) Int { n }\n\n")
	for k := 1; k <= n; k++ {
		if twice {
			fmt.Fprintf(&b, "fn h%d(n Int) Int { if n > 0 { h%d(n) } else { h%d(n) } }\n\n", k, k-1, k-1)
		} else {
			fmt.Fprintf(&b, "fn h%d(n Int) Int { h%d(n) }\n\n", k, k-1)
		}
	}
	return b.String()
}

// Whether a callee without a contract translates on its own is asked once
// for each, so a long chain of them is read at once, and expanded whole.
func TestALongChainOfCalleesWithoutContractsIsReadAtOnce(t *testing.T) {
	t.Parallel()
	src := helpers(30, false) + "fn f(n Int) Int\n  ensures result == n\n{\n  h30(n)\n}\n"
	start := time.Now()
	v := mustTranslate(t, src, "f")
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
	if rep := solveWith(t, v); rep.Status != verify.Proved {
		t.Fatalf("got %+v", rep)
	}
}

// Callees without contracts that each call the next twice would expand to a
// tree of every path. Past a number of bodies, a call stays what its contract
// says, nothing, so the translation ends; a small tree is still expanded.
func TestATreeOfCalleesWithoutContractsIsExpandedUpToABound(t *testing.T) {
	t.Parallel()
	src := helpers(3, true) + "fn f(n Int) Int\n  ensures result == n\n{\n  h3(n)\n}\n"
	if rep := solveWith(t, mustTranslate(t, src, "f")); rep.Status != verify.Proved {
		t.Fatalf("a small tree: got %+v", rep)
	}
	src = helpers(24, true) + "fn f(n Int) Int\n  ensures result == result\n{\n  h24(n)\n}\n"
	start := time.Now()
	mustTranslate(t, src, "f")
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %s", took)
	}
}
