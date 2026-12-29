package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// tableGo holds Go functions that read package variables nothing writes.
const tableGo = `type span struct {
	Lo, Hi rune
	Kind   int
}

type day int

const (
	mon day = iota
	tue
	wed
)

var (
	primes  = []int{2, 3, 5, 7, 11, 13}
	weights = [...]int{wed: 9, mon: 4}
	names   = [...]string{mon: "mon", tue: "tue", wed: "wed"}
	units   = map[string]int{"kb": 1000, "": 1, "mb": 1000000, "b": 1}
	spans   = []span{{'a', 'z', 1}, {'0', '9', 2}, {Lo: 'A', Hi: 'Z'}}
	grid    = [2][3]int8{{1, 2, 3}, {4, 5}}
	limit   = 40
	origin  = &span{Lo: 5, Kind: 7}
	empty   = []int{}
	// A literal whose &T is left out is a pointer of its own.
	refs    = []*span{{'a', 'b', 1}, {Kind: 2}, {}}
	byName  = map[string]*span{"a": {Kind: 3}, "b": {'x', 'y', 4}}
	pair    = [2]*span{1: {Lo: 4}}
)

func RefKind(i int) int { return refs[i].Kind*10 + int(refs[i].Lo) }

func NamedKind(s string) int {
	if p := byName[s]; p != nil {
		return p.Kind + int(p.Hi)
	}
	return -1
}

func PairLo(i int) int {
	if pair[i] == nil {
		return -1
	}
	return int(pair[i].Lo)
}

func Made(n int) int {
	a := []*span{{Kind: n}, {1, 2, n}}
	m := map[string]*span{"a": {Kind: n}}
	b := [3]*span{{Hi: 9}}
	s := a[0].Kind + a[1].Kind + int(a[1].Lo) + m["a"].Kind + int(b[0].Hi)
	if b[1] == nil {
		s++
	}
	return s
}

func Prime(i int) int { return primes[i] }

func Weight(d uint8) int { return weights[d] }

func Name(d int8) int {
	if d < 0 || int(d) >= len(names) {
		return -1
	}
	return len(names[d])
}

func FirstByte(d int8) byte {
	return names[d][0]
}

func Unit(s string) int { return units[s] }

func HasUnit(s string) (int, bool) {
	n, ok := units[s]
	return n, ok
}

func Kind(r rune) int {
	for _, s := range spans {
		if s.Lo <= r && r <= s.Hi {
			return s.Kind
		}
	}
	return -1
}

func Total(n int) int {
	s := n
	for i, p := range primes {
		s += i * p
	}
	return s
}

func Cell(i, j int8) int8 { return grid[i][j] }

func Search(r rune) int { return search(spans, r) }

func search(t []span, r rune) int {
	for i := 0; i < len(t); i++ {
		if t[i].Lo <= r && r <= t[i].Hi {
			return i
		}
	}
	return len(t)
}

func Lens(n int) int { return n + len(units)*100 + len(primes)*10 + len(empty) }

func Limit(n int) bool { return n < limit }

func Origin(n int) int { return n + int(origin.Lo) + origin.Kind }

func Row(i int8) int {
	row := grid[i]
	row[0]++
	n := 0
	for _, x := range row {
		n += int(x)
	}
	return n + int(grid[i][0])
}

func Rest(n int) int {
	rest := primes
	if n > 2 {
		rest = nil
	}
	return len(rest)
}
`

// What a function reads of a table is what is written for it, and a contract
// that says otherwise has a counterexample.
func TestATableIsReadAsWhatIsWritten(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ call, requires, holds, broken string }{
		{"lib.prime(i)", "i >= 0 && i < 6", "result >= 2 && result <= 13", "result < 13"},
		{"lib.kind(i)", "i >= 48 && i <= 57", "result == 2", "result == 1"},
		{"lib.kind(i)", "i >= 65 && i <= 90", "result == 0", "result != 0"},
		{"lib.search(i)", "i >= 0 && i < 128", "result <= 3", "result < 3"},
		{"lib.total(i)", "i == 0", "result == 3 + 10 + 21 + 44 + 65", "result == 0"},
		{"lib.origin(i)", "i == 1", "result == 13", "result == 6"},
		{"lib.lens(i)", "i == 1", "result == 461", "result == 460"},
		{"lib.refKind(i)", "i == 0", "result == 107", "result == 10"},
		{"lib.pairLo(i)", "i == 1", "result == 4", "result == -1"},
		{"lib.made(i)", "i == 2", "result == 17", "result == 16"},
	} {
		src := "fn f(i Int) Int\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
		wantProved(t, goRun(t, tableGo, strings.Replace(src, "%", c.holds, 1), "f"))
		wantCounterexample(t, goRun(t, tableGo, strings.Replace(src, "%", c.broken, 1), "f"), "", "ensures "+c.broken)
	}
	wantCounterexample(t, goRun(t, tableGo, "fn f(i Int) Int\n  requires i >= 0 && i <= 6\n  ensures true\n{\n  lib.prime(i)\n}\n", "f"), "i = 6", "the index at lib/lib.go:59 is in range (in lib.Prime)")
	r := goRun(t, tableGo, "fn f(s String) Int\n  ensures result == 0 || result == 1 || result == 1000 || result == 1000000\n{\n  lib.unit(s)\n}\n", "f")
	wantProved(t, r)
	if !strings.Contains(strings.Join(r.ReadsGo, "\n"), "lib.units (lib/lib.go:") {
		t.Errorf("the proof does not say it reads the table: %q", r.ReadsGo)
	}
}

// The model of each function that reads a table agrees with Go.
func TestTheModelOfTablesAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Prime", "lib.Weight", "lib.Name", "lib.FirstByte", "lib.Unit", "lib.HasUnit", "lib.Kind", "lib.Total", "lib.Cell", "lib.Search", "lib.Limit", "lib.Origin", "lib.Row", "lib.Rest", "lib.Lens", "lib.RefKind", "lib.NamedKind", "lib.PairLo", "lib.Made"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + tableGo}, names...)
	for _, f := range funcs {
		t.Run(f.Qualified, func(t *testing.T) {
			t.Parallel()
			m, err := verify.DiffGo(f, run, z3, 7, verify.DefaultGoCases)
			if err != nil {
				t.Fatalf("%s: %v", f.Qualified, err)
			}
			if m != nil {
				t.Errorf("%v", m)
			}
		})
	}
}
