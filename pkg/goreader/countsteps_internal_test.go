package goreader

import (
	"go/parser"
	"go/token"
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
	got, err := countSteps("lib.go", []byte(src), "steps", "a/steps")
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "lib.go", got, 0); err != nil {
		t.Error(err)
	}
	if none, err := countSteps("t.go", []byte("package lib\n\ntype T struct{}\n"), "steps", "a/steps"); none != nil || err != nil {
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
	got, err := countSteps("lib.go", []byte(src), "steps", "a/steps")
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "lib.go", got, 0); err != nil {
		t.Error(err)
	}
}
