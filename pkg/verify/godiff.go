package verify

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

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
}

func (o GoOutcome) String() string {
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
	m, err := modelGo(f)
	if err != nil {
		return nil, err
	}
	gens := make([]rttesting.Gen, len(f.Params))
	for i, p := range f.Params {
		gens[i] = genFor(p.Type)
	}
	r := rttesting.NewRand(seed)
	cases := make([][]rt.Value, count)
	for i := range cases {
		cases[i] = make([]rt.Value, len(gens))
		for j, g := range gens {
			// Each argument starts at its own edge, as a prop_ run does.
			cases[i][j] = g.Generate(r, i+j)
		}
	}
	got, err := run.Run(f, cases)
	if err != nil {
		return nil, err
	}
	want, err := m.eval(z3, cases)
	if err != nil {
		return nil, err
	}
	first := -1
	for i := range cases {
		if !agree(got[i], want[i]) {
			first = i
			break
		}
	}
	if first < 0 {
		return nil, nil
	}

	// One input at a time while shrinking: an input that agrees, or that
	// cannot be run, is not smaller.
	var runErr error
	differs := func(args []rt.Value) *rttesting.Failure {
		g, gErr := run.Run(f, [][]rt.Value{args})
		if gErr != nil {
			runErr = gErr
			return nil
		}
		w, wErr := m.eval(z3, [][]rt.Value{args})
		if wErr != nil {
			runErr = wErr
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
	g, err := run.Run(f, [][]rt.Value{small})
	if err != nil {
		return nil, err
	}
	w, err := m.eval(z3, [][]rt.Value{small})
	if err != nil {
		return nil, err
	}
	return &GoMismatch{
		Func: f, Input: goArgs(f, small), Original: goArgs(f, cases[first]),
		Go: g[0].String(), Model: w[0].String(), Seed: seed, Cases: first + 1,
	}, nil
}

// genFor is the generator of the values of a Go parameter's type.
func genFor(ty goreader.Type) rttesting.Gen {
	if ty.Kind == goreader.Bool {
		return rttesting.BoolGen()
	}
	return rttesting.WidthGen(ty.Bits, ty.Signed)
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
		parts[i] = name + " = " + a.String()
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
	// params, results and fails are symbols of the script: one per
	// parameter, one per result, and one per obligation in the order a run
	// meets them, true where it is broken.
	params  []val
	results []val
	fails   []goFail
}

// goFail is an obligation of a Go function: a run that breaks it panics.
type goFail struct {
	kind, desc, sym string
}

// goPanicKind is the panic each kind of obligation stands for.
var goPanicKind = map[string]string{"divisor": "divide", "shift": "shift", "panic": "panic"}

// modelGo translates f on its own: what verify expands a call of f to, for
// parameters that may be anything.
func modelGo(f *goreader.Func) (*goModelOf, error) {
	t := &translator{
		bodies: map[string]int{}, measure: -1,
		prog: map[string]*ast.FuncStmt{}, pc: "true", assume: -1,
		names: map[string]int{}, applied: map[string]string{},
		used: map[string]bool{"result": true}, active: map[string]bool{},
		declared: map[string]bool{}, constVals: map[string]*val{},
		reading: map[string]bool{},
	}
	m := &goModelOf{f: f}
	for i, p := range f.Params {
		m.params = append(m.params, t.declare(fmt.Sprintf("arg%d", i+1), goSort(p.Type)))
	}
	results, err := t.inlineGo(f, m.params)
	if err != nil {
		if u, ok := err.(*unsupported); ok {
			return nil, &Unsupported{Func: f.Qualified, Reason: u.reason}
		}
		return nil, err
	}
	for i, r := range results {
		m.results = append(m.results, t.define(fmt.Sprintf("res%d", i+1), r))
	}
	for _, p := range t.pendings {
		kind, ok := goPanicKind[p.kind]
		if !ok {
			return nil, fmt.Errorf("error: %s has an obligation of kind %s, which a run of it alone does not meet", f.Qualified, p.kind)
		}
		sym := t.define("fails", val{term: p.goal, sort: boolSort}).term
		m.fails = append(m.fails, goFail{kind: kind, desc: p.desc, sym: sym})
	}
	m.head = t.head(f.Qualified, "its model", nil, nil)
	return m, nil
}

// eval evaluates the model at each input with z3, in one script.
func (m *goModelOf) eval(z3 string, cases [][]rt.Value) ([]GoOutcome, error) {
	var asked []string
	for _, fl := range m.fails {
		asked = append(asked, fl.sym)
	}
	for _, r := range m.results {
		asked = append(asked, r.term)
	}
	if len(asked) == 0 {
		asked = []string{"true"}
	}
	var b strings.Builder
	b.WriteString(m.head)
	for _, c := range cases {
		b.WriteString("(push 1)\n")
		for i, p := range m.params {
			fmt.Fprintf(&b, "(assert (= %s %s))\n", p.term, smtValue(c[i], p.sort))
		}
		fmt.Fprintf(&b, "(check-sat)\n(get-value (%s))\n(pop 1)\n", strings.Join(asked, " "))
	}
	// Every input fixes every parameter, so each check is a matter of
	// evaluating terms; the bound is only for a solver that does not answer.
	timeout := DefaultTimeout + time.Duration(len(cases))*100*time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, z3, "-in")
	cmd.Stdin = strings.NewReader(b.String())
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	answers := readSexps(out.String())
	outcomes := make([]GoOutcome, 0, len(cases))
	for i := 0; i+1 < len(answers) && len(outcomes) < len(cases); i += 2 {
		if !answers[i].isAtom() || answers[i].atom != "sat" {
			break
		}
		values := map[string]sexp{}
		for _, pair := range answers[i+1].list {
			if len(pair.list) == 2 && pair.list[0].isAtom() {
				values[pair.list[0].atom] = pair.list[1]
			}
		}
		outcomes = append(outcomes, m.outcome(values))
	}
	if len(outcomes) != len(cases) {
		if runErr == nil {
			runErr = fmt.Errorf("it answered %d of %d inputs", len(outcomes), len(cases))
		}
		return nil, fmt.Errorf("error: z3 could not evaluate the model of %s: %v\n%s", m.f.Qualified, runErr, strings.TrimSpace(out.String()))
	}
	return outcomes, nil
}

// outcome reads what the model does on one input from the values z3 gave its
// symbols: the first obligation broken is the panic a run stops with;
// otherwise it returns its results.
func (m *goModelOf) outcome(values map[string]sexp) GoOutcome {
	for _, fl := range m.fails {
		if v, ok := values[fl.sym]; ok && v.isAtom() && v.atom == "true" {
			return GoOutcome{Panic: fl.kind, Message: "it breaks: " + fl.desc}
		}
	}
	var o GoOutcome
	for _, r := range m.results {
		v := values[r.term]
		if r.sort.isBool {
			o.Results = append(o.Results, v.atom)
			continue
		}
		o.Results = append(o.Results, number(v.atom, Param{Bits: r.sort.bits, Signed: r.sort.signed}).String())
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
