package goreader_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

const funcVarHelpers = "import (\n\t\"strconv\"\n\t\"strings\"\n\t\"unicode\"\n)\n\nvar _ = strconv.Itoa\nvar _ = strings.ToUpper\nvar _ = unicode.ToUpper\n\n" +
	"func twice(n int) int { return n * 2 }\n\nfunc next(n int) int { return n + 1 }\n\nfunc quo(n int) int { return 60 / n }\n\n" +
	"func down(n int) int {\n\tif n <= 0 || n > 50 {\n\t\treturn 0\n\t}\n\tf := down\n\tif n%2 == 0 {\n\t\tf = twice\n\t}\n\tm := f(n - 1)\n\treturn m + 1\n}\n\n" +
	"func sum(xs []int) int {\n\ts := 0\n\tfor _, x := range xs {\n\t\ts += x\n\t}\n\treturn s\n}\n\nfunc first(xs []int) int {\n\tif len(xs) == 0 {\n\t\treturn -1\n\t}\n\treturn xs[0]\n}\n\n"

// funcVarForms are calls of variables that hold functions, each a body of
// func(a, b int, xs []int) int.
var funcVarForms = map[string]string{
	"Chosen":    "f := twice\n\tif a > 1 {\n\t\tf = next\n\t}\n\tn := f(b)\n\treturn n*10 + a",
	"Returned":  "f := twice\n\tif a > 1 {\n\t\tf = next\n\t}\n\treturn f(b)",
	"Declared":  "var f func(int) int = next\n\tvar g = twice\n\tswitch a {\n\tcase 0:\n\t\tf = quo\n\tcase 1:\n\t\tg = quo\n\t}\n\tvar n = f(b)\n\tn = g(n)\n\treturn n",
	"Appended":  "f := twice\n\tif a > 1 {\n\t\tf = next\n\t}\n\tys := []int{}\n\tfor _, x := range xs {\n\t\tys = append(ys, f(x))\n\t\tif x == 2 {\n\t\t\tf = quo\n\t\t}\n\t}\n\treturn sum(ys)*10 + len(ys)",
	"Zero":      "f := next\n\tif a > 1 {\n\t\tf = quo\n\t}\n\tn := f(b)\n\treturn n",
	"Slices":    "f := sum\n\tif a > 1 {\n\t\tf = first\n\t}\n\tn := f(xs)\n\treturn n",
	"Arguments": "f := twice\n\tif a > 1 {\n\t\tf = next\n\t}\n\tn := f(60/b + next(a))\n\treturn n",
	"Posted":    "f := next\n\tif a > 1 {\n\t\tf = twice\n\t}\n\ts := 0\n\tfor i := 1; i < 40; s += i {\n\t\ti = f(i)\n\t}\n\treturn s",
	"Std":       "f := unicode.ToLower\n\tif a > 1 {\n\t\tf = unicode.ToUpper\n\t}\n\tn := f(rune(b + 'a' - 1))\n\treturn int(n) + a",
	"Recursive": "return down(a*3 + b)",
	"Inner":     "s := 0\n\tfor i := range b {\n\t\tf := twice\n\t\tif i%2 == 1 {\n\t\t\tf = next\n\t\t}\n\t\tn := f(i + a)\n\t\ts = s*3 + n\n\t}\n\treturn s",
	"Same":      "f := twice\n\tf = twice\n\tn := f(a)\n\treturn n",
}

// A call of a variable that holds a function does what Go does.
func TestACallOfAVariableThatHoldsAFunctionIsReadAsGoRunsIt(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(funcVarHelpers)
	var names []string
	for n, body := range funcVarForms {
		names = append(names, n)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\t%s\n}\n", n, body)
	}
	for i := range 150 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 31)), scope: []string{"a", "b", "s"}}
		g.calls = func(depth int) bool {
			f := []string{"f", "g"}[g.r.IntN(2)]
			to := g.variable()
			switch g.r.IntN(6) {
			case 0:
				g.line(depth, "%s = %s", f, []string{"twice", "next", "quo", "down"}[g.r.IntN(4)])
			case 1:
				g.line(depth, "%s = %s(%s %% 7)", to, f, g.operand())
			case 2:
				g.line(depth, "ys = append(ys, %s(%s))", f, g.operand())
			default:
				return false
			}
			return true
		}
		for range 3 {
			g.stmt(1)
		}
		g.loop(1)
		g.stmt(1)
		name := fmt.Sprintf("F%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\ts, fuel := 0, 60\n\t_ = fuel\n\tys := []int{}\n\tf, g := 0, 0\n\t_, _ = f, g\n%s\treturn s*1000000 + sum(ys)*1000 + a*10 + b\n}\n", name, g.b.String())
	}
	// Each function written at random declares its f and g.
	text := strings.ReplaceAll(src.String(), "\tf, g := 0, 0\n\t_, _ = f, g\n", "\tf := next\n\tg := twice\n\t{\n\t\tn := f(a)\n\t\tys = append(ys, n)\n\t\tys = append(ys, g(b))\n\t}\n")
	sameAsGo(t, text, names)
}

