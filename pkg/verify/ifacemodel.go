package verify

import (
	"fmt"
	"path/filepath"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go function that takes a modeled interface is read (see goreader): its
// calls of the interface's methods are calls of the model's functions. The
// state of the model is one variable of the whole call: each method call takes
// it and replaces it, in the order Go makes the calls, and only on the path
// that makes the call. The model function is what the method does, so its body
// is stood in for the call, and nothing a contract says of it is taken on
// trust; it is proved on its own, as any function called is.
//
// An interface may also be a field of a struct a constructor made. The value of
// the field is only whether it is nil or the model (see goIface): the state is
// an argument of the call of the method, never kept in the struct. The reader
// refuses a function that is given two such interfaces, so every one that is
// not nil in a call is the one the state is of.
//
// A Go error a model answers is the one its function put in Err, a sentinel or
// an error a Go call gave, which Go code compares with a sentinel. So which Go
// error a value holds (val.goErr) is followed through the model functions, and
// a model that loses it is refused.

// modelRun is one call of a Go function with a model: the model, and the state
// as it is at the point being translated.
type modelRun struct {
	model *checker.GoModel
	state val
}

// hasModels reports whether the program models a Go interface.
func (t *translator) hasModels() bool { return t.info != nil && len(t.info.GoModels) > 0 }

// unitSort is the sort of Unit, which only a program with a model reads: a
// method that answers nothing but an error answers Result[Unit, error].
var unitSort = sort{data: &dataSort{name: "Unit", same: "unit", base: "Unit", show: "Unit",
	variants: []variantSort{{name: "unit", show: "()", ctor: "unit_value"}}}}

// restsOnModel notes that the proof reads the model m.
func (t *translator) restsOnModel(m *checker.GoModel) {
	pos := m.Stmt.Token.Pos
	line := fmt.Sprintf("%s for %s (%s:%d)", m.Stmt.Target(), types.Spell(m.State), filepath.Base(pos.File), pos.Line)
	if !contains(t.models, line) {
		t.models = append(t.models, line)
	}
}

// choose is ite, which also keeps which Go error the value chosen holds where
// the program has a model and both values say.
func (t *translator) choose(cond string, a, b val) val {
	out := ite(cond, a, b)
	if t.hasModels() {
		chooseGoErr(cond, &out, a, b)
	}
	return out
}

func chooseGoErr(cond string, out *val, a, b val) {
	if a.goErr != "" && b.goErr != "" {
		out.goErr = iteTerm(cond, a.goErr, b.goErr)
	}
	if len(out.elems) == len(a.elems) && len(a.elems) == len(b.elems) {
		for i := range out.elems {
			chooseGoErr(cond, &out.elems[i], a.elems[i], b.elems[i])
		}
	}
}

// ifaceValues translates a call of a method of a modeled interface, and
// answers what Go is given back.
func (t *translator) ifaceValues(fr *goFrame, c *goreader.IfaceCall, env map[string]val) ([]val, error) {
	args := make([]val, len(c.Args))
	var recv val
	err := t.goGroup(fr, env, goKids(c), func() error {
		var err error
		if recv, err = t.goExpr(fr, c.Recv, env); err != nil {
			return err
		}
		for i, a := range c.Args {
			v, err := t.goExpr(fr, a, env)
			if err != nil {
				return err
			}
			args[i] = v
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !isGoIface(recv.sort) {
		return nil, unsup("%s: %s calls %s of something that is not an interface that has a model", c.At, fr.f.Qualified, c.Method)
	}
	if recv.term != ifaceModel(recv.sort) {
		// Go panics on a call of a nil interface, once it has the arguments.
		t.goObligation("nil", fmt.Sprintf("the interface %s that %s is called on at %s is not nil (in %s)", c.Recv.Type().Go, c.Method, c.At, fr.f.Qualified), isNilPtr(recv.sort, recv.term))
	}
	return t.ifaceStep(fr, c, args)
}

// ifaceStep calls the model function that stands for the method c calls on
// the Go values args.
func (t *translator) ifaceStep(fr *goFrame, c *goreader.IfaceCall, args []val) ([]val, error) {
	run := t.modelRun
	if run == nil || run.model.Interface.Key != c.Recv.Type().Key {
		return nil, unsup("%s: %s calls %s of %s, whose model is not at hand here", c.At, fr.f.Qualified, c.Method, c.Recv.Type().Go)
	}
	target := run.model.Stmt.Target()
	name, listed := run.model.Funcs[c.Method]
	if !listed {
		return nil, unsup("%s: %s calls %s of %s, which its model does not list (add a line for it to model %s)", c.At, fr.f.Qualified, c.Method, target, target)
	}
	callee, known := t.prog[name]
	if !known {
		return nil, unsup("%s of model %s is not a function it can look through", name, target)
	}
	ft, ret, err := t.signature(callee, len(args)+1, &ast.Ident{Name: name})
	if err != nil {
		return nil, err
	}
	given := make([]val, len(args)+1)
	given[0] = run.state
	for i, a := range args {
		ws, why := t.sortOf(ft.Params[i+1])
		if why != "" {
			return nil, paramRefusal(name, callee.Params[i+1].Name, ft.Params[i+1], why)
		}
		ty := c.Args[i].Type()
		if given[i+1], err = t.fromGo(a, ws, name, &ty); err != nil {
			return nil, err
		}
	}
	out, err := t.callModel(callee, ret, given, fmt.Sprintf("the call of %s by %s at %s", name, fr.f.Qualified, c.At))
	if err != nil {
		return nil, err
	}
	if !out.sort.isTuple() || len(out.elems) != 2 {
		return nil, unsup("%s of model %s does not give (state, result)", name, target)
	}
	next := out.elems[0]
	if t.pc != "true" {
		next = t.choose(t.pc, next, run.state)
	}
	run.state = t.define("model_state", next)
	return t.answerToGo(fr, c, name, out.elems[1])
}

// callModel stands the body of the model function callee in for the call, its
// requires asked of the values Go gave it.
func (t *translator) callModel(callee *ast.FuncStmt, ret sort, args []val, at string) (val, error) {
	if callee == t.fn || t.active[callee.Name] {
		return val{}, unsup("the model function %s depends on itself", callee.Name)
	}
	t.active[callee.Name] = true
	defer delete(t.active, callee.Name)
	cenv := scope{}
	for i, p := range callee.Params {
		if sortsDiffer(args[i].sort, t.paramSort(callee, i)) {
			return val{}, unsup("parameter %s of %s is given a value of another type", p.Name, callee.Name)
		}
		cenv[p.Name] = t.forgetOrigin(t.define(callee.Name+"_"+p.Name, args[i]))
	}
	saved := t.inContract
	t.inContract = true
	t.modelDepth++
	defer func() { t.inContract, t.modelDepth = saved, t.modelDepth-1 }()
	if !contains(t.direct, callee.Name) {
		t.direct = append(t.direct, callee.Name)
	}
	if !contains(t.calls, callee.Name) {
		t.calls = append(t.calls, callee.Name)
	}
	for _, r := range callee.Requires {
		rv, err := t.expr(r, cenv, &boolSort)
		if err != nil {
			return val{}, err
		}
		if !saved {
			t.pendings = append(t.pendings, pending{
				kind: "call", desc: fmt.Sprintf("%s satisfies requires %s of %s", at, ast.ExprString(r), callee.Name),
				goal:   and(t.pc, fmt.Sprintf("(not %s)", rv.term)),
				assume: t.assume, reached: len(t.reached),
			})
		}
		if t.expand {
			t.reached = append(t.reached, t.guard(rv.term))
		}
	}
	return t.expandCall(callee, cenv, ret)
}

// paramSort is the sort of the parameter i of callee, the zero sort where it
// has none.
func (t *translator) paramSort(callee *ast.FuncStmt, i int) sort {
	s, _ := t.sortOf(t.info.FuncTypes[callee.Name].Params[i])
	return s
}

// answerToGo is what Go is given of the answer of the model function name: the
// values of the method c calls, and its error where it has one. Where the
// answer is an Err, Go is given the zero values, as the generated Go does.
func (t *translator) answerToGo(fr *goFrame, c *goreader.IfaceCall, name string, answer val) ([]val, error) {
	results := c.Results
	fails := len(results) > 0 && results[len(results)-1].Kind == goreader.Error
	if fails {
		results = results[:len(results)-1]
	}
	arg := &ast.Ident{Name: "that " + name + " answers"}
	param := func(i int) goreader.Param { return goreader.Param{Name: "result", Type: results[i]} }
	if !fails {
		parts := []val{answer}
		if len(results) > 1 {
			parts = answer.elems
		}
		if len(results) > 0 && len(parts) != len(results) {
			return nil, unsup("%s does not give the %d values %s answers", name, len(results), c.Method)
		}
		out := make([]val, len(results))
		for i := range results {
			v, err := t.toGo(parts[i], param(i), fr.f, arg)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	if len(results) > 1 {
		return nil, unsup("%s: a method that gives several values and an error is not supported", c.At)
	}
	if answer.sort.data == nil {
		return nil, unsup("%s does not give a Result", name)
	}
	okV, hasOk := answer.sort.data.variant(prelude.Ok)
	if !hasOk || len(okV.fields) != 1 {
		return nil, unsup("%s does not give a Result", name)
	}
	if answer.goErr == "" {
		return nil, unsup("which Go error %s answers is not known where Go calls %s: write its Err with a sentinel (pkg.errX) or with the error a Go call gave", name, c.Method)
	}
	var out []val
	if len(results) == 1 {
		isOk := answer.sort.data.tester(okV, answer.term)
		f := okV.fields[0]
		saved := t.pc
		t.pc = and(saved, isOk)
		v, err := t.toGo(val{term: fmt.Sprintf("(%s %s)", f.sel, answer.term), sort: f.sort}, param(0), fr.f, arg)
		t.pc = saved
		if err != nil {
			return nil, err
		}
		zero := t.goZero(results[0])
		got := val{term: iteTerm(isOk, v.term, zero.term), sort: zero.sort}
		if zero.isNil != "" {
			vNil := v.isNil
			if vNil == "" {
				vNil = "false"
			}
			got.isNil = iteTerm(isOk, vNil, zero.isNil)
		}
		out = append(out, t.define(goVar(fr.f, "answer"), got))
	}
	return append(out, val{term: answer.goErr, sort: t.goSort(c.Results[len(c.Results)-1])}), nil
}

// notRead says why the Go function or method that mc calls is not read.
func (t *translator) notRead(mc checker.GoModelCall) string {
	if purity, has := t.info.GoPackages.(types.GoPurity); has && mc.Name != "" {
		if pure, why := purity.Pure(mc.Path, mc.Name); !pure && why != "" {
			return why
		}
	}
	return "the Go function is not read"
}
