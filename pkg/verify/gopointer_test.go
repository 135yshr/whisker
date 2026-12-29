package verify_test

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/verify"
)

// pointerGo holds Go functions that hand what they hold to what writes
// through it.
const pointerGo = `import (
	"bytes"
	"strings"
)

type Parser struct {
	s   string
	pos int
}

func (p *Parser) Next() int {
	if p.pos >= len(p.s) {
		return -1
	}
	c := p.s[p.pos]
	p.pos++
	return int(c)
}

func Inc(n *int) bool {
	*n++
	return *n > 3
}

func Mark(b *bytes.Buffer, n int) {
	if b.Len() < n {
		b.WriteByte('-')
	}
}

func Marked(s string, n int) string {
	var w bytes.Buffer
	w.WriteString(s)
	Mark(&w, n)
	return w.String()
}

func First(s string) int {
	p := &Parser{s: s}
	a := p.Next()
	b := p.Next()
	return a*1000 + b
}

func Pad(b *bytes.Buffer, n int) {
	for b.Len() < n && b.Len() < 8 {
		b.WriteByte(' ')
	}
}

func Put(b *strings.Builder, s string) { b.WriteString(s) }

func Swap(x, y *int) {
	t := *x
	*x = *y
	*y = t
}

func Sum(s *int, n int) {
	if n <= 0 {
		return
	}
	*s += n
	Sum(s, n-1)
}

func Even(n *int, k int) {
	if k > 0 {
		*n += 2
		Odd(n, k-1)
	}
}

func Odd(n *int, k int) {
	if k > 0 {
		*n++
		Even(n, k-1)
	}
}

func Incs(a int) int {
	n := a
	Inc(&n)
	ok := Inc(&n)
	if ok {
		return n * 10
	}
	return n
}

func Swapped(a, b int) int {
	Swap(&a, &b)
	return a*100 + b
}

func Total(n int) int {
	s := 0
	Sum(&s, n)
	return s
}

func Turns(k int) int {
	n := 0
	Even(&n, k)
	return n
}

func Padded(s string, n int) string {
	var w bytes.Buffer
	w.WriteString(s)
	Pad(&w, n)
	w.WriteByte('|')
	return w.String()
}

func Twice(s string) string {
	var w strings.Builder
	Put(&w, s)
	Put(&w, s)
	return w.String()
}

func Count(s string) int {
	p := &Parser{s: s}
	n := 0
	for i := 0; i < len(s)+1; i++ {
		c := p.Next()
		if c < 0 {
			break
		}
		n = n*3 + c%3
	}
	return n
}

func Copied(s string) int {
	var p Parser
	p.s = ""
	p.Next()
	q := p
	p.Next()
	return p.pos*10 + q.pos + len(s)
}

func Held(s string) int {
	p := &Parser{s: s}
	q := *p
	p.Next()
	return p.pos*10 + q.pos
}

func Own(a int) *int {
	n := a
	Inc(&n)
	return &n
}

func Owned(a int) int {
	p := Own(a)
	if p == nil {
		return 0
	}
	return *p
}
`

// The model of each of them, those that write through a pointer too, agrees
// with Go on generated inputs.
func TestTheModelOfWhatWritesThroughPointersAgreesWithGo(t *testing.T) {
	t.Parallel()
	names := []string{"lib.Incs", "lib.Swapped", "lib.Total", "lib.Turns", "lib.Padded", "lib.Twice", "lib.Count", "lib.Marked", "lib.First", "lib.Held", "lib.Owned"}
	z3, funcs, run := goDiffModule(t, map[string]string{"lib/lib.go": "package lib\n\n" + pointerGo}, names...)
	seen := map[string]bool{}
	for _, f := range funcs {
		if seen[f.Qualified] {
			continue
		}
		seen[f.Qualified] = true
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

// What holds of them is proved, and what does not is not.
func TestWhatIsWrittenThroughAPointerIsProvedOf(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ params, call, typ, requires, holds, broken string }{
		"a number":    {"a Int", "lib.incs(a)", "Int", "a >= 0 && a < 10", "result >= a + 2", "result == a + 2"},
		"two":         {"a Int, b Int", "lib.swapped(a, b)", "Int", "a == 1 && b == 2", "result == 201", "result == 102"},
		"a buffer":    {"", `lib.marked("a", 3)`, "String", "true", `result == "a-"`, `result == "a"`},
		"a builder":   {"a String", "lib.twice(a)", "String", "true", "result == a + a", "result == a"},
		"a method":    {"", `lib.first("ab")`, "Int", "true", "result == 97098", "result == 97097"},
		"a copy":      {"", `lib.held("a")`, "Int", "true", "result == 10", "result == 11"},
		"its address": {"a Int", "lib.owned(a)", "Int", "a >= 0 && a < 10", "result == a + 1", "result == a"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "fn f(" + c.params + ") " + c.typ + "\n  requires " + c.requires + "\n  ensures %\n{\n  " + c.call + "\n}\n"
			wantProved(t, goRun(t, pointerGo, strings.Replace(src, "%", c.holds, 1), "f"))
			if r := goRun(t, pointerGo, strings.Replace(src, "%", c.broken, 1), "f"); r.Status != verify.Counterexample {
				t.Errorf("%s: %s (%s)", c.broken, r.Status, r.Detail)
			}
		})
	}
}

// A recursion that writes through a pointer has no lemma, so it is not proved:
// the contract is left to be tried.
func TestARecursionThatWritesThroughAPointerIsNotProved(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"lib.total(3)", "lib.turns(3)"} {
		_, err := goTranslate(t, map[string]string{"lib/lib.go": "package lib\n\n" + pointerGo}, "amd64", "fn f() Int\n  ensures result == 6\n{\n  "+call+"\n}\n", "f")
		if err == nil || !strings.Contains(err.Error(), "writes through a pointer, which is not proved") {
			t.Errorf("%s: got %v", call, err)
		}
	}
}
