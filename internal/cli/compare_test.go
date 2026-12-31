package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/135yshr/whisker/internal/goproxytest"
	"github.com/135yshr/whisker/internal/short"
)

// compareLib holds a function for each way two versions can differ, and for
// each way of not differing. The newer version is made of the older by
// replacing the marked lines.
const compareLib = `package lib

import (
	"errors"
	"strconv"
	"strings"
)

// Double is the same in both.
func Double(n int) int { return n * 2 }

// Shorten counts bytes in the older version and characters in the newer.
func Shorten(s string, n int) string {
	if n < 0 || n >= len(s) {
		return s
	}
	return s[:n]
}

// Ratio is written another way in the newer, and gives the same, which is not a
// number for 0.
func Ratio(x float64) float64 { return x / x }

// Parse says another thing of the same mistake in the newer.
func Parse(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, errors.New("not a number")
	}
	return n, nil
}

// Head panics on the empty text in the newer.
func Head(s string) string {
	if s == "" {
		return ""
	}
	return s[:1]
}

// Count does not end on 7 in the newer.
func Count(n uint8) int {
	i := 0
	for i < int(n) {
		i++
	}
	return i
}

// Say may have side effects in the newer.
func Say(s string) string { return s }

// Width takes another type in the newer.
func Width(n int) int { return n }

// Item has a field more in the newer.
type Item struct {
	Name string
}

func MakeItem(s string) Item { return Item{Name: s} }

// Name keeps its text to itself.
type Name struct{ text string }

func NewName(s string) Name { return Name{text: s} }

func (n Name) String() string { return "name " + n.text }

func (n Name) Upper() Name { return Name{text: strings.ToUpper(n.text)} }

// Tally is a number whose method is one of a pointer to it, and its maker gives
// the number itself. The newer counts in twos.
type Tally int

func NewTally(n int) Tally { return Tally(n) }

func (t *Tally) Next() int { return int(*t) + 1 }

// Gone is in the older alone.
func Gone(s string) string { return s }
`

func compareNewer(t *testing.T) string {
	t.Helper()
	out := compareLib
	for _, r := range [][2]string{
		{`	if n < 0 || n >= len(s) {
		return s
	}
	return s[:n]`, `	rs := []rune(s)
	if n < 0 || n >= len(rs) {
		return s
	}
	return string(rs[:n])`},
		{"return x / x }", "y := x; return y / x }"},
		{`errors.New("not a number")`, `errors.New("no number")`},
		{`	if s == "" {
		return ""
	}
	return s[:1]`, `	return s[:1]`},
		{"	for i < int(n) {\n		i++\n", "	for i < int(n) || n == 7 {\n		i++\n"},
		{"func Say(s string) string { return s }", "func Say(s string) string { println(s); return s }"},
		{"func Width(n int) int { return n }", "func Width(s string) int { return len(s) }"},
		{"	Name string\n}", "	Name string\n	Size int\n}"},
		{"Item{Name: s} }", "Item{Name: s, Size: len(s)} }"},
		{"strings.ToUpper(n.text)", `strings.ToUpper(n.text) + "!"`},
		{"int(*t) + 1", "int(*t) + 2"},
		{"// Gone is in the older alone.\nfunc Gone", "// Added is in the newer alone.\nfunc Added"},
	} {
		if !strings.Contains(out, r[0]) {
			t.Fatalf("the fixture has no %q", r[0])
		}
		out = strings.Replace(out, r[0], r[1], 1)
	}
	return out
}

