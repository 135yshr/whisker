package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/dialect"
)

func transpile(t *testing.T, source string) string {
	t.Helper()
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	out, err := c.CompileToGo(source, "prog.wsk")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestWhiskerLoopWordsAreRetired holds each loop word of Whisker to one message
// about what replaced them.
func TestWhiskerLoopWordsAreRetired(t *testing.T) {
	for _, tt := range []struct {
		src  string
		want string
	}{
		{"for x in [1, 2] { print(x) }\n", "for loops were removed; iterate with map, filter, fold, each or recursion"},
		{"i := 0\nfor i < 3 {\n  print(i)\n  break\n}\n", "for loops were removed"},
		{"fn f() {\n  continue\n}\n", "continue was removed along with loops"},
	} {
		err := compileWhisker(tt.src)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: got %v, want an error containing %q", tt.src, err, tt.want)
		}
	}
}

func TestWhiskerNamesThatCompile(t *testing.T) {
	for _, src := range []string{
		"print := 1\n",                 // a predeclared function can be bound again
		"print := 1\nx := print + 1\n", // and read as the binding
		"in := 1\n",                    // contextual keywords are names
		"struct := 2\n",                //
		"pure := 3\n",                  //
		"nyan := 5\nprint(nyan)\n",     // meow's keywords are names
		"true := 0\ny := true + 1\n",   // so are the predeclared constants
		"x := fn(nil) { nil }\nprint(x(1))\n",
	} {
		c := whiskerCompiler()
		c.SetDialect(dialect.Whisker)
		if _, err := c.CompileToGo(src, "prog.wsk"); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestWhiskerRefusesReservedWordsAndMeowBuiltins(t *testing.T) {
	for src, want := range map[string]string{
		"match := 1\n":             `unexpected :=`,
		"nya(1)\n":                 `undefined variable nya`,
		"lick([1], fn(x) { x })\n": `undefined variable lick`,
	} {
		c := whiskerCompiler()
		c.SetDialect(dialect.Whisker)
		_, err := c.CompileToGo(src, "prog.wsk")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want an error containing %q", src, err, want)
		}
	}
}

// TestWhiskerPropAndFuzzMessagesUseWhiskerTypes holds the messages about a
// parameter that cannot be generated or fuzzed to the dialect's own type names.
func TestWhiskerPropAndFuzzMessagesUseWhiskerTypes(t *testing.T) {
	c := whiskerCompiler()
	c.SetDialect(dialect.Whisker)
	_, err := c.CompileTestToGo("fn propX(x Dict[Int]) {\n  assert(true)\n}\n", "p_test.wsk")
	if err == nil {
		t.Fatal("want an error for a Dict parameter")
	}
	for _, bad := range []string{"basket", "litter", "int,"} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("message names meow's %q: %v", bad, err)
		}
	}
	if !strings.Contains(err.Error(), "Int, UInt, Float, String, Bool or List") {
		t.Errorf("message does not list Whisker's types: %v", err)
	}
}
