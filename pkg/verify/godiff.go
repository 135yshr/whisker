package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// This file compares a Go function that a proof expanded with Go compiled: a
// proof rests on the model gocall.go writes of the function, so the model is
// run against the real thing on generated inputs, and a proof whose model
// differs from Go is not taken.

// DefaultGoCases is how many inputs a Go function is compared on, as many as
// a prop_ function is run on.
const DefaultGoCases = rttesting.DefaultPropCount

// GoOutcome is what one run of a Go function came to: the results it returned,
// each written as Go prints it, or the panic it stopped with.
type GoOutcome struct {
	Results []string
	// Panic is "" when the function returned; otherwise "divide" for a
	// division by zero, "shift" for a negative shift count, "runtime" for any
	// other runtime error, and "panic" for a call of panic.
	Panic string
	// Message is what the panic said.
	Message string
	// Deep is set, of the model, when the input calls a function that calls
	// itself deeper than the model expands it: the input is not compared.
	Deep bool
	// Limit is set, of the model, when the input passes a limit of the
	// model before it panics or returns (see goModelLimit): it is not
	// compared either.
	Limit bool
	// Ended is set, by GoRunner.RunEach, when the input ended the program,
	// as a stack that overflows does, with Message the first line it wrote
	// to standard error; Slow when it made all the steps an input has
	// (rttesting.CallSteps).
	Ended, Slow bool
}

func (o GoOutcome) String() string {
	if o.Slow {
		return "does not end within its steps"
	}
	if o.Panic != "" {
		return "panics: " + o.Message
	}
	if len(o.Results) == 1 {
		return "returns " + o.Results[0]
	}
	return "returns (" + strings.Join(o.Results, ", ") + ")"
}

// GoRun runs Go functions compiled, each on a batch of inputs, one value per
// parameter: an *rt.Int, an *rt.UInt for a 64-bit unsigned parameter, or an
// *rt.Bool. GoRunner is the one that builds them; a test can stand in for it.
type GoRun interface {
	Run(f *goreader.Func, cases [][]rt.Value) ([]GoOutcome, error)
}

// GoMismatch is an input on which a Go function and its model do not agree.
type GoMismatch struct {
	Func *goreader.Func
	// Input is the smallest input found, as `a = 0, b = -1`, and Original the
	// one first found, which is Input when it could not be made smaller.
	Input, Original string
	// Go and Model say what each did on Input.
	Go, Model string
	// Seed is the seed the inputs were drawn from, and Cases how many were
	// tried up to the first that differed.
	Seed  uint64
	Cases int
}

// String says where the function is, the input, what each did, and the
// seed: `calc.Max (calc/calc.go:4) on a = 0, b = -1: Go returns 0, the model
// returns -1 (seed 7)`.
func (m *GoMismatch) String() string {
	return fmt.Sprintf("%s (%s) on %s: Go %s, the model %s (seed %d)",
		m.Func.Qualified, m.Func.At, m.Input, m.Go, m.Model, m.Seed)
}

// DiffGo compares f compiled, run by run, with its model on count inputs drawn
// from seed: the type's edges first, then numbers of the parameters' types.
// The model is evaluated by z3 at the same inputs. Both have to return the same
// results, or both panic the same way: a division by zero, a negative shift,
// a call of panic. An input on which they do not is made as small as it still
// differs on, and answered; nil means they agreed on every input.
func DiffGo(f *goreader.Func, run GoRun, z3 string, seed uint64, count int) (*GoMismatch, error) {
	return DiffGoWithin(f, run, z3, seed, count, Limit{})
}

