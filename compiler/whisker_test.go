package compiler_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/dialect"
)

// here matches the source position codegen records before each statement.
// Two dialects spell the same statement with keywords of different lengths
// (`} scratch sniff (` against `} else if`), so a statement can start in a
// different column; that is the one difference the comparison allows.
var here = regexp.MustCompile(`meow\.Here\("[^"]*"\)`)

func transpile(t *testing.T, d *dialect.Dialect, source string) string {
	t.Helper()
	c := compiler.New(nil)
	c.SetDialect(d)
	out, err := c.CompileToGo(source, "prog")
	if err != nil {
		t.Fatalf("%s: %v", d.Name, err)
	}
	return here.ReplaceAllString(out, `meow.Here(_)`)
}

// TestWhiskerLoopWordsAreRetired holds each loop word of Whisker, and the
// meow word it stood for, to one message about what replaced them.
func TestWhiskerLoopWordsAreRetired(t *testing.T) {
	for _, tt := range []struct {
		d    *dialect.Dialect
		src  string
		want string
	}{
		{dialect.Whisker, "for x in [1, 2] { print(x) }\n", "for loops were removed; iterate with map, filter, fold, each or recursion"},
		{dialect.Whisker, "i := 0\nfor i < 3 {\n  print(i)\n  break\n}\n", "for loops were removed"},
		{dialect.Whisker, "fn f() {\n  continue\n}\n", "continue was removed along with loops"},
		{dialect.Meow, "purr x ([1, 2]) { nya(x) }\n", "purr loops were removed; iterate with lick, picky, curl, prowl or recursion"},
		{dialect.Meow, "meow f() {\n  bolt\n}\n", "bolt was removed along with loops"},
	} {
		c := compiler.New(nil)
		c.SetDialect(tt.d)
		_, err := c.CompileToGo(tt.src, "prog"+tt.d.Ext)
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
		c := compiler.New(nil)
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
		c := compiler.New(nil)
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
	c := compiler.New(nil)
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

// sameWords makes the Go of the two dialects comparable where they differ only
// in how a name is spelled: Whisker's camelCase against meow's snake_case. Case and
// underscores are dropped, so firstEven and first_even are the same word.
func sameWords(goCode string) string {
	return strings.ToLower(strings.ReplaceAll(goCode, "_", ""))
}

// lineDiff reports the first line at which two texts part.
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			return "line " + strconv.Itoa(i+1) + ":\n  meow:    " + wl + "\n  whisker: " + gl
		}
	}
	return ""
}
