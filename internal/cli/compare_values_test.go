package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// valuesLib holds a function for each sort of value compare makes, each giving
// something else in the newer version.
const valuesLib = `package lib

import (
	"errors"
	"io"
	"net/url"
	"strings"
	"time"
)

type Pair struct {
	Key string
	N   int
}

func Total(ps []Pair) int {
	t := 0
	for _, p := range ps {
		t += p.N
	}
	return t
}

func Keys(m map[string]*Pair) int { return len(m) }

// Named and Weight tell that the fields and the keys made arrive.
func Named(p Pair) string { return p.Key }

func Weight(m map[string]int) int {
	n, _ := m[""]
	return n
}

func Kind(v any) string {
	switch v.(type) {
	case nil:
		return "nil"
	case []any:
		return "list"
	}
	return "other"
}

func Count(s []string, keep func(string) bool) int {
	n := 0
	for _, x := range s {
		if keep(x) {
			n++
		}
	}
	return n
}

func Year(t time.Time) int { return t.Year() }

func Host(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Host
}

func Size(r io.Reader) int {
	if r == nil {
		return 0
	}
	b, _ := io.ReadAll(r)
	return len(b)
}

// Fill gives nothing but what it leaves in what it is given.
func Fill(p *Pair) bool {
	if p != nil {
		p.N = len(p.Key)
	}
	return true
}

func Last[T any](s []T) int { return len(s) - 1 }

type Stack[T any] struct{ items []T }

func NewStack[T any]() *Stack[T] { return &Stack[T]{} }

func (s *Stack[T]) Fits(v T) int { return len(s.items) + 1 }

// Conn is made by Open alone, which fails on more texts in the newer.
type Conn struct{ name string }

func Open(name string) (*Conn, error) {
	if name == "" {
		return nil, errors.New("no name")
	}
	return &Conn{name}, nil
}

func (c *Conn) Name() string { return c.name }

func (c *Conn) Len() int { return len(c.name) }

func Send(ch chan int) int { return len(ch) }

func Shout(s string) string { return strings.ToUpper(s) }
`

// Not parallel, as TestCompareShowsWhereTwoVersionsDiffer.
func TestCompareMakesValuesByTheirTypes(t *testing.T) {
	short.Skip(t)
	newer := valuesLib
	for _, r := range [][2]string{
		{"t += p.N\n", "t += p.N + 1\n"},
		{"return p.Key }", "if p.Key != \"\" {\n\t\treturn p.Key + \"!\"\n\t}\n\treturn \"\"\n}"},
		{"return n\n}\n\nfunc Kind", "return n * 2\n}\n\nfunc Kind"},
		{"return len(m) }", "return len(m) + 1 }"},
		{`return "list"`, `return "slice"`},
		{"n++\n", "n += 2\n"},
		{"return t.Year() }", "return t.Year() + 1 }"},
		{"return u.Host\n", "return u.Host + \"/\"\n"},
		{"return len(b)\n", "return len(b) + 1\n"},
		{"p.N = len(p.Key)", "p.N = len(p.Key) + 1"},
		{"return len(s) - 1 }", "return len(s) }"},
		{"return len(s.items) + 1 }", "return len(s.items) + 2 }"},
		{`if name == "" {`, `if len(name) < 3 {`},
	} {
		if !strings.Contains(newer, r[0]) {
			t.Fatalf("the fixture has no %q", r[0])
		}
		newer = strings.Replace(newer, r[0], r[1], 1)
	}
	module := func(source string) map[string]string {
		return map[string]string{"go.mod": "module example.com/values\n\ngo 1.22\n", "lib.go": source}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/values@v1.0.0": module(valuesLib),
		"example.com/values@v1.1.0": module(newer),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	out, notes, status := runCompare("-prop-count", "300", "-show", "2", "example.com/values", "v1.0.0", "v1.1.0")
	if status != compareDiffers {
		t.Errorf("status %d\n%s%s", status, out, notes)
	}
	for _, want := range []string{
		"Total: differs on ", "[]Pair{Pair{", "Named: differs on ", "Weight: differs on ", "Keys: differs on ", "Kind: differs on ", "[]any{",
		"Count: differs on ", "func#", "Year: differs on ", "Host: differs on ", "url.Parse(", "Size: differs on ",
		"Fill: not compared: it may have side effects", "Last: differs on ", "Stack.Fits: differs on ",
		"NewStack[", "Open: differs on ",
		"what it makes is given to Conn.Len, Conn.Name, which differ only in that it cannot be made on one side",
		"Send: not compared: argument 1 (ch chan int) cannot be made: it is a channel",
		"Shout: the same code on both sides",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s%s", want, out, notes)
		}
	}
	if strings.Contains(out, "Conn.Len: ") {
		t.Errorf("what differs in being made alone is said twice:\n%s", out)
	}

	out, notes, status = runCompare("-prop-count", "20", "example.com/values", "v1.0.0", "v1.1.0", "Nothing", "Shout")
	if status != compareSame || !strings.Contains(out, "Nothing: not compared: ") || !strings.Contains(out, "Shout: the same code") {
		t.Errorf("status %d\n%s%s", status, out, notes)
	}
}
