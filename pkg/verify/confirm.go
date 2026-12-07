package verify

import (
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/135yshr/whisker-site/pkg/ast"
	"github.com/135yshr/whisker-site/pkg/interpreter"
	"github.com/135yshr/whisker-site/runtime/meowrt"
)

// confirmSteps bounds the confirming run, so that a function that does not
// return for the input found leaves the answer unknown rather than hanging.
const confirmSteps = 1_000_000

// confirm runs the function on the input the solver found for the obligation,
// and reports whether the run really breaks what the obligation says it can.
//
// A solver that was given what the callees promise, and not what they do, may
// find an input that makes a callee do something it never does. The run uses
// the callees' bodies, so when it stops at the broken contract the obligation
// names, the counterexample is real: for an `ensures` that is the function's own
// vow, and for a call it is the beg of a callee. Anything else, a run that
// returns, stops at some other defect or at the step limit, or an input that
// cannot be written as a program, confirms nothing.
//
// Only the program's pure functions and type declarations run: its top-level
// statements, and any function with effects, are left out, so confirming never
// prints or touches anything.
func (v *Verification) confirm(o Obligation, model map[string]sexp) bool {
	if v.prog == nil || v.fn == nil {
		return false
	}
	var kind string
	switch o.Kind {
	case "ensures":
		kind = meowrt.KindVow
	case "call":
		kind = meowrt.KindBeg
	default:
		return false
	}
	args, ok := v.arguments(model)
	if !ok {
		return false
	}
	var stmts []ast.Stmt
	for _, s := range v.prog.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			if !s.Effect {
				stmts = append(stmts, s)
			}
		case *ast.KittyStmt, *ast.BreedStmt, *ast.CollarStmt:
			stmts = append(stmts, s)
		}
	}
	call := &ast.CallExpr{Fn: &ast.Ident{Name: v.fn.Name}, Args: args}
	stmts = append(stmts, &ast.ExprStmt{Expr: call})

	interp := interpreter.New(io.Discard)
	interp.SetTypeInfo(v.info)
	interp.SetStepLimit(confirmSteps)
	viol, stopped := errors.AsType[*interpreter.ViolationError](interp.RunSafe(&ast.Program{Stmts: stmts}))
	if !stopped || viol.Violation.Kind != kind {
		return false
	}
	if kind == meowrt.KindVow {
		return viol.Violation.Function == v.Func
	}
	return slices.Contains(v.Calls, viol.Violation.Function)
}

// arguments writes the input the model gives as one literal for each parameter
// of the function, in order.
func (v *Verification) arguments(model map[string]sexp) ([]ast.Expr, bool) {
	var args []ast.Expr
	for _, p := range v.fn.Params {
		var elems []Param
		for _, q := range v.Params {
			if q.Name == p.Name {
				elems = append(elems, q)
			}
		}
		if len(elems) == 0 {
			return nil, false
		}
		var arg ast.Expr
		var ok bool
		if elems[0].Path == nil {
			arg, ok = literal(valueOf(model, elems[0]), elems[0])
		} else {
			arg, ok = tupleLiteral(elems, 0, model)
		}
		if !ok {
			return nil, false
		}
		args = append(args, arg)
	}
	return args, true
}

// tupleLiteral writes the elements of a tuple parameter, whose paths agree
// before depth, as one tuple.
func tupleLiteral(elems []Param, depth int, model map[string]sexp) (ast.Expr, bool) {
	out := &ast.TupleLit{}
	for i := 0; i < len(elems); {
		var el ast.Expr
		var ok bool
		if len(elems[i].Path) == depth+1 {
			el, ok = literal(valueOf(model, elems[i]), elems[i])
			i++
		} else {
			j := i + 1
			for j < len(elems) && len(elems[j].Path) > depth+1 && elems[j].Path[depth] == elems[i].Path[depth] {
				j++
			}
			el, ok = tupleLiteral(elems[i:j], depth+1, model)
			i = j
		}
		if !ok {
			return nil, false
		}
		out.Elems = append(out.Elems, el)
	}
	return out, len(out.Elems) >= 2
}

// literal writes a value of the solver's as the literal a program would.
func literal(v sexp, p Param) (ast.Expr, bool) {
	v = unwrapAs(v)
	if p.Elem != nil {
		list := &ast.ListLit{}
		for !v.isAtom() && len(v.list) == 3 && strings.HasPrefix(v.list[0].atom, "cons_") {
			item, ok := literal(v.list[1], *p.Elem)
			if !ok {
				return nil, false
			}
			list.Items = append(list.Items, item)
			v = unwrapAs(v.list[2])
		}
		return list, true
	}
	if !v.isAtom() {
		return nil, false
	}
	switch v.atom {
	case "true", "false":
		return &ast.BoolLit{Value: v.atom == "true"}, true
	}
	if p.Bits != 64 {
		return nil, false
	}
	n := number(v.atom, p)
	if p.Signed {
		return &ast.IntLit{Value: n.Int64()}, n.IsInt64()
	}
	return &ast.UIntLit{Value: n.Uint64()}, n.IsUint64()
}
