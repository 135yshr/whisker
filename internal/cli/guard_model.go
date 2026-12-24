package cli

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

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

// companionPath is the file a .wsk file is one program with: the test file of
// a source file, and the source file of a test file.
func companionPath(path string) string {
	stem := strings.TrimSuffix(path, dialect.Whisker.Ext)
	if isTestFile(path) {
		return strings.TrimSuffix(stem, "_test") + dialect.Whisker.Ext
	}
	return stem + "_test" + dialect.Whisker.Ext
}

// joinPrograms is the statements of both programs as one.
func joinPrograms(a, b *ast.Program) *ast.Program {
	return &ast.Program{Stmts: append(slices.Clone(a.Stmts), b.Stmts...)}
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

// changedModelDefs reports each function, top-level binding and type that the
// models rest on, through their state or their functions, directly or through
// others, and that is not now as it was.
func changedModelDefs(file, target string, models []*ast.ModelStmt, oldProg, newProg *ast.Program) []string {
	oldDefs, oldSums := topDefs(oldProg)
	newDefs, newSums := topDefs(newProg)
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		for _, sum := range [][]string{oldSums[name], newSums[name]} {
			for _, typ := range sum {
				walk(typ)
			}
		}
		for _, defs := range []map[string][]ast.Stmt{oldDefs, newDefs} {
			for _, s := range defs[name] {
				eachName(reflect.ValueOf(s), walk)
			}
		}
	}
	for _, m := range models {
		eachName(reflect.ValueOf(m.State), walk)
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

// eachName calls found with each name a node of the tree uses, wherever it is
// written: in a body, a contract, a type or a pattern. It visits every
// exported field, as shape does, since ast.Preorder leaves out contracts and
// types.
func eachName(v reflect.Value, found func(string)) {
	switch v.Kind() {
	case reflect.Interface:
		eachName(v.Elem(), found)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		switch n := v.Interface().(type) {
		case *ast.Ident:
			found(n.Name)
		case *ast.NamedType:
			if n.Pkg == "" {
				found(n.Name)
			}
		case *ast.ConstructorPattern:
			found(n.Name)
		}
		eachName(v.Elem(), found)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				eachName(v.Field(i), found)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			eachName(v.Index(i), found)
		}
	}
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
