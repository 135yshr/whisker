package compiler_test

import "testing"

const noValuePrelude = `fn validate(x Int) Result[Unit, String] {
  if x < 0 { Err("negative") } else { Ok(()) }
}
`

// A function that gives no value on success returns Result[unit, E]: its call
// behaves the same compiled and interpreted wherever it can stand (#239).
func TestANoValueCallBehavesTheSameCompiledAndInterpreted(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		body   string
		output string
	}{
		{
			"as a statement",
			"fn f(x Int) Result[Int, String] {\n  validate(x)?\n  Ok(1)\n}\nprint(unwrapOr(f(1), 0))\nprint(unwrapOr(f(-1), 9))\n",
			"1\n9\n",
		},
		{
			"returned from a function",
			"fn g(x Int) Result[Unit, String] {\n  validate(x)\n}\nprint(match g(1) { Ok(_) => \"ok\", Err(_) => \"bad\" })\nprint(match g(-1) { Ok(_) => \"ok\", Err(_) => \"bad\" })\n",
			"ok\nbad\n",
		},
		{
			"handled with an arm",
			"effect fn h(x Int) String {\n  match validate(x) { Ok(_) => (), Err(_) => print(\"bad\") }\n  \"done\"\n}\nprint(h(1))\nprint(h(-1))\n",
			"done\nbad\ndone\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := noValuePrelude + tt.body
			out, failure := runCompiled(t, src)
			iout, ifailure := runInterpreted(t, src)
			if out != iout || failure != ifailure {
				t.Errorf("compiled and interpreted disagree:\ncompiled:    %q %q\ninterpreted: %q %q", out, failure, iout, ifailure)
			}
			if out != tt.output || failure != "" {
				t.Errorf("output %q failure %q, want %q", out, failure, tt.output)
			}
		})
	}
}
