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
		{"string", "fn g(s String) Int\n  ensures result >= 0\n{\n  len(s)\n}\n", []string{"the length of a string (len(s)) is not supported"}, []string{"the type string"}},
		{"list of floats", "fn h(xs List[Float]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type List[Float] is not supported"}, []string{"list[float"}},
		{"list of tuples of dicts", "fn k(xs List[(Int, Dict[Int])]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"a tuple (Int, Dict[Int]) whose elements"}, []string{"basket["}},
		{"tuple", "fn p(t (Int, Dict[Int])) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"a tuple (Int, Dict[Int]) whose elements"}, []string{"basket["}},
		{"builtin", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  _ := flatMap(xs, fn(x) { [x] })\n  1\n}\n", []string{"it calls flatMap, which"}, []string{"knead"}},
		{"map result", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  len(map(xs, fn(x) { (x, x) }))\n}\n", []string{"the function given to map "}, []string{"lick"}},
		{"fold start", "fn m(xs List[Int]) Int\n  ensures result >= 0\n{\n  _ := fold(xs, (0, 0), fn(a, x) { a })\n  1\n}\n", []string{"fold starts from"}, []string{"curl"}},
		{"lambda", "fn q(x Int) Int\n  ensures result >= 0\n{\n  _ := fn(y) { y }\n  1\n}\n", []string{"a lambda (fn)"}, []string{"paw"}},
		{"option", "fn r(o Option[Dict[Int]]) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type Option[Dict[Int]] is not supported"}, []string{"basket["}},
		{"struct", "type User struct { tags Dict[Int], age Int }\nfn u(x User) Int\n  ensures result >= 0\n{\n  1\n}\n", []string{"the type User is not supported: its field tags: the type Dict[Int] is not supported"}, []string{"basket["}},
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
