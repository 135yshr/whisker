// Package leandiff holds the Lean model `export lean` writes to the program it
// was written from: each definition is evaluated in Lean, and what it was
// written from (a Whisker function, or a Go function of the user's module)
// run compiled, on the same generated inputs, and the two must agree. A proof
// is about the model, so a model that differs from the program proves
// something the program does not do; `prove` compares before it asks for a
// proof.
//
// The inputs are those `verify` holds its model of a Go function to Go on (see
// verify.DiffGo): the edges of each type first, each argument at its own
// edge, then values drawn from a seed. An input the function's own requires
// refuses is not one it is given, and is not compared; neither is one on
// which the program stops on an ensures, which the model does not state, or
// while it works out the function's own requires, nor one on which it stops
// for want of stack. Where the program stops on a defect, a Go panic or the
// requires of a function called, the model must give `.error` of the same
// kind. A definition
// that Lean does not evaluate on an input in the time it is given is not
// passed. A definition that takes or gives a type the comparison does not
// draw or read yet is left out, and the report says why.
package leandiff

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/leanprove"
	"github.com/135yshr/whisker/pkg/types"
	"github.com/135yshr/whisker/pkg/verify"
	"github.com/135yshr/whisker/runtime/rt"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// InputTimeout is how long Lean is given to evaluate a definition on one
// input, far more than one that Go does within its steps takes, and StartTimeout how long it is given to take the definitions before
// it evaluates the first: as long as prove gives it to check a file.
const (
	InputTimeout = 5 * time.Minute
	StartTimeout = 10 * time.Minute
)

// maxShrinkRounds bounds how many times an input that differs is made
// smaller, and maxCandidates how many smaller ones of each argument are tried
// each time, so that one argument with many does not keep the next from
// being made smaller: each time is a run of Go and of Lean.
const (
	maxShrinkRounds = 100
	maxCandidates   = 64
)

// Run runs what a definition was written from, compiled, on each of cases,
// one value per parameter, and answers what each run came to.
type Run func(d *leanexport.Def, cases [][]rt.Value) ([]Outcome, error)

// Outcome is what one run of the program came to.
type Outcome struct {
	// Value is what it returned, as a token (see value.go).
	Value string
	// Stopped says that it stopped on a defect or a Go panic, of Kind, as a
	// Lean model names the kind ("" when it is none of those), saying
	// Message.
	Stopped       bool
	Kind, Message string
	// Skip, when set, says why the input is not compared: the function's
	// requires refuses it, or the program stopped on a contract the model does
	// not state or for want of stack.
	Skip string
	// Fail, when set, says why the run cannot be compared at all, as one that
	// did not end in time: the comparison fails.
	Fail string
}

// The reasons an input is not compared, as a report counts them.
const (
	SkipRefused  = "refused by its requires"
	SkipContract = "stopped on a contract"
	SkipStack    = "ran out of stack in Go"
	SkipSpare    = "sliced a []rune past its length, where Go had room and the model gives .error .index"
)

// SkipSlow is the reason an input is not compared on which the program made all
// the steps it has: one on which it calls itself far deeper than any test
// would, in a call Go makes a loop of, does not end for years.
var SkipSlow = fmt.Sprintf("did not end in Go within %d steps", rttesting.CallSteps)

// Config is what Compare compares.
type Config struct {
	// File is the exported file, and Defs its definitions (see
	// leanexport.Result).
	File *leanprove.File
	Defs []leanexport.Def
	// Probe is leanexport.Result.Probe, read as File is: nil when there is
	// none.
	Probe *leanprove.File
	// Seed and Count are the seed the inputs are drawn from and how many are
	// drawn for each definition.
	Seed  uint64
	Count int
	// Run runs the program, and Eval Lean.
	Run  Run
	Eval Eval
	// PerInput is how long Lean is given for one input: InputTimeout when it
	// is zero. Start is how long it is given to take the definitions:
	// StartTimeout when it is zero.
	PerInput, Start time.Duration
}

