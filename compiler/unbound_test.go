package compiler_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// runCompiled builds source and runs it, giving what it printed and the
// failure it reported, if any, from the file name on.
func runCompiled(t *testing.T, source string) (output, failure string) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "prog.wsk")
	if err := os.WriteFile(srcPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, goenv.Exe("prog"))
	if err := whiskerCompiler().Build(srcPath, binPath); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	cmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	_ = cmd.Run()
	failure = strings.TrimSpace(stderr.String())
	// The path is the temporary directory's, so only the file name and what
	// follows it are compared.
	if i := strings.LastIndex(failure, "prog.wsk:"); i >= 0 {
		failure = failure[i:]
	}
	return stdout.String(), failure
}

// runInterpreted runs source the way the playground does.
func runInterpreted(t *testing.T, source string) (output, failure string) {
	t.Helper()
	out := runInterp(t, source)
	return out.stdout, out.stderr
}

// A function may read a top-level binding written below it, but calling the
// function before the binding's line has run reaches a name with nothing in it
// yet. Both backends used to call that undefined, which sent the reader looking
// for a missing declaration rather than at the order of the lines, and the
// playground said "undefined function" for a call where the compiled program
// said "undefined variable" (#161).
func TestABindingUsedBeforeItIsBoundSaysSo(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		source  string
		output  string
		failure string
	}{
		{
			"read from a typed function",
			"fn greet() String { label }\nprint(greet())\nlabel := \"tama\"\n",
			"",
			"prog.wsk:1:21: error: label is used before it is bound",
		},
		{
			"read from an untyped function",
			"effect fn show() { print(label) }\nprint(\"start\")\nshow()\nlabel := \"tama\"\n",
			"start\n",
			"prog.wsk:1:20: error: label is used before it is bound",
		},
		{
			"called",
			"effect fn run() { print(other(\"x\")) }\nrun()\nother := fn(s) { s }\n",
			"",
			"prog.wsk:1:19: error: other is used before it is bound",
		},
		{
			"called from a typed function",
			"fn run() String { other(\"x\") }\nprint(run())\nother := fn(s) { s }\n",
			"",
			"prog.wsk:1:19: error: other is used before it is bound",
		},
		{
			"piped into",
			"effect fn run() { print(\"x\" |> other) }\nrun()\nother := fn(s) { s }\n",
			"",
			"prog.wsk:1:19: error: other is used before it is bound",
		},
		{
			// Since #154 a top-level binding can take a builtin's name, so an
			// ordinary builtin can be the name that is not bound yet.
			"called over a builtin's name",
			"effect fn run() { print(trim(\"  x  \")) }\nrun()\ntrim := fn(s) { s }\n",
			"",
			"prog.wsk:1:19: error: trim is used before it is bound",
		},
		{
			// A call through anything but a name reads the name as a value
			// first, and calling what that gives has to say the name is not
			// bound yet, not refuse it as something that cannot be called.
			"called through a subscript",
			"print([later][0]())\nlater := fn() { 1 }\n",
			"",
			"prog.wsk:1:1: error: later is used before it is bound",
		},
		{
			"called through parentheses",
			"print((later)())\nlater := fn() { 1 }\n",
			"",
			"prog.wsk:1:1: error: later is used before it is bound",
		},
		{
			"piped into through a subscript",
			"print(1 |> [later][0])\nlater := fn(n) { n }\n",
			"",
			"prog.wsk:1:1: error: later is used before it is bound",
		},
		{
			"piped into a call through a subscript",
			"print(1 |> [later][0](2))\nlater := fn(a, b) { a + b }\n",
			"",
			"prog.wsk:1:1: error: later is used before it is bound",
		},
		{
			// The checker lets the top level itself name a binding written
			// further down, so it can get here without a function too.
			"read at the top level, above the binding",
			"print(\"start\")\nprint(label)\nlabel := \"tama\"\n",
			"start\n",
			"prog.wsk:2:1: error: label is used before it is bound",
		},
		{
			// An operand written before a ? is read before the ? can return,
			// so a name that is not bound yet is reported, not skipped.
			"read before a ? that fails",
			"fn half(n Int) Result[Int, String] { if n % 2 == 0 { Ok(n / 2) } else { Err(\"odd\") } }\nfn pair(a Int, b Int) Int { a + b }\nfn g() Result[Int, String] {\n  Ok(pair(later, half(3)?))\n}\nprint(g())\nlater := 1\n",
			"",
			"prog.wsk:4:25: error: later is used before it is bound",
		},
		{
			// A name copied into another is read where it is copied, even
			// when the copy is never used (#288).
			"copied into a name that is never read",
			"effect fn run() {\n  y := later\n  print(\"copied\")\n}\nrun()\nlater := 1\n",
			"",
			"prog.wsk:2:3: error: later is used before it is bound",
		},
		{
			"copied at the top level, above the binding",
			"y := later\nprint(\"top\")\nlater := 1\n",
			"",
			"prog.wsk:1:1: error: later is used before it is bound",
		},
		{
			"discarded",
			"effect fn run() {\n  _ := later\n  print(\"discarded\")\n}\nrun()\nlater := 1\n",
			"",
			"prog.wsk:2:3: error: later is used before it is bound",
		},
		{
			"read in order around a ?",
			"fn half(n Int) Result[Int, String] { if n % 2 == 0 { Ok(n / 2) } else { Err(\"odd\") } }\nfn pair(a Int, b Int) Int { a + b }\neffect fn t(s String, n Int) Int { print(s)\n n }\n" +
				"effect fn g() Result[Int, String] {\n  Ok(pair(t(\"first\", 1), t(\"second\", half(4)?)))\n}\nprint(g())\n",
			"first\nsecond\nOk(3)\n",
			"",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, backend := range []struct {
				name string
				run  func(*testing.T, string) (string, string)
			}{
				{"compiled", runCompiled},
				{"interpreted", runInterpreted},
			} {
				output, failure := backend.run(t, tt.source)
				if output != tt.output {
					t.Errorf("%s printed %q, want %q", backend.name, output, tt.output)
				}
				if failure != tt.failure {
					t.Errorf("%s failed with %q, want %q", backend.name, failure, tt.failure)
				}
			}
		})
	}
}
