package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/leanexport"
	"github.com/135yshr/whisker/pkg/verify"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// proveSearch looks for a counterexample to each theorem of an exported file
// before the AI is asked for its proof (see searchCounterexamples). A test
// stands in a search of its own.
var proveSearch = searchCounterexamples

// search is what the search for counterexamples reads: the program's file,
// what export lean wrote of it, and the seed and the number of inputs.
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

// searchCounterexamples verifies each function a theorem of the file is
// about, as verify does: z3 is asked for a counterexample, one it finds is
// run to confirm it, as is an input it could not confirm, and the contract of
// a function not proved is tried on generated inputs. With no z3, the trial
// alone is run, and a note says so. A theorem is refused when a run broke on
// the counterexample of its function, and what it broke is what the theorem
// states (see refutes): its clause, or a defect where the function or the
// clause can stop (see defectBreaks). It reports false, having said why,
// when the search could not be made.
func searchCounterexamples(s search, stderr io.Writer) (searched, bool) {
	var order []*ast.FuncStmt
	for _, t := range s.ex.res.Theorems {
		if !slices.Contains(order, t.Func) {
			order = append(order, t.Func)
		}
	}
	outcomes := map[string]*outcome{}
	z3, err := verify.FindSolver()
	if err != nil {
		fmt.Fprintln(stderr, "note: z3 was not found on your PATH, so it was not used to look for a counterexample: the contracts are tried on generated inputs alone")
		for _, fn := range order {
			outcomes[fn.Name] = &outcome{rep: verify.Report{Func: fn.Name, Status: verify.Unknown, Detail: "z3 was not used"}}
		}
	} else {
		cmp := &goComparer{gp: s.ex.gp, z3: z3, settings: s.settings, timeout: verify.DefaultTimeout}
		outcomes, err = verifyAll(s.ex.prog, s.ex.info, order, z3, verify.DefaultTimeout, cmp)
		if err != nil {
			report(stderr, err)
			return searched{}, false
		}
		confirmByRun(s.path, order, outcomes, true)
		runCandidates(s.path, order, outcomes)
	}
	if err := tryUnproved(s.path, order, outcomes, s.settings); err != nil {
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
		}
	}
	return found, true
}

// defectBreaks says, of each theorem of res by its name, whether a run that
// stopped on a defect breaks what it states. Each theorem of a function whose
// definition gives an Except states that it gives .ok, so a defect breaks
// all of them. A function that cannot stop stops only in its contract, and a
// theorem whose clause can stop states that the clause gives .ok true: a
// defect breaks it when no other clause of the function can stop, since
// where two can, which one stopped is not known.
func defectBreaks(res *leanexport.Result) map[string]bool {
	except := map[*ast.FuncStmt]bool{}
	for _, d := range res.Defs {
		if d.Func != nil {
			except[d.Func] = d.Except
		}
	}
	clauses := map[*ast.FuncStmt]int{}
	for _, t := range res.Theorems {
		if t.Stops {
			clauses[t.Func]++
		}
	}
	breaks := map[string]bool{}
	for _, t := range res.Theorems {
		if except[t.Func] || t.Stops && clauses[t.Func] == 1 {
			breaks[t.Name] = true
		}
	}
	return breaks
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
// reached. Another clause of the function's, and a contract of a callee,
// which the model does not check, do not.
func refutes(t leanexport.Theorem, broke string, defect bool) bool {
	if broke == "" {
		return false
	}
	clause, own := strings.CutPrefix(broke, "ensures ")
	if !own {
		fn, c := violatedIn(broke)
		if fn == "" {
			return defect && rttesting.DefectKind(broke, strings.HasPrefix(broke, "panic: ")) != ""
		}
		clause, own = strings.CutPrefix(c, "ensures ")
		if !own || fn != t.Func.Name {
			return false
		}
	}
	e := t.Func.Ensures[t.Clause]
	return clause == ast.ExprString(e) || clause == ast.ExprStringSpelled(e)
}
