package goreader_test

import (
	"strings"
	"testing"
)

// namedMethods are methods of types that are not structs, each with a value
// receiver.
const namedMethods = `import (
	"fmt"
	"strconv"
)

var _ = fmt.Sprintf
var _ = strconv.Itoa

type Tag string

func (t Tag) Len() int { return len(t) }

func (t Tag) Twice() Tag { return t + t }

func (t Tag) String() string { return "tag " + string(t) }

type Count int

func (c Count) Next() Count { return c + 1 }

func (c Count) Set() Count {
	c = 9
	return c
}

type Flag bool

func (f Flag) Error() string {
	if f {
		return "yes"
	}
	return "no"
}

type Pair [2]int

func (p Pair) Swapped() Pair {
	q := p
	q[0] = p[1]
	q[1] = p[0]
	return q
}

func (p Pair) Clear() int {
	p[0] = 0
	return p[0] + p[1]
}

type Big uint64

func (b Big) Half() Big { return b / 2 }
`

func TestAMethodWithAValueReceiverOfATypeThatIsNoStructIsRead(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"a string":     "func F(s string) int { return Tag(s).Twice().Len() }",
		"an integer":   "func F(a int) int {\n\tc := Count(a)\n\tn := c.Next()\n\ts := c.Set()\n\treturn int(c)*100 + int(n)*10 + int(s)\n}",
		"a bool":       "func F(a int) string { return Flag(a > 0).Error() }",
		"its String":   "func F(s string) string { return Tag(s).String() }",
		"an array":     "func F(a int) int {\n\tp := Pair{a, 2}\n\tq := p.Swapped()\n\tn := p.Clear()\n\treturn p[0]*1000 + p[1]*100 + q[0]*10 + q[1] + n*10000\n}",
		"an unsigned":  "func F(a uint64) uint64 { return uint64(Big(a).Half()) }",
		"through it":   "func F(s string) int {\n\tp := new(Tag)\n\t*p = Tag(s)\n\tg(p)\n\treturn p.Len()\n}\n\nfunc g(p *Tag) { *p += \"!\" }",
		"the receiver": "func F(t Tag) int { return t.Len() }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mustRead(t, lib(t, namedMethods+src), "F")
			if !f.HardToProve() {
				t.Error("a form newly read is not marked as hard to prove")
			}
		})
	}
	mustRead(t, lib(t, namedMethods), "Tag.Twice")
}

func TestOtherMethodsOfTypesThatAreNoStructsAreNotRead(t *testing.T) {
	t.Parallel()
	const value = "is read only with a value receiver"
	for _, c := range []struct{ name, src, reason string }{
		{"a pointer receiver", "func (t *Tag) Add() { *t += \"a\" }\n\nfunc F(s string) int {\n\tt := Tag(s)\n\tt.Add()\n\treturn len(t)\n}", value},
		{"a pointer receiver that reads", "func (t *Tag) Get() int { return len(*t) }\n\nfunc F(s string) int {\n\tt := Tag(s)\n\treturn t.Get()\n}", value},
		{"a named slice", "type IDs []int\n\nfunc (x IDs) Set() { x[0] = 1 }\n\nfunc F(x IDs) int {\n\tx.Set()\n\treturn 0\n}", "has methods and holds a slice"},
		{"a named map", "type M map[string]int\n\nfunc (m M) N() int { return len(m) }\n\nfunc F(m M) int { return m.N() }", "has methods"},
		{"a method value", "func F(s string) int {\n\tf := Tag(s).Len\n\treturn f()\n}", "not read"},
		{"a method expression", "func F(s string) int { return Tag.Len(Tag(s)) }", "not read"},
		{"a promoted method", "type W struct{ Tag }\n\nfunc F(w W) int { return w.Len() }", "a method of an embedded field is not read"},
		{"printed by its String", "func F(s string) string { return fmt.Sprintf(\"%s\", Tag(s)) }", "has a method String that would write it"},
		{"printed by its Error", "func F() string { return fmt.Sprintf(\"%v\", Flag(true)) }", "has a method Error that would write it"},
		{"its Error as an error", "func F() error { return Flag(true) }", "an error type of the module is not read"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, rej := lib(t, namedMethods+c.src).Read(libPath, "F")
			if rej == nil || !strings.Contains(rej.Error(), c.reason) {
				t.Fatalf("got %v, want %q", rej, c.reason)
			}
		})
	}
}

// Each of them does what Go does.
func TestMethodsOfTypesThatAreNoStructsAreReadAsGoRunsThem(t *testing.T) {
	t.Parallel()
	src := "type Count int\n\nfunc (c Count) Next() Count { return c + 1 }\n\nfunc (c Count) Set() Count {\n\tc = 9\n\treturn c\n}\n\n" +
		"type Pair [2]int\n\nfunc (p Pair) Swapped() Pair {\n\tq := p\n\tq[0] = p[1]\n\tq[1] = p[0]\n\treturn q\n}\n\nfunc (p Pair) Clear() int {\n\tp[0] = 0\n\treturn p[0] + p[1]\n}\n\n" +
		"type Tag string\n\nfunc (t Tag) Len() int { return len(t) }\n\nfunc (t Tag) Twice() Tag { return t + t }\n\n" +
		"func Methods(a, b int, xs []int) int {\n\tc := Count(a)\n\tn := c.Next()\n\ts := c.Set()\n\tp := Pair{a, b}\n\tq := p.Swapped()\n\tz := p.Clear()\n\tt := Tag(\"ab\")\n\tfor _, x := range xs {\n\t\tc = c.Next() + Count(x)\n\t\tp = p.Swapped()\n\t\tif t.Len() < 9 {\n\t\t\tt = t.Twice()\n\t\t}\n\t}\n\treturn int(c)*100000 + int(n)*10000 + int(s)*1000 + p[0]*100 + p[1] + q[0]*7 + q[1]*11 + z*13 + t.Len()\n}\n"
	sameAsGo(t, src, []string{"Methods"})
}
