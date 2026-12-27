package verify

import (
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
)

// The runs of each classification and case mapping are the unicode
// package's, at every code point and at some that are not.
func TestTheRunsAreTheUnicodePackages(t *testing.T) {
	t.Parallel()
	classes := map[string]func(rune) bool{
		"IsControl": unicode.IsControl, "IsDigit": unicode.IsDigit, "IsGraphic": unicode.IsGraphic,
		"IsLetter": unicode.IsLetter, "IsLower": unicode.IsLower, "IsMark": unicode.IsMark,
		"IsNumber": unicode.IsNumber, "IsPrint": unicode.IsPrint, "IsPunct": unicode.IsPunct,
		"IsSpace": unicode.IsSpace, "IsSymbol": unicode.IsSymbol, "IsTitle": unicode.IsTitle,
		"IsUpper": unicode.IsUpper,
	}
	mappings := map[string]func(rune) rune{
		"SimpleFold": unicode.SimpleFold, "ToLower": unicode.ToLower, "ToTitle": unicode.ToTitle, "ToUpper": unicode.ToUpper,
	}
	if len(classes) != len(unicodeClasses) || len(mappings) != len(unicodeCases) {
		t.Fatalf("%d classes and %d mappings are modeled, %d and %d are tested", len(unicodeClasses), len(unicodeCases), len(classes), len(mappings))
	}
	odd := []rune{-1, -0x80000000, unicode.MaxRune + 1, 0x7fffffff, 0xD800, 0xDFFF}
	for r := rune(0); r <= unicode.MaxRune+1; r++ {
		for name, f := range classes {
			if unicodeHolds(name, r) != f(r) {
				t.Fatalf("%s(%U): the model says %v", name, r, !f(r))
			}
		}
		for name, f := range mappings {
			if got := unicodeMaps(name, r); got != f(r) {
				t.Fatalf("%s(%U) = %U, the model says %U", name, r, f(r), got)
			}
		}
	}
	for _, r := range odd {
		for name, f := range classes {
			if unicodeHolds(name, r) != f(r) {
				t.Errorf("%s(%d): the model says %v", name, r, !f(r))
			}
		}
		for name, f := range mappings {
			if got := unicodeMaps(name, r); got != f(r) {
				t.Errorf("%s(%d) = %d, the model says %d", name, r, f(r), got)
			}
		}
	}
	for _, m := range []map[string]*unicode.RangeTable{unicode.Categories, unicode.Scripts, unicode.Properties} {
		for k, tab := range m {
			if got, want := unicodeTables[k], tableRuns(tab); !slices.Equal(got, want) {
				t.Errorf("unicode.%s: the model has %d runs, the table %d", k, len(got)/2, len(want)/2)
			}
		}
	}
	if unicodeVersion != unicode.Version {
		t.Errorf("the tables are of Unicode %s, the toolchain's of %s: run go generate", unicodeVersion, unicode.Version)
	}
}

// The solver's functions answer as the runs do at the edges of each run, the
// code points where a binary search goes one way or the other.
func TestTheSolversUnicodeIsTheRuns(t *testing.T) {
	// Not parallel: it runs eight solvers at once itself, each held to 60s, which the load of parallel tests made it run past.
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	tr := &translator{declared: map[string]bool{}}
	type job struct {
		fun, script string
	}
	var jobs []job
	// Each function is asked in a process of its own, several at a time:
	// a few thousand ground cases of a binary search are slow to put to one.
	check := func(fun string, cases []string) {
		t.Helper()
		def := tr.funs[len(tr.funs)-1]
		// A few hundred to a question: the time z3 takes grows much faster
		// than the number of cases, and it is slower on some machines.
		for some := range slices.Chunk(cases, 500) {
			jobs = append(jobs, job{fun, fmt.Sprintf("%s\n(assert (not (and %s)))\n(check-sat)\n", def, strings.Join(some, " "))})
		}
	}
	edges := func(runs []int32, step int) []rune {
		rs := []rune{-1, -0x80000000, 0x7fffffff, unicode.MaxRune, unicode.MaxRune + 1}
		for i := 0; i < len(runs); i += step {
			rs = append(rs, runs[i]-1, runs[i], runs[i]+1, runs[i+1]-1, runs[i+1], runs[i+1]+1)
		}
		return rs
	}
	for name, runs := range unicodeClasses {
		fun, err := tr.unicodeClassFun(name)
		if err != nil {
			t.Fatal(err)
		}
		var cases []string
		for _, r := range edges(toInt32(runs), 2) {
			cases = append(cases, fmt.Sprintf("(= (%s %s) %v)", fun, runeLit(r), unicodeHolds(name, r)))
		}
		check(fun, cases)
	}
	for name, segs := range unicodeCases {
		fun, err := tr.unicodeCaseFun(name)
		if err != nil {
			t.Fatal(err)
		}
		var cases []string
		for _, r := range edges(segs, 4) {
			cases = append(cases, fmt.Sprintf("(= (%s %s) %s)", fun, runeLit(r), runeLit(unicodeMaps(name, r))))
		}
		check(fun, cases)
	}
	for _, k := range []string{"Han", "Latin", "White_Space", "Lu", "L"} {
		name := "table " + k
		fun, err := tr.unicodeClassFun(name)
		if err != nil {
			t.Fatal(err)
		}
		var cases []string
		for _, r := range edges(toInt32(unicodeTables[k]), 2) {
			cases = append(cases, fmt.Sprintf("(= (%s %s) %v)", fun, runeLit(r), unicodeHolds(name, r)))
		}
		check(fun, cases)
	}
	// Each question has a time limit: no more of them at once than there are
	// processors, so that they do not take it from each other.
	sem := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			cmd := exec.Command(z3, "-in", "-T:300")
			cmd.Stdin = strings.NewReader(j.script)
			out, err := cmd.CombinedOutput()
			if got := strings.TrimSpace(string(out)); got != "unsat" {
				t.Errorf("%s: the solver answered %s (%v)", j.fun, got, err)
			}
		})
	}
	wg.Wait()
}

// tableRuns are the code points of tab, as runs.
func tableRuns(tab *unicode.RangeTable) []uint32 {
	var out []uint32
	add := func(r uint32) {
		if len(out) > 0 && out[len(out)-1]+1 == r {
			out[len(out)-1] = r
			return
		}
		out = append(out, r, r)
	}
	for _, rg := range tab.R16 {
		for r := uint32(rg.Lo); r <= uint32(rg.Hi); r += uint32(rg.Stride) {
			add(r)
		}
	}
	for _, rg := range tab.R32 {
		for r := rg.Lo; r <= rg.Hi; r += rg.Stride {
			add(r)
		}
	}
	return out
}

func toInt32(us []uint32) []int32 {
	out := make([]int32, len(us))
	for i, u := range us {
		out[i] = int32(u)
	}
	return out
}
