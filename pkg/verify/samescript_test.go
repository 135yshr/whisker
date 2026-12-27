package verify_test

import "testing"

// The steps z3 takes, and with them whether it ends within its limit, depend on
// the order of what it is told: a function is put to it in the same words
// every time.
func TestTheScriptIsTheSameEveryRun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, lib, src, fn string }{
		{
			"the lemmas of what is mapped, then trimmed",
			`import "strings"

func Clean(s string) string {
	return strings.TrimSpace(strings.ToLower(strings.ToUpper(strings.ToTitle(s))))
}
`,
			"fn clean(s String) String\n  ensures len(result) >= 0\n{\n  lib.clean(s)\n}\n", "clean",
		},
		{
			"the variables an if changes",
			`func Pick(a, b int) int {
	v, w, x, y, z := a, b, a, b, a
	if a < b {
		v, w, x, y, z = w, x, y, z, v
	} else {
		v, w, x, y, z = z, y, x, w, v
	}
	return v ^ w ^ x ^ y ^ z
}
`,
			"fn pick(a Int, b Int) Int\n  ensures result == a\n{\n  lib.pick(a, b)\n}\n", "pick",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var first string
			for i := range 12 {
				v, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + c.lib}, "amd64", c.src, c.fn)
				if err != nil {
					t.Fatal(err)
				}
				if s := script(v); i == 0 {
					first = s
				} else if s != first {
					t.Fatalf("run %d is put to z3 as\n%s\nand the first was\n%s", i+1, s, first)
				}
			}
		})
	}
}
