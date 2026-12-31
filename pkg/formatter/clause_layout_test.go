package formatter_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/formatter"
	"github.com/135yshr/whisker/pkg/whisker"
)

// What is in the braces of a clause, of a lambda, a match, an if or a Dict, is a
// step in from the clause, and does not open the body or a clause of its own.
func TestAClauseWithBracesKeepsItsLayout(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a lambda":                 "fn f(s String) String\n  requires s != \"\"\n  ensures len(filter(toRunes(result), fn(c Rune) { c == 'a' })) == 0\n{\n  s\n}\n",
		"a lambda over lines":      "fn f(s String) String\n  ensures len(filter(toRunes(result), fn(c Rune) {\n    c == 'a'\n  })) == 0\n  ensures result == s\n{\n  s\n}\n",
		"a match":                  "fn f(s String) Result[String, String]\n  requires match g(s) {\n    Ok(_) => true, Err(_) => false\n  }\n  ensures match result {\n    Ok(v) => v == s, Err(_) => true\n  }\n{\n  g(s)\n}\n",
		"an if":                    "fn f(s String) String\n  ensures result == if s == \"\" { \"\" } else { s }\n{\n  s\n}\n",
		"an if over lines":         "fn f(s String) String\n  ensures if s == \"\" {\n    result == \"\"\n  } else if s == \"a\" {\n    true\n  } else {\n    result == s\n  }\n  ensures result == s\n{\n  s\n}\n",
		"a match in a match":       "fn f(o Option[Option[Int]]) Bool\n  ensures match o {\n    Some(p) => match p {\n      Some(n) => if n > 0 {\n        result\n      } else {\n        !result\n      }\n      None => true\n    }\n    None => true\n  }\n{\n  true\n}\n",
		"an if that a match is of": "fn f(a Bool) Bool\n  ensures match if a { Some(1) } else { None } {\n    Some(_) => result\n    None => true\n  }\n{\n  true\n}\n",
		"a mapped error":           "fn f(s String) Bool\n  ensures check(result) ? fn(e String) {\n    e\n  }\n  ensures result\n{\n  true\n}\n",
		"a Dict":                   "fn f(n Int) Dict[String, Int]\n  ensures result == {\"a\": n}\n{\n  {\"a\": n}\n}\n",
		"a name in an if":          "fn f(a Bool) Bool\n  ensures if a {\n    fn requires(n Int) Bool { n > 0 }\n    requires(1)\n  } else {\n    ensures := 1\n    ensures == 1\n  }\n  ensures result\n{\n  true\n}\n",
		"a type":                   "type Range struct { lo Int, hi Int }\n  requires if lo > 0 {\n    lo <= hi\n  } else {\n    true\n  }\n  requires lo < 9\n\nfn f(n Int) Int {\n  if n > 0 {\n    1\n  } else {\n    2\n  }\n}\n",
	} {
		got := formatter.FormatSource(src, "p.wsk")
		if got != src {
			t.Errorf("%s:\n%s", name, got)
		}
		if _, errs := whisker.Parse(got, "p.wsk"); len(errs) > 0 {
			t.Errorf("%s: %v", name, errs)
		}
		// Written with no indent, it comes out the same.
		var flat strings.Builder
		for line := range strings.Lines(src) {
			flat.WriteString(strings.TrimLeft(line, " "))
		}
		if got := formatter.FormatSource(flat.String(), "p.wsk"); got != src {
			t.Errorf("%s, from no indent:\n%s", name, got)
		}
	}
}

// A keyword after a dot is a member's name: it opens no block of a clause, and is
// spaced as any other name is.
func TestAMemberNamedAsAKeywordIsLaidOutAsAName(t *testing.T) {
	t.Parallel()
	for _, word := range []string{"match", "if", "fn", "else", "return", "let", "type", "requires", "effect"} {
		for _, src := range []string{
			"fn f(s String) Bool\n  ensures path." + word + "(\"*\", s) == Ok(true)\n{\n  true\n}\n\nfn requires(n Int) Bool { n > 0 }\n\ntype P struct { x Int }\n",
			"x := lib." + word + "((1, 2))\ny := lib." + word + " - 1\nz := lib." + word + "[0]\n",
		} {
			got := formatter.FormatSource(src, "p.wsk")
			if got != src {
				t.Errorf("%s:\n%s", word, got)
			}
			if _, errs := whisker.Parse(got, "p.wsk"); len(errs) > 0 {
				t.Errorf("%s: %v", word, errs)
			}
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
