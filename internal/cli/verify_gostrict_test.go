package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// strictGo holds forms the reader refuses: a loop that skips indices, a
// range over a map, an append whose result is not the slice appended to, and a
// write to an element of a slice from the caller.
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

func Reset(xs []int) []int {
	xs[0] = 1
	return xs
}
`

// A pure function that calls a Go function which ranges over a map or writes to a slice from its caller is refused, with the line of Go
// and the reason: the reader does not read the Go function, and it is not shown
// to have no effects (#118). One that skips indices has none: its contract is
// tried, and is not proved.
func TestStrictRefusesGoTheReaderDoesNotRead(t *testing.T) {
	t.Parallel()
	needZ3(t)
	offlineGo(t)
	path := goApp(t, "import go \"example.com/app/lib\"\n\n"+
		"fn everyOther(xs List[Int]) Int\n  ensures result == result\n{\n  lib.everyOther(xs)\n}\n\n"+
		"fn values() Int\n  ensures result == result\n{\n  lib.values()\n}\n\n"+
		"fn push(xs List[Int]) List[Int]\n  ensures len(result) >= 0\n{\n  lib.push(xs)\n}\n\n"+
		"fn reset(xs List[Int]) List[Int]\n  ensures len(result) >= 0\n{\n  lib.reset(xs)\n}\n\n"+
		"print(everyOther([1, 2, 3]))\nprint(values())\nprint(push([1]))\nprint(reset([1]))\n")
	writeGuardFile(t, filepath.Dir(path), "lib/lib.go", strictGo)
	out, errs, code := verifyIn(t, "-strict", path)
	for _, want := range []string{
		"lib.values, which has side effects (lib/lib.go:14: a range over a map is not read",
		"lib.push, which has side effects (lib/lib.go:20: append is read only as xs = append(xs, a, ...)",
		"lib.reset, which has side effects (lib/lib.go:23: xs is a parameter or a result, so it is only read",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr lacks %q", want)
		}
	}
	if strings.Contains(errs, "everyOther") {
		t.Error("everyOther has no effects")
	}
	if code != 1 || strings.Contains(out, "proved") {
		t.Errorf("code %d", code)
	}
	if t.Failed() {
		t.Logf("stdout:\n%s\nstderr:\n%s", out, errs)
	}
}
