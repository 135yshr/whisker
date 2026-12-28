package verify

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/whisker"
)

// A made expression is one of the tests' own: what is written in the program,
// and what it gives of the accumulator (or the result) a, the element (or the
// length) x. stops is set when a run of it would have stopped at an overflow.
type madeInt struct {
	src  string
	eval func(a, x int64) (v int64, stops bool)
}

type madeBool struct {
	src  string
	eval func(a, x int64) (v, stops bool)
}

// maker makes programs at random. The names say what a and x are written as.
type maker struct {
	*rand.Rand
	a, x string
}

func (m maker) lit() int64 { return int64(m.IntN(5)) - 1 }

func constant(c int64) madeInt {
	return madeInt{strconv.FormatInt(c, 10), func(_, _ int64) (int64, bool) { return c, false }}
}

func (m maker) atom() madeInt {
	switch m.IntN(5) {
	case 0, 1:
		return madeInt{m.a, func(a, _ int64) (int64, bool) { return a, false }}
	case 2, 3:
		return madeInt{m.x, func(_, x int64) (int64, bool) { return x, false }}
	}
	return constant(m.lit())
}

func (m maker) int(depth int) madeInt {
	if depth == 0 {
		return m.atom()
	}
	switch m.IntN(6) {
	case 0:
		return m.atom()
	case 1, 2:
		l, r := m.atom(), m.atom()
		return madeInt{"(" + l.src + " + " + r.src + ")", func(a, x int64) (int64, bool) {
			lv, _ := l.eval(a, x)
			rv, _ := r.eval(a, x)
			sum := lv + rv
			return sum, (sum > lv) != (rv > 0) && rv != 0
		}}
	}
	c, l, r := m.bool(), m.int(depth-1), m.int(depth-1)
	return madeInt{"(if " + c.src + " { " + l.src + " } else { " + r.src + " })", func(a, x int64) (int64, bool) {
		if yes, _ := c.eval(a, x); yes {
			return l.eval(a, x)
		}
		return r.eval(a, x)
	}}
}

func (m maker) bool() madeBool {
	l, r := m.atom(), m.atom()
	if m.IntN(2) == 0 {
		r = constant(m.lit())
	}
	op := []string{">", ">=", "<", "<=", "==", "!="}[m.IntN(6)]
	return madeBool{l.src + " " + op + " " + r.src, func(a, x int64) (bool, bool) {
		lv, _ := l.eval(a, x)
		rv, _ := r.eval(a, x)
		switch op {
		case ">":
			return lv > rv, false
		case ">=":
			return lv >= rv, false
		case "<":
			return lv < rv, false
		case "<=":
			return lv <= rv, false
		case "==":
			return lv == rv, false
		}
		return lv != rv, false
	}}
}

// claim is a bool that is of a.
func (m maker) claim() madeBool {
	for {
		if c := m.bool(); strings.Contains(c.src, m.a) {
			return c
		}
	}
}

// tryLists are the lists a claim that was shown is run on.
func tryLists() [][]int64 {
	values := []int64{-1, 0, 1, 2, 3, math.MaxInt64, math.MinInt64}
	out := [][]int64{nil}
	from := 0
	for range 4 {
		to := len(out)
		for _, l := range out[from:to] {
			for _, v := range values {
				out = append(out, append(slices.Clone(l), v))
			}
		}
		from = to
	}
	for _, v := range values {
		out = append(out, slices.Repeat([]int64{v}, 12))
	}
	return out
}

// lastFunc is the translation of the last function of src.
func lastFunc(t *testing.T, src string) *Verification {
	t.Helper()
	prog, errs := whisker.Parse(src, "p.wsk")
	if len(errs) > 0 {
		t.Fatalf("parse: %v\n%s", errs, src)
	}
	info, cerrs := checker.New().Check(prog)
	if len(cerrs) > 0 {
		t.Fatalf("check: %v\n%s", cerrs, src)
	}
	v, err := Translate(prog, info, prog.Stmts[len(prog.Stmts)-1].(*ast.FuncStmt))
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return v
}

