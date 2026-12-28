package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// propFunc is a prop_ function found in a test file: its parameters, the
// generator type each is made by, and the examples its body listed with
// seed(...).
type propFunc struct {
	name      string
	params    []string
	typeNames []string
	examples  []string // Go expressions: one []rt.Value literal per example
}

// propTypeName names the generator for a parameter's annotation. The bool is
// false, with the reason in the string, when the parameter cannot be
// generated. typeParams are those of the function the parameter is of.
func (g *Generator) propTypeName(p ast.Param, typeParams []ast.TypeParam) (typeName, reason string) {
	if p.TypeAnn == nil {
		return "", "has no type annotation, so there is nothing to generate it from"
	}
	return g.propTypeExpr(p.TypeAnn, typeParams)
}

// propTypeExpr names the generator for a type: a scalar by its name, a list
// by "list" (of ints) or "list[T]" with the name of its element's generator,
// and the other kinds as rttesting.GenFor reads them, with the declared types
// they reach recorded for the program to describe (see genTypeName).
func (g *Generator) propTypeExpr(texpr ast.TypeExpr, typeParams []ast.TypeParam) (typeName, reason string) {
	name, culprit := g.genTypeName(texpr, typeParams)
	if culprit != "" {
		return "", fmt.Sprintf("has a type (%s) that cannot be generated (use %s)", cannotGenerate(texpr, culprit), g.propTypeList())
	}
	return name, ""
}

// addPropFunc checks a prop_ function and records it, with its body as an
// ordinary boxed function the runner can call. The seed(...) calls are the
// examples run before the generated inputs; they are dropped from the body.
func (g *Generator) addPropFunc(fn *ast.FuncStmt) error {
	if len(fn.Params) == 0 {
		return fmt.Errorf("error: property function %s takes no parameters, so there is nothing to generate", fn.Name)
	}
	// A property is run on inputs the generator makes, whatever they are; a
	// precondition would turn some of them into failures and a postcondition
	// would be checked by nothing. Say so, rather than ignore the clauses.
	if hasContract(fn) {
		return fmt.Errorf("error: property function %s cannot carry a contract (requires / ensures): state what it checks with assert", fn.Name)
	}
	pf := propFunc{name: fn.Name}
	for _, p := range fn.Params {
		tn, why := g.propTypeName(p, fn.TypeParams)
		if why != "" {
			return fmt.Errorf("error: property function %s: parameter %s %s", fn.Name, p.Name, why)
		}
		pf.params = append(pf.params, p.Name)
		pf.typeNames = append(pf.typeNames, tn)
	}
	// An example is worked out before the body runs, where nothing the body
	// binds, and no parameter, exists yet.
	local := map[string]bool{}
	for _, p := range fn.Params {
		local[p.Name] = true
	}
	bodyNames(fn.Body, local)
	for i, seed := range extractSeeds(fn) {
		if len(seed) != len(fn.Params) {
			return errFuzzNotChecked("property function %s: seed %d has %d values but function takes %d parameters", fn.Name, i+1, len(seed), len(fn.Params))
		}
		for _, e := range seed {
			for _, n := range ast.IdentNames(e) {
				if local[n] {
					return errFuzzNotChecked("property function %s: seed %d uses %s, which the function binds", fn.Name, i+1, n)
				}
			}
		}
		vals := make([]string, len(seed))
		for j, e := range seed {
			vals[j] = g.genExprBoxed(e)
		}
		pf.examples = append(pf.examples, "{"+strings.Join(vals, ", ")+"}")
	}
	g.funcs = append(g.funcs, g.genFuzzBodyFunc(fn))
	g.propFuncs = append(g.propFuncs, pf)
	return nil
}

// GenerateProperty is GenerateTest for a program that runs the property name
// of prog once, on args, as a test function is run: verify asks it whether an
// input the solver found falsifies the property as `whisker test` would.
func (g *Generator) GenerateProperty(prog *ast.Program, name string, args []ast.Expr) (string, error) {
	g.only, g.onlyArgs = name, args
	g.CountSteps()
	return g.GenerateTest(prog)
}

