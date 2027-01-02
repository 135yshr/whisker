package cli

import (
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// seedsLib holds a difference for each way an input is made to reach it.
const seedsLib = `package lib

import (
	"strings"
	"time"
)

// Version differs on one long text that the tests of the module write.
func Version(s string) int { return len(s) }

// Lookup differs on a key that a table of the tests holds.
func Lookup(name string, limit int) int { return limit }

const (
	Plain = 0
	Upper = 1 << 10
	Trim  = 1 << 11
)

// Render differs when two flags are given together.
func Render(s string, flags int) string {
	if flags&Upper != 0 {
		s = strings.ToUpper(s)
	}
	return s
}

// Sum differs when something is repeated.
func Sum(base int, more ...int) int {
	for _, n := range more {
		base += n
	}
	return base
}

// Day gives a time.
func Day(n uint8) time.Time { return time.Date(2001, 2, 3, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)) }

// Named has names for its results in the older version alone.
func Named(t int) (at int, err error) { return t, nil }

// Greeting differs on the one word the README greets.
func Greeting(s string) int { return len(s) }

// Braces differs on three of the characters it looks for, one after another.
func Braces(s string) int {
	n := 0
	for _, c := range s {
		switch c {
		case '{', '}', '*':
			n++
		}
	}
	return n
}

// Cut differs where a long second text is inside the first, after its start.
func Cut(s, sub string) int { return strings.Index(s, sub) }

// Pick differs on the last place of a long list alone.
func Pick(items []int, i int) int {
	if i < 0 || i >= len(items) {
		return 0
	}
	return i
}

type List struct {
	items []string
	seen  int
}

func NewList() *List { return &List{} }

// Put changes the list the same way in both versions.
func (l *List) Put(s string) { l.items = append(l.items, []string{s}...) }

// Add changes the list, which Len shows.
func (l *List) Add(s string) { l.items = append(l.items, s) }

func (l *List) Len() int { return len(l.items) }

// Mark is only seen through Seen.
func (l *List) Mark(n uint8) { l.seen = int(n) }

func (l *List) Seen() int { return l.seen }

// Join differs on a list that something was added to.
func (l *List) Join() string { return strings.Join(l.items, ",") }
`

const seedsTests = `package lib

import "testing"

func TestVersion(t *testing.T) {
	if Version("release-candidate/2024.11+build.77") == 0 {
		t.Fail()
	}
}

func TestLookup(t *testing.T) {
	for _, c := range []struct {
		name  string
		limit int
	}{{"content-disposition", 4096}, {"accept", 1}} {
		Lookup(c.name, c.limit)
	}
}
`

func seedsNewer(t *testing.T) string {
	t.Helper()
	out := seedsLib
	for _, r := range [][2]string{
		{"int { return len(s) }", `int {
	if strings.HasPrefix(s, "release-candidate/2024") {
		return -1
	}
	return len(s)
}`},
		{"int { return limit }", `int {
	if name == "content-disposition" {
		return limit + 1
	}
	return limit
}`},
		{"	return s\n}", "	if flags == Upper|Trim {\n		s = strings.TrimSpace(s) + \".\"\n	}\n	return s\n}"},
		{"		base += n\n", "		base += n + 1\n"},
		{"AddDate(0, 0, int(n))", "AddDate(0, 0, int(n)+1)"},
		{"func Named(t int) (at int, err error) { return t, nil }", "func Named(at int) (int, error) { return at + 1, nil }"},
		{`return strings.Join(l.items, ",")`, `return strings.Join(l.items, ";") + strings.Repeat(".", len(l.items))`},
		{"l.items = append(l.items, s) }", "l.items = append(l.items, s, s) }"},
		{"func Greeting(s string) int { return len(s) }", `func Greeting(s string) int {
	if s == "wilkommen, friend of the project" {
		return 0
	}
	return len(s)
}`},
		{"	return n\n}", "	if strings.Contains(s, \"{*}\") {\n		return -1\n	}\n	return n\n}"},
		{"int { return strings.Index(s, sub) }", `int {
	i := strings.Index(s, sub)
	if i > 1 && len(sub) > 2 {
		return i + 1
	}
	return i
}`},
		{"		return 0\n	}\n	return i\n}", "		return 0\n	}\n	if i > 2 && i == len(items)-1 {\n		return -1\n	}\n	return i\n}"},
		{"l.seen = int(n) }", "l.seen = int(n) + 1 }"},
	} {
		if !strings.Contains(out, r[0]) {
			t.Fatalf("the fixture has no %q", r[0])
		}
		out = strings.Replace(out, r[0], r[1], 1)
	}
	return out
}

// Not parallel: it sets GOPROXY, GOMODCACHE and GOFLAGS.
func TestCompareMakesInputsFromWhatTheModuleHolds(t *testing.T) {
	short.Skip(t)
	module := func(source string) map[string]string {
		return map[string]string{"go.mod": "module example.com/seeds\n\ngo 1.22\n", "lib.go": source, "lib_test.go": seedsTests,
			"README.md": "# seeds\n\n```go\nn := lib.Greeting(\"wilkommen, friend of the project\")\nfmt.Println(n)\n```\n"}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/seeds@v1.0.0": module(seedsLib),
		"example.com/seeds@v1.1.0": module(seedsNewer(t)),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	out, notes, status := runCompare("-prop-count", "300", "example.com/seeds", "v1.0.0", "v1.1.0")
	if status != compareDiffers {
		t.Fatalf("status %d\n%s%s", status, out, notes)
	}
	t.Log(out)
	for _, want := range []string{
		"Version: differs on ",
		`Version("release-candidate/2024`,
		"[from the module's tests (lib_test.go) at v1.",
		"Lookup: differs on ",
		`Lookup("content-disposition"`,
		"Render: differs on ",
		"Sum: differs on ",
		"Braces: differs on ",
		"Cut: differs on ",
		"Pick: differs on ",
		"3072)",
		"Day: differs on ",
		"time 2001-02-0",
		"Named: differs on ",
		"List.Add: differs on ",
		"List.Join: differs on ",
		"List.Mark: differs on ",
		"after which ",
		"Seen() gives 1",
		"Greeting: differs on ",
		"[from the module's README.md at v1.",
		".Put(",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q", want)
		}
	}
	again, _, _ := runCompare("-prop-count", "300", "example.com/seeds", "v1.0.0", "v1.1.0")
	if again != out {
		t.Errorf("another run says otherwise:\n%s", again)
	}
}
