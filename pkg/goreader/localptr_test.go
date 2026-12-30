package goreader_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

const localPtrTypes = "type T struct {\n\tN int\n\tS string\n}\n\nfunc (t T) get() int { return t.N }\n\nfunc (t *T) add() { t.N++ }\n\nfunc (t *T) ahead() int { return t.N }\n\nfunc inc(n *int) { *n++ }\n\nfunc bump(t *T) { t.N += 3 }\n\n"

// localPtrForms are local pointers to variables, each a body of
// func(a, b int, xs []int) int.
var localPtrForms = map[string]string{
	"Later":        "x, y := a, b\n\tp := &x\n\tif a > 1 {\n\t\tp = &y\n\t}\n\tx += 10\n\ty += 20\n\treturn *p*100 + x",
	"Declared":     "var (\n\t\tsoft int\n\t\thard = &soft\n\t\ttemp int\n\t)\n\tswitch a {\n\tcase 2:\n\t\ttemp = b + 1\n\t\thard = &temp\n\t\tfallthrough\n\tcase 1:\n\t\tsoft = a + b\n\tdefault:\n\t\tsoft = 3\n\t}\n\tif *hard != -1 && soft > *hard {\n\t\treturn -*hard\n\t}\n\treturn soft*100 + *hard",
	"Nil":          "var p *int\n\tx := a\n\tif b > 0 {\n\t\tp = &x\n\t}\n\tif p == nil {\n\t\treturn -7\n\t}\n\tx++\n\treturn *p",
	"Panics":       "var p *int\n\tx := a\n\tif b > 0 {\n\t\tp = &x\n\t}\n\treturn *p",
	"ShortCircuit": "var p *int\n\tx := a\n\tif b > 0 {\n\t\tp = &x\n\t}\n\tif p != nil && *p > 1 {\n\t\treturn 1\n\t}\n\treturn 0",
	"BackToNil":    "x := a\n\tp := &x\n\tif a > b {\n\t\tp = nil\n\t}\n\tif nil != p {\n\t\tx = 40\n\t\treturn *p\n\t}\n\treturn x",
	"Shadowed":     "x := a\n\tp := &x\n\t{\n\t\tx := b + 100\n\t\tif a > 1 {\n\t\t\tp = &x\n\t\t}\n\t\tx++\n\t}\n\tx += 1000\n\treturn *p",
	"Loop":         "x, y := a, 0\n\tp := &x\n\ts := 0\n\tfor i := 0; i < len(xs); i++ {\n\t\ts = s*7 + *p\n\t\tif xs[i] == 1 {\n\t\t\tp = &y\n\t\t\tcontinue\n\t\t}\n\t\tif xs[i] == 4 {\n\t\t\tbreak\n\t\t}\n\t\ty += xs[i]\n\t\tx++\n\t}\n\treturn s*100 + *p",
	"Bound":        "n, m := a+1, 2\n\tp := &n\n\tif b == 0 {\n\t\tp = &m\n\t}\n\ts := 0\n\tfor i := 0; i < *p; i++ {\n\t\ts += i + 1\n\t\tif n > 0 {\n\t\t\tn--\n\t\t}\n\t}\n\treturn s*100 + *p",
	"RangeBound":   "n := a\n\tp := &n\n\ts := 0\n\tfor i := range *p {\n\t\tn += i\n\t\ts = s*3 + *p\n\t}\n\treturn s + n",
	"While":        "n := a + 3\n\tp := &n\n\ts := 0\n\tfor *p > 0 {\n\t\tn--\n\t\ts += *p\n\t}\n\treturn s",
	"Struct":       "v, w := T{N: a, S: \"x\"}, T{N: b, S: \"yz\"}\n\tp := &v\n\tif a < b {\n\t\tp = &w\n\t}\n\tbefore := *p\n\tv = T{N: a * 2, S: \"q\"}\n\tbump(&w)\n\tw.add()\n\treturn p.N*1000 + len(p.S)*100 + before.N*10 + (*p).N + p.N",
	"Written":      "x := a\n\tp := &x\n\tinc(&x)\n\tq := *p\n\tinc(&x)\n\treturn q*100 + *p",
	"String":       "s := \"ab\"\n\tp := &s\n\ts += \"c\"\n\tif len(*p) > 2 {\n\t\ts += string([]rune{'d'})\n\t}\n\treturn len(*p)*1000 + int((*p)[3]) + len((*p)[1:])",
	"Two":          "x := a\n\tp := &x\n\tq := &x\n\tvar r *int\n\ty := b\n\tif a > b {\n\t\tr = &y\n\t\tq = &y\n\t}\n\tx, y = y+1, x+2\n\tif r != nil {\n\t\treturn *r*100 + *p*10 + *q\n\t}\n\treturn *p*10 + *q",
	"Bool":         "ok := a > 0\n\tp := &ok\n\tok = !ok\n\tif *p {\n\t\treturn 1\n\t}\n\treturn 0",
}

