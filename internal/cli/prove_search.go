package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// proveSearch looks for a counterexample to each theorem of an exported file
// before the AI is asked for its proof (see searchCounterexamples). A test
// stands in a search of its own.
var proveSearch = searchCounterexamples

// search is what the search for counterexamples reads: the program's file,
// what export lean wrote of it, and the seed and the number of inputs. What
// is run is the program in the bytes export lean read (ex.source), not the
// file as it is when the run is made: a counterexample is of the program the
// theorems are, though the file is saved again while prove runs.
type search struct {
	path     string
	ex       *leanExport
	settings *propSettings
}

// searched is what the search found.
type searched struct {
	// refused are the theorems a counterexample shows false, in the order
	// of the file: the AI is not asked for them.
	refused []string
	// found holds, for a theorem, what verify found of its function, a line
	// each, in verify's words: the counterexample, for one refused or one
	// whose counterexample breaks something the theorem does not state; for
	// another, what the trial on generated inputs came to, or that z3 proved
	// it. prove writes them under the theorem when the AI is not asked for
	// it, or did not prove it.
	found map[string][]string
}

// searchSteps is what z3 is given for each question here. It is fewer than
// verify gives: a proof is Lean's to find, so nothing hangs on a question z3
// does not decide, and what prove is run on is what z3 seldom does.
const searchSteps = 10_000_000

// searchCounterexamples verifies each function a theorem of the file is
// about, as verify does: z3 is asked for a counterexample, one it finds is
// run to confirm it, as is an input it could not confirm, and the contract of
// a function not proved is tried on generated inputs. With no z3, the trial
// alone is run, and a note says so. A theorem is refused when a run broke on
// the counterexample of its function, and what it broke is what the theorem
// states (see refutes): its clause, or a defect where the function or the
// clause can stop (see defectBreaks and stoppedWhere). It reports false,
// having said why, when the search could not be made.
func searchCounterexamples(s search, stderr io.Writer) (searched, bool) {
	// A property is not searched: its theorem is left to the AI and Lean.
	// Neither is anything of a test file read with the file it tests, whose
	// runs would be made of the test file alone.
	var order []*ast.FuncStmt
	for _, t := range s.ex.res.Theorems {
		if !t.Property && s.ex.under == nil && !slices.Contains(order, t.Func) {
			order = append(order, t.Func)
		}
	}
	if len(order) == 0 {
		return searched{found: map[string][]string{}}, true
	}
	outcomes := map[string]*outcome{}
	z3, err := verify.FindSolver()
	if err != nil {
		fmt.Fprintf(stderr, "note: %s, so it was not used to look for a counterexample: the contracts are tried on generated inputs alone\n", solverReason(err))
		for _, fn := range order {
			outcomes[fn.Name] = &outcome{rep: verify.Report{Func: fn.Name, Status: verify.Unknown, Detail: "z3 was not used"}}
		}
	} else {
		limit := verify.Limit{Steps: searchSteps}
		cmp := &goComparer{gp: s.ex.gp, z3: z3, settings: s.settings, limit: limit}
		confirm := func(fn *ast.FuncStmt, o *outcome) {
			confirmByRun(s.path, readAs{text: s.ex.source}, []*ast.FuncStmt{fn}, map[string]*outcome{fn.Name: o}, true)
		}
		outcomes, err = verifyAll(s.ex.prog, s.ex.info, order, z3, limit, cmp, confirm, nil)
		if err != nil {
			report(stderr, err)
			return searched{}, false
		}
		confirmByRun(s.path, readAs{text: s.ex.source}, order, outcomes, true)
		runCandidates(s.path, readAs{text: s.ex.source}, order, outcomes)
	}
	if err := tryUnproved(s.path, readAs{text: s.ex.source}, order, outcomes, s.settings, verify.Limit{}); err != nil {
		report(stderr, err)
		return searched{}, false
	}

	// What a counterexample breaks is said with the requirement ID of a
	// callee's requires too, which any function with a contract may have.
	var contracted []*ast.FuncStmt
	for _, stmt := range s.ex.prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok && !fn.Effect && hasContract(fn) {
			contracted = append(contracted, fn)
		}
	}
	defect := defectBreaks(s.ex.res)
	stops := stopsOf(s.ex.res)
	for _, fn := range order {
		st, o := stops[fn], outcomes[fn.Name]
		// A run broke on the input, the one that confirmed the solver's or
		// the trial's own, and its arguments can be written to run it again.
		if st == nil || !st.unsure() || o == nil || o.err != nil || o.skipped != "" || !isStop(brokenByRun(o)) || len(o.rep.Args) != len(fn.Params) {
			continue
		}
		at, ok := stoppedWhere(s.path, s.ex.source, fn, st, o)
		if !ok {
			continue
		}
		for _, t := range s.ex.res.Theorems {
			if t.Func == fn {
				defect[t.Name] = at.body && st.body || t.Stops && at.clauses[t.Clause]
			}
		}
	}
	for _, fn := range order {
		o := outcomes[fn.Name]
		if o == nil || !isStop(brokenByRun(o)) || !slices.ContainsFunc(fn.Requires, canStop) || requiresHold(s.path, s.ex.source, fn, o) {
			continue
		}
		// It stopped, or may have, in its own requires, on an input its
		// theorems say nothing of.
		for _, t := range s.ex.res.Theorems {
			if t.Func == fn {
				defect[t.Name] = false
			}
		}
	}
	found := searched{found: map[string][]string{}}
	for _, t := range s.ex.res.Theorems {
		o := outcomes[t.Func.Name]
		switch {
		case o == nil || o.err != nil:
		case o.skipped == "" && o.rep.Status == verify.Counterexample:
			lines := counterexampleLines(t.Func, contracted, o)
			if o.trial != "" {
				lines = append(lines, o.trial)
			}
			found.found[t.Name] = lines
			if refutes(t, brokenByRun(o), defect[t.Name]) {
				found.refused = append(found.refused, t.Name)
			}
		case o.trial != "":
			found.found[t.Name] = []string{o.trial}
		case o.skipped == "" && o.rep.Status == verify.Proved:
			found.found[t.Name] = []string{"proved by z3, as verify proves it"}
		case o.skipped == "" && o.rep.Status == verify.Undecided:
			found.found[t.Name] = []string{"no counterexample was looked for to the end: " + o.rep.Detail}
		}
	}
	return found, true
}

