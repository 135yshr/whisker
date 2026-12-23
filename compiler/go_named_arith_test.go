package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A Go named number keeps its Go type through arithmetic (#324), also in a
// function the checker types fully, where the arithmetic is otherwise done on
// native Go numbers: the result has to be a Duration there too, and a number
// where an int is wanted.
func TestAGoNamedNumberKeepsItsTypeInATypedFunction(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"a plain int times a unit, then a method", "import go \"time\"\neffect fn wait(n Int) String {\n  d := n * time.second\n  d.string()\n}\nprint(wait(7))\n", "7s\n"},
		{"a unit times a plain int, then a method", "import go \"time\"\neffect fn wait(n Int) String {\n  d := time.second * n\n  d.string()\n}\nprint(wait(90))\n", "1m30s\n"},
		{"the method on the product itself", "import go \"time\"\neffect fn wait(n Int) String {\n  (n * time.second).string()\n}\nprint(wait(90))\n", "1m30s\n"},
		{"negated", "import go \"time\"\neffect fn wait(n Int) String {\n  (-(n * time.second)).string()\n}\nprint(wait(2))\n", "-2s\n"},
		{"a negated product held in a name", "import go \"time\"\neffect fn wait(n Int) String {\n  d := -(n * time.second)\n  d.string()\n}\nprint(wait(2))\n", "-2s\n"},
		{"as an int where an int is returned", "import go \"time\"\neffect fn nanos(n Int) Int {\n  n * time.second\n}\nprint(nanos(2))\n", "2000000000\n"},
		{"divided by a unit into an int", "import go \"time\"\neffect fn whole(n Int) Int {\n  d := n * time.second\n  d / time.millisecond\n}\nprint(whole(2))\n", "2000\n"},
		{"as the argument of a typed function", "import go \"time\"\neffect fn twice(x Int) Int { x * 2 }\neffect fn f(n Int) Int {\n  twice(n * time.second)\n}\nprint(f(1))\n", "2000000000\n"},
		{"compared", "import go \"time\"\neffect fn longer(n Int) Bool {\n  n * time.second > time.minute\n}\nprint(longer(90))\nprint(longer(30))\n", "true\nfalse\n"},
		{"a declared int", "import go \"time\"\neffect fn f(n Int) Int {\n  x Int := n * time.second\n  x + 1\n}\nprint(f(1))\n", "1000000001\n"},
		{"a unit times a plain int, printed", "import go \"time\"\n\nfn wait(n Int) String {\n  d := n * time.second\n  d.string()\n}\n\nprint(wait(90))\nprint((time.second * 90).string())\nprint((90 * time.second).string())\n", "1m30s\n1m30s\n1m30s\n"},
		{"a float named type", "import go \"time\"\neffect fn secs(n Int) Float {\n  (n * time.second).seconds()\n}\nprint(secs(90))\n", "90\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := runBinary(t, tt.src)
			if got.status != 0 || got.stdout != tt.want {
				t.Errorf("status %d, stdout %q, stderr %q, want %q", got.status, got.stdout, got.stderr, tt.want)
			}
		})
	}
}

// Two different named types are refused before the program is built.
func TestGoNamedNumbersOfDifferentTypesAreRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "p.wsk")
	if err := os.WriteFile(path, []byte("import go \"time\"\nprint(time.second + time.january)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := whiskerCompiler().Build(path, filepath.Join(dir, "prog"))
	if err == nil || !strings.Contains(err.Error(), "Cannot add time.Duration and time.Month") {
		t.Fatalf("got %v, want the checker's refusal", err)
	}
}