// shownIn is what of f, the last function of src, an induction shows: whether
// each of its ensures and each of its other obligations are.
func shownIn(t *testing.T, z3, src string) (ensures, others bool) {
	t.Helper()
	v := lastFunc(t, src)
	ensures, others = true, true
	for _, o := range v.Obligations {
		// The induction alone, without what byInduction remembers.
		ok := v.inductive(o)
		var err error
		if ok {
			ok, err = v.induct(z3, o, Limit{}.Share(inductionShare))
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, src)
		}
		if o.Kind == "ensures" {
			ensures = ensures && ok
		} else {
			others = others && ok
		}
	}
	return ensures, others
}

// inductionSeeds are how many programs each of the tests below makes. More are
// made with WHISKER_INDUCTION_SEEDS.
func inductionSeeds(t *testing.T) int {
	if n, err := strconv.Atoi(os.Getenv("WHISKER_INDUCTION_SEEDS")); err == nil {
		return n
	}
	return 25
}

// What an induction shows of a fold made at random is so on every list tried,
// whether what the fold's function adds up wraps around or not.
func TestInductionOnFoldsShowsOnlyWhatHolds(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	lists := tryLists()
	var shown, sound int
	for seed := range inductionSeeds(t) {
		r := rand.New(rand.NewPCG(uint64(seed), 345))
		step, init := maker{r, "a", "x"}.int(2), int64(r.IntN(4))-1
		claim := maker{r, "result", "len(xs)"}.claim()
		src := fmt.Sprintf("fn f(xs List[Int]) Int\n  ensures %s\n{\n  fold(xs, %d, fn(a, x) { %s })\n}\n", claim.src, init, step.src)
		ensures, others := shownIn(t, z3, src)
		if ensures {
			shown++
		}
		holds := true
		for _, l := range lists {
			acc := init
			for _, x := range l {
				next, stops := step.eval(acc, x)
				if stops && others {
					t.Fatalf("shown not to overflow, but it does on %v:\n%s", l, src)
				}
				acc = next
			}
			ok, _ := claim.eval(acc, int64(len(l)))
			holds = holds && ok
			if ensures && !ok {
				t.Fatalf("shown, but %v gives %d:\n%s", l, acc, src)
			}
		}
		if holds {
			sound++
		}
	}
	t.Logf("shown %d, of %d that no list tried breaks", shown, sound)
	if shown == 0 {
		t.Error("nothing was shown, so nothing was tested")
	}
}

// The same of what is asked of filters and maps.
func TestInductionOnFiltersShowsOnlyWhatHolds(t *testing.T) {
	t.Parallel()
	z3, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	lists := tryLists()
	var shown, sound int
	for seed := range inductionSeeds(t) {
		r := rand.New(rand.NewPCG(uint64(seed), 346))
		m := maker{r, "x", "x"}
		p, q := m.bool(), m.bool()
		kept := func(l []int64, p madeBool) (out []int64) {
			for _, x := range l {
				if ok, _ := p.eval(x, x); ok {
					out = append(out, x)
				}
			}
			return out
		}
		first, of := fmt.Sprintf("filter(xs, fn(x) { %s })", p.src), func(l []int64) []int64 { return kept(l, p) }
		if r.IntN(3) == 0 {
			lo := m.lit()
			first = fmt.Sprintf("map(xs, fn(x) { if %s { x } else { %d } })", p.src, lo)
			of = func(l []int64) (out []int64) {
				for _, x := range l {
					if ok, _ := p.eval(x, x); !ok {
						x = lo
					}
					out = append(out, x)
				}
				return out
			}
		}
		second := fmt.Sprintf("filter(result, fn(x) { %s })", q.src)
		var claim string
		var holds func(xs, ys, zs []int64) bool
		switch r.IntN(4) {
		case 0:
			claim, holds = "len("+second+") == 0", func(_, _, zs []int64) bool { return len(zs) == 0 }
		case 1:
			claim, holds = second+" == result", func(_, ys, zs []int64) bool { return slices.Equal(ys, zs) }
		case 2:
			claim, holds = second+" == filter(xs, fn(x) { "+q.src+" })", func(xs, _, zs []int64) bool { return slices.Equal(kept(xs, q), zs) }
		default:
			claim, holds = "len(result) <= len(filter(xs, fn(x) { "+q.src+" }))", func(xs, ys, _ []int64) bool { return len(ys) <= len(kept(xs, q)) }
		}
		src := fmt.Sprintf("fn f(xs List[Int]) List[Int]\n  ensures %s\n{\n  %s\n}\n", claim, first)
		ensures, _ := shownIn(t, z3, src)
		if ensures {
			shown++
		}
		all := true
		for _, l := range lists {
			ys := of(l)
			ok := holds(l, ys, kept(ys, q))
			all = all && ok
			if ensures && !ok {
				t.Fatalf("shown, but not so of %v:\n%s", l, src)
			}
		}
		if all {
			sound++
		}
	}
	t.Logf("shown %d, of %d that no list tried breaks", shown, sound)
	if shown == 0 {
		t.Error("nothing was shown, so nothing was tested")
	}
}