// DiffGoWithin is DiffGo for a solver given limit for a proof: the model is
// evaluated on each input in limit, or in evalSteps when that is more.
func DiffGoWithin(f *goreader.Func, run GoRun, z3 string, seed uint64, count int, limit Limit) (*GoMismatch, error) {
	m, err := modelGoUnrolled(f)
	if err != nil {
		return nil, err
	}
	m.evalLimit = limit
	// Each argument starts at its own edge, as a prop_ run does.
	gens, cases := GoInputs(f, seed, count)
	var got, want []GoOutcome
	if m.deep != "" {
		// A function that calls itself may not stop on an input, or stop
		// only after more calls than Go's stack holds: the model is asked
		// first, and only the inputs it works out are run.
		if want, err = m.eval(z3, cases); err != nil {
			return nil, err
		}
		var kept [][]rt.Value
		var shallow []GoOutcome
		deep := 0
		for i, w := range want {
			switch {
			case w.Deep:
				deep++
			case !w.Limit:
				kept, shallow = append(kept, cases[i]), append(shallow, w)
			}
		}
		if len(kept) == 0 && deep == len(want) {
			return nil, fmt.Errorf("error: every input of %s calls a function that calls itself more than %d deep, so none was compared", f.Qualified, m.unroll)
		}
		if len(kept) == 0 {
			return nil, noneCompared(f, m.unroll)
		}
		cases, want = kept, shallow
		if got, err = run.Run(f, cases); err != nil {
			return nil, err
		}
	} else {
		if got, err = run.Run(f, cases); err != nil {
			return nil, err
		}
		if want, err = m.eval(z3, cases); err != nil {
			return nil, err
		}
	}
	first, compared := -1, 0
	for i := range cases {
		if want[i].Limit {
			continue
		}
		compared++
		if !agree(got[i], want[i]) {
			first = i
			break
		}
	}
	if compared == 0 {
		return nil, noneCompared(f, m.unroll)
	}
	if first < 0 {
		return nil, nil
	}

	// One input at a time while shrinking: an input that agrees, or that
	// cannot be run, is not smaller.
	var runErr error
	differs := func(args []rt.Value) *rttesting.Failure {
		w, wErr := m.eval(z3, [][]rt.Value{args})
		if wErr != nil {
			runErr = wErr
			return nil
		}
		if w[0].Deep || w[0].Limit {
			return nil
		}
		g, gErr := run.Run(f, [][]rt.Value{args})
		if gErr != nil {
			runErr = gErr
			return nil
		}
		if agree(g[0], w[0]) {
			return nil
		}
		return &rttesting.Failure{Kind: rttesting.FailAssert}
	}
	small, _, _ := rttesting.Shrink(differs, gens, cases[first], &rttesting.Failure{Kind: rttesting.FailAssert})
	if runErr != nil {
		small = cases[first]
	}
	w, err := m.eval(z3, [][]rt.Value{small})
	if err != nil {
		return nil, err
	}
	g, err := run.Run(f, [][]rt.Value{small})
	if err != nil {
		return nil, err
	}
	return &GoMismatch{
		Func: f, Input: goArgs(f, small), Original: goArgs(f, cases[first]),
		Go: g[0].String(), Model: w[0].String(), Seed: seed, Cases: first + 1,
	}, nil
}

// agree says whether a run and the model came to the same thing: the same
// results, or a panic of the same kind.
func agree(g, w GoOutcome) bool {
	if g.Panic != "" || w.Panic != "" {
		return g.Panic == w.Panic
	}
	if len(g.Results) != len(w.Results) {
		return false
	}
	for i := range g.Results {
		if g.Results[i] != w.Results[i] {
			return false
		}
	}
	return true
}

// goArgs writes an input as `a = 1, b = true`.
func goArgs(f *goreader.Func, args []rt.Value) string {
	parts := make([]string, len(args))
	for i, a := range args {
		name := f.Params[i].Name
		if name == "_" {
			name = fmt.Sprintf("parameter %d", i+1)
		}
		parts[i] = name + " = " + argToken(f, i, a)
	}
	return strings.Join(parts, ", ")
}

// goValue writes a value as the comparison program reads it, and as Go
// prints it.
func goValue(v rt.Value) string {
	switch v := v.(type) {
	case *rt.Int:
		return strconv.FormatInt(v.Val, 10)
	case *rt.UInt:
		return strconv.FormatUint(v.Val, 10)
	case *rt.Bool:
		return strconv.FormatBool(v.Val)
	}
	return v.String()
}

// goModelOf is a Go function translated on its own, its parameters free: the
// model a proof that expands it rests on.
type goModelOf struct {
	f    *goreader.Func
	head string
	// evalLimit is what z3 is given to evaluate the model on one input, and
	// evalSteps at least.
	evalLimit Limit
	// params, results and fails are symbols of the script: one per
	// parameter, one per result, and one per obligation in the order a run
	// meets them, true where it is broken.
	params  []val
	results []val
	fails   []goFail
	// bytes is set when the model reads a byte of a string (byte_at), which
	// an input then says of each of its strings.
	bytes bool
	// roots are the strings it reads a byte of (see tieBytes), whose bytes
	// an input states as well where they are not a parameter.
	roots []string
	// loops are the loops of the model (see goFor).
	loops []goLoop
	// deep is true on an input that calls a function that calls itself
	// deeper than unroll, "" when the model calls none.
	deep   string
	unroll int
}

// goFail is an obligation of a Go function: a run that breaks it panics.
type goFail struct {
	kind, desc, sym string
	// limit is set for a limit of the model (see goModelLimit).
	limit bool
	// inLoop is set for an obligation in a loop, which a run breaks when it
	// does at some index: it is asked of the solver on its own. at is set for
	// one in a fold, and is the function of the index that says it breaks
	// there; loop is that fold.
	inLoop bool
	at     string
	loop   goLoop
}

