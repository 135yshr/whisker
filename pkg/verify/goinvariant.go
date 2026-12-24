package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
)

// invariantKind is the kind of the obligation that an invariant of a Go loop
// holds before the loop, and keptKind that an iteration keeps it. One that is
// not kept is not a run that goes wrong: the state it starts from may be one
// no run reaches, so the answer is unknown, not a counterexample.
const (
	invariantKind = "invariant"
	keptKind      = "kept"
)

// exactSym says, in a script, that the state after each loop with an
// invariant is the one the run reaches; without it, the state is any one the
// invariant holds of where the loop halts (see goWhile and askIn).
const (
	exactSym  = "go_exact"
	exactDecl = "(declare-const go_exact Bool)"
)

// exact declares exactSym, once.
func (t *translator) exact() string {
	if !t.declared[exactDecl] {
		t.declared[exactDecl] = true
		t.decls = append(t.decls, exactDecl)
	}
	return exactSym
}

// invariantOf is the invariant the program declares of the loop s of fr's
// function, `invariant lib.sum at "lib/lib.go:12"`, or nil.
func (t *translator) invariantOf(fr *goFrame, s *goreader.While) *ast.InvariantStmt {
	// The model a Go function is compared with (see goModel) is the run
	// alone: the comparison does not ask with exactSym. Nor is an invariant
	// read in a callee's body or clause (inContract), where its obligations
	// are not asked (see invariantObligations): when callees are expanded to
	// confirm a counterexample, an invariant not proved there could cut the
	// run that confirms it. The callee's own proof asks them.
	if t.program == nil || t.info == nil || t.goModel || t.inContract {
		return nil
	}
	at := s.At.String()
	for _, st := range t.program.Stmts {
		inv, ok := st.(*ast.InvariantStmt)
		if !ok || inv.At != at {
			continue
		}
		if gi, ok := t.info.GoInvariants[inv]; ok && gi.Member.Path == fr.f.Pkg && gi.Member.Name == fr.f.Name {
			return inv
		}
	}
	return nil
}

// loopInvariant translates the invariant of the loop s, if it has one, with
// the variables as env holds them: those the loop carries as the symbols of an
// iteration, the others as they are before the loop. Each variable in scope
// there is the Whisker value the bridge makes of it, under its Go name. What
// translating it asks is not an obligation, as in a contract.
func (t *translator) loopInvariant(fr *goFrame, s *goreader.While, env map[string]val) (term string, inv *ast.InvariantStmt, err error) {
	inv = t.invariantOf(fr, s)
	if inv == nil {
		return "", nil, nil
	}
	gi := t.info.GoInvariants[inv]
	pendings, reached := len(t.pendings), len(t.reached)
	defer func() { t.pendings, t.reached = t.pendings[:pendings], t.reached[:reached] }()
	saved := t.inContract
	t.inContract = true
	defer func() { t.inContract = saved }()
	vars := scope{}
	why := map[string]string{}
	for _, v := range s.Visible {
		gv, ok := env[v.Name]
		wt, known := gi.Scope[v.Go]
		if !ok || !known {
			why[v.Go] = "the loop does not see it as verify reads the function"
			continue
		}
		ws, reason := t.sortOf(wt)
		if reason != "" {
			why[v.Go] = reason
			continue
		}
		// The variable does not cross to Whisker: a value of the sort it is
		// read as is that value, a nil slice the empty list as any empty
		// one. Another sort is the value the bridge would make of it.
		if gv.sort.equal(ws) {
			vars[v.Go] = gv
			continue
		}
		wv, ferr := t.fromGo(gv, ws, v.Go, nil)
		if ferr != nil {
			why[v.Go] = ferr.Error()
			continue
		}
		vars[v.Go] = wv
	}
	for _, name := range freeNames(inv.Cond) {
		if reason, ok := why[name]; ok {
			return "", nil, unsup("invariant %s at %q: %s is in scope at the loop, but an invariant cannot read it: %s", inv.Target(), inv.At, name, reason)
		}
	}
	v, err := t.expr(inv.Cond, vars, &boolSort)
	if err != nil {
		return "", nil, fmt.Errorf("invariant %s at %q: %w", inv.Target(), inv.At, err)
	}
	return v.term, inv, nil
}

// freeNames are the names the expression reads, each once.
func freeNames(e ast.Expr) []string {
	var out []string
	seen := map[string]bool{}
	for n := range ast.Preorder(e) {
		if id, ok := n.(*ast.Ident); ok && !seen[id.Name] {
			seen[id.Name] = true
			out = append(out, id.Name)
		}
	}
	return out
}

// invariantObligations records that the invariant inv, as at says it of a
// state of the loop, holds before the loop, of what the variables hold there
// (inits), and that an iteration from a state it holds of that runs on to
// another keeps it. of says what holds of any state (see goWhile).
func (t *translator) invariantObligations(fr *goFrame, s *goreader.While, names []string, inv *ast.InvariantStmt, pc0 string, inits, accs []val, halts string, nexts []string, app func(fn, at string, state []string) string, at, of func(state []string) string) {
	if t.inContract {
		return
	}
	before := make([]string, len(inits))
	for i, v := range inits {
		before[i] = v.term
	}
	name := fmt.Sprintf("the invariant of the loop of %s at %s (%s)", fr.f.Qualified, s.At, ast.ExprString(inv.Cond))
	t.pendings = append(t.pendings, pending{
		kind: invariantKind, desc: name + " holds before it",
		goal:   and(pc0, not(at(before))),
		assume: t.assume, reached: len(t.reached),
	})
	zero := bvLit(0, whileSort)
	state := make([]string, len(accs))
	for i, a := range accs {
		state[i] = t.declare(goVar(fr.f, "loop.kept."+names[i]), a.sort).term
	}
	next := make([]string, len(accs))
	for i := range accs {
		next[i] = app(nexts[i], zero, state)
	}
	t.pendings = append(t.pendings, pending{
		kind: keptKind, desc: name + " is kept by an iteration",
		goal:   and(pc0, of(state), of(next), at(state), not(app(halts, zero, state)), not(at(next))),
		assume: t.assume, reached: len(t.reached),
	})
}

// letState writes term, of the symbols syms, of the values of state instead.
func letState(syms, state []string, term string) string {
	if len(syms) == 0 {
		return term
	}
	binds := make([]string, len(syms))
	for i, s := range syms {
		binds[i] = fmt.Sprintf("(%s %s)", s, state[i])
	}
	return fmt.Sprintf("(let (%s) %s)", strings.Join(binds, " "), term)
}
