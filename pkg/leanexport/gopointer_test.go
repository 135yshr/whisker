package leanexport_test

import (
	"testing"
)

// pointerGo holds Go functions that hand what they hold to what writes
// through it, as in pkg/verify.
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

// What writes through a pointer is written as giving back what it was given,
// and evaluates as Go runs it.
func TestWhatIsWrittenThroughAGoPointerEvaluatesAsInGo(t *testing.T) {
	t.Parallel()
	r := exportGo(t, pointerGo,
		"fn incs(a Int) Int { lib.incs(a) }\n\nfn swapped(a Int, b Int) Int { lib.swapped(a, b) }\n\n"+
			"fn twice(s String) String { lib.twice(s) }\n\nfn count(s String) Int { lib.count(s) }\n\n"+
			"fn marked(s String, n Int) String { lib.marked(s, n) }\n\nfn first(s String) Int { lib.first(s) }\n\n"+
			"fn held(s String) Int { lib.held(s) }\n\nfn owned(a Int) Int { lib.owned(a) }\n")
	wants(t, r, "def lib.Inc (n : Int64) : Int64 × Bool :=", "def lib.Incs ", "def lib.Swapped ", "def lib.Twice ", "def lib.Count ",
		"def lib.Marked ", "def lib.First ", "def lib.Held ", "def lib.Owned ")
	leanTakesWhole(t, r.Source)
	leanEvals(t, r.Source,
		[2]string{"lib.Incs 1", "3"},
		[2]string{"lib.Incs 3", "50"},
		[2]string{"lib.Swapped 1 2", "201"},
		[2]string{"lib.Twice [97, 98]", "[97, 98, 97, 98]"},
		[2]string{"lib.Count [97, 98]", "Except.ok 5"},
		[2]string{"lib.Marked [97] 3", "[97, 45]"},
		[2]string{"lib.First [97, 98]", "Except.ok 97098"},
		[2]string{"lib.Held [97]", "Except.ok 10"},
		[2]string{"lib.Owned 4", "5"},
	)
}

// A recursion that writes through a pointer is written as any other: the value
// written through is one of its results.
func TestAGoRecursionWrittenThroughAPointerIsWritten(t *testing.T) {
	t.Parallel()
	r := exportGo(t, pointerGo, "fn total(n Int) Int { lib.total(n) }\n\nfn turns(k Int) Int { lib.turns(k) }\n")
	wants(t, r, "def lib.Sum (s : Int64) (n : Int64) : Int64 :=", "let s : Int64 := lib.Sum s (n - 1)", "mutual\ndef lib.Even ", "def lib.Odd ")
}