// goPanicKind is the panic each kind of obligation stands for.
var goPanicKind = map[string]string{"divisor": "divide", "shift": "shift", "panic": "panic", "index": "runtime", "slice": "runtime", "make": "runtime", "nil": "runtime", "allocation": "runtime", "capacity": "runtime"}

// noneCompared is the error of a comparison that left out every input, each
// past a limit of the model or, for a function that calls itself, too deep.
func noneCompared(f *goreader.Func, unroll int) error {
	if unroll > 0 {
		return fmt.Errorf("error: every input of %s passes a limit of the model (a make longer than it allows, or a slice past the length of what it slices) or calls a function that calls itself more than %d deep, so none was compared", f.Qualified, unroll)
	}
	return fmt.Errorf("error: every input of %s passes a limit of the model (a make longer than it allows, or a slice past the length of what it slices), so none was compared", f.Qualified)
}

// goModelLimit are the kinds of obligation that are a limit of the model, not
// a panic of Go: Go may make a slice longer than the model allows, or stop
// for want of memory, and slices past the length of a slice within its
// capacity, which the model does not have. An input that breaks one is not
// compared.
var goModelLimit = map[string]bool{"allocation": true, "capacity": true}

// modelGoUnrolled is modelGo, with a function that calls itself expanded as
// deep as goUnroll allows within maxGoExpanded: 32 calls, or fewer when they
// branch.
func modelGoUnrolled(f *goreader.Func) (*goModelOf, error) {
	recursive := f.Recursive
	for _, g := range f.Reached() {
		recursive = recursive || g.Recursive
	}
	if !recursive {
		return modelGo(f, 0)
	}
	for d := goUnfold; ; d /= 2 {
		m, err := modelGo(f, d)
		var u *Unsupported
		if err == nil || d <= 2 || !errors.As(err, &u) || !strings.Contains(u.Reason, "more than") {
			return m, err
		}
	}
}

// modelGo translates f on its own: what verify expands a call of f to, for
// parameters that may be anything. A function that calls itself is expanded
// unroll calls deep, past which an input is deep.
func modelGo(f *goreader.Func, unroll int) (*goModelOf, error) {
	t := &translator{
		goUnroll: unroll, goModel: true, newly: f.ReadsNew(),
		bodies: map[string]int{}, measure: -1, goMeasure: -1,
		prog: map[string]*ast.FuncStmt{}, pc: "true", assume: -1,
		names: map[string]int{}, applied: map[string]string{},
		used: map[string]bool{"result": true}, active: map[string]bool{},
		declared: map[string]bool{}, constVals: map[string]*val{},
		reading: map[string]bool{},
	}
	m := &goModelOf{f: f}
	for i, p := range f.Params {
		a := t.declare(fmt.Sprintf("arg%d", i+1), t.goSort(p.Type))
		if a.sort.isList() {
			// The runner makes a slice of what it is given, never nil.
			a.isNil = "false"
		}
		m.params = append(m.params, a)
	}
	results, err := t.callGo(f, m.params, "")
	if err != nil {
		if u, ok := err.(*unsupported); ok {
			return nil, &Unsupported{Func: f.Qualified, Reason: u.reason}
		}
		return nil, err
	}
	if why := t.refuseDoubled(); why != "" {
		return nil, &Unsupported{Func: f.Qualified, Reason: why}
	}
	for i, r := range results {
		m.results = append(m.results, t.define(fmt.Sprintf("res%d", i+1), r))
	}
	if t.goDeep != "" {
		m.deep, m.unroll = t.define("deep", val{term: t.goDeep, sort: boolSort}).term, unroll
	}
	for _, p := range t.pendings {
		if p.kind == endsKind {
			// That a loop ends is no panic: a run that does not end is not
			// compared (see goWhile).
			continue
		}
		kind, ok := goPanicKind[p.kind]
		if !ok {
			return nil, fmt.Errorf("error: %s has an obligation of kind %s, which a run of it alone does not meet", f.Qualified, p.kind)
		}
		fl := goFail{kind: kind, desc: p.desc, limit: goModelLimit[p.kind]}
		goal := p.goal
		var chain []goLoop
		for _, l := range t.goLoops {
			if slices.Contains(strings.FieldsFunc(p.goal, func(r rune) bool { return r == '(' || r == ')' || unicode.IsSpace(r) }), l.at) {
				chain = append(chain, l)
			}
		}
		if len(chain) > 0 {
			fl.inLoop = true
			slices.SortStableFunc(chain, func(a, b goLoop) int { return a.depth - b.depth })
			if goal, err = t.failsInside(chain, goal); err != nil {
				return nil, fmt.Errorf("error: %s: %w", f.Qualified, err)
			}
			if l := chain[0]; l.fold {
				// The goal with the index given and the variables of the fold
				// as it leaves them there: the definitions of the body
				// name the index and the variables, so they are written in
				// its scope.
				k := t.fresh("k")
				binds := []string{fmt.Sprintf("(%s %s)", l.at, k)}
				for i, a := range l.accs {
					binds = append(binds, fmt.Sprintf("(%s (%s %s))", a, l.uptos[i], k))
				}
				fl.at = t.fresh("fails_at")
				fl.loop = l
				t.defs = append(t.defs, fmt.Sprintf("(define-fun %s ((%s %s)) Bool (let (%s) %s))", fl.at, k, l.sort.smt(), strings.Join(binds, " "), t.letIn(l.mark, goal)))
			}
		}
		fl.sym = t.define("fails", val{term: goal, sort: boolSort}).term
		m.fails = append(m.fails, fl)
	}
	m.bytes = t.declared["byte_at"]
	m.roots = t.byteRoots
	m.loops = t.goLoops
	// The model is evaluated on inputs it is given, where the recursive
	// functions unfold to values, and every list is as long as it is: the
	// lemmas and the bounds on the lengths of lists, true of those values,
	// only slow the solver down, as it searches for how far to unfold.
	m.head = stripMarked(t.head(f.Qualified, "its model", nil, nil), lemmaMark, boundMark, instanceMark, opaqueMark, loopMark)
	return m, nil
}

