package compiler_test

import "testing"

// A nested function is not held to a top-level function of the same name, and a
// return-type mismatch is blamed on the line that returned it.
func TestTypedReturnChecksFollowTheDeclarationThatRuns(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		source  string
		output  string
		failure string
	}{
		{
			"a nested function shadowing a typed top-level one",
			"fn pick() Int {\n  1\n}\nfn outer() String {\n  fn pick() String {\n    \"s\"\n  }\n  pick()\n}\nprint(outer(), pick())\n",
			"s 1\n",
			"",
		},
		{
			"a mismatch is blamed on the returning line",
			"effect fn s(x Int) String {\n  print(\"in\")\n  id := fn(v) { v }\n  id(x)\n}\nprint(s(2))\n",
			"in\n",
			"prog.wsk:4:3: error: expected string but got Int",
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
