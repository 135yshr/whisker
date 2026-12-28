package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/compiler"
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
)

// A proof that reads Go against a model of an interface takes the model on
// trust: a model whose method always fails proves a contract of nearly
// anything. So a model added, removed or bound otherwise, and a change to what
// its functions do, is reported as a contract loosened is. Whether a change
// makes a proof weaker cannot be told, so every change is reported.

// guardModels reports how the models of the old program differ from those of
// the new one.
func guardModels(file string, oldProg, newProg *ast.Program) []string {
	return guardModelsAmong(file, oldProg, newProg, oldProg, newProg)
}

// guardModelsAmong is guardModels where oldAll and newAll hold what the models
// rest on, of the files the programs import too.
func guardModelsAmong(file string, oldProg, newProg, oldAll, newAll *ast.Program) []string {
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
		out = append(out, changedModelDefs(file, target, was, oldAll, newAll)...)
	}
	return out
}

// companionPath is the file a .wsk file is one program with: the test file of
// a source file, and the source file of a test file.
func companionPath(path string) string {
	stem := strings.TrimSuffix(path, dialect.Whisker.Ext)
	if isTestFile(path) {
		return strings.TrimSuffix(stem, "_test") + dialect.Whisker.Ext
	}
	return stem + "_test" + dialect.Whisker.Ext
}

// joinTest is a source file and its test file as the one program they are.
func joinTest(source, test *ast.Program) *ast.Program {
	return &ast.Program{Stmts: compiler.JoinTest(source.Stmts, test.Stmts)}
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

// changedModelDefs reports each function, top-level binding, type and import
// that the model rested on, through its state or its functions, directly or
// through others, and that is not now as it was, and each name it used that the
// program did not declare and does now. What only the model as it is now uses,
// it uses through one of these or through a line of its own, which is reported.
func changedModelDefs(file, target string, model *ast.ModelStmt, oldProg, newProg *ast.Program) []string {
	was, now := topNamesOf(oldProg), topNamesOf(newProg)
	says := []any{model.State}
	for _, l := range model.Methods {
		says = append(says, &ast.Ident{Name: l.Func})
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(was.reachedFrom(freeNames(says, nil), nil))) {
		before, after := was.defs[name], now.defs[name]
		if before == nil && (after == nil || was.sums[name] != nil) || before != nil && shape(asCompared(before)) == shape(asCompared(after)) {
			continue
		}
		out = append(out, fmt.Sprintf("%s: model %s: %s changed, which proofs rest on", file, target, name))
	}
	return out
}

// topDefs are the functions, bindings and types of the top level of p, by
// name, and the sum types that have each variant.
func topDefs(p *ast.Program) (defs map[string][]ast.Stmt, sums map[string][]string) {
	defs, sums = map[string][]ast.Stmt{}, map[string][]string{}
	add := func(name string, s ast.Stmt) { defs[name] = append(defs[name], s) }
	for _, s := range p.Stmts {
		switch s := s.(type) {
		case *ast.FuncStmt:
			add(s.Name, s)
		case *ast.VarStmt:
			add(s.Name, s)
		case *ast.DestructStmt:
			for _, b := range ast.PatternBindings(s.Pattern) {
				add(b.Name, s)
			}
		case *ast.StructStmt:
			add(s.Name, s)
			for _, v := range s.Variants {
				sums[v.Name] = append(sums[v.Name], s.Name)
			}
		case *ast.AliasStmt:
			add(s.Name, s)
		case *ast.NewTypeStmt:
			add(s.Name, s)
		}
	}
	return defs, sums
}
