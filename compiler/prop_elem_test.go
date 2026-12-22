package compiler_test

import (
	"strings"
	"testing"
)

// The generator names a property is built with carry the element type of a
// List parameter.
func TestPropListGeneratorNames(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ src, want string }{
		"string": {"fn propA(xs List[String]) {\n assert(true)\n}\n", `[]string{"list[string]"}`},
		"nested": {"fn propA(xs List[List[UInt]]) {\n assert(true)\n}\n", `[]string{"list[list[uint]]"}`},
		"bare":   {"fn propA(xs List) {\n assert(true)\n}\n", `[]string{"list"}`},
		"float":  {"fn propA(xs List[Float], b Bool) {\n assert(true)\n}\n", `[]string{"list[float]", "bool"}`},
		"int":    {"fn propA(xs List[Int]) {\n assert(true)\n}\n", `[]string{"list[int]"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := whiskerCompiler().CompileTestToGo(tc.src, "p_test.wsk")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("generated Go lacks %s:\n%s", tc.want, got)
			}
		})
	}
}

func TestPropWhiskerListGeneratorName(t *testing.T) {
	t.Parallel()
	got, err := whiskerCompiler().CompileTestToGo("fn propA(xs List[UInt]) {\n  assert(true)\n}\n", "p_test.wsk")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `[]string{"list[uint]"}`) {
		t.Errorf("generated Go lacks list[uint]:\n%s", got)
	}
}

// An element type that cannot be generated is an error that lists the types
// that can, not a silent list of ints.
func TestPropRejectsListOfUngeneratable(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"fn propA(xs List[Dict]) {\n assert(true)\n}\n",
		"fn propA(xs List[List[fn(Int) Int]]) {\n assert(true)\n}\n",
		"fn propA(xs List[(Int, Dynamic)]) {\n assert(true)\n}\n",
	} {
		_, err := whiskerCompiler().CompileTestToGo(src, "p_test.wsk")
		if err == nil || !strings.Contains(err.Error(), "cannot be generated") || !strings.Contains(err.Error(), "UInt") {
			t.Errorf("%s: want a cannot-be-generated error naming the usable types, got %v", src, err)
		}
	}
}
