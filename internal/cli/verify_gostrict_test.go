package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// strictGo holds the three forms the reader refuses: a loop that skips
// indices, a range over a map, and an append to a slice from the caller.
const strictGo = `package lib

func EveryOther(xs []int) int {
	total := 0
	for i := 0; i < len(xs); i += 2 {
		total += xs[i]
	}
	return total
}

func Values() int {
	m := map[string]int{"a": 1, "b": 2}
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}

func Push(xs []int) []int { return append(xs, 1) }

func Grow(xs []int) []int {
	xs = append(xs, 1)
	return xs
}
`

// A pure function that calls a Go function which skips indices, ranges over
// a map or appends to a slice from its caller is refused, with the line of Go
// and the reason: the reader does not read the Go function, so it is not
// known to be pure (#118).
func TestStrictRefusesGoTheReaderDoesNotRead(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn everyOther(xs List[Int]) Int\n  ensures result == result\n{\n  lib.everyOther(xs)\n}\n\n"+
		"fn values() Int\n  ensures result == result\n{\n  lib.values()\n}\n\n"+
		"fn push(xs List[Int]) List[Int]\n  ensures len(result) >= 0\n{\n  lib.push(xs)\n}\n\n"+
		"fn grow(xs List[Int]) List[Int]\n  ensures len(result) >= 0\n{\n  lib.grow(xs)\n}\n\n"+
		"print(everyOther([1, 2, 3]))\nprint(values())\nprint(push([1]))\nprint(grow([1]))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", strictGo)
	out, errs, code := verifyIn(t, "-strict", path)
	for _, want := range []string{
		"lib.everyOther, which has side effects (lib/lib.go:5: a loop whose post statement is not i++ is not read",
		"lib.values, which has side effects (lib/lib.go:14: a range over a map is not read",
		"lib.push, which has side effects (lib/lib.go:20: append is read only as xs = append(xs, a, ...)",
		"lib.grow, which has side effects (lib/lib.go:23: xs is a parameter or a result, so it is only read",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q", want)
		}
	}
	if code != 1 || strings.Contains(out, "proved") {
		t.Errorf("code %d", code)
	}
	if t.Failed() {
		t.Logf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}
