package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// A proof that reads Go against a model of an interface takes the model on
// trust: a model whose method always fails proves a contract of nearly
// anything. So a model added, removed or bound otherwise, and a change to what
// its functions do, is reported as a contract loosened is. Whether a change
// makes a proof weaker cannot be told, so every change is reported.

// guardModels reports how the models of the old program differ from those of
// the new one.
func guardModels(file string, oldProg, newProg *ast.Program) []string {
	before, after := modelStmts(oldProg), modelStmts(newProg)
	var out []string
	for _, target := range slices.Sorted(maps.Keys(before)) {
		if _, kept := after[target]; !kept {
			out = append(out, fmt.Sprintf("%s: model %s removed", file, target))
		}
	}
	for _, target := range slices.Sorted(maps.Keys(after)) {
		now := after[target]
		was, had := before[target]
		if !had {
			out = append(out, fmt.Sprintf("%s: model %s added, which proofs may rest on", file, target))
			continue
		}
		if typeText(was.State) != typeText(now.State) {
			out = append(out, fmt.Sprintf("%s: model %s: the type of its state changed", file, target))
		}
		if b, a := modelBinding(was), modelBinding(now); b != a {
			out = append(out, fmt.Sprintf("%s: model %s: bound otherwise: %s, now %s", file, target, b, a))
		}
		out = append(out, changedModelDefs(file, target, []*ast.ModelStmt{was, now}, oldProg, newProg)...)
	}
	return out
}

// guardModelsOfTests reports the changes to the definitions of a source file
// that the models of its test file rest on: the test file is read with the
// source, and may not have changed itself.
func guardModelsOfTests(file string, tests, oldProg, newProg *ast.Program) []string {
	models := modelStmts(tests)
	var out []string
	for _, target := range slices.Sorted(maps.Keys(models)) {
		joined := func(p *ast.Program) *ast.Program {
			return &ast.Program{Stmts: append(slices.Clone(p.Stmts), tests.Stmts...)}
		}
		out = append(out, changedModelDefs(file, target, []*ast.ModelStmt{models[target]}, joined(oldProg), joined(newProg))...)
	}
	return out
}

func modelStmts(p *ast.Program) map[string]*ast.ModelStmt {
	models := map[string]*ast.ModelStmt{}
	for _, s := range p.Stmts {
		if m, ok := s.(*ast.ModelStmt); ok {
			models[m.Target()] = m
		}
	}
	return models
}

// modelBinding is what a model binds: the function of each method, whatever
// order they are written in.
func modelBinding(m *ast.ModelStmt) string {
	lines := make([]string, len(m.Methods))
	for i, l := range m.Methods {
		lines[i] = l.Method + " = " + l.Func
	}
	slices.Sort(lines)
	return strings.Join(lines, ", ")
}

// changedModelDefs reports each function and top-level binding that the
// functions of the models rest on, directly or through others, and that is
// not now as it was.
func changedModelDefs(file, target string, models []*ast.ModelStmt, oldProg, newProg *ast.Program) []string {
	oldDefs, newDefs := topDefs(oldProg), topDefs(newProg)
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] || oldDefs[name] == nil && newDefs[name] == nil {
			return
		}
		seen[name] = true
		for _, defs := range []map[string][]ast.Stmt{oldDefs, newDefs} {
			for _, s := range defs[name] {
				for n := range ast.Preorder(s) {
					if id, ok := n.(*ast.Ident); ok {
						walk(id.Name)
					}
				}
			}
		}
	}
	for _, m := range models {
		for _, l := range m.Methods {
			walk(l.Func)
		}
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(seen)) {
		// One that was not there is new with what now names it, which is
		// reported.
		if was := oldDefs[name]; was != nil && shape(was) != shape(newDefs[name]) {
			out = append(out, fmt.Sprintf("%s: model %s: %s changed, which proofs rest on", file, target, name))
		}
	}
	return out
}

// topDefs are the functions and bindings of the top level of p, by name.
func topDefs(p *ast.Program) map[string][]ast.Stmt {
	defs := map[string][]ast.Stmt{}
	for _, s := range p.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			defs[s.Name] = append(defs[s.Name], s)
		case *ast.VarStmt:
			defs[s.Name] = append(defs[s.Name], s)
		}
	}
	return defs
}
