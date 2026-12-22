package formatter

import (
	"testing"
)

func TestFormatContractClauses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			"whisker, several lines",
			"fn abs(x Int) Int\nrequires x > -9223372036854775807\n      ensures result >= 0\n{\nif x < 0 { return -x }\nreturn x\n}\n",
			"fn abs(x Int) Int\n  requires x > -9223372036854775807\n  ensures result >= 0\n{\n  if x < 0 { return -x }\n  return x\n}\n",
		},
		{
			"whisker, one line",
			"fn f(x Int) Int requires x > 0 ensures result > 0 {\nreturn x\n}\n",
			"fn f(x Int) Int\n  requires x > 0\n  ensures result > 0\n{\n  return x\n}\n",
		},
		{
			"whisker, no result type and a negative number",
			"fn g(x Int) requires -x < 0 {\nprint(x)\n}\n",
			"fn g(x Int)\n  requires -x < 0\n{\n  print(x)\n}\n",
		},
		{
			"requirement IDs are kept",
			"fn f(s String) Bool\nrequires   \"PASSWORD-1\"  :  len(s) > 0\n   ensures \"PASSWORD-2\":result\n  ensures \"abc\" == s\n{\ns == \"abc\"\n}\n",
			"fn f(s String) Bool\n  requires \"PASSWORD-1\": len(s) > 0\n  ensures \"PASSWORD-2\": result\n  ensures \"abc\" == s\n{\n  s == \"abc\"\n}\n",
		},
		{
			"requirement IDs on one line",
			"fn f(x Int) Int requires \"A-1\": x > 0 ensures \"A-2\": result > 0 {\nx\n}\n",
			"fn f(x Int) Int\n  requires \"A-1\": x > 0\n  ensures \"A-2\": result > 0\n{\n  x\n}\n",
		},
		{
			"a function without clauses is left alone",
			"fn f(requires Int) Int {\nreturn requires\n}\n",
			"fn f(requires Int) Int {\n  return requires\n}\n",
		},
		{
			"a name that is not a clause",
			"requires := 1\nprint(requires)\n",
			"requires := 1\nprint(requires)\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := plain(tc.input, "test")
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			if again := plain(got, "test"); again != got {
				t.Errorf("a second format changed it:\n%s\n---\n%s", got, again)
			}
		})
	}
}
