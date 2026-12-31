package interpreter

import (
	"reflect"
	"strings"
	"testing"
)

// pointerTable has a Go function that gives a nil *int, one that gives a *int
// that is there, and one that changes what that points at.
func pointerTable() GoPackages {
	n := 3
	return GoPackages{
		"ptrs": {
			"None": reflect.ValueOf(func() *int { return nil }),
			"Some": reflect.ValueOf(func() *int { return &n }),
			"Set":  reflect.ValueOf(func(v int) { n = v }),
		},
	}
}

// A nil pointer comes across as (), a pointer that is there is held as the
// pointer and shows a digest of what it points at, and .deref() reads it again each time.
func TestInterpreterReadsPointersToNumbers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"nil", "import go \"ptrs\"\n\nprint(ptrs.none() == ())\nprint(ptrs.some() == ())\n", "true\nfalse\n"},
		{"shows a digest", "import go \"ptrs\"\nprint(ptrs.some())\nprint(toString(ptrs.some()))\n", "<*int #f487350360a9832c>\n<*int #f487350360a9832c>\n"},
		{"deref reads again", "import go \"ptrs\"\n\np := ptrs.some()\nprint(p.deref())\nptrs.set(9)\nprint(p.deref())\n", "3\n9\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := runGo(t, pointerTable(), tt.src)
			if err != nil {
				t.Fatalf("run: %v\n%s", err, got)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInterpreterDerefOfNilIsADefect(t *testing.T) {
	t.Parallel()
	_, err := runGo(t, pointerTable(), "import go \"ptrs\"\n\nprint(ptrs.none().deref())\n")
	if err == nil || !strings.Contains(err.Error(), "deref") {
		t.Errorf("got %v, want a defect naming deref", err)
	}
}
