package goreader_test

import (
	"strings"
	"testing"
)

const pointerImports = "import (\n\t\"bytes\"\n\t\"io\"\n\t\"strings\"\n)\n\nvar _ = bytes.NewBuffer\nvar _ = strings.Index\nvar _ io.Writer\n\n" +
	"type P struct {\n\ts string\n\tpos int\n}\n\n" +
	"type Q struct{ items []int }\n\n" +
	"func (p *P) next() int {\n\tif p.pos >= len(p.s) {\n\t\treturn -1\n\t}\n\tc := p.s[p.pos]\n\tp.pos++\n\treturn int(c)\n}\n\n" +
	"func (p *P) ahead() int {\n\tif p.pos >= len(p.s) {\n\t\treturn -1\n\t}\n\treturn int(p.s[p.pos])\n}\n\n" +
	"func inc(n *int) bool {\n\t*n++\n\treturn *n > 3\n}\n\n" +
	"func pad(b *bytes.Buffer, n int) {\n\tfor b.Len() < n {\n\t\tb.WriteByte(' ')\n\t}\n}\n\n"

// What a parameter written through is given is read as what it holds, and
// given back.
func TestWritingThroughAPointerIsRead(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a number":             "func F(a int) int {\n\tn := a\n\tinc(&n)\n\treturn n\n}",
		"a result too":         "func F(a int) (int, bool) {\n\tn := a\n\tok := inc(&n)\n\treturn n, ok\n}",
		"in an if":             "func F(a int) int {\n\tif ok := inc(&a); ok {\n\t\treturn a\n\t}\n\treturn -a\n}",
		"assigned to itself":   "func F(a int) int {\n\ta = twice(&a)\n\treturn a\n}\n\nfunc twice(n *int) int {\n\t*n += 1\n\treturn *n * 2\n}",
		"returned":             "func F(a int) bool { return inc(&a) }",
		"a var declaration":    "func F(a int) bool {\n\tvar ok = inc(&a)\n\treturn ok && a > 0\n}",
		"handed on":            "func F(a int) int {\n\tg(&a)\n\treturn a\n}\n\nfunc g(n *int) {\n\tinc(n)\n\tinc(n)\n}",
		"a struct of its own":  "func F(s string) int {\n\tp := &P{s: s}\n\tp.next()\n\tp.next()\n\treturn p.pos\n}",
		"a struct value":       "func F(s string) int {\n\tvar p P\n\tp.next()\n\tq := p\n\tp.next()\n\treturn p.pos*10 + q.pos\n}",
		"by address":           "func F(s string) int {\n\tp := P{s: s}\n\tq := &p\n\tq.next()\n\treturn q.pos\n}",
		"new":                  "func F(a int) int {\n\tn := new(int)\n\t*n = a\n\tinc(n)\n\treturn *n\n}",
		"a field written":      "func F(s string) int {\n\tp := &P{}\n\tp.s = s\n\tp.pos += 2\n\tp.pos++\n\treturn p.pos + len(p.s)\n}",
		"a field assigned":     "func F(s string) int {\n\tp := &P{s: s}\n\tp.pos = p.next()\n\treturn p.pos\n}",
		"a buffer":             "func F(s string, n int) string {\n\tvar b bytes.Buffer\n\tb.WriteString(s)\n\tpad(&b, n)\n\tb.WriteByte('|')\n\treturn b.String()\n}",
		"a buffer pointer":     "func F(n int) int {\n\tb := new(bytes.Buffer)\n\tpad(b, n)\n\treturn b.Len()\n}",
		"a builder":            "func F(s string) string {\n\tvar b strings.Builder\n\tput(&b, s)\n\tput(&b, s)\n\treturn b.String()\n}\n\nfunc put(b *strings.Builder, s string) { b.WriteString(s) }",
		"in a loop":            "func F(s string) int {\n\tp := &P{s: s}\n\tn := 0\n\tfor i := 0; i < len(s); i++ {\n\t\tc := p.next()\n\t\tn += c\n\t}\n\treturn n\n}",
		"in a loop's body":     "func F(a, k int) int {\n\tfor i := 0; i < k; i++ {\n\t\tinc(&a)\n\t}\n\treturn a\n}",
		"the index of a loop":  "func F(k int) int {\n\tn := 0\n\tfor i := 0; i < k; i++ {\n\t\tinc(&i)\n\t\tn++\n\t}\n\treturn n\n}",
		"converted":            "func F(a int) int {\n\tn := int64(g(&a))\n\treturn int(n) + a\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn *n\n}",
		"converted and put":    "func F(a int) int {\n\tvar n uint8 = uint8(int16(g(&a)))\n\treturn int(n) + a\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn *n\n}",
		"converted, returned":  "func F(a int) int8 { return int8(g(&a)) }\n\nfunc g(n *int) int {\n\t*n++\n\treturn *n\n}",
		"in parentheses":       "func F(a int) int {\n\tn := (g(&a))\n\treturn n + a\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn *n\n}",
		"two variables":        "func F(a, b int) int {\n\tswap(&a, &b)\n\treturn a*100 + b\n}\n\nfunc swap(x, y *int) {\n\tt := *x\n\t*x = *y\n\t*y = t\n}",
		"recursion":            "func F(n int) int {\n\ts := 0\n\tsum(&s, n)\n\treturn s\n}\n\nfunc sum(s *int, n int) {\n\tif n <= 0 {\n\t\treturn\n\t}\n\t*s += n\n\tsum(s, n-1)\n}",
		"one of each other":    "func F(n int) int {\n\ts := 0\n\teven(&s, n)\n\treturn s\n}\n\nfunc even(s *int, n int) {\n\tif n > 0 {\n\t\todd(s, n-1)\n\t}\n}\n\nfunc odd(s *int, n int) {\n\tif n > 0 {\n\t\t*s += n\n\t\teven(s, n-1)\n\t}\n}",
		"a value beside":       "func F(a int) int {\n\tadd(&a, a)\n\treturn a\n}\n\nfunc add(n *int, k int) { *n += k }",
		"the address returned": "func F(a int) *int {\n\tn := a\n\tinc(&n)\n\treturn &n\n}",
		"the pointer returned": "func F(s string) *P {\n\tp := &P{s: s}\n\tp.next()\n\treturn p\n}",
		"a reader handed it":   "func F(s string) int {\n\tp := &P{s: s}\n\tp.next()\n\treturn first(p)\n}\n\nfunc first(p *P) int { return p.pos }",
		"a buffer handed on":   "func F() int {\n\tvar a strings.Builder\n\tg(&a)\n\treturn a.Len()\n}\n\nfunc g(b *strings.Builder) { b.WriteByte(1) }",
		"a buffer read by it":  "func F() string {\n\ta := new(bytes.Buffer)\n\treturn g(a)\n}\n\nfunc g(b *bytes.Buffer) string { return b.String() }",
		"a whole struct":       "func F(s string) int {\n\tp := &P{}\n\tinit_(p, s)\n\treturn len(p.s)\n}\n\nfunc init_(p *P, s string) { *p = P{s: s} }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, pointerImports+src), "F")
			if !f.HardToProve() {
				t.Error("a form newly read is not marked as hard to prove")
			}
		})
	}
}

