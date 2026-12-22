package checker_test

import (
	"strings"
	"testing"
)

func TestDuplicateTypeDeclarations(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"struct":  "type A struct { x Int }\ntype A struct { x Int }\n",
		"alias":   "type N = Int\ntype N = String\n",
		"newtype": "type C Int\ntype C Int\n",
		"mixed":   "type A struct { x Int }\ntype A = Int\n",
	} {
		_, errs := check(t, src)
		if len(errs) == 0 || !strings.Contains(errs[0].Error(), "Type A is already declared") && !strings.Contains(errs[0].Error(), "already declared") {
			t.Errorf("%s: want a duplicate type error, got %v", name, errs)
		}
	}
}
