package goreader

import (
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
	"testing"
)

// Each function and each turn of a loop calls Step, on the line it was on, and
// the label a break names stays on its loop.
func TestCountSteps(t *testing.T) {
	t.Parallel()
	src := `// Package lib is one.
package lib // import "x/lib"

import "strings"

func F(n int) int {
	g := func() int { return 1 }
outer:
	for i := range n {
		for {
			break outer
		}
		_ = i
	}
again:
	n--
	if n > 0 {
		goto again
	}
	return g() + strings.Count("{", "{")
}

func body(x int) int

func whiskerSteps() {}
`
	want := `// Package lib is one.
package lib; import steps "a/steps" // import "x/lib"

import "strings"

func F(n int) int { steps.Step();
	g := func() int { steps.Step(); return 1 }
outer:
	for i := range n { steps.Step();
		for { steps.Step();
			break outer
		}
		_ = i
	}
again:
	n--
	if n > 0 {
		 steps.Step();goto again
	}
	return g() + strings.Count("{", "{")
}

func body(x int) int

func whiskerSteps() { steps.Step();}
`
	got, err := countSteps("lib.go", []byte(src), "steps", "a/steps", nil)
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "lib.go", got, 0); err != nil {
		t.Error(err)
	}
	if none, err := countSteps("t.go", []byte("package lib\n\ntype T struct{}\n"), "steps", "a/steps", nil); none != nil || err != nil {
		t.Errorf("a file with no function: %s, %v", none, err)
	}
	if !strings.Contains(string(got), "package lib;") {
		t.Error("the import is not on the line of the package")
	}
}

// What a turn or a call copies of a string or a slice made longer by each is
// counted by its length. The rest of the code is as it was.
func TestCountStepsOfCopies(t *testing.T) {
	t.Parallel()
	src := `package lib

func F(n int, sep string, _ string, k, l string) (out string) {
	var xs []int
	for range n {
		out += sep // more
		out = out + sep
		xs = append([]int{n}, xs...)
		xs = append(xs, n)
	}
	switch p := (T{}); {
	case n > 1:
		p.s += sep; n += 1
		a[n] += sep
		a[f()] += sep
		a[a[0]] = n + 1
		a[p.n] += 1
		*q += f()
		b[0].s += string(r) + "x"
		n := append(xs, n...)
		xs = append(xs, p.xs...)
		xs := append(first(), p.xs...)
		p.xs = append(xs, p.xs...)
		xs = append(first(), n...)
	}
	return
}

func R(n int) string {
	g := func() int { return n + 1 }
	if n > 1 {
		return ("a" +
			R(n-1))
	}
	return R(g())
}
`
	want := `package lib; import steps "a/steps"

func F(n int, sep string, _ string, k, l string) (out string) { steps.Step(); steps.Size(sep); steps.Size(k); steps.Size(l);
	var xs []int
	for range n { steps.Step();
		out += sep; steps.Size(out) // more
		out = out + sep; steps.Size(out)
		steps.Size(xs); xs = append([]int{n}, xs...)
		xs = append(xs, n)
	}
	switch p := (T{}); {
	case n > 1:
		p.s += sep; steps.Size(p.s); n += 1; steps.Size(n)
		a[n] += sep; steps.Size(a[n])
		a[f()] += sep
		a[a[0]] = n + 1
		a[p.n] += 1
		*q += f()
		b[0].s += string(r) + "x"; steps.Size(b[0].s)
		steps.Size(n); n := append(xs, n...)
		steps.Size(p.xs); xs = append(xs, p.xs...)
		xs := append(first(), p.xs...)
		p.xs = append(xs, p.xs...)
		steps.Size(n); xs = append(first(), n...)
	}
	return
}

func R(n int) string { steps.Step();
	g := func() int { steps.Step(); return n + 1 }
	if n > 1 {
		return steps.Text(("a" +
			R(n-1)))
	}
	return R(g())
}
`
	got, err := countSteps("lib.go", []byte(src), "steps", "a/steps", nil)
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "lib.go", got, 0); err != nil {
		t.Error(err)
	}
}

// A package that gives string or append a meaning of its own is counted
// without sizes, which would not compile or not mean the same. One that names
// a parameter min, or a field string, is counted as any other.
func TestRedeclared(t *testing.T) {
	t.Parallel()
	for src, want := range map[string]string{
		"func f(s string) string { return s + s }":                                 "",
		"type T struct{ string, len int }\n\nfunc (T) len(x int) int { return x }": "",
		"type I interface{ append(int) }":                                          "",
		"func f(x int) (len int) { return x }":                                     "len",
		"func clamp(x, min, max int) int { return x }":                             "max min",
		"type string int": "string",
		"func f[string ~int](x string) string { return x + 1 }":                "string",
		"type P[string any] struct{ a string }":                                "string",
		"type T[A any] struct{ a A }\n\nfunc (t T[string]) f() {}":             "string",
		"type T[A, B any] struct{ a A }\n\nfunc (t *T[A, string]) f() {}":      "string",
		"type T int\n\nfunc (append T) f() {}":                                 "append",
		"func append(a, b []int) []int { return a }":                           "append",
		"func f() { append := 1; _ = append }":                                 "append",
		"func f() { for string := range 3 { _ = string } }":                    "string",
		"func f(x any) { switch string := x.(type) { case int: _ = string } }": "string",
		"func f() { g := func(string int) {}; g(1) }":                          "string",
	} {
		own, err := redeclared([][]byte{[]byte("package lib\n"), []byte("package lib\n\n" + src + "\n")})
		if got := strings.Join(slices.Sorted(maps.Keys(own)), " "); err != nil || got != want {
			t.Errorf("%s: %q, %v", src, got, err)
		}
	}
	got, err := countSteps("lib.go", []byte("package lib\n\nfunc f(a string) string { a += a; return a + a }\n"), "steps", "a/steps", map[string]bool{"string": true})
	if want := "package lib; import steps \"a/steps\"\n\nfunc f(a string) string { steps.Step(); a += a; return a + a }\n"; err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	src := "package lib\n\nfunc f(p *T, a string) { p.s += len(a) }\n"
	for own, sized := range map[string]bool{"min": true, "len": false} {
		got, err := countSteps("lib.go", []byte(src), "steps", "a/steps", map[string]bool{own: true})
		if err != nil || strings.Contains(string(got), "steps.Size(p.s)") != sized || !strings.Contains(string(got), "steps.Size(a)") {
			t.Errorf("own %s: %v\n%s", own, err, got)
		}
	}
}