// What is written through is refused from Whisker.
func TestAFunctionThatWritesThroughAParameterIsNotRead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"inc", "pad", "P.next", "F"} {
		_, rej := lib(t, pointerImports+"func F(n *int) { inc(n) }").Read(libPath, name)
		want := "it writes through the pointer"
		if name == "pad" {
			want = "it takes the pointer to a buffer"
		}
		if rej == nil || !strings.Contains(rej.Error(), want) {
			t.Errorf("%s: got %v", name, rej)
		}
	}
	// A method that only reads is read as it was.
	mustRead(t, lib(t, pointerImports), "P.ahead")
}

func TestWhatCouldShareAPointerWrittenThroughIsNotRead(t *testing.T) {
	t.Parallel()
	const otherwise = "is used otherwise"
	const handed = "is read only as &x of a local variable"
	const position = "is read only as a statement"
	const twice = "is handed twice to be written"
	const named = "is named here too"
	const own = "is not a pointer of the function's own"
	const through = "is handed to"
	for _, c := range []struct{ name, src, reason string }{
		{"the same twice", "func F(a int) int {\n\tswap(&a, &a)\n\treturn a\n}\n\nfunc swap(x, y *int) {\n\t*x, *y = *y+1, *x+2\n}", twice},
		{"a pointer twice", "func F(s string) int {\n\tp := &P{s: s}\n\tboth(p, p)\n\treturn p.pos\n}\n\nfunc both(a, b *P) {\n\ta.pos = 1\n\tb.pos++\n}", twice},
		{"written and read", "func F(s string) int {\n\tp := &P{s: s}\n\tcopyTo(p, p)\n\treturn p.pos\n}\n\nfunc copyTo(a, b *P) {\n\ta.pos = 1\n\ta.pos += b.pos\n}", named},
		{"a receiver and an argument", "func F(s string) int {\n\tp := &P{s: s}\n\tp.from(p)\n\treturn p.pos\n}\n\nfunc (p *P) from(b *P) {\n\tp.pos = 1\n\tp.pos += b.pos\n}", named},
		{"a receiver that reads it", "func F(a int) int {\n\tvar p P\n\tp.put(&p.pos)\n\treturn a\n}\n\nfunc (p *P) put(n *int) { *n = p.pos }", handed},
		{"a field's address", "func F(a int) int {\n\tvar p P\n\tinc(&p.pos)\n\treturn p.pos\n}", handed},
		{"a field's method", "type W struct{ p P }\n\nfunc F() int {\n\tvar w W\n\tw.p.next()\n\treturn w.p.pos\n}", handed},
		{"nil", "func F() int {\n\tinc(nil)\n\treturn 0\n}", handed},
		{"a nil pointer", "func F() int {\n\tvar n *int\n\tinc(n)\n\treturn 0\n}", own},
		{"a pointer of a call's", "func F() int {\n\tn := mk()\n\tinc(n)\n\treturn *n\n}\n\nfunc mk() *int { return new(int) }", own},
		{"a pointer of a field", "type W struct{ n *int }\n\nfunc F(w W) int {\n\tinc(w.n)\n\treturn 0\n}", handed},
		{"compared with nil", "func F(n *int) int {\n\tg(n)\n\treturn 0\n}\n\nfunc g(n *int) {\n\tif n != nil {\n\t\t*n = 1\n\t}\n}\n\nfunc h() { F(nil) }", otherwise},
		{"returned by the callee", "func F() int {\n\ta := 0\n\tb := g(&a)\n\ta = 5\n\treturn *b\n}\n\nfunc g(n *int) *int {\n\t*n = 1\n\treturn n\n}", "is written through and returned"},
		{"stored by the callee", "type W struct{ n *int }\n\nfunc F() int {\n\ta := 0\n\tvar w W\n\tg(&w, &a)\n\ta = 5\n\treturn *w.n\n}\n\nfunc g(w *W, n *int) {\n\t*n = 1\n\tw.n = n\n}", otherwise},
		{"kept by the callee", "type W struct{ n *int }\n\nfunc F() int {\n\ta := new(int)\n\tvar w W\n\tg(&w, a)\n\t*a = 5\n\treturn *w.n\n}\n\nfunc g(w *W, n *int) {\n\tw.n = n\n}", through},
		{"kept in a result", "type W struct{ n *int }\n\nfunc F() int {\n\ta := new(int)\n\t*a = 1\n\tw := keep(a)\n\t*a = 5\n\treturn *w.n\n}\n\nfunc keep(n *int) W { return W{n: n} }", through},
		{"a method keeps the variable", "type W struct{ p *P }\n\nfunc (p *P) keep(w *W) { w.p = p }\n\nfunc F() int {\n\tvar p P\n\tvar w W\n\tp.keep(&w)\n\tp.next()\n\treturn w.p.pos\n}", "it could keep the variable's address"},
		{"compared by the callee", "func F() bool {\n\ta, b := 0, 0\n\treturn g(&a, &b)\n}\n\nfunc g(x, y *int) bool {\n\t*x = 1\n\t*y = 2\n\treturn x == y\n}", "is used otherwise"},
		{"captured", "func F() int {\n\ta := 0\n\tg(&a)\n\treturn a\n}\n\nfunc g(n *int) {\n\tf := func() { *n = 1 }\n\tf()\n}", "a function value (a closure) is not read"},
		{"deferred", "func F() int {\n\ta := 0\n\tdefer inc(&a)\n\treturn a\n}", "defer is not read"},
		{"a goroutine", "func F() int {\n\ta := 0\n\tgo inc(&a)\n\treturn a\n}", "a go statement is not read"},
		{"copied pointer", "func F() int {\n\tp := new(int)\n\tq := p\n\tinc(p)\n\treturn *q\n}", otherwise},
		{"copied in the callee", "func F() int {\n\ta := 0\n\tg(&a)\n\treturn a\n}\n\nfunc g(n *int) {\n\tm := n\n\t*n = 1\n\t_ = m\n}", otherwise},
		{"used after its address", "func F() int {\n\ta := 0\n\tp := &a\n\tinc(p)\n\treturn a\n}", "is used after its address is taken"},
		{"two pointers to it", "func F() int {\n\ta := 0\n\tp := &a\n\tq := &a\n\tswap(p, q)\n\treturn *p\n}\n\nfunc swap(x, y *int) {\n\t*x, *y = *y+1, *x+2\n}", "is used after its address is taken"},
		{"the address of a variable from outside", "func F(k int) int {\n\ta := 0\n\tn := 0\n\tfor i := 0; i < k; i++ {\n\t\tp := &a\n\t\tinc(p)\n\t\tn += *p\n\t}\n\treturn n\n}", "declared in the same block"},
		{"reassigned", "func F() int {\n\tp := new(int)\n\tinc(p)\n\tp = new(int)\n\treturn *p\n}", otherwise},
		{"converted and added", "func F(a int) int {\n\tn := int(g(&a)) + a\n\treturn n\n}\n\nfunc g(n *int) int8 {\n\t*n++\n\treturn 1\n}", position},
		{"converted into an element", "func F(a int) int {\n\txs := []int{0}\n\txs[0] = int(g(&a))\n\treturn xs[0]\n}\n\nfunc g(n *int) int8 {\n\t*n++\n\treturn 1\n}", "read only"},
		{"converted into a field", "func F(a int) int {\n\tp := &P{}\n\tp.pos = int(g(p))\n\treturn p.pos\n}\n\nfunc g(p *P) int8 {\n\tp.pos++\n\treturn 1\n}", "assigned to a variable"},
		{"converted in a condition", "func F(a int) int {\n\tif int(g(&a)) > 0 {\n\t\treturn 1\n\t}\n\treturn a\n}\n\nfunc g(n *int) int8 {\n\t*n++\n\treturn 1\n}", position},
		{"converted beside", "func F(a int) (int, int) { return a, int(g(&a)) }\n\nfunc g(n *int) int8 {\n\t*n++\n\treturn 1\n}", "assign the result of the call first"},
		{"a function around it", "func F(a int) int {\n\tn := h(g(&a))\n\treturn n\n}\n\nfunc h(n int8) int { return int(n) }\n\nfunc g(n *int) int8 {\n\t*n++\n\treturn 1\n}", position},
		{"in a condition", "func F(a int) int {\n\tif inc(&a) {\n\t\treturn 1\n\t}\n\treturn a\n}", position},
		{"short-circuit", "func F(a int) bool {\n\tok := a > 0 && inc(&a)\n\treturn ok\n}", position},
		{"an argument", "func F(a int) int { return g(inc(&a), a) }\n\nfunc g(b bool, n int) int { return n }", position},
		{"a case", "func F(a int) int {\n\tswitch {\n\tcase inc(&a):\n\t\treturn 1\n\t}\n\treturn a\n}", position},
		{"a tag", "func F(a int) int {\n\tswitch inc(&a) {\n\tcase true:\n\t\treturn 1\n\t}\n\treturn a\n}", position},
		{"a loop's condition", "func F(a int) int {\n\tfor !inc(&a) {\n\t}\n\treturn a\n}", position},
		{"beside another value", "func F(a int) (int, bool) { return a, inc(&a) }", "assign the result of the call first"},
		{"a sum", "func F(a int) int {\n\tn := a + g(&a)\n\treturn n\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn 1\n}", position},
		{"added to", "func F(a int) int {\n\ta += g(&a)\n\treturn a\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn 1\n}", position},
		{"an element assigned", "func F(a int) int {\n\txs := []int{0, 0}\n\txs[a] = g(&a)\n\treturn xs[0]\n}\n\nfunc g(n *int) int {\n\t*n++\n\treturn 1\n}", "read only when it is assigned to a variable"},
		{"an io.Writer", "func F() string {\n\tvar b bytes.Buffer\n\tg(&b)\n\treturn b.String()\n}\n\nfunc g(w io.Writer) {}", "is a buffer, and here it is used otherwise"},
		{"a buffer twice", "func F() string {\n\tvar b bytes.Buffer\n\tg(&b, &b)\n\treturn b.String()\n}\n\nfunc g(x, y *bytes.Buffer) {\n\tx.WriteString(\"a\")\n\ty.WriteString(\"b\")\n}", twice},
		{"a buffer kept", "type W struct{ b *bytes.Buffer }\n\nfunc F() string {\n\tvar b bytes.Buffer\n\tvar w W\n\tg(&w, &b)\n\treturn b.String()\n}\n\nfunc g(w *W, b *bytes.Buffer) { w.b = b }", "is a buffer, and here it is used otherwise"},
		{"a buffer returned", "func F() string {\n\tvar b bytes.Buffer\n\tg(&b)\n\treturn b.String()\n}\n\nfunc g(b *bytes.Buffer) *bytes.Buffer { return b }", "is a buffer, and here it is used otherwise"},
		{"a slice kept", "type W struct{ xs []int }\n\nfunc F() int {\n\txs := []int{1}\n\tvar w W\n\tg(&w, xs)\n\txs[0] = 2\n\treturn w.xs[0]\n}\n\nfunc g(w *W, xs []int) { w.xs = xs }", "could share its elements"},
		{"a map kept", "type W struct{ m map[string]int }\n\nfunc F() int {\n\tm := map[string]int{}\n\tvar w W\n\tg(&w, m)\n\tm[\"a\"] = 2\n\treturn w.m[\"a\"]\n}\n\nfunc g(w *W, m map[string]int) { w.m = m }", "could"},
		{"an element of a field", "func F() int {\n\tp := &Q{}\n\tg(p)\n\treturn 0\n}\n\nfunc g(p *Q) { p.items[0] = 1 }", "is not read"},
		{"appended to a field", "func F() int {\n\tp := &Q{}\n\tg(p)\n\treturn 0\n}\n\nfunc g(p *Q) { p.items = append(p.items, 1) }", "append is read only"},
		{"a table", "var table = P{}\n\nfunc F() int {\n\ttable.next()\n\treturn table.pos\n}", "is not read"},
		{"a table's address", "var count int\n\nfunc F() int {\n\tinc(&count)\n\treturn count\n}", handed},
		{"a generic callee", "func F(a int) int {\n\tg(&a)\n\treturn a\n}\n\nfunc g[T int](n *T) { *n++ }", "is not read"},
		{"a pointer to a slice", "func F() int {\n\txs := []int{}\n\tg(&xs)\n\treturn len(xs)\n}\n\nfunc g(p *[]int) { *p = append(*p, 1) }", "is not read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, pointerImports+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}

// A function of another package of the module is read so too.
func TestWritingThroughAPointerOfAnotherPackageIsRead(t *testing.T) {
	t.Parallel()
	r := newReader(t, map[string]string{
		"lib/lib.go": "package lib\n\nimport \"" + module + "/other\"\n\nfunc F(a int) int {\n\tvar c other.C\n\tc.Add(a)\n\tother.Twice(&c)\n\treturn c.N\n}\n",
		"other/c.go": "package other\n\ntype C struct{ N int }\n\nfunc (c *C) Add(n int) { c.N += n }\n\nfunc Twice(c *C) { c.Add(c.N) }\n",
	})
	mustRead(t, r, "F")
}