// failsInside is the goal of an obligation in the loops of chain, the
// outermost first, each inside the one before, as a goal of the outermost
// loop's index alone, or of none where that loop is a search by recursion: an obligation in a loop inside another breaks at an
// index of the outer one where it breaks at some index of the inner one,
// which a function of the inner index says by recursion, from the inner
// loop's start to its bound, with the outer loops' symbols its parameters
// (see goNest). The inner loop is then evaluated on the input as a fold is,
// not searched for an index by the solver.
func (t *translator) failsInside(chain []goLoop, goal string) (string, error) {
	for i, l := range chain {
		if l.depth != i {
			return "", fmt.Errorf("an obligation in a loop inside a loop is not in each loop it is inside of (%d loops, one inside %d)", len(chain), l.depth)
		}
	}
	top := chain[0].mark
	// The outermost loop is said so too where it is a search by recursion:
	// the goal is then of the input alone. A fold, or a search with
	// quantifiers, is asked at its own index (see evalOne).
	last := 1
	if chain[0].nested {
		last = 0
	}
	for i := len(chain) - 1; i >= last; i-- {
		l := chain[i]
		k, fn := t.fresh("k"), t.fresh("fails_in")
		binds := []string{fmt.Sprintf("(%s %s)", l.at, k)}
		args := ""
		var params strings.Builder
		for p, name := range l.params {
			args += " " + name
			fmt.Fprintf(&params, " (%s %s)", name, l.psorts[p].smt())
		}
		for a, acc := range l.accs {
			binds = append(binds, fmt.Sprintf("(%s (%s %s%s))", acc, l.uptos[a], k, args))
		}
		lt := "bvult"
		if l.sort.signed {
			lt = "bvslt"
		}
		body := fmt.Sprintf("(ite (%s %s %s) (or (let (%s) %s) (%s (bvadd %s %s)%s)) false)", lt, k, l.hi, strings.Join(binds, " "), t.letIn(top, goal), fn, k, bvLit(1, l.sort), args)
		body = goNest{on: true, mark: top}.within(t, l.mark, body)
		t.defs = append(t.defs, fmt.Sprintf("(define-fun-rec %s ((%s %s)%s) Bool %s)", fn, k, l.sort.smt(), params.String(), body))
		goal = fmt.Sprintf("(%s %s%s)", fn, l.lo, args)
	}
	if last == 1 && len(chain) > 1 {
		// The outermost index is in range where the goal holds: said first,
		// the solver asked of an index outside the range sees that the goal
		// fails there, rather than unfold the inner loops at it, whose bounds
		// are unknown there.
		l := chain[0]
		lt, le := "bvult", "bvule"
		if l.sort.signed {
			lt, le = "bvslt", "bvsle"
		}
		goal = and(fmt.Sprintf("(%s %s %s)", le, l.lo, l.at), fmt.Sprintf("(%s %s %s)", lt, l.at, l.hi), goal)
	}
	return goal, nil
}

