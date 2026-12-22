package compiler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/short"
)

// A Go type written as a call converts to it (#325): time.Duration(5) is a
// Duration, and has the methods of one.
func TestAGoTypeIsConvertedToWhenCalled(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"prints as the number", "import go \"time\"\nprint(time.Duration(5))\n", "5\n"},
		{"a method of it", "import go \"time\"\nprint(time.Duration(90000000000).string())\n", "1m30s\n"},
		{"from a variable", "import go \"time\"\nn := 90\nprint((time.Duration(n) * time.second).string())\n", "1m30s\n"},
		{"a month", "import go \"time\"\nprint(time.Month(3).string())\n", "March\n"},
		{"another type with the same representation", "import go \"time\"\nprint(time.Month(time.Duration(2)).string())\n", "February\n"},
		{"a file mode", "import go \"os\"\nprint(os.FileMode(420).string())\n", "-rw-r--r--\n"},
		{"in a typed function", "import go \"time\"\neffect fn wait(n Int) String {\n  time.Duration(n).string()\n}\nprint(wait(1500000000))\n", "1.5s\n"},
		{"in a typed function, as an int", "import go \"time\"\neffect fn nanos(n Int) Int {\n  time.Duration(n) * 2\n}\nprint(nanos(21))\n", "42\n"},
		{"in a pure function", "import go \"time\"\nfn label(n Int) String {\n  time.Duration(n).string()\n}\nprint(label(60000000000))\n", "1m0s\n"},
		{"a duration times a unit", "import go \"time\"\n\nn := 90\nprint(time.Duration(n) * time.second)\nprint(time.Duration(90000000000).string())\nprint(time.Month(3).string())\n", "90000000000\n1m30s\nMarch\n"},
		{"passed on to Go", "import go \"time\"\nt := time.unix(0, 0).add(time.Duration(5000000000))\nprint(t.unix())\n", "5\n"},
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

// A value that does not fit the type is a defect at run time, not a wrapped
// number.
func TestConvertingOutOfRangeIsADefect(t *testing.T) {
	t.Parallel()
	got := runBinary(t, "import go \"os\"\nn := 0 - 1\nprint(os.FileMode(n))\n")
	if got.status == 0 || !strings.Contains(got.stderr, "does not fit") || !strings.Contains(got.stderr, "os.FileMode") {
		t.Errorf("status %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
}

// What is wrong with a conversion is said before the program is built.
func TestAWrongGoTypeConversionIsRefusedBeforeTheBuild(t *testing.T) {
	t.Parallel()
	short.Skip(t)
	tests := []struct{ name, src, want string }{
		{"lowercase", "import go \"time\"\nprint(time.duration(5))\n", "time.duration is a Go type; write time.Duration(5)"},
		{"a float", "import go \"time\"\nprint(time.Duration(1.5))\n", "Cannot convert Float to time.Duration"},
		{"text", "import go \"time\"\nprint(time.Duration(\"x\"))\n", "Cannot convert String to time.Duration"},
		{"a struct", "import go \"net/url\"\nprint(url.URL(\"x\"))\n", "url.URL is a Go type, not a value, so it cannot be used as one"},
		{"two arguments", "import go \"time\"\nprint(time.Duration(1, 2))\n", "time.Duration converts one value but got 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "p.wsk")
			if err := os.WriteFile(path, []byte(tt.src), 0o644); err != nil {
				t.Fatal(err)
			}
			err := whiskerCompiler().Build(path, filepath.Join(dir, "prog"))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want one containing %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "go build failed") {
				t.Errorf("the refusal came from go build, not from the checker: %v", err)
			}
		})
	}
}
