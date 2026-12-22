package checker_test

import (
	"strings"
	"testing"
)

// The runtime takes only an Int as a list's index, and as a bound of slice, and
// stops on anything else whatever its value, so what is known not to be an Int
// is refused.
func TestAListIndexIsAnInt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ src, want string }{
		"a UInt": {"fn f(xs List[Int], u UInt) Int { xs[u] }\n",
			"a list index is an Int, but this is a UInt: toInt(u) gives it as an Option[Int]"},
		"a UInt literal": {"fn f(xs List[Int]) Int { xs[0u] }\n", "a list index is an Int, but this is a UInt"},
		"an alias of UInt": {"type U = UInt\nfn f(xs List[Int], u U) Int { xs[u] }\n",
			"a list index is an Int, but this is a U: toInt(u)"},
		"an alias of a list": {"type L = List[Int]\nfn f(xs L, u UInt) Int { xs[u] }\n",
			"a list index is an Int, but this is a UInt"},
		"a new type over UInt": {"type Id UInt\nfn f(xs List[Int], i Id) Int { xs[i] }\n",
			"a list index is an Int, but this is Id: toInt(i.value) gives it as an Option[Int]"},
		"a new type over Int": {"type Id Int\nfn f(xs List[Int], i Id) Int { xs[i] }\n",
			"a list index is an Int, but this is Id: write i.value"},
		"a Rune": {"fn f(xs List[Int], r Rune) Int { xs[r] }\n",
			"a list index is an Int, but this is a Rune: runeToInt(r) gives it"},
		"a Float": {"fn f(xs List[Int]) Int { xs[1.0] }\n", "a list index is an Int, but this is a Float"},
		"a list of unknown type": {"fn f(xs Dynamic, u UInt) Dynamic { xs[u] }\n",
			"a list index is an Int, but this is a UInt"},
		"the start of slice": {"fn f(s String, u UInt) String { slice(s, u, 2) }\n",
			"slice takes an Int, but this is a UInt: toInt(u) gives it as an Option[Int]"},
		"the end of slice": {"fn f(s String) String { slice(s, 0, 2u) }\n", "slice takes an Int, but this is a UInt"},
		"a bound piped":    {"fn f(s String, u UInt) String { s |> slice(0, u) }\n", "slice takes an Int, but this is a UInt"},
	} {
		errs := wskCheck(t, tc.src)
		if !strings.Contains(messages(errs), tc.want) {
			t.Errorf("%s: errors %q, want %q", name, messages(errs), tc.want)
		}
	}
}

// A Dict is keyed by a String and is not read with an index of a list, and an
// index whose type is not known is left to the runtime.
func TestAnIndexThatMayBeAnIntChecks(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"an Int":           "fn f(xs List[Int], i Int) Int { xs[i] }\n",
		"an alias of Int":  "type I = Int\nfn f(xs List[Int], i I) Int { xs[i] }\n",
		"a type parameter": "fn f[T](xs List[Int], i T) Int { xs[i] }\n",
		"Dynamic":          "fn f(xs List[Int], i Dynamic) Int { xs[i] }\n",
		"a Dict":           "fn f(d Dict[Int], k String) Int { d[k] }\n",
		"slice":            "fn f(s String, i Int) String { slice(s, i, -1) }\n",
	} {
		if errs := wskCheck(t, src); len(errs) > 0 {
			t.Errorf("%s: errors %q", name, messages(errs))
		}
	}
}
