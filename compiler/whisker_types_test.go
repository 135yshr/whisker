package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

func compileWhisker(source string) error {
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	_, err := c.CompileToGo(source, "prog.wsk")
	return err
}

func TestANewTypeIsNotTheTypeItWraps(t *testing.T) {
	err := compileWhisker("type Age Int\nfn years(n Int) Int { n }\na := Age(3)\nprint(years(a))\n")
	if err == nil {
		t.Fatal("passing an Age where an int is wanted compiled, want a type error")
	}
}

func TestAnAliasIsTheTypeItNames(t *testing.T) {
	if err := compileWhisker("type Age = Int\nfn years(n Int) Int { n }\na Age := 3\nprint(years(a))\n"); err != nil {
		t.Fatalf("passing an alias of int as an int: %v", err)
	}
}

func TestAPureFunctionMayNotPrint(t *testing.T) {
	err := compileWhisker("fn f() { print(1) }\n")
	if err == nil || !strings.Contains(err.Error(), "function f is pure, so it cannot call print") {
		t.Fatalf("got %v, want the effect error", err)
	}
}

// A member call on a value from a Go package is a call into Go and stays: only
// a call on a value of a type the program declares is refused. Compiled
// programs only: the playground has no Go.
func TestAMemberCallOnAGoValueStillWorks(t *testing.T) {
	got := runBinary(t, "import go \"strings\"\nr := strings.newReplacer(\"a\", \"b\")\nprint(r.replace(\"aaa\"))\nprint(\"aca\" |> r.replace)\n")
	if got.status != 0 || got.stdout != "bbb\nbcb\n" {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// A call that looks like a method on a value of a declared type is the error
// that says what to write.
func TestAMethodCallOnADeclaredTypeIsRefused(t *testing.T) {
	const want = "e.g. fn area(s Shape) Float, and call it as area(s) or s |> area"
	err := compileWhisker("type Cat struct { name String }\nprint(Cat(\"x\").shout())\n")
	if err == nil || !strings.Contains(err.Error(), "methods are gone") || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want an error containing %q", err, want)
	}
}