// Report is what Compare found.
type Report struct {
	Seed uint64
	// PerInput is how long Lean was given for one input.
	PerInput time.Duration
	// Defs are the definitions compared, in the order of the file, up to the
	// first one Lean did not evaluate in time.
	Defs []DefReport
}

// DefReport is what became of one definition.
type DefReport struct {
	Def *leanexport.Def
	// Inputs is how many inputs were drawn, and Compared how many of them
	// were compared; Skipped counts the rest by why.
	Inputs, Compared int
	Skipped          map[string]int
	// Difference is the smallest input found on which the two differ.
	Difference *Difference
	// Stuck is the input Lean did not evaluate in time, when it did not;
	// ShrinkStuck the one it did not while Difference was made smaller.
	Stuck, ShrinkStuck string
	// Left, when set, says why the definition is not compared at all: it
	// takes or gives a type the comparison does not draw or read yet.
	Left string
}

// Difference is an input on which the program and the model differ: the
// input, as `x = 11, y = 2`, and what each did on it.
type Difference struct {
	Input, Go, Lean string
}

// Failed reports whether a definition differs from the program, or was not
// evaluated in time.
func (r *Report) Failed() bool {
	return slices.ContainsFunc(r.Defs, func(d DefReport) bool { return d.Difference != nil || d.Stuck != "" })
}

// Problems are the lines that say what failed: `differs from Go: lib.Clamp
// (lib/clamp.go:4) on x = 11: Go returns 110, Lean returns 11 (seed 5)`.
func (r *Report) Problems() []string {
	var out []string
	for _, d := range r.Defs {
		if d.Difference != nil {
			out = append(out, fmt.Sprintf("differs from Go: %s on %s: Go %s, Lean %s (seed %d)",
				where(d.Def), d.Difference.Input, d.Difference.Go, d.Difference.Lean, r.Seed))
		}
		if d.ShrinkStuck != "" {
			out = append(out, fmt.Sprintf("not evaluated by Lean: %s on %s did not end within %s while the difference was made smaller, so it is not compared with Go (seed %d)",
				where(d.Def), d.ShrinkStuck, r.PerInput, r.Seed))
		}
		if d.Stuck != "" {
			out = append(out, fmt.Sprintf("not evaluated by Lean: %s on %s did not end within %s, so it is not compared with Go (seed %d)",
				where(d.Def), d.Stuck, r.PerInput, r.Seed))
		}
	}
	return out
}

// Summary says how many inputs each definition was compared on: `compared
// with Go: half on 100 inputs, lib.Clamp on 60 of 100 inputs (40 refused by
// its requires) (seed 5)`, or `compared with Go: no definition (seed 5)` when
// every one was left out.
func (r *Report) Summary() string {
	var parts []string
	for _, d := range r.Defs {
		if d.Left == "" {
			parts = append(parts, d.Def.Name+" on "+d.counted())
		}
	}
	if len(parts) == 0 {
		parts = []string{"no definition"}
	}
	return fmt.Sprintf("compared with Go: %s (seed %d)", strings.Join(parts, ", "), r.Seed)
}

// LeftOut are the lines that say which definitions were not compared, and
// why: `not compared with Go: shift (shift.wsk:6), as its parameter p is of
// the type Point, which the comparison does not draw yet`.
func (r *Report) LeftOut() []string {
	var out []string
	for _, d := range r.Defs {
		if d.Left != "" {
			out = append(out, fmt.Sprintf("not compared with Go: %s, as %s", where(d.Def), d.Left))
		}
	}
	return out
}

