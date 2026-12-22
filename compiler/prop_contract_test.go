package compiler_test

import (
	"strings"
	"testing"
)

// A property or a fuzz target runs on inputs the tool makes; a contract on it
// would be silently unchecked, so it is refused.
func TestAPropertyOrFuzzTargetCannotCarryAContract(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"requires": "fn propA(x Int)\n  requires x > 0\n{\n  assert(true)\n}\n",
		"ensures":  "fn propB(x Int)\n  ensures x > 0\n{\n  assert(true)\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := whiskerCompiler().CompileTestToGo(src, "p_test.wsk")
			if err == nil || !strings.Contains(err.Error(), "cannot carry a contract") {
				t.Errorf("got %v", err)
			}
		})
	}
	_, _, _, err := whiskerCompiler().CompileFuzzToGo("fn fuzzA(x Int)\n  requires x > 0\n{\n  assert(true)\n}\n", "f.wsk")
	if err == nil || !strings.Contains(err.Error(), "cannot carry a contract") {
		t.Errorf("fuzz: got %v", err)
	}
}
