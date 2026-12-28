package cli

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/scope"
)

// freeKeys are the names node uses and does not bind itself, by key, once each,
// in the order found: values, types, constructors and imported packages. own
// are the keys of names bound around it.
func freeKeys(node any, own map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	scope.Walk(node, nil, func(key string, name *string, in *scope.Bound) {
		if *name != "" && !seen[key] && !own[key] && in.Find(key) == nil {
			seen[key] = true
			out = append(out, key)
		}
	}, nil)
	return out
}

// freeNames are freeKeys as names of the top level, where a name is that of a
// value or of a type.
func freeNames(node any, own map[string]bool) []string {
	return namesOf(freeKeys(node, own))
}

func namesOf(keys []string) []string {
	var out []string
	for _, key := range keys {
		if name := strings.TrimPrefix(key, "type "); !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// boundAround answers what is bound around each function of p that is declared
// inside another statement of its top level.
func boundAround(p *ast.Program) map[*ast.FuncStmt]*scope.Bound {
	out := map[*ast.FuncStmt]*scope.Bound{}
	// top marks the outermost, so that one with nothing around it is there.
	top := &scope.Bound{}
	for _, s := range p.Stmts {
		scope.Walk(s, top, func(string, *string, *scope.Bound) {}, func(fn *ast.FuncStmt, in *scope.Bound) { out[fn] = in })
	}
	return out
}

// captured is what keys, names used where in is bound, are of what is bound
// there: what binds each, directly or through others, in the order reached. top
// are the names it uses that are not bound there but at the top level, and text
// says all of it, so that two that say the same are the same.
func captured(keys []string, in *scope.Bound) (by []ast.Stmt, top []string, text string) {
	var b strings.Builder
	at := map[*scope.Bound]int{}
	var left []*scope.Bound
	refer := func(keys []string, in *scope.Bound) {
		for _, key := range keys {
			found := in.Find(key)
			if found == nil || found.By == nil {
				top = append(top, namesOf([]string{key})...)
				fmt.Fprintf(&b, " %s=top", key)
				continue
			}
			if at[found] == 0 {
				at[found] = len(at) + 1
				left = append(left, found)
			}
			fmt.Fprintf(&b, " %s=%d", key, at[found])
		}
	}
	refer(keys, in)
	for len(left) > 0 {
		next := left[0]
		left = left[1:]
		by = append(by, next.By)
		fmt.Fprintf(&b, "\n%d: %s:", at[next], shape(asCompared([]ast.Stmt{next.By})))
		refer(freeKeys(next.By, nil), next.In)
	}
	return by, top, b.String()
}

// renameTypes gives each type of prog, a program just parsed, the name renames
// has for it, wherever it is written. A value of the same name keeps it.
func renameTypes(prog *ast.Program, renames map[string]string) {
	set := func(name *string) {
		if to := renames[*name]; to != "" {
			*name = to
		}
	}
	values := map[string]bool{}
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.VarStmt:
			values[s.Name] = true
		case *ast.FuncStmt:
			values[s.Name] = true
		}
	}
	scope.Walk(prog.Stmts, nil, func(key string, name *string, in *scope.Bound) {
		isValue := key == *name
		if in.Find(key) == nil && (!isValue || !values[key]) {
			set(name)
		}
	}, nil)
	for _, s := range prog.Stmts {
		switch s := s.(type) {
		case *ast.StructStmt:
			set(&s.Name)
		case *ast.AliasStmt:
			set(&s.Name)
		case *ast.NewTypeStmt:
			set(&s.Name)
		}
	}
}

// renamedTypes are the types of the top level of oldProg that newProg has under
// another name, by the old one: those guardTypeRenames finds, and of the others
// each that is gone when exactly one new type says the same but for the name.
func renamedTypes(oldProg, newProg *ast.Program) map[string]string {
	oldTypes, order := guardStructs(oldProg)
	newTypes, newOrder := guardStructs(newProg)
	was, now := guardTypeNames(oldProg), guardTypeNames(newProg)
	out := map[string]string{}
	taken := map[string]bool{}
	for name, r := range guardTypeRenames(oldTypes, order, newTypes, newOrder, now) {
		out[name] = r.to
		taken[r.to] = true
	}
	// says is a type's declaration with its own name left out.
	says := func(p *ast.Program, of func(string) bool) map[string][]string {
		same := map[string][]string{}
		for _, s := range p.Stmts {
			var name string
			switch s := s.(type) {
			case *ast.StructStmt:
				name = s.Name
			case *ast.AliasStmt:
				name = s.Name
			case *ast.NewTypeStmt:
				name = s.Name
			}
			if name != "" && of(name) {
				text := shapeNamed(s, name)
				if !slices.Contains(same[text], name) {
					same[text] = append(same[text], name)
				}
			}
		}
		return same
	}
	after := says(newProg, func(name string) bool { return !was[name] && !taken[name] })
	for text, names := range says(oldProg, func(name string) bool { return !now[name] && out[name] == "" }) {
		if len(names) == 1 && len(after[text]) == 1 {
			out[names[0]] = after[text][0]
		}
	}
	return out
}

// copyProgram is a copy of prog that shares nothing with it, so that one can be
// rewritten and the other stay as it was parsed. What prog holds in two places,
// as it does the body of an arm (see scope.EachPart), the copy holds in two places.
func copyProgram(prog *ast.Program) *ast.Program {
	copied := map[any]reflect.Value{}
	var of func(v reflect.Value) reflect.Value
	of = func(v reflect.Value) reflect.Value {
		out := reflect.New(v.Type()).Elem()
		out.Set(v)
		switch v.Kind() {
		case reflect.Interface:
			if !v.IsNil() {
				out.Set(of(v.Elem()))
			}
		case reflect.Pointer:
			if !v.IsNil() {
				if made, ok := copied[v.Interface()]; ok {
					return made
				}
				out.Set(reflect.New(v.Type().Elem()))
				copied[v.Interface()] = out
				out.Elem().Set(of(v.Elem()))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					out.Field(i).Set(of(v.Field(i)))
				}
			}
		case reflect.Slice:
			if !v.IsNil() {
				out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
				for i := range v.Len() {
					out.Index(i).Set(of(v.Index(i)))
				}
			}
		}
		return out
	}
	return of(reflect.ValueOf(prog)).Interface().(*ast.Program)
}
