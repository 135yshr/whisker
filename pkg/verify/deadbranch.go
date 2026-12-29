package verify

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// A branch is dead when no input that meets the requires of the function
// reaches it: the path condition at its start, with the condition that takes
// it, is unsatisfiable. One check is made for each branch the body of the
// function is translated through: the two sides of an `if`, and an arm of a
// `match` with a guard. The branches of a function written inside it, and of
// the functions it calls, are not asked about.

// branchShare is what part of the steps for a proof the solver is given for one
// branch, as its fraction's denominator: what it does not decide by then is not
// reported.
const branchShare = 5

// DeadBranch is a branch no input reaches.
type DeadBranch struct {
	Pos token.Position
	// Branch is how the report names it: `else if x > 20`.
	Branch string
}

// branch is one met while the body was translated.
type branch struct {
	at DeadBranch
	// path is what a run that takes the branch meets, and reached how much
	// of translator.reached held when it was met.
	path    string
	reached int
	// parent is the index of the branch this one is in, or -1.
	parent int
}

// noteBranch records the branch that the path condition now leads into, and
// answers what to call where the branch ends. Only the body of the function
// itself is recorded: a function written in it, or given to map, filter or
// fold, may be run in ways its translation does not follow.
func (t *translator) noteBranch(pos token.Position, name string) (leave func()) {
	if !t.inBody || t.inContract || t.depth > 0 || t.lamDepth > 0 || t.perElement > 0 {
		return func() {}
	}
	outer := t.inBranch
	t.branches = append(t.branches, branch{
		at: DeadBranch{Pos: pos, Branch: name}, path: t.pc, reached: len(t.reached), parent: outer - 1,
	})
	t.inBranch = len(t.branches)
	return func() { t.inBranch = outer }
}

// noteIf is noteBranch of one side of s. An `else` that is not written is no
// branch.
func (t *translator) noteIf(s *ast.IfStmt, then bool) (leave func()) {
	name := "if " + ast.ExprString(s.Condition)
	if t.elseIfs[s] {
		name = "else " + name
	}
	if then {
		return t.noteBranch(s.Pos(), name)
	}
	if len(s.ElseBody) == 0 {
		return func() {}
	}
	if len(s.ElseBody) == 1 {
		var next ast.Node = s.ElseBody[0]
		if e, ok := next.(*ast.ExprStmt); ok {
			next = e.Expr
		}
		if inner, ok := next.(*ast.IfStmt); ok {
			if t.elseIfs == nil {
				t.elseIfs = map[*ast.IfStmt]bool{}
			}
			t.elseIfs[inner] = true
		}
	}
	return t.noteBranch(s.Pos(), "else after "+name)
}

// DeadBranches answers the branches of v that z3 shows no input reaches, in
// the order met; a branch in a dead one is not listed again, and nor is any
// where no input meets the requires. proved says that v was proved, and so
// were the contracts it rests on: only then is what its callees promise taken
// into account.
func (v *Verification) DeadBranches(z3 string, limit Limit, proved bool) ([]DeadBranch, error) {
	if len(v.branches) == 0 {
		return nil, nil
	}
	// The lemmas are those the proof had.
	failed, err := v.jsonFailed(z3, limit)
	if err != nil {
		return nil, err
	}
	limit = limit.Share(branchShare)
	unsat := func(script string) (bool, error) {
		verdict, _, _, err := solve(z3, dropJSONLemmas(script, failed), nil, v.bytesArgs, limit)
		return verdict == "unsat", err
	}
	under := make([]bool, len(v.branches)) // it, or what it is in, is dead
	var dead []DeadBranch
	for i, b := range v.branches {
		if b.parent >= 0 && under[b.parent] {
			under[i] = true
			continue
		}
		no, err := unsat(v.branchScript(b.path, b.reached, proved))
		if isCrash(err) {
			// It is not shown to be dead.
			continue
		}
		if err != nil {
			return nil, err
		}
		if no {
			under[i] = true
			dead = append(dead, b.at)
		}
	}
	if len(dead) > 0 {
		// Where no input meets the requires, every branch is dead, and
		// that is not said branch by branch.
		none, err := unsat(v.branchScript("true", v.requiresReached, proved))
		if isCrash(err) {
			// Every branch may be dead because no input meets the requires.
			return nil, nil
		}
		if err != nil || none {
			return nil, err
		}
	}
	return dead, nil
}

// branchScripts answers how the script is written that asks whether a path is
// taken, after the requires clauses reqTerms.
func (t *translator) branchScripts(reqTerms []string) func(path string, reached int, proved bool) string {
	return func(path string, reached int, proved bool) string {
		if !proved {
			// What the callees promise is not known to hold, and without
			// it no input is left out that would be there with it.
			saved := t.assumptions
			defer func() { t.assumptions = saved }()
			t.assumptions = nil
		}
		return finish(t.head(t.fn.Name, "branch", reqTerms, t.reached[:reached]), path)
	}
}
