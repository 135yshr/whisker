package compiler_test

import "testing"

// A failure inside a lambda has to be reported at the line that failed, as it
// is inside a named function. The compiled program handed a boxed result back
// through rt.Returning, which put the program back at the caller's line
// whatever came back — so an Err returned by a lambda, or by any function
// whose result is boxed, was blamed on the line that called it, and a lambda
// passed to map was blamed on the whole call (#163). The playground reported
// the line that failed.
func TestAFailureInsideALambdaIsBlamedOnItsOwnLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		source  string
		output  string
		failure string
	}{
		{
			"a lambda called by name",
			"g := fn() { 1 / 0 }\nprint(g())\n",
			"",
			"prog.wsk:1:15: error: Division by zero",
		},
		{
			"a lambda passed to map",
			"xs := [1, 2]\nprint(map(xs, fn(x) {\n  1 / 0\n}))\n",
			"",
			"prog.wsk:3:5: error: Division by zero",
		},
		{
			"the last line of a longer lambda",
			"g := fn() {\n  print(\"in\")\n  1 / 0\n}\nprint(g())\n",
			"in\n",
			"prog.wsk:3:5: error: Division by zero",
		},
		{
			"a lambda called inside a typed function",
			"fn f() Int {\n  h := fn() { 1 / 0 }\n  h()\n}\nprint(f())\n",
			"",
			"prog.wsk:2:17: error: Division by zero",
		},
		{
			// The last expression of a block is the lambda's implicit result;
			// a failure in it is blamed on its own line, not the one before.
			"an implicit result after a binding",
			"xs := [1, 0]\nys := map(xs, fn(x) {\n  q := 10\n  q / x\n})\n",
			"",
			"prog.wsk:4:5: error: Division by zero",
		},
		{
			// Not a lambda, but the same return: a function whose result is
			// boxed hands a failure back as a value too.
			"a named function returning a record",
			"type P struct { x Float }\neffect fn f() P {\n  print(\"in f\")\n  P(1.0 / 0.0)\n}\nprint(f())\n",
			"in f\n",
			"prog.wsk:4:3: error: Division by zero",
		},
		{
			// A lambda that succeeds still leaves the program where it was
			// called, so a failure later in the same statement is blamed on
			// that statement and not on the lambda's last line.
			"a failure after a lambda that succeeded",
			"g := fn() {\n  2.5\n}\nprint(g(), 1 / 0)\n",
			"",
			"prog.wsk:4:1: error: Division by zero",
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
