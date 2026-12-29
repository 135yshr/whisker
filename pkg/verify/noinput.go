package verify

import (
	"fmt"
	"maps"
	"slices"
	"strings"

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
// Each question of whether there is an input is given limit, and those that
// name the clauses share one between them.
func (v *Verification) noInput(z3 string, limit Limit) (*Verification, string, error) {
	if v.fn == nil || v.property || len(v.fn.Requires) == 0 && !v.takesClauses() {
		return nil, "", nil
	}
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
		failed, err := x.jsonFailed(z3, limit)
		if err != nil {
			return nil, "", err
		}
		o := x.Obligations[0]
		o.Script, o.head = dropJSONLemmas(o.Script, failed), dropJSONLemmas(o.head, failed)
		if !v.takesClauses() {
			if x.shortInput(z3, o, limit) {
				return nil, "", nil
			}
		}
		verdict, model, _, err := solve(z3, o.Script, x.Params, x.bytesArgs, limit)
		if isCrash(err) {
			// Not shown to have no input, as with an unknown answer.
			return nil, "", nil
		}
		if err != nil {
			return nil, "", err
		}
		if verdict == "unsat" {
			detail, err := x.unmet(t, z3, failed, limit)
			return x, detail, err
		}
		if verdict != "sat" || !v.takesClauses() || !x.inputValues(model, &known) {
			break
		}
	}
	return nil, "", nil
}

// inputShare is the part of the steps z3 has to find an input of its own, before
// it is asked of the short strings.
const inputShare = 10

// shortInput reports whether z3 shows that o, the requires of v, is met by an
// input whose strings are one of a few short ones (see candidateStrings), which
// it works out at once where it may make all its steps to find a string that
// meets them, and no more is asked than whether there is one. It is asked only
// where a part of the steps decides nothing: false says nothing, and so does a
// failure of z3 here.
func (v *Verification) shortInput(z3 string, o Obligation, limit Limit) bool {
	if !slices.ContainsFunc(v.Params, func(p Param) bool { return p.Sort == "String" && p.Path == nil }) {
		return false
	}
	limit, _ = limit.apart()
	verdict, _, _, err := solve(z3, o.Script, nil, nil, limit.Share(inputShare))
	if err == nil && (verdict == "sat" || verdict == "unsat") {
		return verdict == "sat"
	}
	var strs []Param
	for _, p := range v.Params {
		if p.Sort == "String" && p.Path == nil {
			strs = append(strs, p)
		}
	}
	for _, c := range candidateStrings(o.head, o.goal, v.regexpSamples) {
		candidate := map[string]sexp{}
		for _, p := range strs {
			candidate[p.Sym] = sexp{atom: stringLit(c)}
		}
		fixed := fixParams(strs, candidate) + groundStrings(strs, candidate, o.head, v.byteRoots)
		// An assertion more only leaves out inputs, so one that meets this
		// meets the requires.
		verdict, _, _, err := solve(z3, o.head+fixed+finish("", o.goal), nil, nil, limit.Share(candidateShare*maxCandidates))
		if err == nil && verdict == "sat" {
			return true
		}
	}
	return false
}

// unmet says which clauses no input meets, where t translated the
// requires alone, which is unsatisfiable, and v that translation.
//
// Where no clause can stop, the clauses named are a set that conflicts and
// would not without any one of them: each is left out in turn, and stays out
// while the rest are still unsatisfiable. A clause that can stop says, to the
// ones after it, that it did not, so leaving one out would not take back all
// it says, and they are all named. So are those the solver does not tell apart
// in its share of limit, which is split evenly over the questions.
func (v *Verification) unmet(t *translator, z3 string, failed map[string]bool, limit Limit) (string, error) {
	share := limit.Share(len(t.reqTerms) + len(v.Types))
	kept := make([]int, len(t.reqTerms))
	for i := range kept {
		kept[i] = i
	}
	unsat := func(clauses []int, reached []string) (bool, error) {
		terms := make([]string, len(clauses))
		for i, c := range clauses {
			terms[i] = t.reqTerms[c]
		}
		script := finish(t.head(t.fn.Name, "requires", terms, reached), "true")
		verdict, _, _, err := solve(z3, dropJSONLemmas(script, failed), nil, v.bytesArgs, share)
		if isCrash(err) {
			err = nil
		}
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
	for _, memo := range slices.Sorted(maps.Keys(t.facts)) {
		key, _, _ := strings.Cut(memo, "\x00")
		for _, text := range t.facts[memo].text {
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
