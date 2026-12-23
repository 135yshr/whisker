package linter

import (
	"strings"
	"testing"
)

// Every rule reads a function's contract clauses as it reads its body (#267).
func TestRulesReadContractClauses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		rule string
		// want is what the rule's one finding says; "" means it has none.
		want string
	}{
		{"a name used in requires",
			"limit := 10\nfn small(n Int) Int\n  requires n < limit\n{\n  n\n}\n", "unused-var", ""},
		{"a name used in ensures",
			"limit := 10\nfn small(n Int) Int\n  ensures result < limit\n{\n  n\n}\n", "unused-var", ""},
		{"a name used in a clause of a nested function",
			"fn outer() Int {\n  limit := 10\n  fn small(n Int) Int\n    requires n < limit\n    ensures result < limit\n  {\n    n\n  }\n  small(1)\n}\n",
			"unused-var", ""},
		{"a name used in no clause",
			"limit := 10\nfn small(n Int) Int\n  requires n < 10\n{\n  n\n}\n", "unused-var", `"limit" is declared but never used`},
		{"an unused binding in a clause",
			"fn small(n Int) Int\n  requires find([n], fn(v) {\n    spare := v\n    true\n  }) == None\n{\n  n\n}\n",
			"unused-var", `"spare" is declared but never used`},
		{"a builtin taken in a clause",
			"fn small(n Int) Int\n  requires find([n], fn(len) { len > 0 }) == None\n{\n  n\n}\n",
			"shadows-builtin", `parameter "len" shadows the builtin len`},
		{"an outer name bound again in a clause",
			"fn small(n Int) Int\n  ensures find([result], fn(v) {\n    n := v\n    n > 0\n  }) == None\n{\n  n\n}\n",
			"shadows-outer", `"n" is bound again here`},
		{"an unreachable arm in a clause",
			"fn small(n Int) Int\n  requires match n {\n    _ => true\n    1 => false\n  }\n{\n  n\n}\n",
			"unreachable-arm", "never reached"},
		{"an empty if in a clause",
			"fn small(n Int) Int\n  requires find([n], fn(v) {\n    if v > 0 {}\n    true\n  }) == None\n{\n  n\n}\n",
			"empty-block", "if block has an empty body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			found := findByRule(lint(t, tc.src), tc.rule)
			if tc.want == "" {
				if len(found) != 0 {
					t.Errorf("unexpected findings: %v", found)
				}
				return
			}
			if len(found) != 1 || !strings.Contains(found[0].Message, tc.want) {
				t.Errorf("findings = %v, want one containing %q", found, tc.want)
			}
		})
	}
}
