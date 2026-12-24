package checker

import (
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/types"
)

// This file is the checker's half of a model of a Go interface: each function
// a model names is held to the method it stands for, and a Go function that
// takes the interface is called with the model's state in that place.

// GoModel is what the checker settled of a model of a Go interface.
type GoModel struct {
	// Stmt is the model as it is written.
	Stmt      *ast.ModelStmt
	Interface *types.GoInterface
	// State is the type of the state the model functions keep.
	State types.Type
	// Funcs names the function that stands for each method listed, by the
	// name Go spells the method with.
	Funcs map[string]string
}

// GoModelCall is a call of a Go function that takes a modeled interface: the
// model, and the position of the argument that is its state.
type GoModelCall struct {
	Model *GoModel
	Index int
}

// UsesModel answers the model the code under root calls a Go function with,
// or nil when it calls none with one.
func (info *TypeInfo) UsesModel(root ast.Node) *GoModel {
	for n := range ast.Preorder(root) {
		if m, ok := n.(*ast.MemberExpr); ok {
			if call, ok := info.GoModelCalls[m]; ok {
				return call.Model
			}
		}
	}
	return nil
}

// errorWord is how a program with a model writes the type of a Go error.
const errorWord = "error"

// checkModel holds a model to the interface it names, and records it.
func (c *Checker) checkModel(s *ast.ModelStmt) {
	state := c.resolveTypeExpr(s.State)
	if !c.goImports[s.Pkg] {
		c.addError(s.Token.Pos, "model %s: %s is not a Go package imported with import go", s.Target(), s.Pkg)
		return
	}
	ifaces, ok := c.goPackages.(types.GoInterfaces)
	if !ok {
		return
	}
	member, err := c.goPackages.Member(c.info.ImportNames[s.Pkg], s.Name)
	if err != nil {
		c.addError(s.Token.Pos, "model %s: %v", s.Target(), err)
		return
	}
	if member.Kind != types.GoTypeMember {
		c.addError(s.Token.Pos, "model %s: %s is not an interface", s.Target(), s.Target())
		return
	}
	iface, err := ifaces.Interface(member.Path, member.Name)
	if err != nil {
		c.addError(s.Token.Pos, "model %s: %v", s.Target(), err)
		return
	}
	if other, ok := c.info.GoModels[iface.Key]; ok {
		c.addError(s.Token.Pos, "model %s: the interface already has a model, at %s", s.Target(), other.Stmt.Token.Pos)
		return
	}
	model := &GoModel{Stmt: s, Interface: iface, State: state, Funcs: map[string]string{}}
	c.info.GoModels[iface.Key] = model
	if reader, ok := c.goPackages.(types.GoModelReader); ok {
		// A function that takes the interface may now be read, and so be pure.
		reader.ModelInterface(iface.Key)
	}
	names := make([]string, len(iface.Methods))
	byName := map[string]types.GoMethod{}
	for i, m := range iface.Methods {
		names[i], byName[m.Name] = m.Name, m
	}
	for _, line := range s.Methods {
		pick, candidates := gopkg.Match(line.Method, names)
		switch _, listed := model.Funcs[pick]; {
		case pick == "" && len(candidates) > 0:
			c.addError(line.Token.Pos, "model %s: several methods of it are named like %s (%s); write the one you mean as Go spells it",
				s.Target(), line.Method, strings.Join(candidates, ", "))
		case pick == "":
			c.addError(line.Token.Pos, "model %s: %s has no method %s", s.Target(), s.Target(), line.Method)
		case listed:
			c.addError(line.Token.Pos, "model %s: %s is listed twice", s.Target(), line.Method)
		default:
			model.Funcs[pick] = line.Func
			c.checkModelFunc(model, line, byName[pick])
		}
	}
}

// checkModelFunc holds the function of one line of a model to its method: it
// takes the state and then what the method takes, and gives the state and what
// the method gives.
func (c *Checker) checkModelFunc(model *GoModel, line ast.ModelMethod, method types.GoMethod) {
	written := model.Stmt.Target()
	if method.Unsupported != "" {
		c.addError(line.Token.Pos, "model %s: %s cannot be modeled: %s", written, line.Method, method.Unsupported)
		return
	}
	ft, ok := c.info.FuncTypes[line.Func]
	switch {
	case !ok:
		c.addError(line.FuncPos, "model %s: %s is not a function of this program", written, line.Func)
		return
	case len(ft.TypeParams) > 0:
		c.addError(line.FuncPos, "model %s: %s is generic, and a model function cannot be", written, line.Func)
		return
	case ft.Effect:
		c.addError(line.FuncPos, "model %s: %s has side effects, and a model function must be pure", written, line.Func)
		return
	}
	want := types.FuncType{
		Params: append([]types.Type{model.State}, method.Params...),
		Return: types.TupleType{Elems: []types.Type{model.State, c.goOutcome(method.Results, method.Fails)}},
	}
	if !sameModelTypes(want.Params, ft.Params) || !sameModelType(want.Return, ft.Return) {
		c.addError(line.FuncPos, "model %s: %s = %s: %s has to be %s, but it is %s",
			written, line.Method, line.Func, line.Func, types.Type(want), types.Type(ft))
	}
}

