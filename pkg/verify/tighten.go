package verify

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	astscope "github.com/135yshr/whisker/pkg/scope"
)

// Tightens reports whether the contract of newFn is proved to be no looser than
// the contract of oldFn: every input the old `requires` clauses admit is one
// the new ones admit (requires_old implies requires_new), and for each such
// input what the new `ensures` clauses promise is at least what the old ones
// did (requires_old and ensures_new imply ensures_old). Both are asked of the
// solver at z3, each given at most limit, over the same parameters and the
// same returned value, so a callee that sees the new contract cannot be given
// less than it was promised before.
//
// It answers true only when both are proved. It answers false when either is
// not (a counterexample, unknown, or a solver that fails), and when the
// question cannot be put: a function that is effectful, generic or outside what
// is translated; parameters or a result that differ in name or type; or a
// clause that needs more than its parameters and the returned value, such as a
// call, anything of Go (see usesGo), a value of a type with requires clauses, a division, an arithmetic
// operation whose overflow would be an
// obligation, or a local. Those are left to a person.
//
// Each function is read with its own program's checker information, which is
// what the translator reads the types of literals from. The error is that z3
// was interrupted, so that it is not known.
func Tightens(oldProg *ast.Program, oldInfo *checker.TypeInfo, oldFn *ast.FuncStmt,
	newProg *ast.Program, newInfo *checker.TypeInfo, newFn *ast.FuncStmt,
	z3 string, limit Limit) (bool, error) {
	ot, oreq, oens, osorts, err := contractOf(oldProg, oldInfo, oldFn)
	if err != nil {
		return false, nil
	}
	nt, nreq, nens, nsorts, err := contractOf(newProg, newInfo, newFn)
	if err != nil {
		return false, nil
	}
	// One script speaks for both, so the two must have declared the same
	// symbols of the same sorts: the same parameters, and the same result.
	if !slices.Equal(ot.datatypes, nt.datatypes) || !slices.Equal(ot.funs, nt.funs) || !slices.Equal(ot.decls, nt.decls) {
		return false, nil
	}
	// A declaration does not say whether a bit vector is signed, and a type
	// keeps its name when what it stands for changes (a Go alias made int of
	// uint), so the sorts are compared too.
	if !reflect.DeepEqual(osorts, nsorts) {
		return false, nil
	}
	questions := []struct{ desc, assumed, goal string }{
		{"requires", oreq, fmt.Sprintf("(not %s)", nreq)},
		{"ensures", and(oreq, nens), fmt.Sprintf("(not %s)", oens)},
	}
	for _, q := range questions {
		head := nt.head(newFn.Name, "contract tightened: "+q.desc, []string{q.assumed}, nil)
		verdict, _, _, err := solve(z3, finish(head, q.goal), nil, nil, limit)
		if stopped := interrupted(err); stopped != nil {
			return false, stopped
		}
		if err != nil || verdict != "unsat" {
			return false, nil
		}
	}
	return true, nil
}

// usesGo reports whether a clause of fn names a Go package that prog imports.
// What it says of one is what the Go says, which may differ between the two
// programs compared, so no implication is asked of it. A local of the same name
// counts too.
func usesGo(prog *ast.Program, fn *ast.FuncStmt) bool {
	imports := map[string]bool{}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok && f.Go {
			imports[f.Name()] = true
		}
	}
	uses := false
	for _, e := range slices.Concat(fn.Requires, fn.Ensures) {
		astscope.EachNode(reflect.ValueOf(e), func(id *ast.Ident) bool {
			uses = uses || imports[id.Name]
			return true
		})
	}
	return uses
}

// contractOf translates the clauses of fn alone: the conjunction of its
// requires over its parameters, and of its ensures over its parameters and a
// returned value that is any value of the result's sort. It refuses a clause
// that adds an obligation, a definition or a callee's contract, since the
// implication is asked of the clauses as written and nothing else.
func contractOf(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt) (t *translator, req, ens string, sorts []sort, err error) {
	if fn.Effect {
		return nil, "", "", nil, unsup("it has side effects")
	}
	if len(fn.TypeParams) > 0 {
		return nil, "", "", nil, unsup("it is generic")
	}
	if usesGo(prog, fn) {
		return nil, "", "", nil, unsup("a clause names Go")
	}
	t = &translator{
		measure:   -1,
		goMeasure: -1,
		program:   prog,
		prog:      map[string]*ast.FuncStmt{},
		info:      info,
		sorts:     newSortReader(info),
		fn:        fn,
		pc:        "true",
		assume:    -1,
		bodies:    map[string]int{},
		names:     map[string]int{},
		applied:   map[string]string{},
		used:      map[string]bool{"result": true},
		active:    map[string]bool{},
		declared:  map[string]bool{},
	}
	for _, s := range prog.Stmts {
		if f, ok := s.(*ast.FuncStmt); ok {
			t.prog[f.Name] = f
		}
	}
	ft, ok := info.FuncTypes[fn.Name]
	if !ok || len(ft.Params) != len(fn.Params) {
		return nil, "", "", nil, unsup("its type is unknown")
	}
	ret, why := t.sortOf(ft.Return)
	if why != "" {
		return nil, "", "", nil, unsup("its result: %s", why)
	}
	env := scope{}
	var params []Param
	for i, p := range fn.Params {
		s, why := t.sortOf(ft.Params[i])
		if why != "" {
			return nil, "", "", nil, unsup("parameter %s: %s", p.Name, why)
		}
		name := sym(p.Name)
		if t.used[name] {
			name = t.fresh(p.Name)
		}
		pv := t.param(p.Name, name, s, nil, &params)
		pv.param = p.Name
		env[p.Name] = pv
		sorts = append(sorts, s)
	}
	var reqs []string
	for _, e := range fn.Requires {
		r, err := t.expr(e, env, &boolSort)
		if err != nil {
			return nil, "", "", nil, err
		}
		reqs = append(reqs, r.term)
	}
	result := t.declare("result", ret)
	sorts = append(sorts, ret)
	envR := env.with(resultKey, result)
	var enss []string
	for _, e := range fn.Ensures {
		r, err := t.expr(e, envR, &boolSort)
		if err != nil {
			return nil, "", "", nil, err
		}
		enss = append(enss, r.term)
	}
	if t.opened > 0 || len(t.pendings) > 0 || len(t.defs) > 0 || len(t.assumptions) > 0 || len(t.lemmas) > 0 || len(t.calls) > 0 || len(t.reached) > 0 {
		return nil, "", "", nil, unsup("a clause needs more than its parameters and the returned value")
	}
	// What a type of Go holds, and which values it has, is of the Go of one
	// side, and one script speaks for both.
	if t.sorts.metGo {
		return nil, "", "", nil, unsup("a value of it is of a Go type")
	}
	return t, and(reqs...), and(enss...), sorts, nil
}