// A term is rewritten where it stands whole: not in a longer name, and not in
// a string.
func TestRewrittenReadsWholeTerms(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ term, from, to, want string }{
		{"(f xs xs_1)", "xs", "l", "(f l xs_1)"},
		{`(= s "(f xs)" (f xs))`, "(f xs)", "a", `(= s "(f xs)" a)`},
		{`(= "a "" xs" xs)`, "xs", "l", `(= "a "" xs" l)`},
		{"(g (f xs) (f ys))", "(f xs)", "a", "(g a (f ys))"},
	} {
		if got := rewritten(c.term, c.from, c.to); got != c.want {
			t.Errorf("rewritten(%q, %q, %q) = %q, want %q", c.term, c.from, c.to, got, c.want)
		}
	}
}

// What the cases are asked under leaves every recursive function undefined and
// says nothing quantified, so that the solver has nothing to unfold.
func TestTheCasesHaveNothingToUnfold(t *testing.T) {
	t.Parallel()
	head, recs := unfoldless(`; f: ensures
(set-logic ALL)
(declare-datatypes ((L 0)) (((nil) (cons (hd Int) (tl L)))))
(define-fun-rec len ((l L)) Int (ite ((_ is nil) l) 0 (+ 1 (len (tl l)))))
(define-fun size ((l L)) Int (len l))
(define-fun other ((l L)) Int (+ (len l) 1))
(declare-const xs L)
(assert (forall ((l L)) (>= (len l) 0))) ; lemma
(assert (forall ((l L)) (>= (len l) 0)))
(assert (> (len xs) 0))
`)
	if strings.Contains(head, "define-fun-rec") || strings.Contains(head, "forall") || !maps.Equal(recs, map[string]string{"len": "len", "size": "len"}) {
		t.Errorf("recs %v, head:\n%s", recs, head)
	}
	for _, want := range []string{"(declare-fun len (L) Int)", "(define-fun len.once ((l L)) Int ", "(assert (> (len xs) 0))"} {
		if !strings.Contains(head, want) {
			t.Errorf("no %s in:\n%s", want, head)
		}
	}
	if got := unfolded(recs, `(> (size (tl xs)) 0)`, `(= s "(len xs)")`); got != "(assert (= (size (tl xs)) (len.once (tl xs))))\n" {
		t.Errorf("unfolded: %s", got)
	}
}

// A case z3 is interrupted at loses no counterexample: the question is asked
// as ever, and only one it does not decide is undecided.
func TestAnInterruptedCaseLosesNoCounterexample(t *testing.T) {
	t.Parallel()
	solver, err := exec.LookPath("z3")
	if err != nil {
		t.Skip("z3 is not installed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script to stand in for z3")
	}
	// It is killed on every question with the steps of a case, and answers the
	// others.
	limit := Limit{Steps: 1_000_000}
	steps := limit.Share(inductionShare).steps("")
	z3 := filepath.Join(t.TempDir(), "z3")
	stand := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *rlimit=%d\\ *) kill -KILL $$;; esac\nexec '%s' \"$@\"\n", steps, strings.ReplaceAll(solver, "'", `'\''`))
	if err := os.WriteFile(z3, []byte(stand), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ensures string
		want    Status
	}{{"result >= 1", Counterexample}, {"result >= 0", Undecided}} {
		src := "fn f(xs List[Int]) Int\n  ensures " + c.ensures + "\n{\n  fold(xs, 0, fn(a, x) { if x > a { x } else { a } })\n}\n"
		v := lastFunc(t, src)
		if rep, err := Run(v, z3, limit); err != nil || rep.Status != c.want {
			t.Errorf("%s: got %+v, %v, want %s", c.ensures, rep, err, c.want)
		}
	}
}