// eval evaluates the model at each input with z3, a few at once.
//
// An input fixes every parameter, so each check is a matter of evaluating
// terms: a parameter is defined as its value, not asserted equal to it, and
// byte_at as the byte the string has there, so that what the model computes
// of the input is worked out by the solver's simplifier, unfolding a recursive
// function on values, not searched for. Where nothing is asserted either, there
// is nothing to search for, and most of the time goes to reading the model: such
// inputs are put many to a z3, each in a push and a pop (see evalTogether). With
// an assertion that is far slower than a script for each: the solver works
// incrementally there, and unfolds a recursive function one level for each
// search, as many as a string of the input is long for each element of it read.
//
// What a loop is, is said with quantifiers over its index (see goFor), so each
// input also has them instantiated at every index up to the longest string it
// holds, which they then need not be to be evaluated; and an obligation in a
// loop is broken when it is at some index, which is asked on its own.
func (m *goModelOf) eval(z3 string, cases [][]rt.Value) ([]GoOutcome, error) {
	var asked, sorts []string
	var inLoop []goFail
	for _, fl := range m.fails {
		if fl.inLoop {
			inLoop = append(inLoop, fl)
			continue
		}
		asked, sorts = append(asked, fl.sym), append(sorts, "Bool")
	}
	for _, r := range m.results {
		asked, sorts = append(asked, r.term), append(sorts, r.sort.smt())
	}
	if m.deep != "" {
		asked, sorts = append(asked, m.deep), append(sorts, "Bool")
	}
	if len(asked) == 0 {
		asked, sorts = []string{"true"}, []string{"Bool"}
	}
	head := localAsUTC(m.head)
	if m.bytes {
		// Every byte is the string's, which the ties of the first bytes to
		// their characters then say again.
		var kept []string
		for line := range strings.SplitSeq(head, "\n") {
			if namesStrAt(line) {
				continue
			}
			if line == byteAtDecl {
				line = byteAtDef
			}
			kept = append(kept, line)
		}
		head = strings.Join(kept, "\n")
	}
	// After the ties of bytes are taken out, which the definition is not of.
	head = withQuote(head)
	outcomes := make([]GoOutcome, len(cases))
	errs := make([]error, len(cases))
	sem := make(chan struct{}, max(runtime.NumCPU(), 2))
	var wg sync.WaitGroup
	// failed is the first input the solver gave no answer for. One is enough
	// to compare none, so no input after it is asked about, which for a
	// model the solver cannot evaluate would take its steps each time.
	var failed atomic.Int64
	failed.Store(int64(len(cases)))
	for start := 0; start < len(cases); start += casesTogether {
		wg.Go(func() {
			sem <- struct{}{}
			if int64(start) > failed.Load() {
				<-sem
				return
			}
			batch := make([]evalQuestion, min(casesTogether, len(cases)-start))
			for i := range batch {
				batch[i] = m.question(head, cases[start+i], asked, sorts, inLoop)
			}
			done := m.evalTogether(z3, batch)
			<-sem
			for i, q := range batch {
				ci := start + i
				if o, ok := done[i]; ok {
					outcomes[ci] = o
					continue
				}
				wg.Go(func() {
					sem <- struct{}{}
					defer func() { <-sem }()
					if int64(ci) > failed.Load() {
						return
					}
					outcomes[ci], errs[ci] = m.evalOne(z3, q)
					for errs[ci] != nil {
						first := failed.Load()
						if int64(ci) >= first || failed.CompareAndSwap(first, int64(ci)) {
							break
						}
					}
				})
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return outcomes, nil
}

// byteAtOf is byteAtDef with the bytes of each string of the input written
// out: the same function, but one that a loop over an input's bytes reads as
// bit vectors, where the solver would otherwise work out the characters of a
// string at an index it picks, which is slow. It is said as a recursive
// function, though it is none: z3 writes any other out in full in each
// function that calls it, and in each of those, as it reads them.
func byteAtOf(inputs map[string]bool) string {
	if len(inputs) == 0 {
		return byteAtDef
	}
	// One case for each byte of each string, and every other string and
	// index left to the definition: as long as the input.
	body := "((_ int2bv 8) (str.to_code (str.at s (bv2nat i))))"
	for _, v := range slices.Backward(slices.Sorted(maps.Keys(inputs))) {
		lit := stringLit(v)
		for k := len(v) - 1; k >= 0; k-- {
			body = fmt.Sprintf("(ite (and (= i (_ bv%d 64)) (= s %s)) (_ bv%d 8) %s)", k, lit, v[k], body)
		}
	}
	return "(define-fun-rec byte_at ((s String) (i (_ BitVec 64))) (_ BitVec 8) " + body + ")"
}

// byteAtDecl declares byte_at, which a proof knows only some bytes of (see
// tieBytes); byteAtDef defines it as what a string has at the index, for an
// input known.
const (
	byteAtDecl = "(declare-fun byte_at (String (_ BitVec 64)) (_ BitVec 8))"
	byteAtDef  = "(define-fun byte_at ((s String) (i (_ BitVec 64))) (_ BitVec 8) ((_ int2bv 8) (str.to_code (str.at s (bv2nat i)))))"
)

// evalQuestion is what z3 is asked to evaluate the model at the input c.
type evalQuestion struct {
	c      []rt.Value
	script string
	// asked are the terms whose values say the outcome, and terms those and
	// then ats, terms that say an obligation is broken at an index.
	asked, terms []string
	ats          []evalAt
	// checks are the obligations asked of the solver, each under what it is
	// asked under.
	checks []evalCheck
	// tupled says that the terms are asked as one value.
	tupled bool
}

type (
	evalAt    struct{ sym, term string }
	evalCheck struct{ sym, assuming string }
)

// question is what evaluates the model at the input c, which head, the model,
// is given as definitions of its parameters; sorts are the sorts of the terms
// asked.
func (m *goModelOf) question(head string, c []rt.Value, asked, sorts []string, inLoop []goFail) evalQuestion {
	var b strings.Builder
	longest, upto, listLen := 0, 0, 0
	var asserted []string
	var inputs map[string]bool
	for i, p := range m.params {
		v := smtGoValue(c[i], m.f.Params[i].Type, p.sort)
		if str, ok := c[i].(*rt.String); ok && m.f.Params[i].Type.Kind == goreader.String {
			if inputs == nil {
				inputs = map[string]bool{}
			}
			inputs[str.Val] = true
		}
		decl := fmt.Sprintf("(declare-const %s %s)", p.term, p.sort.smt())
		if strings.Contains(head, decl+"\n") {
			head = strings.Replace(head, decl+"\n", fmt.Sprintf("(define-fun %s () %s %s)\n", p.term, p.sort.smt(), v), 1)
		} else {
			asserted = append(asserted, fmt.Sprintf("(assert (= %s %s))\n", p.term, v))
		}
		longest = max(longest, longestString(c[i]))
		listLen = max(listLen, longestList(c[i]))
		upto = max(upto, smallInt(c[i]))
	}
	if strings.Contains(head, byteAtDef+"\n") {
		head = strings.Replace(head, byteAtDef+"\n", byteAtOf(inputs)+"\n", 1)
	}
	b.WriteString(head)
	for _, a := range asserted {
		b.WriteString(a)
	}
	for _, l := range m.loops {
		if l.strs {
			b.WriteString(l.instances(max(listLen, upto)))
			continue
		}
		for k := 0; k <= longest; k++ {
			b.WriteString(l.instance(k))
		}
	}
	// What the input asks besides: in a fold, an obligation at each index up
	// to the longest string or slice of the input, evaluated in the model,
	// since everything it rests on is fixed there; and the obligations in a
	// loop, asked of the solver, each under what it is asked under.
	var ats []evalAt
	var checks []evalCheck
	terms, termSorts := slices.Clone(asked), slices.Clone(sorts)
	for _, fl := range inLoop {
		if fl.at == "" {
			checks = append(checks, evalCheck{fl.sym, fl.sym})
			continue
		}
		// A fold is worked out at an index given far more readily than at
		// one the solver picks: each index up to the longest string or slice
		// of the input, or up to a small integer of it, which may bound a
		// loop, is evaluated, and the solver is asked of the rest. The
		// indexes evaluated are 0 up to the last, which the solver is told as
		// a range: a disjunction of every one, it would look for an index
		// among them by unfolding the fold at each.
		last := ""
		for k := 0; k <= max(longest, upto); k++ {
			if K, ok := fl.loop.index(k); ok {
				term := fmt.Sprintf("(%s %s)", fl.at, K)
				ats = append(ats, evalAt{fl.sym, term})
				terms, termSorts = append(terms, term), append(termSorts, "Bool")
				last = K
			}
		}
		outside := "true"
		if last != "" {
			le := "bvule"
			if fl.loop.sort.signed {
				le = "bvsle"
			}
			zero, _ := fl.loop.index(0)
			outside = not(fmt.Sprintf("(and (%s %s %s) (%s %s %s))", le, zero, fl.loop.at, le, fl.loop.at, last))
		}
		checks = append(checks, evalCheck{fl.sym, fl.sym + " " + outside})
	}
	// Every term is asked as one value, a tuple of them, which z3 evaluates
	// sharing what they have in common: asked one by one, each is evaluated
	// from the start, and a fold asked at every index is unfolded from its
	// first index again at each, as the result is. A script of bit vectors
	// alone has a logic with no datatypes, and nothing of the kind to share:
	// its terms are asked one by one.
	tupled := strings.Contains(head, "(set-logic ALL)\n")
	if tupled {
		fields := make([]string, len(termSorts))
		for i, so := range termSorts {
			fields[i] = fmt.Sprintf("(%s_%d %s)", askedTuple, i, so)
		}
		fmt.Fprintf(&b, "(declare-datatypes ((%s 0)) (((%s %s))))\n", askedTuple, askedTuple, strings.Join(fields, " "))
		fmt.Fprintf(&b, "(check-sat)\n(get-value ((%s %s)))\n", askedTuple, strings.Join(terms, " "))
	} else {
		fmt.Fprintf(&b, "(check-sat)\n(get-value (%s))\n", strings.Join(terms, " "))
	}
	for _, ch := range checks {
		fmt.Fprintf(&b, "(check-sat-assuming (%s))\n", ch.assuming)
	}
	return evalQuestion{c: c, script: withoutUnused(b.String()), asked: asked, terms: terms, ats: ats, checks: checks, tupled: tupled}
}

// evalOne evaluates the model at the input of q, in a z3 of its own.
func (m *goModelOf) evalOne(z3 string, q evalQuestion) (GoOutcome, error) {
	limit := m.evalLimit.atLeast(evalSteps)
	ctx, cancel := limit.within(context.Background())
	defer cancel()
	var out bytes.Buffer
	runErr := runSolver(ctx, z3, &out, q.script, limit.args(q.script)...)
	if ctx.Err() != nil {
		return GoOutcome{}, limit.stillRunning()
	}
	if err := endedEarly(runErr); err != nil {
		return GoOutcome{}, err
	}
	answers := readSexps(out.String())
	if o, ok := m.answered(q, answers); ok {
		return o, nil
	}
	if len(answers) > 0 && answers[0].isAtom() && answers[0].atom == "unknown" {
		return GoOutcome{}, fmt.Errorf("error: z3 did not evaluate the model of %s in %d steps on %s", m.f.Qualified, limit.steps(q.script), goArgs(m.f, q.c))
	}
	if runErr == nil {
		runErr = fmt.Errorf("it answered %d of the %d questions of the input %s", len(answers), 2+len(q.checks), goArgs(m.f, q.c))
	}
	return GoOutcome{}, fmt.Errorf("error: z3 could not evaluate the model of %s: %v\n%s", m.f.Qualified, runErr, firstLines(strings.TrimSpace(out.String()), 5))
}

// casesTogether is how many inputs one z3 is given. It is the same on every
// machine, so that each z3 is asked the same whatever runs beside it.
const casesTogether = 25

// evalMark is the line z3 writes between the answers of two inputs.
const evalMark = "whisker_next_input"

// evalTogether evaluates the model at the inputs of qs in one z3, which reads
// what their scripts start with alike, most of the model, once. It answers the
// outcomes by their place in qs. One that is missing says nothing: that input
// is to be evaluated on its own, as is every one when a script asserts
// something, or asks the solver something (see eval).
func (m *goModelOf) evalTogether(z3 string, qs []evalQuestion) map[int]GoOutcome {
	if len(qs) < 2 {
		return nil
	}
	forms := make([][]string, len(qs))
	for i, q := range qs {
		if len(q.checks) > 0 {
			return nil
		}
		forms[i] = topForms(q.script)
	}
	shared := 0
	for ; shared < len(forms[0]); shared++ {
		if slices.ContainsFunc(forms, func(f []string) bool { return shared >= len(f) || f[shared] != forms[0][shared] }) {
			break
		}
	}
	var b strings.Builder
	for _, f := range forms[0][:shared] {
		if strings.HasPrefix(f, "(assert ") {
			return nil
		}
		b.WriteString(f)
	}
	for _, own := range forms {
		b.WriteString("\n(push 1)\n")
		for _, f := range own[shared:] {
			// An option or a logic is set before anything is pushed, and z3
			// need not forget the body of a recursive function at a pop.
			if strings.HasPrefix(f, "(assert ") || strings.HasPrefix(f, "(set-") || strings.HasPrefix(f, "(define-fun-rec ") || strings.HasPrefix(f, "(define-funs-rec ") {
				return nil
			}
			b.WriteString(f)
		}
		b.WriteString("\n(echo \"" + evalMark + "\")\n(pop 1)\n")
	}
	limit := m.evalLimit.atLeast(evalSteps)
	ctx, cancel := limit.within(context.Background())
	defer cancel()
	var out bytes.Buffer
	runErr := runSolver(ctx, z3, &out, b.String(), limit.args(b.String())...)
	if runErr != nil || ctx.Err() != nil {
		return nil
	}
	text := out.String()
	answers := strings.Split(text, "\n"+evalMark+"\n")
	if len(answers) != len(qs)+1 || strings.Contains(text, "(error ") {
		return nil
	}
	done := map[int]GoOutcome{}
	for i, q := range qs {
		if o, ok := m.answered(q, readSexps(answers[i])); ok {
			done[i] = o
		}
	}
	return done
}

// answered reads the outcome of the input of q from what z3 answered. ok is
// false when it did not answer all it was asked.
func (m *goModelOf) answered(q evalQuestion, answers []sexp) (o GoOutcome, ok bool) {
	if len(answers) < 2+len(q.checks) || !answers[0].isAtom() || answers[0].atom != "sat" {
		return GoOutcome{}, false
	}
	// The values of the terms asked by name, then those at an index, in
	// order.
	var got []sexp
	if q.tupled {
		if len(answers[1].list) != 1 || len(answers[1].list[0].list) != 2 {
			return GoOutcome{}, false
		}
		tuple := expandLets(answers[1].list[0].list[1])
		if len(tuple.list) != len(q.terms)+1 || !tuple.list[0].isAtom() || tuple.list[0].atom != askedTuple {
			return GoOutcome{}, false
		}
		got = tuple.list[1:]
	} else {
		for _, pair := range answers[1].list {
			if len(pair.list) != 2 {
				return GoOutcome{}, false
			}
			got = append(got, pair.list[1])
		}
	}
	if len(got) != len(q.terms) {
		return GoOutcome{}, false
	}
	values := map[string]sexp{}
	for i, term := range q.asked {
		values[term] = got[i]
	}
	broken := map[string]bool{}
	for j, a := range q.ats {
		switch v := got[len(q.asked)+j]; {
		case v.isAtom() && v.atom == "true":
			broken[a.sym] = true
		case v.isAtom() && v.atom == "false":
		default:
			return GoOutcome{}, false
		}
	}
	for j, ch := range q.checks {
		switch a := answers[2+j]; {
		case a.isAtom() && a.atom == "sat":
			broken[ch.sym] = true
		case a.isAtom() && a.atom == "unsat":
		default:
			return GoOutcome{}, false
		}
	}
	return m.outcome(values, broken), true
}

// askedTuple is the datatype, and its constructor, of the tuple of the terms
// the evaluation of a model asks: a name no translation gives a symbol.
const askedTuple = "whisker_asked"

// firstLines is the first n lines of s.
func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

// outcome reads what the model does on one input from the values z3 gave its
// symbols: the first obligation broken is the panic a run stops with;
// otherwise it returns its results. One in a loop is broken at some index,
// not knowing which comes first, so a limit of the model broken in a loop
// gives way to a panic broken in a loop, which Go may reach past the limit.
// Where Go panics at the limit instead, or the panic is worked out from what
// the model does not know past it, the comparison may report a difference
// the model has by design: a false alarm, never a false agreement.
func (m *goModelOf) outcome(values map[string]sexp, broken map[string]bool) GoOutcome {
	if v, ok := values[m.deep]; m.deep != "" && (!ok || !v.isAtom() || v.atom != "false") {
		return GoOutcome{Deep: true}
	}
	limited := false
	for _, fl := range m.fails {
		if v, ok := values[fl.sym]; broken[fl.sym] || ok && v.isAtom() && v.atom == "true" {
			switch {
			case fl.limit && fl.inLoop:
				limited = true
				continue
			case fl.limit, limited && !fl.inLoop:
				return GoOutcome{Limit: true}
			}
			return GoOutcome{Panic: fl.kind, Message: "it breaks: " + fl.desc}
		}
	}
	if limited {
		return GoOutcome{Limit: true}
	}
	var o GoOutcome
	named := sentinelsOf(m.f)
	for i, r := range m.results {
		o.Results = append(o.Results, modelToken(values[r.term], m.f.Results[i].Type, r.sort, named))
	}
	return o
}

// smtValue writes an input value as a term of the sort.
func smtValue(v rt.Value, s sort) string {
	switch v := v.(type) {
	case *rt.Bool:
		return strconv.FormatBool(v.Val)
	case *rt.Int:
		return bvLit(v.Val, s)
	case *rt.UInt:
		return bvLit(int64(v.Val), s)
	}
	return v.String()
}
