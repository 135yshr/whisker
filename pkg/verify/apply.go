package verify

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// onlyApplied is what a refusal says of a function value that is anything but
// bound to a local, or a parameter, and called.
const onlyApplied = "a function can be bound to a local, or be a parameter, and called, but not returned, stored in a list or tuple, or passed to another function"

// maxLamDepth bounds how many lambda bodies are open at once.
const maxLamDepth = 32

// declareFn declares a parameter of a function type as an uninterpreted
// function. The function is pure (the checker gives a function that is not
// marked as having effects no way to do any, and a function with effects does
// not fit a pure function type), so it gives the same result for the same
// arguments, and the proof holds for every such function. An argument or a
// result that is a tuple, or itself a function, is refused.
func (t *translator) declareFn(name string, ft types.FuncType) (*fnVal, error) {
	if ft.Effect {
		return nil, unsup("parameter %s is a function with side effects, so the function is not pure", name)
	}
	fv := &fnVal{}
	var smts []string
	for _, p := range ft.Params {
		s, why := t.sortOf(p)
		if why != "" {
			return nil, unsup("parameter %s is a function whose argument is not supported: %s", name, why)
		}
		if s.isTuple() {
			return nil, unsup("parameter %s is a function that takes a tuple, which is not supported", name)
		}
		fv.params = append(fv.params, s)
		smts = append(smts, s.smt())
	}
	ret, why := t.sortOf(ft.Return)
	if why != "" {
		return nil, unsup("parameter %s is a function whose result is not supported: %s", name, why)
	}
	if ret.isTuple() {
		return nil, unsup("parameter %s is a function that returns a tuple, which is not supported", name)
	}
	if ret.hasGoStruct() {
		// As with a parameter that holds one (see translate): the function
		// a caller passes may return a nil pointer from Go.
		return nil, unsup("parameter %s is a function whose result holds a Go struct, which a caller's function may give as a nil pointer from Go, which is not read", name)
	}
	fv.ret = ret
	fv.uf = sym(name)
	if t.used[fv.uf] {
		fv.uf = t.fresh(name)
	}
	t.used[fv.uf] = true
	t.ufs = true
	t.decls = append(t.decls, fmt.Sprintf("(declare-fun %s (%s) %s)", fv.uf, strings.Join(smts, " "), ret.smt()))
	return fv, nil
}

// fnValue reads e as a function value: a lambda, which takes the scope it is
// written in, a name that holds a function, or a top-level pure function. The
// second result is false when e is none of them, and is then to be read as an
// expression.
func (t *translator) fnValue(e ast.Expr, env scope) (*fnVal, bool, error) {
	switch e := e.(type) {
	case *ast.LambdaExpr:
		if e.Effect {
			return nil, false, unsup("it uses a lambda (%s) with side effects", "fn")
		}
		if e.Body == nil && e.Block == nil {
			return nil, false, unsup("it uses a lambda (%s) with no body", "fn")
		}
		return &fnVal{lam: e, env: env}, true, nil
	case *ast.Ident:
		if v, ok := env[e.Name]; ok {
			return v.fn, v.fn != nil, nil
		}
		if !t.info.FuncRefs[e] {
			return t.ctorValue(e)
		}
		callee, ok := t.prog[e.Name]
		if !ok {
			return nil, false, nil
		}
		if callee.Effect {
			return nil, false, unsup("it uses %s, which has side effects, as a value", e.Name)
		}
		return &fnVal{named: callee}, true, nil
	}
	return nil, false, nil
}

// calledFn is fnValue for the function of a call: it is a function value only
// when it is a lambda written there or a name that holds one, not when it names
// a top-level function, which a call reads as a call of that function.
func (t *translator) calledFn(e ast.Expr, env scope) (*fnVal, bool, error) {
	if id, ok := e.(*ast.Ident); ok {
		if v, in := env[id.Name]; !in || v.fn == nil {
			return nil, false, nil
		}
	}
	return t.fnValue(e, env)
}

