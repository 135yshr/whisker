package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// mapGo holds Go functions over maps from strings: written out, made, read,
// written, deleted from, measured, compared with nil, and handed out.
const mapGo = `type Item struct {
	N    int
	Name string
}

func Get(m map[string]int, k string) int {
	return m[k]
}

func Has(m map[string]int, k string) (int, bool) {
	v, ok := m[k]
	return v, ok
}

func Size(m map[string]Item) int {
	return len(m)
}

func IsNil(m map[string]bool) bool {
	return m == nil
}

func Lit(a, b string) map[string]int {
	return map[string]int{"z": 3, a: 1, b: 2}
}

func Count(a, b, c string) map[string]int {
	m := make(map[string]int)
	m[a]++
	m[b]++
	m[c]++
	return m
}

func Sum(n int) map[string]int {
	m := make(map[string]int, 4)
	for i := range n % 8 {
		if i%2 == 0 {
			m["even"] += i
		} else {
			m["odd"] += i
		}
	}
	return m
}

func Drop(k string) int {
	m := map[string]int{"a": 1, "b": 2}
	m[k] = 7
	delete(m, "a")
	if v, ok := m["b"]; ok {
		return v + len(m)
	}
	return -len(m)
}

func NilWrite(n int) int {
	var m map[string]int
	if n > 5 {
		m = map[string]int{}
	}
	m["x"] = n
	return m["x"]
}

func Items(n int) map[string]Item {
	m := map[string]Item{"one": {N: n, Name: "x"}}
	m["two"] = Item{N: n + 1}
	delete(m, "none")
	return m
}

func Ptrs(m map[string]*Item, k string) int {
	if p := m[k]; p != nil {
		return p.N
	}
	return -1
}

func Nested(m map[string]map[string]int, a, b string) int {
	return m[a][b] + len(m[a])
}

func Gone(n int) map[string]int {
	if n < 0 {
		return nil
	}
	return map[string]int{"n": n}
}

func Keyed(a, b string) int {
	m := map[string]int{}
	m[a] = 1
	m[b] += 2
	v, _ := m[a]
	return v*10 + len(m)
}

func CountOf(a, b, k string) int {
	return Count(a, b, a)[k]
}
`

// A map a Go function makes, reads and writes is read as Go reads it.
func TestMapsAreRead(t *testing.T) {
	t.Parallel()
	wantProved(t, goRun(t, mapGo, "fn f(a String, b String) Int\n  requires a != b\n  ensures result == 12\n{\n  lib.keyed(a, b)\n}\n", "f"))
	wantProved(t, goRun(t, mapGo, "fn f(a String) Int\n  ensures result == 31\n{\n  lib.keyed(a, a)\n}\n", "f"))
	wantProved(t, goRun(t, mapGo, "fn f(k String) Int\n  ensures result == 4 || result == 3 || result == 8\n{\n  lib.drop(k)\n}\n", "f"))
	wantProved(t, goRun(t, mapGo, "fn f(a String, b String) Int\n  requires a != b\n  ensures result == 2\n{\n  lib.countOf(a, b, a)\n}\n", "f"))
	wantProved(t, goRun(t, mapGo, "fn f(n Int) Int\n  requires n > 5\n  ensures result == n\n{\n  lib.nilWrite(n)\n}\n", "f"))
	wantProved(t, goRun(t, mapGo, "fn f(n Int) Int\n  requires n >= 0 && n < 1000\n  ensures result == n\n{\n  unwrapOr(get(lib.gone(n), \"n\"), -1)\n}\n", "f"))
}

// Go panics on a write to a nil map, and a nil map crosses to Whisker as ():
// both are obligations.
func TestANilMapIsAnObligation(t *testing.T) {
	t.Parallel()
	rep := goRun(t, mapGo, "fn f(n Int) Int\n  ensures true\n{\n  lib.nilWrite(n)\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "the map written at lib/lib.go:") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
	rep = goRun(t, mapGo, "fn f(n Int) Int\n  ensures true\n{\n  unwrapOr(get(lib.gone(n), \"n\"), -1)\n}\n", "f")
	if rep.Status != verify.Counterexample || !strings.Contains(rep.Violates, "lib.gone gives a Go map that is not nil") {
		t.Fatalf("got %s (%s), breaks %q", rep.Status, rep.Detail, rep.Violates)
	}
}

// The model of each function over maps agrees with Go, nil maps, keys that
// are not valid UTF-8 and their order included.
func TestTheModelOfMapsAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Get", "lib.Has", "lib.Size", "lib.IsNil", "lib.Lit", "lib.Count", "lib.Drop", "lib.NilWrite", "lib.Items", "lib.Ptrs", "lib.Nested", "lib.Gone", "lib.Keyed", "lib.CountOf", "lib.Sum"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + mapGo}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGoWithin(f, run, z3, 7, verify.DefaultGoCases, diffTime)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}
