package codegen

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/types"
)

// modelCall answers the model the call of member passes a state to, when the
// checker found it calls a Go function that takes a modeled interface.
func (g *Generator) modelCall(member *ast.MemberExpr) (checker.GoModelCall, bool) {
	if g.typeInfo == nil {
		return checker.GoModelCall{}, false
	}
	mc, ok := g.typeInfo.GoModelCalls[member]
	return mc, ok
}

// answerShape is where what a call with a model answers, beside the state,
// holds a Rune.
func answerShape(t types.Type) string {
	if t != nil {
		if tt, ok := types.Unwrap(t).(types.TupleType); ok && len(tt.Elems) == 2 {
			return types.RuneShape(tt.Elems[1])
		}
	}
	return ""
}

// genModelCall emits the call of a Go function that takes a modeled interface:
// the state at mc.Index is held by a Go value that implements the interface.
func (g *Generator) genModelCall(mc checker.GoModelCall, pkg, wrote, member, argStr string, t types.Type) string {
	if mc.Held {
		what := wrote + "." + member
		call := fmt.Sprintf("rt.CallGo(%q, go_%s.%s, args...)", what, pkg, g.goMemberName(pkg, member))
		return g.genHeldModelCall(mc, what, mc.Index, call, argStr, t)
	}
	name := g.declareModel(mc.Model)
	shape := answerShape(t)
	return fmt.Sprintf("func() rt.Value {\n\t__m := &%s{}\n\treturn rt.CallGoModel(%q, go_%s.%s, __m, &__m.state, %d, %q, %s)\n}()",
		name, wrote+"."+member, pkg, g.goMemberName(pkg, member), mc.Index, shape, argStr)
}

// genHeldMethodCall emits the call of a method on objCode, a Go value, that is
// given a struct that holds a modeled interface: its receiver, or an argument.
func (g *Generator) genHeldMethodCall(mc checker.GoModelCall, objCode, member, argStr string, t types.Type) string {
	call := fmt.Sprintf("rt.CallMember(args[0], %q, args[1:]...)", member)
	return g.genHeldModelCall(mc, member, mc.Index+1, call, objCode+", "+argStr, t)
}

// genHeldModelCall emits call, made with the arguments argStr but for the one at
// at, the state of a model that the struct before it holds.
func (g *Generator) genHeldModelCall(mc checker.GoModelCall, what string, at int, call, argStr string, t types.Type) string {
	return fmt.Sprintf("rt.CallHeldModel(%q, (*%s)(nil), %q, %d, %q, func(args []rt.Value) rt.Value { return %s }, %s)",
		what, g.declareModel(mc.Model), mc.Model.Interface.Key, at, answerShape(t), call, argStr)
}

// declareModel declares, once, the Go type that implements the interface of
// model with the model's functions, and answers its name.
func (g *Generator) declareModel(model *checker.GoModel) string {
	// Named by the interface, not by how it is spelled: foo_B.C and foo.B_C
	// are two interfaces.
	if name, done := g.modelNames[model.Interface.Key]; done {
		return name
	}
	if g.modelDecls == nil {
		g.modelNames, g.modelDecls, g.modelImports = map[string]string{}, map[string]string{}, map[string]string{}
	}
	name := fmt.Sprintf("__model_%d", len(g.modelNames))
	g.modelNames[model.Interface.Key] = name // taken, should a model function call Go with it
	var b strings.Builder
	fmt.Fprintf(&b, "// %s implements %s with its model.\ntype %s struct{ state rt.ModelState }\n", name, model.Stmt.Target(), name)
	for _, m := range model.Interface.Methods {
		g.writeModelMethod(&b, name, model, m)
	}
	g.modelDecls[name] = b.String()
	maps.Copy(g.modelImports, model.Interface.Imports)
	return name
}

// writeModelMethod writes the method m of the type name. A method the model
// does not list ends the program: nothing says what it does.
func (g *Generator) writeModelMethod(b *strings.Builder, name string, model *checker.GoModel, m types.GoMethod) {
	var params []string
	if m.Context != "" {
		params = append(params, "_ "+m.Context)
	}
	for i, p := range m.ParamGo {
		if m.Variadic && i == len(m.ParamGo)-1 {
			p = "..." + strings.TrimPrefix(p, "[]")
		}
		params = append(params, fmt.Sprintf("__p%d %s", i, p))
	}
	results := slices.Clone(m.ResultGo)
	if m.Fails {
		results = append(results, "error")
	}
	fmt.Fprintf(b, "\nfunc (__m *%s) %s(%s) (%s) {\n", name, m.Name, strings.Join(params, ", "), strings.Join(results, ", "))
	// Go may recover a panic that ends the program; it is kept for CallGoModel.
	b.WriteString("\tdefer __m.state.Keep()\n")
	fn, listed := model.Funcs[m.Name]
	ft, known := g.typeInfo.FuncTypes[fn]
	if !listed || !known {
		written := model.Stmt.Target()
		fmt.Fprintf(b, "\trt.Defectf(\"%%s\", %q)\n\tpanic(nil)\n}\n",
			fmt.Sprintf("error: Go called %s of %s, which its model does not list; add a line for it to model %s", m.Name, written, written))
		return
	}
	args := []string{fmt.Sprintf("%q", fn), g.genPartialCall(fn, ft, nil)}
	for i := range m.ParamGo {
		args = append(args, g.goRunes(fmt.Sprintf("rt.FromGo(__p%d)", i), m.Params[i]))
	}
	fmt.Fprintf(b, "\t__r := __m.state.Step(%s)\n\t_ = __r\n", strings.Join(args, ", "))
	value := "__r"
	if m.Fails {
		value = "__v"
		fmt.Fprintf(b, "\t__v, __err := rt.ModelResult(%q, __r)\n\t_ = __v\n\tif __err != nil {\n", fn)
		var zeros []string
		for i, r := range m.ResultGo {
			fmt.Fprintf(b, "\t\tvar __z%d %s\n", i, r)
			zeros = append(zeros, fmt.Sprintf("__z%d", i))
		}
		fmt.Fprintf(b, "\t\treturn %s\n\t}\n", strings.Join(append(zeros, "__err"), ", "))
	}
	var out []string
	for i, r := range m.ResultGo {
		v := value
		if len(m.ResultGo) > 1 {
			v = fmt.Sprintf("rt.ModelElem(%q, %s, %d)", fn, value, i)
		}
		out = append(out, fmt.Sprintf("rt.ModelValue[%s](%q, %s)", r, fn, v))
	}
	if m.Fails {
		out = append(out, "nil")
	}
	if len(out) > 0 {
		fmt.Fprintf(b, "\treturn %s\n", strings.Join(out, ", "))
	}
	b.WriteString("}\n")
}

// writeModelImports writes the imports the model types spell Go types with.
func (g *Generator) writeModelImports(b *strings.Builder) {
	for _, alias := range slices.Sorted(maps.Keys(g.modelImports)) {
		fmt.Fprintf(b, "import %s %q\n", alias, g.modelImports[alias])
	}
}

// writeModelDecls writes the types that implement the modeled interfaces the
// program passes to Go.
func (g *Generator) writeModelDecls(b *strings.Builder) {
	for _, name := range slices.Sorted(maps.Keys(g.modelDecls)) {
		b.WriteString(g.modelDecls[name])
		b.WriteString("\n")
	}
}
