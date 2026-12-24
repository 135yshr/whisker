package verify

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/135yshr/whisker/pkg/ast"
)

// An input is what meets the requires of a function, and the clauses of the
// types of its parameters (see typeclause.go). Where there is none, every
// obligation is unsatisfiable and nothing is proved of anything, so what would
// be proved is asked whether an input exists, as vacuous asks of a property
// whether one reaches its assertions. The same is asked of the clauses of a
// type, whose inputs are the values of its fields.

// noInput asks whether v, whose every obligation holds, has no input. It
// answers the translation of the requires alone that shows there is none, and
// what to say of it; nil when there is an input, or none is shown not to be.
// All it asks takes one timeout, not one for each question.
func (v *Verification) noInput(z3 string, timeout time.Duration) (*Verification, string, error) {
	if v.fn == nil || v.property || len(v.fn.Requires) == 0 && !v.takesClauses() {
		return nil, "", nil
	}
	deadline := time.Now().Add(timeout)
	// The values of types with clauses that a model's parameters hold, in a
	// list, a dict or a variant too, are known to meet them: with that said,
	// the solver is asked for another input, as checkInput does.
	var known []inputValue
	for range maxInputRounds {
		t := newTranslator(v.prog, v.info, v.fn, false, 0, nil, -1, false)
		t.requiresOnly, t.clauseOf, t.inputs = true, v.clauseOf, known
		x, err := t.run()
		if err != nil {
			return nil, "", nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		failed, err := x.jsonFailed(z3, left)
		if err != nil {
			return nil, "", err
		}
		if left = time.Until(deadline); left <= 0 {
			break
		}
		verdict, model, _, err := solve(z3, dropJSONLemmas(x.Obligations[0].Script, failed), x.Params, x.bytesArgs, left)
		if err != nil {
			return nil, "", err
		}
		if verdict == "unsat" {
			detail, err := x.unmet(t, z3, failed, deadline)
			return x, detail, err
		}
		if verdict != "sat" || !v.takesClauses() || !x.inputValues(model, &known) {
			break
		}
	}
	return nil, "", nil
}

// unmet says which clauses no input meets, where t translated the
// requires alone, which is unsatisfiable, and v that translation.
//
// Where no clause can stop, the clauses named are a set that conflicts and
// would not without any one of them: each is left out in turn, and stays out
// while the rest are still unsatisfiable. A clause that can stop says, to the
// ones after it, that it did not, so leaving one out would not take back all
// it says, and they are all named. So are those not left out by the deadline.
func (v *Verification) unmet(t *translator, z3 string, failed map[string]bool, deadline time.Time) (string, error) {
	kept := make([]int, len(t.reqTerms))
	for i := range kept {
		kept[i] = i
	}
	unsat := func(clauses []int, reached []string) (bool, error) {
		left := time.Until(deadline)
		if left <= 0 {
			return false, nil
		}
		terms := make([]string, len(clauses))
		for i, c := range clauses {
			terms[i] = t.reqTerms[c]
		}
		script := finish(t.head(t.fn.Name, "requires", terms, reached), "true")
		verdict, _, _, err := solve(z3, dropJSONLemmas(script, failed), nil, v.bytesArgs, left)
		return verdict == "unsat", err
	}
	if len(t.pendings) == 0 {
		for i := 0; i < len(kept); {
			rest := slices.Delete(slices.Clone(kept), i, i+1)
			without, err := unsat(rest, t.reached)
			if err != nil {
				return "", err
			}
			if without {
				kept = rest
			} else {
				i++
			}
		}
	}

	// The clauses of a type are named when they are part of it: what was said
	// of the values of each type is left out in turn, as a clause is.
	saidOf := map[string]string{} // a fact to the key of its type
	for memo, f := range t.facts {
		key, _, _ := strings.Cut(memo, "\x00")
		for _, text := range f.text {
			saidOf[text] = key
		}
	}
	left := map[string]bool{}
	without := func(r string) bool { return left[saidOf[r]] }
	var types []string
	for _, ct := range v.Types {
		if len(saidOf) == 0 {
			break
		}
		left[ct.Key] = true
		still, err := unsat(kept, slices.DeleteFunc(slices.Clone(t.reached), without))
		if err != nil {
			return "", err
		}
		if still {
			continue
		}
		delete(left, ct.Key)
		if !slices.Contains(types, ct.Name) {
			types = append(types, ct.Name)
		}
	}

	what := "input"
	if v.clauseOf != nil {
		what = "value"
	}
	clauses := make([]string, len(kept))
	for i, c := range kept {
		e := t.fn.Requires[c]
		clauses[i] = "requires " + ast.ExprString(e)
		if strings.Contains(clauses[i], "…") {
			// What is not written out, a match, is found by its line.
			clauses[i] += fmt.Sprintf(" at line %d", e.Pos().Line)
		}
		if id := t.fn.RequiresID(c); id != "" {
			clauses[i] = ast.RequirementIDText(id) + " (" + clauses[i] + ")"
		}
	}
	var detail string
	switch {
	case len(clauses) == 0:
		detail = "no " + what + " can be made, as no value meets the clauses of " + strings.Join(types, " and ")
	case len(types) == 0:
		detail = "no " + what + " meets " + strings.Join(clauses, " and ")
	default:
		detail = "no " + what + " meets " + strings.Join(clauses, " and ") + " with the clauses of " + strings.Join(types, " and ")
	}
	return detail + ", so there is nothing to prove of it", nil
}
