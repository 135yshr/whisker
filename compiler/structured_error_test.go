package compiler_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

const structuredErrorPrelude = `type ParseError struct {
  Empty
  BadDigit(ch String)
}
type ParseFailed struct {
  line Int
  col Int
}
`

// A program that fails with a value of its own type reads, handled or not, the
// same on the compiled path and on the playground's interpreter (#237).
func TestAStructuredErrorBehavesTheSameCompiledAndInterpreted(t *testing.T) {
	t.Parallel()
	pre := structuredErrorPrelude + `fn bad(e ParseError) Result[Int, ParseError] { Err(e) }
fn failed() Result[Int, ParseFailed] { Err(ParseFailed(1, 2)) }
`
	tests := []struct {
		name    string
		body    string
		output  string
		failure string
	}{
		{
			"handled and taken apart",
			"print(match bad(BadDigit(\"x\")) { Ok(_) => \"?\", Err(e) => match e { BadDigit(c) => c, Empty => \"e\" } })\n",
			"x\n",
			"",
		},
		{
			"a struct, and its fields",
			"print(match failed() { Ok(_) => 0, Err(ParseFailed(l, c)) => l * 10 + c, Err(_) => 0 })\n",
			"12\n",
			"",
		},
		{
			"printed",
			"print(bad(BadDigit(\"x\")))\n",
			"Err(BadDigit(x))\n",
			"",
		},
		{
			"not handled by anyone",
			"print(\"start\")\nprint(bad(BadDigit(\"x\"))?)\n",
			"start\n",
			"error: BadDigit(\"x\")",
		},
		{
			"not handled, a struct",
			"print(failed()?)\n",
			"",
			"error: ParseFailed{line: 1, col: 2}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := pre + tt.body
			out, failure := runCompiled(t, src)
			if out != tt.output || !strings.HasSuffix(failure, tt.failure) {
				t.Errorf("compiled: output %q failure %q, want %q and %q", out, failure, tt.output, tt.failure)
			}
			out, failure = runInterpreted(t, src)
			if out != tt.output || !strings.HasSuffix(failure, tt.failure) {
				t.Errorf("interpreted: output %q failure %q, want %q and %q", out, failure, tt.output, tt.failure)
			}
		})
	}
}

// An error nobody handles prints the value it carries and ends the program
// with status 1.
func TestAnUnhandledStructuredErrorEndsWithStatusOne(t *testing.T) {
	t.Parallel()
	tests := []struct {
		file   string
		source string
		want   string
	}{
		{
			"prog.wsk",
			"type E struct {\n  Empty\n  BadDigit(ch String)\n}\nfn bad() Result[Int, E] {\n  Err(BadDigit(\"x\"))\n}\nprint(\"start\")\n_ := bad()?\n",
			"prog.wsk:9:1: error: BadDigit(\"x\")",
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, tt.file)
			if err := os.WriteFile(path, []byte(tt.source), 0o644); err != nil {
				t.Fatal(err)
			}
			c := whiskerCompiler()
			bin := filepath.Join(dir, goenv.Exe("prog"))
			if err := c.Build(path, bin); err != nil {
				t.Fatalf("build failed: %v", err)
			}
			cmd := exec.Command(bin)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Errorf("exit = %v, want status 1", err)
			}
			if stdout.String() != "start\n" {
				t.Errorf("stdout = %q", stdout.String())
			}
			got := strings.TrimSpace(stderr.String())
			if i := strings.LastIndex(got, "prog."); i >= 0 {
				got = got[i:]
			}
			if got != tt.want {
				t.Errorf("stderr = %q, want %q", got, tt.want)
			}
		})
	}
}