// GeneratePropertyTrial is GenerateTest for a program that tries each property
// of prog on generated inputs, as GenerateTrial tries a contract: each prints
// its trial, and EnvTrialFunc keeps a run to one of them.
//
// notTried says, of each property that cannot be tried, why.
func (g *Generator) GeneratePropertyTrial(prog *ast.Program) (code string, notTried map[string]string, err error) {
	g.tryProps, g.goStructs = true, true
	g.notTried = map[string]string{}
	g.CountSteps()
	code, err = g.GenerateTest(prog)
	return code, g.notTried, err
}

// emitPropTrial writes the call that tries one property. Its seed(...) inputs
// are left to `whisker test`.
func (g *Generator) emitPropTrial(pf propFunc) string {
	args := make([]string, len(pf.params))
	for i := range args {
		args[i] = fmt.Sprintf("args[%d]", i)
	}
	return fmt.Sprintf("\trt_testing.TryProperty(%q, %s, %s, func(args ...rt.Value) rt.Value {\n\t\treturn %s(%s)\n\t})\n",
		pf.name, quoteStrings(pf.params), quoteStrings(pf.typeNames), pf.name, strings.Join(args, ", "))
}

// emitPropertyRun writes the one run of the property GenerateProperty names.
func (g *Generator) emitPropertyRun(pf propFunc) string {
	args := make([]string, len(g.onlyArgs))
	for i, a := range g.onlyArgs {
		args[i] = g.genExprBoxed(a)
	}
	// A run that fills the stack says nothing of the property: see
	// rt.LeaveStackToGo.
	return fmt.Sprintf("\trt.LeaveStackToGo()\n\trt.ExitAfterSteps(%d)\n\trt_testing.Run(rt.NewString(%q), rt.NewFunc(%q, func(...rt.Value) rt.Value {\n\t\treturn %s(%s)\n\t}))\n",
		rttesting.RunSteps, pf.name, pf.name, pf.name, strings.Join(args, ", "))
}

// emitPropCall writes the call that runs one prop_ function from main.
func (g *Generator) emitPropCall(pf propFunc) string {
	var b strings.Builder
	quote := func(xs []string) string {
		q := make([]string, len(xs))
		for i, x := range xs {
			q[i] = fmt.Sprintf("%q", x)
		}
		return "[]string{" + strings.Join(q, ", ") + "}"
	}
	args := make([]string, len(pf.params))
	for i := range args {
		args[i] = fmt.Sprintf("args[%d]", i)
	}
	fmt.Fprintf(&b, "\trt_testing.Prop(%q, %s, %s, [][]rt.Value{%s}, func(args ...rt.Value) rt.Value {\n",
		pf.name, quote(pf.params), quote(pf.typeNames), strings.Join(pf.examples, ", "))
	fmt.Fprintf(&b, "\t\treturn %s(%s)\n", pf.name, strings.Join(args, ", "))
	b.WriteString("\t})\n")
	return b.String()
}

// bodyNames adds the names a property body binds at its top level, where a
// seed is written. A name bound inside a nested block is not in scope there, so
// a seed using that name means the top-level one.
func bodyNames(stmts []ast.Stmt, into map[string]bool) {
	for _, stmt := range stmts {
		if s, ok := stmt.(*ast.VarStmt); ok {
			into[s.Name] = true
		}
	}
}

// basicWord is how a program writes the type the AST holds under name: Int for
// int, UInt for uint, any other name (List, Dict) as it is.
func basicWord(name string) string {
	switch name {
	case "int":
		return "Int"
	case "float":
		return "Float"
	case "uint":
		return "UInt"
	case "rune":
		return "Rune"
	case "string":
		return "String"
	case "bool":
		return "Bool"
	case "unit":
		return "Unit"
	}
	return name
}

// propTypeList names the types a property parameter may have.
func (g *Generator) propTypeList() string {
	return "Int, UInt, Rune, Float, String, Bool, Unit, List, Dict, Option, Result, a tuple, or a type declared from these"
}
