package verify

//go:generate go run ./internal/genunicode

import (
	"fmt"
	"slices"
	"strings"
)

// The unicode package is modelled, not read: each classification is the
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
	if !t.declared[fun] {
		t.declared[fun] = true
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((r (_ BitVec 32))) Bool %s)", fun, inRuns(runs)))
	}
	return fun, nil
}

// unicodeRuns are the runs of the classification name, or of the table
// "table T", and the name of its function in the solver.
func unicodeRuns(name string) ([]uint32, string, error) {
	if t, ok := strings.CutPrefix(name, "table "); ok {
		key, ok := unicodeTableOf[t]
		if !ok {
			return nil, "", fmt.Errorf("unicode.%s is not a table of the unicode package that is modelled", t)
		}
		return unicodeTables[key], "u_t_" + key, nil
	}
	runs, ok := unicodeClasses[name]
	if !ok {
		return nil, "", fmt.Errorf("unicode.%s is not modelled", name)
	}
	return runs, "u_" + name, nil
}

// inRuns is whether r is in one of runs, as a binary search.
func inRuns(runs []uint32) string {
	if len(runs) == 0 {
		return "false"
	}
	m := len(runs) / 4 * 2
	lo, hi := runeLit(int32(runs[m])), runeLit(int32(runs[m+1]))
	return fmt.Sprintf("(ite (bvslt r %s) %s (or (bvsle r %s) %s))", lo, inRuns(runs[:m]), hi, inRuns(runs[m+2:]))
}

// unicodeCaseFun defines the case mapping name of the unicode package, once,
// and answers its name in the solver.
func (t *translator) unicodeCaseFun(name string) (string, error) {
	segs, ok := unicodeCases[name]
	if !ok {
		return "", fmt.Errorf("unicode.%s is not modelled", name)
	}
	fun := "u_" + name
	if !t.declared[fun] {
		t.declared[fun] = true
		t.funs = append(t.funs, fmt.Sprintf("(define-fun %s ((r (_ BitVec 32))) (_ BitVec 32) %s)", fun, mapRuns(segs)))
	}
	return fun, nil
}

// mapRuns is r mapped by segs, as a binary search.
func mapRuns(segs []int32) string {
	if len(segs) == 0 {
		return "r"
	}
	m := len(segs) / 8 * 4
	lo, hi, d0, d1 := segs[m], segs[m+1], segs[m+2], segs[m+3]
	moved := fmt.Sprintf("(bvadd r %s)", runeLit(d0))
	if d0 != d1 {
		moved = fmt.Sprintf("(ite (= ((_ extract 0 0) (bvsub r %s)) #b0) (bvadd r %s) (bvadd r %s))", runeLit(lo), runeLit(d0), runeLit(d1))
	}
	return fmt.Sprintf("(ite (bvslt r %s) %s (ite (bvsle r %s) %s %s))", runeLit(lo), mapRuns(segs[:m]), runeLit(hi), moved, mapRuns(segs[m+4:]))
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
