package compiler_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/135yshr/whisker/internal/goenv"
)

// whisker test works on UInt: an assertion compares two, and a mutant of a UInt
// function still builds (a UInt literal is left as it is, an operator swaps).
func TestUIntInTestAndMutation(t *testing.T) {
	t.Parallel()
	src := writeSrc(t, "m.wsk", "fn twice(x UInt) UInt {\n  x * 2u + 0u\n}\n")
	test := writeSrc(t, "m_test.wsk", "testTwice := test(\"test_twice\", fn() {\n  assertEq(twice(2u), 4u)\n  assert(twice(3u) > 5u)\n})\n")
	if err := whiskerCompiler().RunMutationTest(src, []string{test}); err != nil {
		t.Errorf("mutation run: %v", err)
	}
	bin := filepath.Join(t.TempDir(), goenv.Exe("t"))
	prog := "fn add1(x UInt) UInt {\n  x + 1u\n}\ntestAdd1 := test(\"test_add1\", fn() {\n  assertEq(add1(18446744073709551614u), 18446744073709551615u)\n})\n"
	if err := whiskerCompiler().BuildTest(writeSrc(t, "u_test.wsk", prog), bin); err != nil {
		t.Fatalf("build test: %v", err)
	}
	if out, err := exec.Command(bin).CombinedOutput(); err != nil {
		t.Errorf("run: %v\n%s", err, out)
	}
}
