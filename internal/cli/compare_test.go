package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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

// Say may reach outside the program in the newer.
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
		{"func Say(s string) string { return s }", "func Say(s string) string { os.Hostname(); return s }"},
		{"import (\n", "import (\n\t\"os\"\n"},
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
		return module("example.com/starts", "package lib\n\nimport \"os\"\n\nvar table = map[int]int{}\n\nfunc init() { os.Hostname() }\n\nfunc Get(n int) int { return table[n] + "+n+" }\n")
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
		"v1.1.0 did not end within 20000000 steps and the memory of a call where v1.0.0 returns, on ",
		"Count(7)",
		"Say: differs: it may reach outside the program in v1.1.0 alone, so it is not run: example.com/lib/lib.go:50: Say uses os.Hostname, which is not known to stay in the memory of the program\n",
		"Width: not compared: its type changed, from func(int) int to func(string) int\n",
		"the field Size of lib.Item is in the newer one alone, and is not compared",
		"MakeItem: same on 500 inputs\n",
		`Name{}.Upper()`,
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
		"a function that is not there": {[]string{"example.com/lib", "v1.0.0", "v1.1.0", "Nothing"}, "has no exported function of that name"},
		"initialization code":          {[]string{"example.com/starts", "v1.0.0", "v1.1.0"}, "initialization code"},
		"nothing to compare":           {[]string{"example.com/lib", "v1.0.0", "v1.1.0", "Width"}, "nothing of example.com/lib could be compared"},
	} {
		out, notes, status := runCompare(tt.args...)
		if status != compareFailed || !strings.Contains(out+notes, tt.want) {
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

// Not parallel, as TestCompareShowsWhereTwoVersionsDiffer.
func TestCompareOfWhatIsSlowHeldOrMissing(t *testing.T) {
	short.Skip(t)
	const older = `package lib

import (
	"strconv"
	"strings"
)

// Sum ends for every n, and needs more than the steps of an input for most in
// the newer, which counts a call for each turn too.
func Sum(n uint8) int {
	s := 0
	for i := 0; i < int(n)*4000; i++ {
		s += i
	}
	return s
}

type Code int

func (c Code) Error() string { return "code" }

func Classify(n int) Code { return Code(n % 7) }

func Partial(n int) (int, error) {
	_, err := strconv.Atoi("x")
	return n, err
}

func Heavy(n int) int { return len(strings.Repeat("a", 50_000_000)) + n }
`
	newer := strings.NewReplacer(
		"s += i\n", "s += same(i)\n",
		"Code(n % 7)", "Code(n % 5)",
		"return n, err", "return n + 1, err",
		"50_000_000)) + n }", "50_000_001)) + n }\n\nfunc same(i int) int { return i }",
	).Replace(older)
	module := func(source string) map[string]string {
		return map[string]string{"go.mod": "module example.com/slow\n\ngo 1.22\n", "lib.go": source}
	}
	t.Setenv("GOPROXY", goproxytest.Serve(t, map[string]map[string]string{
		"example.com/slow@v1.0.0": module(older),
		"example.com/slow@v1.1.0": module(newer + "\nfunc Added() {}\n"),
	}))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-mod=mod -modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	out, notes, status := runCompare("-prop-count", "100", "example.com/slow", "v1.0.0", "v1.1.0", "Sum", "Classify", "Partial")
	for _, want := range []string{"Sum: same on ", "Classify: differs on ", "Partial: differs on ", "1 and the error"} {
		if !strings.Contains(out, want) {
			t.Errorf("status %d, no %q in:\n%s%s", status, want, out, notes)
		}
	}
	if strings.Contains(out, "did not end") || strings.Contains(notes, "go: ") {
		t.Errorf("%s%s", out, notes)
	}
	for name, args := range map[string][]string{
		"a function the newer alone has": {"example.com/slow", "v1.0.0", "v1.1.0", "Added"},
		"an empty version":               {"example.com/slow", "", "v1.1.0"},
	} {
		if out, notes, status := runCompare(args...); status != compareFailed || notes == "" {
			t.Errorf("%s: status %d\n%s%s", name, status, out, notes)
		}
	}

	if runtime.GOOS == "windows" {
		return // no interrupt is sent to one process
	}
	// An interrupted comparison leaves nothing in the directory for temporary
	// files.
	tmp := t.TempDir()
	cmd := exec.Command(os.Args[0], "compare", "-prop-count", "100000", "example.com/slow", "v1.0.0", "v1.1.0", "Heavy")
	cmd.Env = append(os.Environ(), "WHISKER_CLI_TEST_AS_TOOL=whisker", "TMPDIR="+tmp) // see TestMain
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ran := func() bool {
		// Both sides are built by then, so that nothing is being written.
		found, _ := filepath.Glob(filepath.Join(tmp, "whisker-compare-run-*"))
		return len(found) > 1
	}
	for deadline := time.Now().Add(2 * time.Minute); !ran(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("nothing was run:\n%s", said.String())
		}
	}
	time.Sleep(500 * time.Millisecond)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if left, _ := filepath.Glob(filepath.Join(tmp, "whisker-*")); len(left) > 0 {
		t.Errorf("left behind: %q\n%s", left, said.String())
	}
}
