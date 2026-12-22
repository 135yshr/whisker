package verify

//go:generate go run ./internal/genunicode

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The unicode package is modeled, not read: each classification is the
// runs of code points it holds of, and each case mapping the runs it moves by
// a difference, worked out from the package itself over every code point by
// genunicode (see unicode_tables.go). In the solver a classification is a
// function of a rune, a signed 32-bit vector, that asks its runs as a binary
// search, so that the solver compares a rune with a dozen numbers, not
// hundreds; a rune that is no code point is in none, and a case mapping leaves
// it as it is, as Go's do.

// unicodeClassFun defines the classification name of the unicode package (or
// the table name, with a "table " prefix), once, and answers its name in the
// solver.
func (t *translator) unicodeClassFun(name string) (string, error) {
	runs, fun, err := unicodeRuns(name)
	if err != nil {
		return "", err
	}
	t.unicode = true
	if !t.declared[fun] {
		t.declared[fun] = true
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((r (_ BitVec 32))) Bool %s)", fun, inRuns(runs)))
	}
	return fun, nil
}

// unicodeRuns are the runs of the classification name, or of the table
// "table T", and the name of its function in the solver.
func unicodeRuns(name string) (runs []uint32, fun string, err error) {
	if t, ok := strings.CutPrefix(name, "table "); ok {
		key, ok := unicodeTableOf[t]
		if !ok {
			return nil, "", fmt.Errorf("unicode.%s is not a table of the unicode package that is modeled", t)
		}
		return unicodeTables[key], "u_t_" + key, nil
	}
	runs, ok := unicodeClasses[name]
	if !ok {
		return nil, "", fmt.Errorf("unicode.%s is not modeled", name)
	}
	return runs, "u_" + name, nil
}

// UnicodeRuns answers the runs of the classification name of the unicode
// package (IsUpper), or of the table "table T" (table Han), as the first and
// the last code point of each: what the models of the unicode package are
// made of, here and in export lean.
func UnicodeRuns(name string) ([]uint32, bool) {
	runs, _, err := unicodeRuns(name)
	return slices.Clone(runs), err == nil
}

// UnicodeCaseRuns answers the runs of the case mapping name of the unicode
// package (ToUpper, SimpleFold), four numbers each: the first and the last
// code point of the run, and what is added to a code point at an even and
// at an odd distance from the first.
func UnicodeCaseRuns(name string) ([]int32, bool) {
	segs, ok := unicodeCases[name]
	return slices.Clone(segs), ok
}

// UnicodeTables are the names of the tables of the unicode package that are
// modeled, as Go names them (Han, Letter, L).
func UnicodeTables() []string {
	return slices.Sorted(maps.Keys(unicodeTableOf))
}

// inRuns is whether r is in one of runs, as a decision diagram over its
// bits (see diagram).
func inRuns(runs []uint32) string {
	uniform := func(base, size uint32) (int64, bool) {
		// The first run that ends at base or after.
		i := firstTrue(len(runs)/2, func(i int) bool { return runs[2*i+1] >= base })
		if i == len(runs)/2 || runs[2*i] > base+size-1 {
			return 0, true
		}
		if runs[2*i] <= base && runs[2*i+1] >= base+size-1 {
			return 1, true
		}
		return 0, false
	}
	leaf := func(v int64) string {
		if v == 1 {
			return "true"
		}
		return "false"
	}
	return fmt.Sprintf("(and (= ((_ extract 31 21) r) #b00000000000) %s)", diagram(uniform, leaf))
}

