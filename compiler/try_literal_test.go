package compiler_test

import (
	"strings"
	"testing"
)

const tryPrelude = `fn bad() Result[Int, String] {
  Err("boom")
}
`

// x? hands the Err on where it is, even inside a list or a dict; compiled and
// interpreted programs agree (#254).
func TestQuestionInsideALiteralFailsAtOnce(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		body    string
		output  string
		failure bool
	}{
		{
			"a list in a function",
			"effect fn lst() Result[List, String] {\n  xs := [bad()?, 1]\n  print(\"not reached\")\n  Ok(xs)\n}\nprint(unwrapOr(lst(), [0]))\nprint(\"after\")\n",
			"[0]\nafter\n", false,
		},
		{
			"a dict in a function",
			"effect fn mk() Result[Dict, String] {\n  d := {\"a\": bad()?}\n  print(\"not reached\")\n  Ok(d)\n}\nprint(len(unwrapOr(mk(), {})))\nprint(\"after\")\n",
			"0\nafter\n", false,
		},
		{
			"a list at the top level ends the program",
			"print(\"before\")\nxs := [bad()?, 1]\nprint(\"not reached\")\n",
			"before\n", true,
		},
		{
			"a dict at the top level ends the program",
			"print(\"before\")\nd := {\"a\": bad()?}\nprint(\"not reached\")\n",
			"before\n", true,
		},
		{
			"a list of values still works",
			"fn ok() Result[List, String] {\n  Ok([parseOk()?, 2])\n}\nfn parseOk() Result[Int, String] {\n  Ok(1)\n}\nprint(ok())\n",
			"Ok([1, 2])\n", false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := tryPrelude + tt.body
			out, failure := runCompiled(t, src)
			iout, ifailure := runInterpreted(t, src)
			if out != iout || (failure == "") != (ifailure == "") {
				t.Errorf("compiled and interpreted disagree:\ncompiled:    %q %q\ninterpreted: %q %q", out, failure, iout, ifailure)
			}
			if out != tt.output {
				t.Errorf("output %q, want %q", out, tt.output)
			}
			if tt.failure && !strings.Contains(failure, "error: boom") {
				t.Errorf("failure %q, want the boom", failure)
			}
			if !tt.failure && failure != "" {
				t.Errorf("unexpected failure %q", failure)
			}
		})
	}
}
