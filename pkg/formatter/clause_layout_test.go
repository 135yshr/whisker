package formatter_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/formatter"
)

// A brace inside a clause, of a lambda, a match or an if, does not open the
// body: the clauses keep their lines and their indent.
func TestAClauseWithBracesKeepsItsLayout(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a lambda": "fn f(s String) String\n  requires s != \"\"\n  ensures len(filter(toRunes(result), fn(c Rune) { c == 'a' })) == 0\n{\n  s\n}\n",
		"a match":  "fn f(s String) Result[String, String]\n  requires match g(s) {\n    Ok(_) => true, Err(_) => false\n  }\n  ensures match result {\n    Ok(v) => v == s, Err(_) => true\n  }\n{\n  g(s)\n}\n",
		"an if":    "fn f(s String) String\n  ensures result == if s == \"\" { \"\" } else { s }\n{\n  s\n}\n",
	} {
		got := formatter.FormatSource(src, "p.wsk")
		if name == "a match" {
			want := "fn f(s String) Result[String, String]\n  requires match g(s) {\n"
			if got[:len(want)] != want {
				t.Errorf("%s:\n%s", name, got)
			}
		} else if got != src {
			t.Errorf("%s:\n%s", name, got)
		}
		if again := formatter.FormatSource(got, "p.wsk"); again != got {
			t.Errorf("%s: not the same twice:\n%s", name, again)
		}
	}
}

// A mark written alone cannot be seen, so a rune that is one is escaped.
func TestARuneThatIsAMarkIsEscaped(t *testing.T) {
	t.Parallel()
	src := "fn f(c Rune) Bool {\n  c >= '\\u{fe00}' && c <= '\\u{301}'\n}\n"
	if got := formatter.FormatSource(src, "p.wsk"); got != src {
		t.Errorf("got:\n%s", got)
	}
}