// stops is where a function can stop, as export lean says it: in its body,
// when its definition gives an Except, and in each clause of its ensures
// whose theorem states that the clause gives .ok true.
type stops struct {
	body    bool
	clauses []int
}

// unsure says whether a run of the function that stopped on a defect could
// have stopped in more than one of those places, so that which theorem it
// breaks is not known from the run alone.
func (st *stops) unsure() bool {
	return st.body && len(st.clauses) > 0 || len(st.clauses) > 1
}

// stopsOf says where each function a theorem of res is about can stop.
func stopsOf(res *leanexport.Result) map[*ast.FuncStmt]*stops {
	all := map[*ast.FuncStmt]*stops{}
	for _, t := range res.Theorems {
		if all[t.Func] == nil {
			all[t.Func] = &stops{}
		}
		if t.Stops && !slices.Contains(all[t.Func].clauses, t.Clause) {
			all[t.Func].clauses = append(all[t.Func].clauses, t.Clause)
		}
	}
	for _, d := range res.Defs {
		if st := all[d.Func]; d.Func != nil && st != nil {
			st.body = d.Except
		}
	}
	return all
}

// defectBreaks says, of each theorem of res by its name, whether a run that
// stopped on a defect breaks what it states, where that is known from where
// its function can stop alone (see stops). Each theorem of a function whose
// definition gives an Except states that it gives .ok, and a theorem whose
// clause can stop that the clause gives .ok true. When only the body can
// stop, the defect is in the body, or in a function it calls, and breaks
// every theorem of the function; when only one clause can, it breaks the
// theorem of that clause. Where two places can, which one stopped is not
// known here: a defect breaks none of them, unless stoppedWhere finds it.
func defectBreaks(res *leanexport.Result) map[string]bool {
	stops := stopsOf(res)
	breaks := map[string]bool{}
	for _, t := range res.Theorems {
		st := stops[t.Func]
		if st.unsure() {
			continue
		}
		if st.body || t.Stops {
			breaks[t.Name] = true
		}
	}
	return breaks
}

// stopped is where a run that stopped on a defect stopped: in the body of
// the function, or in a function the body calls, or in the clauses of its
// ensures, by their index.
type stopped struct {
	body    bool
	clauses map[int]bool
}

// runChecking runs the function fn of source, the program of the file at
// path as it was read, on args as runCall does, with the ensures of no
// function checked but clauses of fn's (see compiler.RunCallChecking). A
// test stands in a run.
var runChecking = func(path string, source []byte, fn string, clauses []int, args []string, raw map[string]string, runes map[rune]rune) (string, error) {
	return compiler.New(nil).RunCallChecking(path, source, fn, clauses, args, raw, runes)
}