// counted says how many inputs a definition was compared on.
func (d DefReport) counted() string {
	if d.Compared == d.Inputs {
		return plural(d.Compared, "input")
	}
	var why []string
	for _, k := range []string{SkipRefused, SkipContract, SkipStack, SkipSlow, SkipSpare} {
		if n := d.Skipped[k]; n > 0 {
			why = append(why, fmt.Sprintf("%d %s", n, k))
		}
	}
	return fmt.Sprintf("%d of %s (%s)", d.Compared, plural(d.Inputs, "input"), strings.Join(why, ", "))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// where names a definition and where it is: lib.Clamp (lib/clamp.go:4), or
// clamp (clamp.wsk:3).
func where(d *leanexport.Def) string {
	switch {
	case d.Go != nil:
		return fmt.Sprintf("%s (%s)", d.Go.Qualified, d.Go.At)
	case d.Func != nil:
		return fmt.Sprintf("%s (%s:%d)", d.Func.Name, d.Func.Token.Pos.File, d.Func.Token.Pos.Line)
	}
	return d.Name
}

// target is a definition being compared.
type target struct {
	def   *leanexport.Def
	gens  []rttesting.Gen
	cases [][]rt.Value
	got   []Outcome
	// at is the index of its report in the Report's Defs.
	at  int
	rep *DefReport
}

// Compare compares each definition with the program it was written from, but
// those that take or give a type no input can be drawn of or that cannot be
// read, which it leaves out with why. The error is a comparison that could not
// be made: a program that could not be run, a Lean that did not take the
// definitions or stopped, or a definition every input of which was left out.
func Compare(ctx context.Context, c Config) (*Report, error) {
	if c.PerInput == 0 {
		c.PerInput = InputTimeout
	}
	if c.Start == 0 {
		c.Start = StartTimeout
	}
	rep := &Report{Seed: c.Seed, PerInput: c.PerInput}
	var targets []*target
	for i := range c.Defs {
		d := &c.Defs[i]
		gens, left := gensOf(d)
		if left != "" {
			rep.Defs = append(rep.Defs, DefReport{Def: d, Left: left})
			continue
		}
		n := c.Count
		if len(gens) == 0 {
			// Every input of a function of no parameters is the same.
			n = 1
		}
		t := &target{def: d, gens: gens, cases: verify.DrawInputs(gens, c.Seed, n)}
		var err error
		if t.got, err = c.Run(d, t.cases); err != nil {
			return nil, err
		}
		if len(t.got) != len(t.cases) {
			return nil, fmt.Errorf("%s: the program answered %d of %d inputs", where(d), len(t.got), len(t.cases))
		}
		for i, o := range t.got {
			if o.Fail != "" {
				return nil, fmt.Errorf("%s cannot be compared with Go: on %s, %s", where(d), showArgs(d, t.cases[i]), o.Fail)
			}
		}
		rep.Defs = append(rep.Defs, DefReport{Def: d, Inputs: len(t.cases), Skipped: map[string]int{}})
		t.at = len(rep.Defs) - 1
		targets = append(targets, t)
	}

	// One file evaluates every input of every definition that is compared.
	var evals []evaluation
	var owners []*target
	var indexes []int
	for _, t := range targets {
		t.rep = &rep.Defs[t.at]
		for i, o := range t.got {
			if o.Skip == "" {
				evals = append(evals, evaluation{def: t.def, args: t.cases[i]})
				owners, indexes = append(owners, t), append(indexes, i)
			}
		}
	}
	results, stuck, err := c.evaluate(ctx, evals)
	if err != nil {
		return nil, err
	}
	var outcomes []Outcome
	for e := range evals {
		outcomes = append(outcomes, owners[e].got[indexes[e]])
	}
	spare, err := c.spare(ctx, evals, outcomes, results)
	if err != nil {
		return nil, err
	}

	for _, t := range targets {
		first := -1
		for _, o := range t.got {
			if o.Skip != "" {
				t.rep.Skipped[o.Skip]++
			}
		}
		for e := range evals {
			if owners[e] != t {
				continue
			}
			if stuck >= 0 && e >= stuck {
				if e == stuck {
					t.rep.Stuck = showArgs(t.def, t.cases[indexes[e]])
				}
				break
			}
			if spare[e] {
				t.rep.Skipped[SkipSpare]++
				continue
			}
			t.rep.Compared++
			if first < 0 && !agree(t.got[indexes[e]], results[e]) {
				first = indexes[e]
			}
		}
		if t.rep.Stuck != "" {
			rep.Defs = rep.Defs[:t.at+1]
			return rep, nil
		}
		if t.rep.Compared == 0 {
			return nil, fmt.Errorf("%s cannot be compared with Go: none of its %s was compared (%s)", where(t.def), plural(t.rep.Inputs, "input"), t.rep.counted())
		}
		if first >= 0 {
			if t.rep.Difference, t.rep.ShrinkStuck, err = c.shrink(ctx, t, t.cases[first]); err != nil {
				return nil, err
			}
		}
	}
	return rep, nil
}

// spare answers which of the evals are left out as Go sliced a []rune past its
// length, into room it had: Go returned, the model gave .error .index, and the
// probe (see leanexport.Result.Probe) gives .error .shift, so the .error was
// that of such a slice and of nothing else. got and results are what Go and the
// model did on them, up to the last one Lean evaluated.
func (c Config) spare(ctx context.Context, evals []evaluation, got []Outcome, results []leanResult) (map[int]bool, error) {
	if c.Probe == nil {
		return nil, nil
	}
	var asked []evaluation
	var at []int
	for e, r := range results {
		if r.err == "index" && !got[e].Stopped {
			asked, at = append(asked, evals[e]), append(at, e)
		}
	}
	probe := c
	probe.File = c.Probe
	probed, _, err := probe.evaluate(ctx, asked)
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for i, r := range probed {
		if r.err == "shift" {
			out[at[i]] = true
		}
	}
	return out, nil
}

// leanResult is what Lean gave on one input: a value, or .error of a kind.
type leanResult struct {
	value value
	err   string
}

func (r leanResult) String() string {
	if r.err != "" {
		return "gives .error ." + r.err
	}
	return "returns " + r.value.show()
}

// evaluate evaluates evals in Lean, and answers the result of each, up to
// stuck, the one Lean did not evaluate in time, -1 when it did them all.
func (c Config) evaluate(ctx context.Context, evals []evaluation) (results []leanResult, stuck int, err error) {
	if len(evals) == 0 {
		return nil, -1, nil
	}
	src, err := leanFile(c.File, c.Defs, evals)
	if err != nil {
		return nil, -1, err
	}
	ev, err := c.Eval(ctx, src, Limits{Start: c.Start, PerInput: c.PerInput})
	if err != nil {
		if n := len(ev.Lines); n > 0 && n <= len(evals) {
			e := evals[n-1]
			return nil, -1, fmt.Errorf("lean did not finish evaluating %s on %s: %w", where(e.def), showArgs(e.def, e.args), err)
		}
		return nil, -1, fmt.Errorf("lean could not be run to evaluate the definitions: %w", err)
	}
	if ev.NotStarted {
		var names []string
		for _, e := range evals {
			if !slices.Contains(names, where(e.def)) {
				names = append(names, where(e.def))
			}
		}
		return nil, -1, fmt.Errorf("lean did not take the definitions within %s, so it evaluated none of %s", c.Start, strings.Join(names, ", "))
	}
	lines := ev.Lines
	if len(lines) == 0 || lines[0] != startLine {
		return nil, -1, fmt.Errorf("lean did not take the definitions to evaluate them:\n%s", leanErrors(ev.Output))
	}
	for _, line := range lines[1:] {
		num, payload, _ := strings.Cut(line, "\t")
		if num != strconv.Itoa(len(results)) {
			return nil, -1, fmt.Errorf("lean wrote %q where the result of input %d was due", line, len(results))
		}
		r, perr := readLeanResult(evals[len(results)].def, payload)
		if perr != nil {
			return nil, -1, fmt.Errorf("lean gave what cannot be read for %s: %q: %w", evals[len(results)].def.Name, payload, perr)
		}
		results = append(results, r)
	}
	switch {
	case ev.Stuck:
		return results, len(results), nil
	case len(results) < len(evals):
		e := evals[len(results)]
		return nil, -1, fmt.Errorf("lean stopped evaluating %s on %s (status %d):\n%s", where(e.def), showArgs(e.def, e.args), ev.Status, leanErrors(ev.Output))
	}
	return results, -1, nil
}

// leanErrors is what Lean said that is not a warning: its errors, or the last
// lines it printed when none is marked one.
func leanErrors(out string) string {
	var errs []string
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for _, l := range lines {
		if strings.Contains(l, "error") {
			errs = append(errs, l)
		}
	}
	if len(errs) == 0 {
		errs = lines[max(len(lines)-5, 0):]
	}
	if len(errs) > 10 {
		errs = append(errs[:10], fmt.Sprintf("... and %d more", len(errs)-10))
	}
	return strings.Join(errs, "\n")
}

// readLeanResult reads what the #eval line of a definition wrote.
func readLeanResult(d *leanexport.Def, payload string) (leanResult, error) {
	if d.Except {
		if kind, ok := strings.CutPrefix(payload, "error "); ok {
			return leanResult{err: kind[strings.LastIndex(kind, ".")+1:]}, nil
		}
		tok, ok := strings.CutPrefix(payload, "ok ")
		if !ok {
			return leanResult{}, errors.New("it is neither ok nor error")
		}
		payload = tok
	}
	v, err := parseValue(payload)
	return leanResult{value: v}, err
}

// agree says whether a run and Lean came to the same thing: the same value,
// or a defect of the same kind.
func agree(o Outcome, r leanResult) bool {
	if o.Stopped || r.err != "" {
		return o.Stopped && r.err != "" && o.Kind == r.err
	}
	v, err := parseValue(o.Value)
	return err == nil && v.equal(r.value)
}

// showOutcome says what a run came to, as a report says it after "Go".
func showOutcome(o Outcome) string {
	msg := strings.TrimPrefix(o.Message, "error: ")
	switch {
	case o.Stopped && o.Kind != "":
		return fmt.Sprintf("stops with .%s (%s)", o.Kind, msg)
	case o.Stopped:
		return fmt.Sprintf("stops (%s)", msg)
	}
	v, err := parseValue(o.Value)
	if err != nil {
		return "returns " + o.Value
	}
	return "returns " + v.show()
}

// shrink makes an input on which t differs as small as it still differs on, a
// round at a time: each round, the inputs one argument smaller are run in Go
// and evaluated in Lean together, and the first that still differs is kept.
// stuck is the first input smaller Lean did not evaluate in time: shrinking
// goes on from one before it that still differs, stops there when none does,
// and it is reported either way.
func (c Config) shrink(ctx context.Context, t *target, args []rt.Value) (d *Difference, stuck string, err error) {
	cur := args
	for range maxShrinkRounds {
		var cands [][]rt.Value
		for j := range cur {
			for i, s := range t.gens[j].Shrink(cur[j]) {
				if i == maxCandidates {
					break
				}
				next := slices.Clone(cur)
				next[j] = s
				cands = append(cands, next)
			}
		}
		if len(cands) == 0 {
			break
		}
		var got []Outcome
		if got, err = c.Run(t.def, cands); err != nil {
			return nil, "", err
		}
		var evals []evaluation
		var kept []int
		for i, o := range got {
			if i < len(cands) && o.Skip == "" && o.Fail == "" {
				evals = append(evals, evaluation{def: t.def, args: cands[i]})
				kept = append(kept, i)
			}
		}
		var results []leanResult
		var hung int
		if results, hung, err = c.evaluate(ctx, evals); err != nil {
			return nil, "", err
		}
		var outcomes []Outcome
		for e := range results {
			outcomes = append(outcomes, got[kept[e]])
		}
		var spare map[int]bool
		if spare, err = c.spare(ctx, evals[:len(results)], outcomes, results); err != nil {
			return nil, "", err
		}
		found := false
		for e, r := range results {
			if !spare[e] && !agree(got[kept[e]], r) {
				cur, found = cands[kept[e]], true
				break
			}
		}
		// A hang is reported whether or not one before it still differs;
		// the first is kept.
		if hung >= 0 && stuck == "" {
			stuck = showArgs(t.def, evals[hung].args)
		}
		if !found {
			break
		}
	}
	got, err := c.Run(t.def, [][]rt.Value{cur})
	if err != nil {
		return nil, "", err
	}
	results, hung, err := c.evaluate(ctx, []evaluation{{def: t.def, args: cur}})
	if err != nil {
		return nil, "", err
	}
	if hung >= 0 {
		return nil, "", fmt.Errorf("%s differs from Go on %s, which Lean did not evaluate again within %s", where(t.def), showArgs(t.def, cur), c.PerInput)
	}
	if len(got) != 1 || got[0].Skip != "" || got[0].Fail != "" || len(results) != 1 {
		return nil, "", fmt.Errorf("%s differs from Go on %s, which could not be run again", where(t.def), showArgs(t.def, cur))
	}
	return &Difference{Input: showArgs(t.def, cur), Go: showOutcome(got[0]), Lean: results[0].String()}, stuck, nil
}

// showArgs writes an input as a report shows it: `x = 11, s = "ab"`, a Go
// function's as verify shows it.
func showArgs(d *leanexport.Def, args []rt.Value) string {
	if d.Go != nil {
		return verify.GoArgs(d.Go, args)
	}
	parts := make([]string, len(args))
	for i, a := range args {
		shown := rttesting.EncodeValue(a)
		if v, err := parseValue(shown); err == nil {
			shown = v.show()
		}
		parts[i] = d.Params[i].Name + " = " + shown
	}
	if len(parts) == 0 {
		return "no arguments"
	}
	return strings.Join(parts, ", ")
}

// gensOf are the generators of a definition's parameters: a Go function's as
// verify draws them, a Whisker function's as a prop_ function's are. left,
// when set, says why the definition is not compared instead: a parameter no
// input is drawn of, or a result that is not read back.
func gensOf(d *leanexport.Def) (gens []rttesting.Gen, left string) {
	gens = make([]rttesting.Gen, len(d.Params))
	for i, p := range d.Params {
		notDrawn := fmt.Sprintf("its parameter %s is of the type %s, which the comparison does not draw yet", p.Name, paramType(d, p))
		if p.Shape.Kind == leanexport.ShapeUnknown {
			return nil, notDrawn
		}
		if d.Go != nil {
			gens[i] = goGen(p.GoType)
			continue
		}
		g, ok := genOf(p.Shape)
		if !ok {
			return nil, notDrawn
		}
		gens[i] = g
	}
	// A Whisker function holds a value of Go's as Go's own, which is not
	// written as a token: a result with one in it is not read.
	read := d.Result.Kind != leanexport.ShapeUnknown
	if read && d.Go == nil {
		_, read = genOf(d.Result)
	}
	if !read {
		return nil, "its result is of " + resultType(d) + ", which the comparison does not read yet"
	}
	return gens, ""
}

// goGen draws the values of a Go parameter's type as verify does, but for an
// int32, a rune, and a slice of them: half of those are the runes where UTF-8
// and the code points have their edges (see rttesting.AnyRuneGen), which
// numbers drawn from all of int32 rarely are.
func goGen(ty goreader.Type) rttesting.Gen {
	isRune := func(t goreader.Type) bool { return t.Kind == goreader.Int && t.Signed && t.Bits == 32 }
	odd := rttesting.AnyRuneGen()
	number := func(v rt.Value) rt.Value {
		if c, ok := v.(*rt.Rune); ok {
			return rt.NewInt(int64(c.Val))
		}
		return v
	}
	g := verify.GoGen(ty)
	switch {
	case isRune(ty):
		base := g.Generate
		g.Generate = func(r *rand.Rand, i int) rt.Value {
			if i%2 == 1 {
				return number(odd.Generate(r, i/2))
			}
			return base(r, i/2)
		}
	case ty.Kind == goreader.SliceKind && isRune(*ty.Elem):
		base := g.Generate
		g.Generate = func(r *rand.Rand, i int) rt.Value {
			if i%2 == 1 {
				items := make([]rt.Value, 1+r.IntN(5))
				for j := range items {
					items[j] = number(odd.Generate(r, i/2+j))
				}
				return rt.NewList(items...)
			}
			return base(r, i/2)
		}
	}
	return g
}

// paramType names the type of a parameter as the program writes it.
func paramType(d *leanexport.Def, p leanexport.DefParam) string {
	if d.Go != nil {
		return p.GoType.Go
	}
	return types.Spell(p.Type)
}

// resultType names the type of a definition's value as the program writes
// it: "the type Point", "the types (int, error)" where a Go function gives
// several, or "no type" where there is none to name.
func resultType(d *leanexport.Def) string {
	switch {
	case d.Go != nil:
		names := make([]string, len(d.Go.Results))
		for i, r := range d.Go.Results {
			names[i] = r.Type.Go
		}
		switch len(names) {
		case 0:
			return "no type"
		case 1:
			return "the type " + names[0]
		}
		return "the types (" + strings.Join(names, ", ") + ")"
	case d.ResultType != nil:
		return "the type " + types.Spell(d.ResultType)
	}
	return "no type"
}

// genOf is the generator of the values of a Whisker type of the shape, as the
// program's own generators draw them. ok is false for a shape that holds a
// struct of Go, which no program's generator makes.
func genOf(s leanexport.Shape) (rttesting.Gen, bool) {
	var decls []rttesting.TypeDecl
	named := map[string]string{}
	var typeName func(s leanexport.Shape) (string, bool)
	fields := func(of []leanexport.ShapeField) ([]rttesting.Field, bool) {
		var out []rttesting.Field
		for _, f := range of {
			t, ok := typeName(f.Shape)
			if !ok {
				return nil, false
			}
			out = append(out, rttesting.Field{Name: f.Source, Type: t})
		}
		return out, true
	}
	typeName = func(s leanexport.Shape) (string, bool) {
		switch s.Kind {
		case leanexport.ShapeInt:
			return "int", true
		case leanexport.ShapeNat:
			return "uint", true
		case leanexport.ShapeBool:
			return "bool", true
		case leanexport.ShapeRune:
			// Any int32: the theorems are of every one, as a Rune from Go
			// may be.
			return "anyrune", true
		case leanexport.ShapeFloat:
			return "float", true
		case leanexport.ShapeBytes:
			return "string", true
		case leanexport.ShapeList:
			el, ok := typeName(s.Elems[0])
			return "list[" + el + "]", ok
		case leanexport.ShapeDict:
			el, ok := typeName(s.Elems[0])
			return "dict[" + el + "]", ok
		case leanexport.ShapeTuple:
			parts := make([]string, len(s.Elems))
			for i, e := range s.Elems {
				p, ok := typeName(e)
				if !ok {
					return "", false
				}
				parts[i] = p
			}
			return "(" + strings.Join(parts, ", ") + ")", true
		case leanexport.ShapeStruct, leanexport.ShapeSum:
			if s.Type == "" {
				return "", false
			}
			if name, ok := named[s.Lean]; ok {
				return name, true
			}
			name := "T" + strconv.Itoa(len(named))
			named[s.Lean] = name
			decl := rttesting.TypeDecl{Name: name, Type: s.Type}
			ok := true
			if s.Kind == leanexport.ShapeStruct {
				decl.Fields, ok = fields(s.Fields)
			}
			for _, v := range s.Variants {
				of, fine := fields(v.Fields)
				ok = ok && fine
				decl.Variants = append(decl.Variants, rttesting.Variant{Name: v.Type, Fields: of})
			}
			decls = append(decls, decl)
			return name, ok
		}
		return "", false
	}
	name, ok := typeName(s)
	if !ok {
		return rttesting.Gen{}, false
	}
	return rttesting.GenOf(decls, name)
}
