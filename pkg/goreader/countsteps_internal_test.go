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
