package cli

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// eachPart calls visit with each exported field of a struct of the tree, but
// for those that hold again what another field holds: once the checker has read
// a program, an arm of a match in a function's last position has its body
// twice, and a `?` keeps what it was made of. A walk that went into both would
// take twice as long for each `?` in a row, and find everything twice.
func eachPart(v reflect.Value, visit func(reflect.Value)) {
	switch v.Type() {
	case reflect.TypeFor[token.Token](), reflect.TypeFor[token.Position]():
		return
	case reflect.TypeFor[ast.MatchArm]():
		for _, name := range []string{"Pattern", "Guard", "Body"} {
			visit(v.FieldByName(name))
		}
		return
	}
	for i := range v.NumField() {
		f := v.Type().Field(i)
		if !f.IsExported() || f.Type == reflect.TypeFor[*ast.TryOrigin]() || f.Name == "Wraps" {
			continue
		}
		visit(v.Field(i))
	}
}

// eachNode calls found with each node of the tree of v that has type T, and
// goes inside it when found answers true.
func eachNode[T any](v reflect.Value, found func(T) bool) {
	switch v.Kind() {
	case reflect.Interface:
		eachNode(v.Elem(), found)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if n, ok := v.Interface().(T); ok && !found(n) {
			return
		}
		eachNode(v.Elem(), found)
	case reflect.Struct:
		eachPart(v, func(f reflect.Value) { eachNode(f, found) })
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			eachNode(v.Index(i), found)
		}
	}
}

// bound is a name bound around a place of the tree, and those bound around it,
// the nearest first. A type parameter is one of the types, which are named
// apart from values: a parameter R can be of a type R.
type bound struct {
	key string // see typeName
	// by is what binds it, as it is compared, and in what is bound around
	// that; nil where only the name matters.
	by ast.Stmt
	in *bound
	up *bound
}

func typeName(name string) string { return "type " + name }

func (b *bound) find(key string) *bound {
	for ; b != nil; b = b.up {
		if b.key == key {
			return b
		}
	}
	return nil
}

func (b *bound) with(key string, by ast.Stmt) *bound {
	return &bound{key: key, by: by, in: b, up: b}
}

// params is b with what a function or a type binds for what is inside it.
func (b *bound) params(typeParams []ast.TypeParam, params []ast.Param) *bound {
	in := b
	for _, p := range typeParams {
		in = in.with(typeName(p.Name), &ast.AliasStmt{Name: p.Name, TypeParams: []ast.TypeParam{p}})
	}
	around := in // which the types of the parameters are read in
	for _, p := range params {
		in = in.with(p.Name, &ast.VarStmt{Name: p.Name, TypeAnn: p.TypeAnn})
		in.in = around
	}
	return in
}

func (b *bound) pattern(p ast.Pattern, by ast.Stmt) *bound {
	in := b
	for _, n := range ast.PatternBindings(p) {
		in = in.with(n.Name, by)
		in.in = b
	}
	return in
}

