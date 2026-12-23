package compiler_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

func compileSrc(t *testing.T, src string) (string, error) {
	t.Helper()
	return whiskerCompiler().CompileToGo(src, "p.wsk")
}

const flagHead = "import go \"flag\"\n\nn := flag.int(\"n\", 3, \"count\")\n"

// A pointer to a number is not a number: it is compared with (), read with
// .deref(), and refused where a number is wanted.
func TestPointerToANumberIsCheckedAsAPointer(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string // "" means it compiles
	}{
		{"multiply", flagHead + "print(n * 2)\n", ".deref()"},
		{"int param takes int", "import go \"flag\"\np := flag.int(\"n\", 3, \"c\")\nq := flag.string(\"s\", \"a\", \"c\")\nflag.intVar(5, \"n2\", 1, \"c\")\nflag.intVar((), \"n3\", 1, \"c\")\nflag.intVar(p, \"n4\", 1, \"c\")\n", ""},
		{"add", flagHead + "x := n + 1\n", "Cannot add *Int and Int"},
		{"add says deref", flagHead + "x := n + 1\n", ".deref()"},
		{"annotated binding", flagHead + "m Int := n\n", ".deref()"},
		{"compare with unit", flagHead + "b := n == ()\n", ""},
		{"deref", flagHead + "x := n.deref() + 1\n", ""},
		{"pointer param refuses text", "import go \"flag\"\n\nflag.intVar(\"x\", \"n2\", 1, \"c\")\n", "Argument 1: expected *Int but got String"},
		{"pointer param takes int", "import go \"flag\"\n\nflag.intVar(5, \"n2\", 1, \"c\")\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := compileSrc(t, tt.src)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("want it to compile, got %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

// A pointer to a named kind passes where an interface its methods satisfy is
// wanted (*time.Duration is an expvar.Var), and two pointers are the same type
// only when the Go type pointed at is the same.
func TestPointerIdentityAndInterfaces(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string // "" means it compiles
	}{
		{"duration pointer is an expvar.Var", "import go \"flag\"\nimport go \"expvar\"\np := flag.duration(\"timeout\", 0, \"t\")\nexpvar.publish(\"timeout\", p)\n", ""},
		{"int pointer is not an int64 pointer", "import go \"flag\"\nimport go \"sync/atomic\"\np := flag.int(\"n\", 3, \"n\")\nprint(atomic.loadInt64(p))\n", "the Go type pointed at is int, not int64"},
		{"int64 param still takes an int", "import go \"sync/atomic\"\nprint(atomic.loadInt64(5))\n", ""},
		{"int64 param takes unit", "import go \"sync/atomic\"\nprint(atomic.loadInt64(()))\n", ""},
		{"same pointer type passes", "import go \"flag\"\np := flag.int(\"n\", 3, \"n\")\nflag.intVar(p, \"m\", 1, \"c\")\n", ""},
		{"pointer equality", flagHead + "b := n == n\n", "Cannot compare *Int and *Int"},
		{"pointer equality says deref", flagHead + "b := n != n\n", ".deref()"},
		{"pointer with unit", flagHead + "b := n == ()\nc := () != n\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := compileSrc(t, tt.src)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("want it to compile, got %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

// A pointer given where Go wants the number, and a pointer negated, name
// .deref(); an error that is not about a pointer says nothing of it.
func TestPointerErrorsNameDeref(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
		not  string
	}{
		{"go argument", "import go \"strconv\"\n" + flagHead + "print(strconv.itoa(n))\n", ".deref()", ""},
		{"go argument deref is fine", "import go \"strconv\"\n" + flagHead + "print(strconv.itoa(n.deref()))\n", "", ""},
		{"go argument not a pointer", "import go \"strconv\"\nprint(strconv.itoa(\"x\"))\n", "expected Int but got String", ".deref()"},
		{"negate", flagHead + "print(-n)\n", ".deref()", ""},
		{"negate deref is fine", flagHead + "print(-n.deref())\n", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := compileSrc(t, tt.src)
			if tt.want == "" {
				if err != nil {
					t.Errorf("want it to compile, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want an error containing %q", err, tt.want)
			}
			if tt.not != "" && strings.Contains(err.Error(), tt.not) {
				t.Errorf("got %v, want no %q", err, tt.not)
			}
		})
	}
}
