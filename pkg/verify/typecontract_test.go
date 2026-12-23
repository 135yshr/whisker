package verify_test

import (
	"strings"
	"testing"
)

// verify does not read a type's clauses yet, so it proves nothing of a
// function that takes a value of such a type or makes one: the constructor
// does not hold every value its fields could.
func TestAFunctionWithATypeThatHasClausesIsNotTranslated(t *testing.T) {
	t.Parallel()
	const types = `type Range struct { lo Int, hi Int }
  requires lo <= hi
type Holder struct { r Range }
`
	for name, fn := range map[string]string{
		"a parameter":          "fn f(r Range) Int\n  ensures result == r.lo\n{ r.lo }\n",
		"a field":              "fn f(h Holder) Int\n  ensures result == h.r.lo\n{ h.r.lo }\n",
		"a list":               "fn f(rs List[Range]) Int\n  ensures result >= 0\n{ len(rs) }\n",
		"a constructor":        "fn f(a Int) Int\n  ensures result == a\n{ Range(2, 1).lo }\n",
		"a lambda that makes":  "fn f(a Int) Int\n  ensures result == a\n{\n  mk := fn() { Range(2, 1) }\n  _ := mk()\n  a\n}\n",
		"a lambda over a list": "fn f(a Int) Int\n  ensures result == a\n{\n  _ := map([a], fn(x Int) { Range(x, 0) })\n  a\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := translateIn(t, types+fn, "f")
			if err == nil || !strings.Contains(err.Error(), "it has requires clauses, which verify does not read yet") {
				t.Errorf("err = %v", err)
			}
		})
	}
}