// compareModules serves example.com/lib at two versions, and a module whose
// package starts with more than the values of its variables.
func compareModules(t *testing.T) {
	t.Helper()
	module := func(path, source string) map[string]string {
		return map[string]string{"go.mod": "module " + path + "\n\ngo 1.22\n", "lib.go": source}
	}
	starts := func(n string) map[string]string {
		return module("example.com/starts", "package lib\n\nvar table = map[int]int{}\n\nfunc init() { println("+n+") }\n\nfunc Get(n int) int { return table[n] + "+n+" }\n")
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/lib@v1.0.0":    module("example.com/lib", compareLib),
		"example.com/lib@v1.1.0":    module("example.com/lib", compareNewer(t)),
		"example.com/starts@v1.0.0": starts("1"),
		"example.com/starts@v1.1.0": starts("2"),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
}

func runCompare(args ...string) (out, notes string, status int) {
	var said, noted bytes.Buffer
	status = compareStatus(&said, &noted, args)
	return said.String(), noted.String(), status
}

// Not parallel: it sets GOPROXY, GOMODCACHE and GOFLAGS, which the Go commands
// of every test read.
func TestCompareShowsWhereTwoVersionsDiffer(t *testing.T) {
	short.Skip(t)
	compareModules(t)

	out, notes, status := runCompare("-prop-count", "500", "example.com/lib", "v1.0.0", "v1.1.0")
	if status != compareDiffers {
		t.Fatalf("status %d\n%s%s", status, out, notes)
	}
	for _, want := range []string{
		"Double: the same code on both sides, so it is not run\n",
		"Shorten: differs on ",
		"Ratio: same on 500 inputs\n",
		"the two errors say different things, which is not counted as a difference",
		"v1.1.0 panics where v1.0.0 returns, on ",
		`Head("")`,
		"v1.1.0 does not end where v1.0.0 returns, on ",
		"Count(7)",
		"Say: differs: it may have side effects in v1.1.0 alone, so it is not run\n",
		"Width: not compared: its type changed, from func(n int) int to func(s string) int\n",
		"the field Size of lib.Item is in the newer one alone, and is not compared",
		"MakeItem: same on 500 inputs\n",
		`NewName("`,
		`lib.Name that says "name `,
		"Tally.Next: differs on ",
		"only in v1.0.0: Gone\n",
		"only in v1.1.0: Added\n",
		"Inputs that show no difference do not say that there is none.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(strings.ToLower(out), "proved") {
		t.Errorf("it says proved:\n%s", out)
	}
	again, _, _ := runCompare("-prop-count", "500", "example.com/lib", "v1.0.0", "v1.1.0")
	if again != out {
		t.Errorf("another run says otherwise:\n%s\nand before:\n%s", again, out)
	}

	out, notes, status = runCompare("-prop-count", "200", "example.com/lib", "v1.0.0", "v1.0.0", "Shorten", "Double", "Name.Upper")
	if status != compareSame || strings.Contains(out, "differs on") {
		t.Errorf("one version against itself: status %d\n%s%s", status, out, notes)
	}
}

// Not parallel, as TestCompareShowsWhereTwoVersionsDiffer.
func TestCompareSaysWhatItCannotCompare(t *testing.T) {
	short.Skip(t)
	compareModules(t)
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"a version that is not there":  {[]string{"example.com/lib", "v1.0.0", "v9.0.0"}, "Cannot read example.com/lib at v9.0.0"},
		"a function that is not there": {[]string{"example.com/lib", "v1.0.0", "v1.1.0", "Nothing"}, "has no exported function Nothing"},
		"initialization code":          {[]string{"example.com/starts", "v1.0.0", "v1.1.0"}, "initialization code"},
		"nothing to compare":           {[]string{"example.com/lib", "v1.0.0", "v1.1.0", "Width"}, "nothing of example.com/lib could be compared"},
	} {
		out, notes, status := runCompare(tt.args...)
		if status != compareFailed || !strings.Contains(notes, tt.want) {
			t.Errorf("%s: status %d\n%s%s", name, status, out, notes)
		}
	}
}

func TestCompareRefusesACommandLineThatAsksForNoComparison(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{},
		{"example.com/lib", "v1.0.0"},
		{"strings", "v1.0.0", "v1.1.0"},
		{"example.com/lib@v1.0.0", "v1.0.0", "v1.1.0"},
		{"-write", "x", "example.com/lib", "v1.0.0", "v1.1.0"},
		{"-prop-count", "0", "example.com/lib", "v1.0.0", "v1.1.0"},
		{"example.com/lib", "v1.0.0", "v1.1.0", "-seed"},
	} {
		if out, notes, status := runCompare(args...); status != compareFailed || notes == "" {
			t.Errorf("%q: status %d\n%s%s", args, status, out, notes)
		}
	}
}
