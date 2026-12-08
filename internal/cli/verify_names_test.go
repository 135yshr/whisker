package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker-site/pkg/dialect"
)

// A reason a function is skipped names types and builtins as the program's own
// dialect spells them.
func TestVerifyNamesTypesAndBuiltinsInTheProgramsDialect(t *testing.T) {
	needZ3(t)
	cases := []struct {
		name, src string
		want      []string
		not       []string
	}{
		{"dict", "fn f(d Dict[Int]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type Dict[Int] is not supported"}, []string{"basket"}},
		{"string", "fn g(s String) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type String is not supported"}, []string{"the type string"}},
		{"float", "fn h(x Float) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type Float is not supported"}, []string{"the type float"}},
		{"list of tuples", "fn k(xs List[(Int, Int)]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type List[(Int, Int)] is not supported"}, []string{"list["}},
		{"tuple", "fn p(t (Int, String)) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"a tuple (Int, String) whose elements"}, []string{"string)"}},
		{"builtin", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  _ := flatMap(xs, fn(x) { [x] })\n  1\n}\n", []string{"it calls flatMap, which"}, []string{"knead"}},
		{"map result", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  len(map(xs, fn(x) { (x, x) }))\n}\n", []string{"the function given to map "}, []string{"lick"}},
		{"fold start", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  _ := fold(xs, (0, 0), fn(a, x) { a })\n  1\n}\n", []string{"fold starts from"}, []string{"curl"}},
		{"lambda", "fn q(x Int) Int\n  ensures result >= 0\n{\n  _ := fn(y) { y }\n  1\n}\n", []string{"a lambda (fn)"}, []string{"paw"}},
		{"option", "fn r(o Option[String]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type Option[String] is not supported"}, []string{"Option[string]"}},
		{"struct", "type User struct { name String, age Int }\nfn u(x User) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type User is not supported: its field name: the type String is not supported"}, []string{"the type string"}},
	}
	for _, c := range cases {
		out, _ := verifyFile(t, dialect.Whisker, c.src)
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: want %q:\n%s", c.name, w, out)
			}
		}
		for _, n := range c.not {
			if strings.Contains(out, n) {
				t.Errorf("%s: found Meow's %q:\n%s", c.name, n, out)
			}
		}
	}
}

func TestVerifyKeepsMeowsNamesForMeow(t *testing.T) {
	needZ3(t)
	out, _ := verifyFile(t, dialect.Meow, "meow f(d basket[int]) int\n  vow prey >= 0\n{\n  1\n}\n")
	if !strings.Contains(out, "the type basket[int] is not supported") {
		t.Errorf("%s", out)
	}
}
