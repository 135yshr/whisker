package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// GenerateCalls produces the program that answers calls of targets, pure
// functions of prog, on inputs it reads (see rttesting.ServeCalls): `prove`
// runs it to hold the Lean model of each to the program. Nothing else of the
// program runs but its top-level statements, which a caller keeps to plain
// bindings. notServed says, of each target that cannot be called so, why: a
// parameter of a type whose values cannot be generated.
func (g *Generator) GenerateCalls(prog *ast.Program, targets []string) (code string, notServed map[string]string, err error) {
	want := map[string]bool{}
	for _, name := range targets {
		want[name] = true
	}
	if _, err = g.Generate(prog); err != nil {
		return "", nil, err
	}
	notServed = map[string]string{}
	var served []string
	for _, stmt := range prog.Stmts {
		fn, ok := stmt.(*ast.FuncStmt)
		if !ok || !want[fn.Name] {
			continue
		}
		var params, typeNames []string
		why := ""
		for _, p := range fn.Params {
			tn, reason := g.propTypeName(p, fn.TypeParams)
			if reason == "" && !rttesting.Decodable(tn) {
				reason = "is of a type (" + tn + ") whose values a call is not given"
			}
			if reason != "" {
				why = "parameter " + p.Name + " " + reason
				break
			}
			params = append(params, p.Name)
			typeNames = append(typeNames, tn)
		}
		if why != "" {
			notServed[fn.Name] = why
			continue
		}
		served = append(served, fmt.Sprintf("rt_testing.CallTarget{Name: %q, Params: %s, TypeNames: %s, Fn: func(args ...rt.Value) rt.Value {\n\t\treturn %s\n\t}}",
			fn.Name, quoteStrings(params), quoteStrings(typeNames), g.boxedCall(fn)))
	}
	if len(served) > 0 {
		g.ensureImport("testing")
		if call := g.declareCall(); call != "" {
			g.topLevel = append(g.topLevel, call)
		}
		g.topLevel = append(g.topLevel, "rt_testing.ServeCalls(\n\t"+strings.Join(served, ",\n\t")+")")
	}
	return g.emit(), notServed, nil
}
