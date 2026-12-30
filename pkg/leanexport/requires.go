package leanexport

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// A call of a function with requires clauses checks them on its arguments, as
// a run does on the way into the function, and gives .error .contract where one
// does not hold: the function that makes the call is one that can stop. The
// clauses are written once, as a definition named after the function
// (half.requires): a Bool where none can stop, and else an Except that gives
// .error at the clause that does not hold or cannot be worked out, the clauses
// in the order written. The function's own definition does not check them:
// they are the hypotheses of its theorems.

// noteContract says, in a file where a call checks requires clauses, what that
// check is.
const noteContract = "-- A call of a function with requires checks them first, by the definition named after it (f.requires):\n" +
	"-- `.error .contract` where one does not hold, as the program stops there."

// requiresName is the name of the definition of fn's requires clauses, after
// fn: fn.requires. Where a type or a Go package is named fn, which may name
// something of its own requires, or a function of the program has the last
// part, which the definition would hide from its own clauses, it takes a _.
func (e *exporter) requiresName(fn string) string {
	suffix := "requires"
	shared := slices.Contains(e.typeNames(), fn)
	for pkg := range e.goPkgNames {
		shared = shared || goIdent(pkg) == name(fn)
	}
	if shared {
		suffix += "_"
	}
	for e.funcs[suffix] != nil {
		suffix += "_"
	}
	return name(fn) + "." + suffix
}

// calledContracts answers the functions of the program with requires clauses
// that a pure function names, in its body or its contract: those whose clauses
// a definition may have to check.
func (e *exporter) calledContracts(order []*ast.FuncStmt) []*ast.FuncStmt {
	called := map[string]bool{}
	for _, f := range order {
		roots := make([]ast.Node, 0, len(f.Body)+len(f.Requires)+len(f.Ensures))
		for _, s := range f.Body {
			roots = append(roots, s)
		}
		for _, c := range slices.Concat(f.Requires, f.Ensures) {
			roots = append(roots, &ast.ExprStmt{Expr: c})
		}
		for _, root := range roots {
			for n := range ast.Preorder(root) {
				if id, ok := n.(*ast.Ident); ok && e.info.FuncRefs[id] {
					called[id.Name] = true
				}
			}
		}
	}
	var out []*ast.FuncStmt
	for _, f := range order {
		if called[f.Name] && len(f.Requires) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// translateRequires writes the definition of fn's requires clauses, key.
func (e *exporter) translateRequires(fn *ast.FuncStmt, key string) (b *body, why string) {
	ft, ok := e.info.FuncTypes[fn.Name]
	if !ok {
		return nil, "its type is unknown"
	}
	t := e.newTranslator(fn, map[string]string{}, "")
	e.using = t.b.types
	defer func() { e.using = nil }()
	t.monadic = e.stops[key]
	t.b.monadic = t.monadic
	t.st.inRun = e.run[key]
	t.b.run = t.st.inRun
	t.b.requiresOf = fn
	for _, c := range fn.Requires {
		maps.Copy(t.locals, clauseBinds(c))
	}
	for i, p := range fn.Params {
		if p.TypeAnn == nil {
			return nil, fmt.Sprintf("parameter %s has no type", p.Name)
		}
		lt, reason := e.leanType(ft.Params[i])
		if reason != "" {
			return nil, fmt.Sprintf("parameter %s: %s", p.Name, reason)
		}
		t.b.params = append(t.b.params, param{p.Name, lt, ft.Params[i]})
		t.vars[p.Name] = lt
	}
	var conds []string
	var lines strings.Builder
	for _, c := range fn.Requires {
		s, typ, err := t.expr(c, 0)
		if err == nil {
			err = t.boolCond(c, typ)
		}
		if err != nil {
			return nil, err.reason
		}
		lines.WriteString(t.lines(t.st.take()))
		if t.st.inRun {
			fmt.Fprintf(&lines, "Run.check (!(%s)) .contract\n", s)
		} else if t.monadic {
			fmt.Fprintf(&lines, "if !(%s) then .error .contract\n", s)
		}
		conds = append(conds, s)
	}
	t.b.own = t.st.checks > 0
	if t.monadic {
		t.b.ret = "Unit"
		t.b.term = lines.String() + t.st.pureName() + " ()"
		return t.b, ""
	}
	t.b.ret = "Bool"
	if len(conds) > 1 {
		for i, c := range conds {
			conds[i] = "(" + c + ")"
		}
	}
	t.b.term = strings.Join(conds, " && ")
	return t.b, ""
}

// checkRequires adds, ahead of a call of callee on args, the check of its
// requires clauses.
func (t *fnTranslator) checkRequires(callee *ast.FuncStmt, args []string) {
	if len(callee.Requires) == 0 {
		return
	}
	key := t.e.requiresName(callee.Name)
	t.b.calls[key] = true
	app := strings.Join(append([]string{key}, args...), " ")
	if t.e.stops[key] {
		t.st.run(t.st.lift(app, t.e.run[key]))
		return
	}
	t.st.check("!("+app+")", "contract")
}

// guardedValue writes a function with requires clauses that is handed over as
// a value: a fun that checks them on what it is given, and calls it.
func (t *fnTranslator) guardedValue(callee *ast.FuncStmt) (term string, bad *unsupported) {
	ft := t.e.info.FuncTypes[callee.Name]
	binders := make([]string, len(callee.Params))
	args := make([]string, len(callee.Params))
	for i := range callee.Params {
		lt, why := t.e.leanType(ft.Params[i])
		if why != "" {
			return "", unsup("parameter %s of %s: %s", callee.Params[i].Name, callee.Name, why)
		}
		args[i] = fmt.Sprintf("__a%d", i+1)
		for t.nameTaken(args[i]) {
			args[i] += "_"
		}
		binders[i] = fmt.Sprintf("(%s : %s)", args[i], lt)
	}
	rt, why := t.e.leanType(ft.Return)
	if why != "" {
		return "", unsup("the result of %s: %s", callee.Name, why)
	}
	call := strings.Join(append([]string{name(callee.Name)}, args...), " ")
	value := call
	pre := t.st.aside(func() {
		t.checkRequires(callee, args)
		if t.e.stops[callee.Name] {
			value = t.st.bind(t.st.lift(call, t.e.run[callee.Name]), rt)
		}
	})
	body := t.st.monadic(pre, value)
	return "(fun " + strings.Join(binders, " ") + " => " + body + ")", nil
}

// reach answers the definitions a run of the function start can reach, start
// included when it reaches itself: what its definition calls and what the
// clauses of its contract call, and so on.
func reach(start string, bodies map[string]*body, clauses map[string]map[string]bool) map[string]bool {
	seen := map[string]bool{}
	queue := []string{start}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		next := clauses[n]
		var calls map[string]bool
		if b, ok := bodies[n]; ok {
			calls = b.calls
		}
		for _, edges := range []map[string]bool{calls, next} {
			for c := range edges {
				if !seen[c] {
					seen[c] = true
					queue = append(queue, c)
				}
			}
		}
	}
	return seen
}