func TestWhatIsNotOnlyCalledThroughAVariableIsNotRead(t *testing.T) {
	t.Parallel()
	const otherwise = "is used otherwise"
	const part = "the call is part of something"
	const named = "is not a function named there"
	for _, c := range []struct{ name, src, reason string }{
		{"nil", "func F(a int) int {\n\tf := twice\n\tif a > 0 {\n\t\tf = nil\n\t}\n\treturn f(a)\n}", named},
		{"declared nil", "func F(a int) int {\n\tvar f func(int) int\n\tif a > 0 {\n\t\tf = twice\n\t}\n\treturn f(a)\n}", "declared with no function"},
		{"compared", "func F(a int) bool {\n\tf := twice\n\treturn f != nil\n}", otherwise},
		{"a closure", "func F(a int) int {\n\tf := twice\n\tif a > 0 {\n\t\tf = func(n int) int { return a }\n\t}\n\treturn f(a)\n}", named},
		{"a method value", "func F(a int) int {\n\tt := T{}\n\tf := twice\n\tif a > 0 {\n\t\tf = t.m\n\t}\n\treturn f(a)\n}\n\ntype T struct{ n int }\n\nfunc (t T) m(a int) int { return a }", named},
		{"copied", "func F(a int) int {\n\tf := twice\n\tg := f\n\treturn g(a)\n}", otherwise},
		{"handed on", "func F(a int) int {\n\tf := twice\n\treturn h(f)\n}\n\nfunc h(f func(int) int) int { return f(1) }", otherwise},
		{"returned", "func F(a int) func(int) int {\n\tf := twice\n\treturn f\n}", "function values are not read"},
		{"stored", "type W struct{ f func(int) int }\n\nfunc F(a int) int {\n\tf := twice\n\tw := W{f: f}\n\treturn w.f(a)\n}", otherwise},
		{"a parameter", "func F(f func(int) int, a int) int {\n\tif a > 0 {\n\t\tf = twice\n\t}\n\treturn f(a)\n}", "function values are not read"},
		{"in an expression", "func F(a int) int {\n\tf := twice\n\treturn f(a) + 1\n}", part},
		{"in a condition", "func F(a int) int {\n\tf := twice\n\tif f(a) > 1 {\n\t\treturn 1\n\t}\n\treturn 0\n}", part},
		{"an argument", "func F(a int) int {\n\tf := twice\n\tn := next(f(a))\n\treturn n\n}", part},
		{"as a statement", "func F(a int) int {\n\tf := twice\n\tf(a)\n\treturn a\n}", "a statement that is only an expression"},
		{"a time function", "func F(a int) int {\n\tf := strings.Repeat\n\t_ = f\n\treturn a\n}", otherwise},
		{"not modeled", "func F(a int) string {\n\tf := strconv.Quote\n\ts := f(\"a\")\n\treturn s\n}", "a variable that holds strconv.Quote is not read"},
		{"two results", "func F(a int) int {\n\tf := strconv.Atoi\n\tn, _ := f(\"1\")\n\treturn n\n}", "gives anything but one result"},
		{"variadic", "func F(a int) int {\n\tf := many\n\tn := f(a)\n\treturn n\n}\n\nfunc many(n ...int) int { return len(n) }", "variadic"},
		{"writes through", "func F(a int) int {\n\tf := inc\n\tn := f(&a)\n\treturn n + a\n}\n\nfunc inc(n *int) int {\n\t*n++\n\treturn 1\n}", "writes through a pointer it is given"},
		{"an unread function", "func F(a int) int {\n\tf := float\n\tn := f(a)\n\treturn n\n}\n\nfunc float(n int) int { return int(float64(n)) }", "floating point is not read"},
		{"deferred", "func F(a int) int {\n\tf := twice\n\tdefer f(a)\n\treturn a\n}", "defer is not read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, funcVarHelpers+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}