// stoppedWhere finds where the run of fn on the counterexample of o, which
// stopped on a defect, stopped, when it could have stopped in more than one
// place (see stops.unsure): the body is run again on that input with no
// ensures checked, its requires still checked. A run that stops on a defect
// stopped in the body. One that returns stopped in an ensures, and each
// clause of fn's that can stop is run on its own, the others not checked:
// those that stop on a defect are where it stopped, and a clause of a
// function fn calls is none of them. It reports false when the body's run
// could not be made, or stopped on something else, which leaves where unknown.
func stoppedWhere(path string, source []byte, fn *ast.FuncStmt, st *stops, o *outcome) (stopped, bool) {
	said, err := runChecking(path, source, fn.Name, nil, o.rep.Args, o.rep.Raw, o.rep.Runes)
	switch {
	case err != nil:
		return stopped{}, false
	case said != "":
		return stopped{body: true}, isStop(withoutPosition(firstLine(said)))
	}
	at := stopped{clauses: map[int]bool{}}
	for _, i := range st.clauses {
		said, err := runChecking(path, source, fn.Name, []int{i}, o.rep.Args, o.rep.Raw, o.rep.Runes)
		at.clauses[i] = err == nil && isStop(withoutPosition(firstLine(said)))
	}
	return at, true
}

// requiresHold says whether a run finds that the requires of fn hold on the
// counterexample of o. It reports false when the run could not be made, which
// leaves unknown whether the function was entered.
func requiresHold(path string, source []byte, fn *ast.FuncStmt, o *outcome) bool {
	if len(o.rep.Args) != len(fn.Params) {
		return false
	}
	said, err := compiler.New(nil).RunRequires(path, source, fn.Name, o.rep.Args, o.rep.Raw, o.rep.Runes)
	return err == nil && said == ""
}

// canStop says whether working out the clause e could stop: whether it is
// more than names, fields and literals compared.
func canStop(e ast.Expr) bool {
	for n := range ast.Preorder(&ast.ExprStmt{Expr: e}) {
		switch n := n.(type) {
		case *ast.ExprStmt, *ast.Ident, *ast.MemberExpr, *ast.IntLit, *ast.UIntLit, *ast.RuneLit, *ast.FloatLit, *ast.StringLit, *ast.BoolLit:
		case *ast.UnaryExpr:
			if _, lit := n.Right.(*ast.IntLit); n.Op != token.NOT && !lit {
				return true
			}
		case *ast.BinaryExpr:
			switch n.Op {
			case token.EQ, token.NEQ, token.LT, token.LTE, token.GT, token.GTE, token.AND, token.OR:
			default:
				return true
			}
		default:
			return true
		}
	}
	return false
}

// isDefect says whether what a run broke, as brokenByRun says it, is a defect
// of a kind the Lean model names, not a contract.
func isDefect(broke string) bool {
	if fn, _ := violatedIn(broke); broke == "" || fn != "" || strings.HasPrefix(broke, "ensures ") {
		return false
	}
	return rttesting.DefectKind(broke, strings.HasPrefix(broke, "panic: ")) != ""
}

// isStop says whether what a run broke is something the Lean model stops on:
// a defect, or the requires of a function called.
func isStop(broke string) bool {
	_, clause := violatedIn(broke)
	return isDefect(broke) || strings.HasPrefix(clause, "requires ")
}

// brokenByRun is what a run broke on the counterexample of o, as the run
// says it, and "" when no run broke on it: "ensures …" or "contract violated:
// f ensures …" for an ensures, "contract violated: g requires …" for the
// requires of a callee, and the message of a defect.
func brokenByRun(o *outcome) string {
	switch {
	case o.run != "":
		return withoutPosition(o.run)
	case o.found:
		return o.rep.Violates
	}
	return ""
}

// refutes says whether a run that broke what broke, on an input the
// function's requires allows, shows theorem t false. The theorem states the
// clause of t.Clause of what the function gives, under its requires, and,
// where a defect breaks it (defect, see defectBreaks), that the function or
// the clause gives .ok: so the clause broken refutes it, and so does a
// defect of a kind the Lean model names, which such a theorem states is not
// reached, or the requires of a function called, which the model checks too.
// Another clause of the function's, and an ensures of a callee, which the
// model does not check, do not.
func refutes(t leanexport.Theorem, broke string, defect bool) bool {
	if broke == "" {
		return false
	}
	clause, own := strings.CutPrefix(broke, "ensures ")
	if !own {
		fn, c := violatedIn(broke)
		if fn == "" {
			return defect && isDefect(broke)
		}
		if strings.HasPrefix(c, "requires ") {
			// Broken by a call: the input is one the function's own requires
			// allows.
			return defect
		}
		clause, own = strings.CutPrefix(c, "ensures ")
		if !own || fn != t.Func.Name {
			return false
		}
	}
	e := t.Func.Ensures[t.Clause]
	return clause == ast.ExprString(e) || clause == ast.ExprStringSpelled(e)
}