// A local pointer to a variable gives what the variable holds now.
func TestALocalPointerIsReadAsGoRunsIt(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString(localPtrTypes)
	var names []string
	for n, body := range localPtrForms {
		names = append(names, n)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\t%s\n}\n", n, body)
	}
	for i := range 200 {
		g := &generator{r: rand.New(rand.NewPCG(uint64(i), 29)), scope: []string{"a", "b", "s", "c"}}
		g.calls = func(depth int) bool {
			p := []string{"p", "q"}[g.r.IntN(2)]
			x := []string{"a", "b", "s", "c"}[g.r.IntN(4)]
			switch g.r.IntN(7) {
			case 0:
				g.line(depth, "%s = &%s", p, x)
			case 1:
				if g.r.IntN(4) == 0 {
					g.line(depth, "%s = nil", p)
				} else {
					g.line(depth, "inc(&%s)", x)
				}
			case 2, 3:
				g.line(depth, "if %s != nil {", p)
				g.line(depth+1, "%s = (%s*3 + *%s) %% 97", g.variable(), g.variable(), p)
				g.line(depth, "}")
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
		name := fmt.Sprintf("L%d", i)
		names = append(names, name)
		fmt.Fprintf(&src, "\nfunc %s(a, b int, xs []int) int {\n\ts, c, fuel := 0, len(xs), 60\n\t_ = fuel\n\tvar p *int\n\tq := &s\n\tp = &c\n%s\th := s*1000 + c*100 + a*10 + b\n\tif p != nil {\n\t\th += *p * 100000\n\t}\n\tif q != nil {\n\t\th += *q * 10000000\n\t}\n\treturn h\n}\n", name, g.b.String())
	}
	sameAsGo(t, src.String(), names)
}

func TestWhatIsNotOnlyReadThroughALocalPointerIsNotRead(t *testing.T) {
	t.Parallel()
	const otherwise = "is used otherwise"
	const loop = "is declared in a loop"
	const given = "neither nil nor &x"
	for _, c := range []struct{ name, src, reason string }{
		{"written through", "func F(a int) int {\n\tx := a\n\tp := &x\n\t*p = 1\n\treturn x\n}", "is used after its address is taken"},
		{"incremented", "func F(a int) int {\n\tx := a\n\tp := &x\n\tif a > 0 {\n\t\tp = &x\n\t}\n\t*p++\n\treturn x\n}", ""},
		{"a field written", "func F(a int) int {\n\tx := T{}\n\tp := &x\n\tif a > 0 {\n\t\tp = &x\n\t}\n\tp.N = 1\n\treturn x.N\n}", ""},
		{"returned", "func F(a int) *int {\n\tx := a\n\tp := &x\n\treturn p\n}", otherwise},
		{"copied", "func F(a int) int {\n\tx := a\n\tp := &x\n\tq := p\n\treturn *q\n}", ""},
		{"copied after", "func F(a int) int {\n\tx := a\n\tp := &x\n\tvar q *int\n\tq = p\n\treturn *q\n}", ""},
		{"handed on", "func F(a int) int {\n\tx := a\n\tp := &x\n\treturn g(p)\n}\n\nfunc g(p *int) int { return *p }", otherwise},
		{"handed to be written", "func F(a int) int {\n\tx := a\n\tp := &x\n\tif a > 0 {\n\t\tp = &x\n\t}\n\tinc(p)\n\treturn x\n}", ""},
		{"compared", "func F(a int) bool {\n\tx, y := a, a\n\tp := &x\n\tq := &y\n\treturn p == q\n}", otherwise},
		{"captured", "func F(a int) int {\n\tx := a\n\tp := &x\n\tf := func() int { return *p }\n\treturn f()\n}", ""},
		{"a field's address", "func F(a int) int {\n\tx := T{}\n\tp := &x\n\tq := &p.N\n\treturn *q\n}", ""},
		{"its own address", "func F(a int) int {\n\tx := a\n\tp := &x\n\tq := &*p\n\treturn *q\n}", ""},
		{"a method on it", "func F(a int) int {\n\tx := T{N: a}\n\tp := &x\n\treturn p.get()\n}", otherwise},
		{"a method through it", "func F(a int) int {\n\tx := T{N: a}\n\tp := &x\n\t(*p).add()\n\treturn x.N\n}", ""},
		{"declared in a loop", "func F(a int) int {\n\tx := a\n\tfor i := 0; i < a; i++ {\n\t\tp := &x\n\t\tx += *p\n\t}\n\treturn x\n}", loop},
		{"to a loop's variable", "func F(a int) int {\n\tvar p *int\n\tfor i := 0; i < a; i++ {\n\t\tp = &i\n\t}\n\treturn *p\n}", loop},
		{"to a loop's local", "func F(xs []int) int {\n\tvar p *int\n\tfor _, x := range xs {\n\t\ty := x\n\t\tp = &y\n\t}\n\treturn *p\n}", loop},
		{"of a field", "func F(a int) int {\n\tx := T{N: a}\n\tp := &x.N\n\treturn *p\n}", ""},
		{"of an element", "func F(xs []int) int {\n\tys := []int{1}\n\tp := &ys[0]\n\treturn *p\n}", ""},
		{"a new one too", "func F(a int) int {\n\tx := a\n\tp := &x\n\tif a > 0 {\n\t\tp = new(int)\n\t}\n\treturn *p\n}", given},
		{"a parameter", "func F(p *int, a int) int {\n\tx := a\n\tif a > 0 {\n\t\tp = &x\n\t}\n\treturn *p\n}", "is a parameter or a result"},
		{"a result", "func F(a int) (p *int) {\n\tx := a\n\tp = &x\n\treturn\n}", "is a parameter or a result"},
		{"to a named result", "func F(a int) (r int) {\n\tp := &r\n\treturn a + *p\n}", "is not read here"},
		{"to what is written through", "func F(a int) int {\n\tx := a\n\tp := &x\n\tq := &x\n\tinc(q)\n\treturn *p\n}", "written through q"},
		{"two at once", "func F(a int) int {\n\tx := a\n\tp, n := &x, 1\n\treturn *p + n\n}", ""},
		{"to a slice", "func F(a int) int {\n\txs := []int{a}\n\tp := &xs\n\treturn len(*p)\n}", ""},
		{"to a pointer", "func F(a int) int {\n\tx := new(int)\n\tp := &x\n\treturn **p\n}", ""},
		{"stored", "type W struct{ n *int }\n\nfunc F(a int) int {\n\tx := a\n\tp := &x\n\tw := W{n: p}\n\treturn *w.n\n}", otherwise},
		{"a range key", "func F(a int) int {\n\tx := a\n\tp := &x\n\tfor *p = range 3 {\n\t}\n\treturn x\n}", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, localPtrTypes+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}
