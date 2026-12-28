package formatter

import (
	"testing"
)

// A name that happens to be requires is not a clause, wherever it stands.
func TestFormatLeavesNamesThatLookLikeClauses(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, input, want string }{
		{"a function called requires", "fn requires(x Int) Int {\nreturn x\n}\n", "fn requires(x Int) Int {\n  return x\n}\n"},
		{"a parameter called ensures", "fn f(ensures Int) Int {\nreturn ensures\n}\n", "fn f(ensures Int) Int {\n  return ensures\n}\n"},
		{
			"a clause naming a parameter called requires",
			"fn f(requires Bool) requires requires {\nreturn\n}\n",
			"fn f(requires Bool)\n  requires requires\n{\n  return\n}\n",
		},
		{
			"a function called ensures",
			"fn ensures(t T) Int requires t.n > 0 {\nreturn 1\n}\n",
			"fn ensures(t T) Int\n  requires t.n > 0\n{\n  return 1\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := plain(tc.input, "test.wsk")
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			if again := plain(got, "test.wsk"); again != got {
				t.Errorf("a second format changed it:\n%s", again)
			}
		})
	}
}

// A comment between the name of a file and what it declares changes nothing.
func TestFormatKeepsATypeOfAnotherFileAfterAComment(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"import \"a\"\nprint(a /* hi */ .T(2), a.T(2))\n": "import \"a\"\nprint(a /* hi */.T(2), a.T(2))\n",
		"import /* hi */ \"a\"\nprint(a.T(2))\n":          "import /* hi */ \"a\"\nprint(a.T(2))\n",
		"import a /* hi */ \"a\"\nprint(a.T(2))\n":        "import a /* hi */ \"a\"\nprint(a.T(2))\n",
		"import \"a\"\nprint((a).T(2), ((a)).T(2))\n":     "import \"a\"\nprint((a).T(2), ((a)).T(2))\n",
		"import \"a\"\nprint(f(a).T(2), (x.a).T(2))\n":    "import \"a\"\nprint(f(a).t(2), (x.a).t(2))\n",
	} {
		if got := plain(src, "test.wsk"); got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
	}
}
