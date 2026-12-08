package verify_test

import (
	"testing"

	"github.com/135yshr/whisker-site/pkg/verify"
)

// A struct may name a type declared after it. Its field is then the whole of
// that type, not an empty one: two Outers that differ inside are not equal.
func TestAFieldOfATypeDeclaredLaterKeepsItsFields(t *testing.T) {
	for name, decls := range map[string]string{
		"struct later": "type Outer struct { inner Inner }\ntype Inner struct { v Int }\n",
		"struct first": "type Inner struct { v Int }\ntype Outer struct { inner Inner }\n",
		"sum later":    "type Outer struct { inner Shape }\ntype Shape struct {\n  Circle(r Int)\n  Dot\n}\n",
		"two deep":     "type Outer struct { mid Mid }\ntype Mid struct { inner Inner }\ntype Inner struct { v Int }\n",
	} {
		t.Run(name, func(t *testing.T) {
			v := mustTranslate(t, decls+"fn same(a Outer, b Outer) Bool\n  ensures result\n{\n  a == b\n}\n", "same")
			if rep := solveWith(t, v); rep.Status != verify.Counterexample {
				t.Errorf("two Outers can differ: %v %s", rep.Status, rep.Detail)
			}
		})
	}
}