// walkNames goes through node, which is where in is bound, and calls use with
// each name written in it, by key, and what is bound there; the name can be
// changed. It calls fn, when not nil, with each function declared inside a
// block, and what is bound around it.
func walkNames(node any, in *bound, use func(key string, name *string, in *bound), fn func(*ast.FuncStmt, *bound)) {
	var walk func(v reflect.Value, in *bound)
	of := func(node any, in *bound) { walk(reflect.ValueOf(node), in) }
	block := func(stmts []ast.Stmt, in *bound) {
		// A function is known in the whole of its block.
		known := map[*ast.FuncStmt]*bound{}
		for _, s := range stmts {
			if f, ok := s.(*ast.FuncStmt); ok {
				in = in.with(f.Name, f)
				known[f] = in
			}
		}
		for _, s := range stmts {
			if f, ok := s.(*ast.FuncStmt); ok {
				known[f].in = in
				if fn != nil {
					fn(f, in)
				}
			}
			of(s, in)
			// A binding is known after it, and may be made again.
			switch s := s.(type) {
			case *ast.VarStmt:
				in = in.with(s.Name, s)
			case *ast.DestructStmt:
				in = in.pattern(s.Pattern, s)
			}
		}
	}
	walk = func(v reflect.Value, in *bound) {
		switch v.Kind() {
		case reflect.Interface:
			walk(v.Elem(), in)
			return
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i), in)
			}
			return
		case reflect.Struct:
			eachPart(v, func(f reflect.Value) { walk(f, in) })
			return
		case reflect.Pointer:
			if v.IsNil() {
				return
			}
		default:
			return
		}
		switch n := v.Interface().(type) {
		case *ast.Ident:
			use(n.Name, &n.Name, in)
		case *ast.BoolLit:
			// true and false are names the language declares, and a program
			// can declare again.
			name := fmt.Sprint(n.Value)
			use(name, &name, in)
		case *ast.NamedType:
			if n.Pkg != "" {
				use(typeName(n.Pkg), &n.Pkg, nil)
			} else {
				use(typeName(n.Name), &n.Name, in)
			}
			of(n.Args, in)
		case *ast.ConstructorPattern:
			use(n.Name, &n.Name, nil) // a constructor, whatever is bound
			of(n.Args, in)
		case *ast.InvariantStmt:
			use(n.Pkg, &n.Pkg, in)
			of(n.Cond, in)
		case *ast.FuncStmt:
			in = in.params(n.TypeParams, n.Params)
			of(n.Params, in)
			of(n.ReturnType, in)
			of(n.Requires, in)
			of(n.Ensures, in)
			block(n.Body, in)
		case *ast.LambdaExpr:
			in = in.params(nil, n.Params)
			of(n.Params, in)
			of(n.Body, in)
			block(n.Block, in)
		case *ast.StructStmt:
			in = in.params(n.TypeParams, nil)
			of(n.Fields, in)
			of(n.Variants, in)
			for _, f := range n.Fields {
				in = in.with(f.Name, nil)
			}
			of(n.Requires, in)
		case *ast.AliasStmt:
			of(n.Original, in.params(n.TypeParams, nil))
		case *ast.MatchExpr:
			of(n.Subject, in)
			for _, a := range n.Arms {
				of(a.Pattern, in)
				arm := in.pattern(a.Pattern, &ast.ExprStmt{Expr: &ast.MatchExpr{Subject: n.Subject, Arms: []ast.MatchArm{{Pattern: a.Pattern}}}})
				of(a.Guard, arm)
				of(a.Body, arm)
			}
		case *ast.IfStmt:
			of(n.Condition, in)
			block(n.Body, in)
			block(n.ElseBody, in)
		case *ast.BlockExpr:
			block(n.Stmts, in)
		default:
			walk(v.Elem(), in)
		}
	}
	of(node, in)
}

// freeKeys are the names node uses and does not bind itself, by key, once each,
// in the order found: values, types, constructors and imported packages. own
// are the keys of names bound around it.
func freeKeys(node any, own map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	walkNames(node, nil, func(key string, name *string, in *bound) {
		if *name != "" && !seen[key] && !own[key] && in.find(key) == nil {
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
func boundAround(p *ast.Program) map[*ast.FuncStmt]*bound {
	out := map[*ast.FuncStmt]*bound{}
	// top marks the outermost, so that one with nothing around it is there.
	top := &bound{}
	for _, s := range p.Stmts {
		walkNames(s, top, func(string, *string, *bound) {}, func(fn *ast.FuncStmt, in *bound) { out[fn] = in })
	}
	return out
}

// captured is what keys, names used where in is bound, are of what is bound
// there: what binds each, directly or through others, in the order reached. top
// are the names it uses that are not bound there but at the top level, and text
// says all of it, so that two that say the same are the same.
func captured(keys []string, in *bound) (by []ast.Stmt, top []string, text string) {
	var b strings.Builder
	at := map[*bound]int{}
	var left []*bound
	refer := func(keys []string, in *bound) {
		for _, key := range keys {
			found := in.find(key)
			if found == nil || found.by == nil {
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
		by = append(by, next.by)
		fmt.Fprintf(&b, "\n%d: %s:", at[next], shape(asCompared([]ast.Stmt{next.by})))
		refer(freeKeys(next.by, nil), next.in)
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
	walkNames(prog.Stmts, nil, func(key string, name *string, in *bound) {
		isValue := key == *name
		if in.find(key) == nil && (!isValue || !values[key]) {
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
// as it does the body of an arm (see eachPart), the copy holds in two places.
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
