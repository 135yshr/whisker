package verify_test

import (
	"strings"
	"testing"
)

// A text that doubles, or that is changed around a quoted part of which
// nothing is said, is not translated: the solver does not end on it in a time
// its steps bound.
func TestATextTheSolverDoesNotEndOnIsRefused(t *testing.T) {
	const src = "fn f(n Int) Int\n  requires n <= 100\n  ensures result == 7\n{\n  lib.f(n)\n}\n"
	const text = "fn f(s String) String\n  requires len(s) < 5\n  ensures len(result) >= 2\n{\n  lib.f(s)\n}\n"
	for name, c := range map[string]struct{ goSrc, src, want string }{
		"written one after another": {
			"func F(n int) int {\n\ts := \"a\"\n" + strings.Repeat("\ts += s\n", 24) + "\treturn len(s)\n}\n",
			src, "a text longer than",
		},
		"written in a loop": {
			"import \"strings\"\n\nfunc F(n int) int {\n\tvar b strings.Builder\n\tb.WriteByte('a')\n\tfor i := 0; i < 24; i++ {\n\t\tb.WriteString(b.String())\n\t}\n\treturn b.Len()\n}\n",
			src, "more than one copy of itself",
		},
		"two that grow from each other, beside a buffer": {
			"import \"strings\"\n\nfunc F(n int) int {\n\tvar w strings.Builder\n\ta, b := w.String()+\"a\", \"b\"\n\tfor i := 0; i < n; i++ {\n\t\ta, b = b, a+b\n\t}\n\treturn len(a)\n}\n",
			src, "more than one copy of itself",
		},
		"a changed quoted text": {
			"import (\n\t\"fmt\"\n\t\"strconv\"\n\t\"strings\"\n)\n\nfunc F(s string) string {\n\t_, err := strconv.Atoi(s)\n\tif err == nil {\n\t\treturn \"ok\"\n\t}\n\treturn strings.ToUpper(fmt.Sprintf(\"%v\", err))\n}\n",
			text, "of a text with a quoted part",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + c.goSrc}, "amd64", c.src, "f")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// A loop that writes what it carries once is translated as before.
func TestATextThatGrowsByAPartIsTranslated(t *testing.T) {
	t.Parallel()
	_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\nfunc F(n int) int {\n\ta, b := \"\", \"b\"\n\tfor i := 0; i < n; i++ {\n\t\tif i%2 == 0 {\n\t\t\ta = a + b\n\t\t} else {\n\t\t\ta = \"x\" + a\n\t\t}\n\t}\n\treturn len(a)\n}\n"},
		"amd64", "fn f(n Int) Int\n  ensures result >= 0\n{\n  lib.f(n)\n}\n", "f")
	if err != nil {
		t.Error(err)
	}
}

// A loop of a function that was read before is translated as it was, though it
// concatenates two copies of what it carries: it need not grow, and many that
// do are proved.
func TestALoopThatWasReadBeforeIsTranslatedAsItWas(t *testing.T) {
	t.Parallel()
	for name, goSrc := range map[string]string{
		"turned round":              "func F(s string) string {\n\tfor i := 0; i < 3; i++ {\n\t\tif len(s) > 1 {\n\t\t\ts = s[1:] + s[:1]\n\t\t}\n\t}\n\treturn s\n}\n",
		"its last byte again":       "func F(s string) string {\n\tfor i := 0; i < 3; i++ {\n\t\ts = s + s[len(s)-1:]\n\t}\n\treturn s\n}\n",
		"none of it again":          "func F(s string) string {\n\tfor i := 0; i < 4; i++ {\n\t\ts = s + s[:0] + \"x\"\n\t}\n\treturn s\n}\n",
		"doubled a few times":       "func F(s string) string {\n\tfor i := 0; i < 3; i++ {\n\t\ts += s\n\t}\n\treturn s\n}\n",
		"around a part":             "func F(s string) string {\n\tfor i := 0; i < 2; i++ {\n\t\ts = s + \"a\" + s\n\t}\n\treturn s\n}\n",
		"two that grow from others": "func F(s string) string {\n\ta, b := s, \"b\"\n\tfor i := 0; i < 3; i++ {\n\t\ta, b = b, a+b\n\t}\n\treturn a\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + goSrc}, "amd64",
				"fn f(s String) String\n  requires len(s) < 5\n  ensures len(result) >= 0\n{\n  lib.f(s)\n}\n", "f")
			if err != nil {
				t.Error(err)
			}
		})
	}
}

// A struct with a text, written field by field many times over, holds it once.
func TestAStructWrittenManyTimesIsNotATextThatDoubles(t *testing.T) {
	t.Parallel()
	goSrc := "package lib\n\ntype P struct {\n\tName string\n\tN    int\n}\n\nfunc F(s string) int {\n\tp := P{Name: s}\n" +
		strings.Repeat("\tp = P{Name: p.Name, N: p.N + 1}\n", 24) + "\treturn p.N\n}\n"
	_, err := goTranslate(t, map[string]string{"lib/lib.go": goSrc}, "amd64",
		"fn f(s String) Int\n  ensures result == 24\n{\n  lib.f(s)\n}\n", "f")
	if err != nil {
		t.Error(err)
	}
}

// A contract over what is newly read refuses a loop that doubles a text though
// the function that holds the loop was read before, whether what says it is
// newly read is met before the loop or after it.
func TestALoopThatDoublesIsRefusedForTheContractAsAWhole(t *testing.T) {
	t.Parallel()
	const dbl = "func Dbl(s string, n int) string {\n\tif n < 0 || n > 16 {\n\t\treturn s\n\t}\n\tfor i := 0; i < n; i++ {\n\t\ts = s + s\n\t}\n\treturn s\n}\n"
	for name, c := range map[string]struct{ goSrc, body string }{
		"a caller that writes through a pointer": {
			"func bump(p *int) { *p = *p + 1 }\n\nfunc Via(s string, n int) string {\n\tbump(&n)\n\treturn Dbl(s, n)\n}\n",
			"lib.via(s, n)",
		},
		"a builtin that converts, before": {"", "lib.dbl(toString(n), n)"},
		"a builtin that converts, after":  {"", "toString(len(lib.dbl(s, n)))"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + dbl + c.goSrc}, "amd64",
				"fn f(s String, n Int) String\n  requires n >= 0 && n < 10\n  ensures len(result) >= 0\n{\n  "+c.body+"\n}\n", "f")
			if err == nil || !strings.Contains(err.Error(), "more than one copy of itself") {
				t.Errorf("got %v, want the loop refused", err)
			}
		})
	}
}