// goOutcome is the type of what a Go method with these results gives, a
// trailing error making it a Result.
func (c *Checker) goOutcome(results []types.Type, fails bool) types.Type {
	value, _ := types.GoFunc{Results: results}.Outcome()
	if fails {
		return c.resultType(value)
	}
	return value
}

// sameModelType reports whether a model function's type got stands for want.
// A part of want that Whisker has no shape for takes any type; a part of got
// that is not written stands for nothing else.
func sameModelType(want, got types.Type) bool {
	if want == nil || types.IsAny(types.Unwrap(want)) {
		return true
	}
	if got == nil || types.IsAny(types.Unwrap(got)) {
		return false
	}
	w, g := types.Unwrap(want), types.Unwrap(got)
	if types.IsHeldError(w) {
		return types.IsHeldError(g)
	}
	switch w := w.(type) {
	case types.TupleType:
		g, ok := g.(types.TupleType)
		return ok && sameModelTypes(w.Elems, g.Elems)
	case types.ListType:
		g, ok := g.(types.ListType)
		return ok && sameModelType(w.Elem, g.Elem)
	case types.MapType:
		g, ok := g.(types.MapType)
		return ok && sameModelType(w.Val, g.Val)
	case types.SumType:
		g, ok := g.(types.SumType)
		return ok && w.Name == g.Name && sameModelTypes(w.Args, g.Args)
	case types.StructType:
		g, ok := g.(types.StructType)
		return ok && w.Name == g.Name && sameModelTypes(w.Args, g.Args)
	}
	return w.Equals(g) || g.Equals(w)
}

func sameModelTypes(want, got []types.Type) bool {
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if !sameModelType(want[i], got[i]) {
			return false
		}
	}
	return true
}

// modeledParams are the positions of the parameters of f that are an interface
// with a model.
func (c *Checker) modeledParams(f *types.GoFunc) []int {
	var at []int
	for i, p := range f.Params {
		if _, ok := c.info.GoModels[p.Iface]; ok && p.Iface != "" {
			at = append(at, i)
		}
	}
	return at
}

// modelCall settles the call of a Go function f that takes a modeled
// interface: it is called with the model's state there. It answers the model
// and the position of that argument, or nil when the call takes no model.
func (c *Checker) modelCall(e *ast.CallExpr, f *types.GoFunc, name string) (model *GoModel, index int) {
	m, ok := e.Fn.(*ast.MemberExpr)
	at := c.modeledParams(f)
	if !ok || len(at) == 0 {
		return nil, -1
	}
	switch {
	case len(at) > 1:
		c.addError(e.Token.Pos, "%s takes %d interfaces that have a model; a call with more than one is not supported", name, len(at))
		return nil, -1
	case f.Variadic && at[0] == len(f.Params)-1:
		c.addError(e.Token.Pos, "%s takes any number of an interface that has a model, which is not supported", name)
		return nil, -1
	}
	model = c.info.GoModels[f.Params[at[0]].Iface]
	c.info.GoModelCalls[m] = GoModelCall{Model: model, Index: at[0]}
	return model, at[0]
}

// checkModeledValue refuses a Go function that takes a modeled interface held
// as a value: only a call of it passes a state in and hands one back.
func (c *Checker) checkModeledValue(m *ast.MemberExpr) {
	if len(c.info.GoModels) == 0 || c.calledMembers[m] {
		return
	}
	member, ok := c.goMember(m)
	if !ok || member.Kind != types.GoFuncMember || member.Func == nil {
		return
	}
	if at := c.modeledParams(member.Func); len(at) > 0 {
		c.addError(m.Token.Pos, "%s takes %s, which has a model, so it can only be called, not held as a value",
			ast.ExprStringSpelled(m), c.info.GoModels[member.Func.Params[at[0]].Iface].Stmt.Target())
	}
}
