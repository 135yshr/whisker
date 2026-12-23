package compiler_test

import "testing"

// A match has to cover what it is given, so it always takes an arm; the way to
// answer nothing for the values that are not wanted is an arm that says None.
// Where a value of the wrong type lands in a function whose result is a native
// type, both backends refuse it the same way (2-D9), with a defect.
func TestMatchAnsweringNoneAgreesAcrossBackends(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		source  string
		output  string
		failure string
	}{
		{
			"bound to a variable it is None",
			"x := match 9 { 1 => Some(5), _ => None }\nprint(x)\n",
			"None\n",
			"",
		},
		{
			"a defect when a typed function cannot return it",
			"fn s(x Int) String {\n  id := fn(v) { v }\n  match x { 1 => \"a\", 2 => \"b\", _ => id(x) }\n}\nprint(s(1))\nprint(s(3))\n",
			"a\n",
			"prog.wsk:3:38: error: expected string but got Int",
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
