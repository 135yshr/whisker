package compiler_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// A result type written on a test function is the checker's error, found
// before any Go is built, whichever way the test file is compiled.
func TestATestFunctionWithAResultTypeIsACheckerError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		file string
		src  string
		want string
	}{
		{"prop", "a_test.wsk", "fn propSmall(n Int) Bool {\n  n != n\n}\n", "property function propSmall returns nothing: state what it checks with assert"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := writeFiles(t, map[string]string{tc.file: tc.src})
			err := whiskerCompiler().BuildTest(filepath.Join(dir, tc.file), filepath.Join(t.TempDir(), "t.bin"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("BuildTest: got %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "go build") {
				t.Errorf("the error comes from go build: %v", err)
			}
		})
	}
}

func TestAFuzzFunctionWithAResultTypeIsACheckerError(t *testing.T) {
	t.Parallel()
	_, _, _, err := whiskerCompiler().CompileFuzzToGo("fn fuzzX(n Int) Bool {\n  seed(1)\n  n != n\n}\n", "x_fuzz.wsk")
	if err == nil || !strings.Contains(err.Error(), "fuzz function fuzzX returns nothing") {
		t.Errorf("got %v, want the checker's error", err)
	}
}

// A program that is not a test file may name a function testEq and give it a type.
func TestAResultTypeOnATestNamedFunctionOutsideATestFileIsAllowed(t *testing.T) {
	t.Parallel()
	if _, err := whiskerCompiler().CompileToGo("fn testEq() Bool {\n  true\n}\nprint(testEq())\n", "a.wsk"); err != nil {
		t.Errorf("got %v, want none", err)
	}
}