// fnArg reads the i-th argument of a call of fv. What a lambda is applied to
// may itself be a function, which its body then applies.
func (t *translator) fnArg(fv *fnVal, i int, e ast.Expr, env scope) (val, error) {
	if fv.lam != nil {
		if arg, ok, err := t.fnValue(e, env); err != nil {
			return val{}, err
		} else if ok {
			return val{fn: arg}, nil
		}
	}
	return t.expr(e, env, t.argHint(fv, i))
}

// argHint is the sort a literal takes as the i-th argument of fv, when it is
// known from the function's type.
func (t *translator) argHint(fv *fnVal, i int) *sort {
	var ty types.Type
	switch {
	case fv.ctor != nil:
		if fields := fv.ctor.data.variants[0].fields; i < len(fields) {
			s := fields[i].sort
			return &s
		}
		return nil
	case fv.uf != "":
		if i < len(fv.params) {
			s := fv.params[i]
			return &s
		}
		return nil
	case fv.named != nil:
		if ft, ok := t.info.FuncTypes[fv.named.Name]; ok && i < len(ft.Params) {
			ty = ft.Params[i]
		}
	case fv.lam != nil:
		if ft, ok := types.Unwrap(t.info.ExprTypes[fv.lam]).(types.FuncType); ok && i < len(ft.Params) {
			ty = ft.Params[i]
		}
	}
	if ty == nil {
		return nil
	}
	if s, why := sortIn(ty); why == "" {
		return &s
	}
	return nil
}

// applyFn applies a function value to arguments already translated, and gives
// the value it returns. It is how a call of a lambda, of a local that holds
// one, of a named function used as a value and of a function-typed parameter
// is read, and how a translated builtin applies the function it is given to the
// values it picks.
//
//   - A lambda is inlined: its parameters are bound to the arguments, in the
//     scope it was written in, and its body is translated here, so a division
//     or an overflow in it is an obligation under the path condition of the
//     place it is applied, as the same code written there would be.
//   - A named function is applied by its contract, as a call is.
//   - A function-typed parameter is an uninterpreted function.
//
// shown is the expression a reason and an obligation write the application as.
func (t *translator) applyFn(fv *fnVal, args []val, shown ast.Expr) (val, error) {
	switch {
	case fv.ctor != nil:
		return t.applyCtor(*fv.ctor, args, shown)
	case fv.named != nil:
		_, ret, err := t.signature(fv.named, len(args), shown)
		if err != nil {
			return val{}, err
		}
		for _, a := range args {
			if a.fn != nil {
				return val{}, unsup("a function is passed to %s, which is not supported: %s", fv.named.Name, onlyApplied)
			}
		}
		return t.callNamed(fv.named, ret, args, shown)
	case fv.uf != "":
		if len(args) != len(fv.params) {
			return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
		}
		terms := make([]string, len(args))
		for i, a := range args {
			if a.fn != nil || !a.sort.equal(fv.params[i]) {
				return val{}, unsup("the call %s passes something the function does not take (%s)", ast.ExprString(shown), onlyApplied)
			}
			terms[i] = a.term
		}
		term := fv.uf
		if len(terms) > 0 {
			term = "(" + fv.uf + " " + strings.Join(terms, " ") + ")"
		}
		return val{term: term, sort: fv.ret}, nil
	}
	lam := fv.lam
	if len(args) != len(lam.Params) {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	if t.lamDepth >= maxLamDepth {
		return val{}, unsup("it applies lambdas more than %d deep", maxLamDepth)
	}
	t.lamDepth++
	defer func() { t.lamDepth-- }()
	env := fv.env
	for i, p := range lam.Params {
		a := args[i]
		if a.fn == nil {
			s := a.suffixOf
			a = t.forgetOrigin(t.define(p.Name, a))
			a.suffixOf = s
		}
		env = env.with(p.Name, a)
	}
	var hint *sort
	if ft, ok := types.Unwrap(t.info.ExprTypes[lam]).(types.FuncType); ok && ft.Return != nil {
		if s, why := sortIn(ft.Return); why == "" {
			hint = &s
		}
	}
	var out val
	var err error
	if lam.Body != nil {
		out, err = t.expr(lam.Body, env, hint)
	} else {
		out, err = t.valueBlock(lam.Block, env, hint)
	}
	if err != nil {
		return val{}, err
	}
	if out.fn != nil {
		return out, nil
	}
	return t.withoutOrigin(out), nil
}
