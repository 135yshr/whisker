package verify

import (
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/goreader"
)

// The folding table is foldRune on every rune: those it changes and those it
// does not, read as z3 reads the term.
func TestTheFoldingTableIsFoldRune(t *testing.T) {
	t.Parallel()
	term := foldTokens(foldRuneTerm())
	for r := rune(0); r <= 0x10FFFF; r += 1 + rune(r>>12) {
		want := goreader.FoldRune(r)
		if r < 0x80 {
			want = r // the ASCII runes are folded before the table is asked
		}
		if got := evalFold(t, term, r); got != want {
			t.Fatalf("the table folds %U to %U, foldRune to %U", r, got, want)
		}
	}
	for r := rune(0x80); r <= 0x10FFFF; r++ {
		if f := goreader.FoldRune(r); f != r {
			if got := evalFold(t, term, r); got != f {
				t.Fatalf("the table folds %U to %U, foldRune to %U", r, got, f)
			}
		}
	}
}

// The table is a search: no rune is compared more than a few dozen times.
func TestTheFoldingTableIsShallow(t *testing.T) {
	t.Parallel()
	depth, deepest := 0, 0
	for _, c := range foldRuneTerm() {
		switch c {
		case '(':
			depth++
			deepest = max(deepest, depth)
		case ')':
			depth--
		}
	}
	if deepest > 40 {
		t.Errorf("the table nests %d deep", deepest)
	}
}

// foldTokens is the tokens of term.
func foldTokens(term string) []string {
	return strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ").Replace(term))
}

// evalFold evaluates the term of toks, made of (ite (< r N) A B),
// (ite (= r N) M B) and r, at r.
func evalFold(t *testing.T, toks []string, r rune) rune {
	t.Helper()
	pos := 0
	var eval func() int64
	var skip func()
	next := func() string { tok := toks[pos]; pos++; return tok }
	num := func() int64 {
		n, err := strconv.ParseInt(next(), 10, 64)
		if err != nil {
			t.Fatalf("not a number at token %d: %v", pos, err)
		}
		return n
	}
	skip = func() {
		if next() != "(" {
			return
		}
		for depth := 1; depth > 0; {
			switch next() {
			case "(":
				depth++
			case ")":
				depth--
			}
		}
	}
	eval = func() int64 {
		tok := next()
		if tok == "r" {
			return int64(r)
		}
		if tok != "(" || next() != "ite" || next() != "(" {
			t.Fatalf("unexpected term at token %d", pos)
		}
		op := next()
		if next() != "r" {
			t.Fatalf("a comparison not of r at token %d", pos)
		}
		n := num()
		next() // )
		var v int64
		switch op {
		case "<":
			if int64(r) < n {
				v = eval()
				skip()
			} else {
				skip()
				v = eval()
			}
		case "=":
			m := num()
			if int64(r) == n {
				v = m
				skip()
			} else {
				v = eval()
			}
		default:
			t.Fatalf("unexpected comparison %q", op)
		}
		next() // )
		return v
	}
	return rune(eval())
}