// diagram is a function of the 21 low bits of the rune r, given by uniform: a
// decision diagram over them, each node a test of one bit, a node written
// once however many lead to it. uniform answers the value the function has
// over the runes base to base+size-1, a power of two that starts at a
// multiple of it, if it has one there, and leaf writes a value.
//
// A classification of hundreds of runs is a few hundred nodes so, which the
// solver turns into a few clauses each: asked as comparisons of r with the
// edges of the runs, it is a comparison of 32 bits for each, hundreds of
// thousands of clauses for each rune it is asked of, which the solver takes
// seconds over even where r is known.
func diagram(uniform func(base, size uint32) (int64, bool), leaf func(int64) string) string {
	type node struct {
		bit    int
		lo, hi string
	}
	names := map[node]string{}
	var b strings.Builder
	open := 0
	var build func(bit int, base uint32) string
	build = func(bit int, base uint32) string {
		if v, ok := uniform(base, 1<<(bit+1)); ok {
			return leaf(v)
		}
		lo := build(bit-1, base)
		hi := build(bit-1, base|1<<bit)
		if lo == hi {
			return lo
		}
		n := node{bit, lo, hi}
		if name, ok := names[n]; ok {
			return name
		}
		name := fmt.Sprintf("n%d", len(names))
		names[n] = name
		fmt.Fprintf(&b, "(let ((%s (ite (= ((_ extract %d %d) r) #b1) %s %s))) ", name, bit, bit, hi, lo)
		open++
		return name
	}
	root := build(20, 0)
	return b.String() + root + strings.Repeat(")", open)
}

// unicodeCaseFun defines the case mapping name of the unicode package, once,
// and answers its name in the solver.
func (t *translator) unicodeCaseFun(name string) (string, error) {
	segs, ok := unicodeCases[name]
	if !ok {
		return "", fmt.Errorf("unicode.%s is not modeled", name)
	}
	fun := "u_" + name
	t.unicode = true
	if !t.declared[fun] {
		t.declared[fun] = true
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((r (_ BitVec 32))) (_ BitVec 32) %s)", fun, mapRuns(segs)))
	}
	return fun, nil
}

// mapRuns is r mapped by segs: r and what is added to it, a decision diagram
// over its bits (see diagram). A rune past the 21 bits is left as it is.
func mapRuns(segs []int32) string {
	uniform := func(base, size uint32) (int64, bool) {
		last := base + size - 1
		// The first segment that ends at base or after.
		i := firstTrue(len(segs)/4, func(i int) bool { return uint32(segs[4*i+1]) >= base })
		if i == len(segs)/4 || uint32(segs[4*i]) > last {
			return 0, true
		}
		lo, hi, d0, d1 := uint32(segs[4*i]), uint32(segs[4*i+1]), segs[4*i+2], segs[4*i+3]
		if size == 1 {
			if (base-lo)%2 == 0 {
				return int64(d0), true
			}
			return int64(d1), true
		}
		if lo <= base && hi >= last && d0 == d1 {
			return int64(d0), true
		}
		return 0, false
	}
	leaf := func(v int64) string { return runeLit(int32(v)) }
	return fmt.Sprintf("(ite (= ((_ extract 31 21) r) #b00000000000) (bvadd r %s) r)", diagram(uniform, leaf))
}

// runeLit is n as a rune in the solver.
func runeLit(n int32) string {
	return fmt.Sprintf("#x%08x", uint32(n))
}

// unicodeHolds is whether the classification or table name holds of r, read
// from the runs as the solver does: what the tests compare with the unicode
// package.
func unicodeHolds(name string, r rune) bool {
	runs, _, err := unicodeRuns(name)
	if err != nil {
		return false
	}
	i, _ := slices.BinarySearchFunc(runs, uint32(r), func(a, b uint32) int {
		switch {
		case a < b:
			return -1
		case a > b:
			return 1
		}
		return 0
	})
	if r < 0 {
		return false
	}
	// runs[i] is the first number at least r: r is in a run if that is the
	// first of a run equal to r, or the last of one.
	if i == len(runs) {
		return false
	}
	return runs[i] == uint32(r) || i%2 == 1
}

// unicodeMaps is r mapped by the case mapping name, read from its runs.
func unicodeMaps(name string, r rune) rune {
	segs := unicodeCases[name]
	for i := 0; i < len(segs); i += 4 {
		if r >= segs[i] && r <= segs[i+1] {
			if (r-segs[i])%2 == 0 {
				return r + segs[i+2]
			}
			return r + segs[i+3]
		}
	}
	return r
}

// firstTrue is the least i in [0, n) at which f, false and then true, is
// true, or n.
func firstTrue(n int, f func(int) bool) int {
	lo, hi := 0, n
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if f(m) {
			hi = m
		} else {
			lo = m + 1
		}
	}
	return lo
}
