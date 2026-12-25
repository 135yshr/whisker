package cli

import (
	"reflect"
	"slices"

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

// scope is the names bound around a place of the tree, the nearest first.
type scope struct {
	names map[string]bool
	up    *scope
}

func (s *scope) has(name string) bool {
	for ; s != nil; s = s.up {
		if s.names[name] {
			return true
		}
	}
	return false
}

func (s *scope) with(names ...string) *scope {
	in := &scope{names: map[string]bool{}, up: s}
	for _, n := range names {
		in.names[n] = true
	}
	return in
}

// paramNames are the names a function or a type binds for what is inside it.
func paramNames(typeParams []ast.TypeParam, params []ast.Param) []string {
	var out []string
	for _, p := range typeParams {
		out = append(out, p.Name)
	}
	for _, p := range params {
		out = append(out, p.Name)
	}
	return out
}

// freeNames are the names node uses and does not bind itself, once each, in
// the order found: values, types, constructors and imported packages. own are
// names bound around it.
func freeNames(node any, own map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	use := func(name string, in *scope) {
		if name != "" && !seen[name] && !in.has(name) {
			seen[name] = true
			out = append(out, name)
		}
	}
	var walk func(v reflect.Value, in *scope)
	of := func(node any, in *scope) { walk(reflect.ValueOf(node), in) }
	block := func(stmts []ast.Stmt, in *scope) {
		in = in.with()
		for _, s := range stmts {
			// A function is known in the whole of its block.
			if fn, ok := s.(*ast.FuncStmt); ok {
				in.names[fn.Name] = true
			}
		}
		for _, s := range stmts {
			of(s, in)
			// A binding is known after it, and may be made again.
			switch s := s.(type) {
			case *ast.VarStmt:
				in = in.with(s.Name)
			case *ast.DestructStmt:
				in = in.with(patternNames(s.Pattern)...)
			}
		}
	}
	walk = func(v reflect.Value, in *scope) {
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
			use(n.Name, in)
		case *ast.BoolLit:
			// true and false are names the language declares, and a program
			// can declare again.
			if n.Value {
				use("true", in)
			} else {
				use("false", in)
			}
		case *ast.NamedType:
			if n.Pkg != "" {
				use(n.Pkg, in)
			} else {
				use(n.Name, in)
			}
			of(n.Args, in)
		case *ast.ConstructorPattern:
			use(n.Name, in)
			of(n.Args, in)
		case *ast.InvariantStmt:
			use(n.Pkg, in)
			of(n.Cond, in)
		case *ast.FuncStmt:
			in = in.with(paramNames(n.TypeParams, n.Params)...)
			of(n.Params, in)
			of(n.ReturnType, in)
			of(n.Requires, in)
			of(n.Ensures, in)
			block(n.Body, in)
		case *ast.LambdaExpr:
			in = in.with(paramNames(nil, n.Params)...)
			of(n.Params, in)
			of(n.Body, in)
			block(n.Block, in)
		case *ast.StructStmt:
			in = in.with(paramNames(n.TypeParams, nil)...)
			of(n.Fields, in)
			of(n.Variants, in)
			for _, f := range n.Fields {
				in = in.with(f.Name)
			}
			of(n.Requires, in)
		case *ast.AliasStmt:
			of(n.Original, in.with(paramNames(n.TypeParams, nil)...))
		case *ast.MatchExpr:
			of(n.Subject, in)
			for _, a := range n.Arms {
				of(a.Pattern, in)
				arm := in.with(patternNames(a.Pattern)...)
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
	of(node, &scope{names: own})
	return out
}

func patternNames(p ast.Pattern) []string {
	var out []string
	for _, b := range ast.PatternBindings(p) {
		out = append(out, b.Name)
	}
	return out
}

// bindingsAround are the names bound anywhere in the statement of the top level
// that holds inner, a function declared inside it, but for those bound in inner
// itself: the parameters, the bindings, the functions and what the patterns
// bind. Which of them inner sees is not told, so a name it uses is compared by
// all of that name.
func bindingsAround(stmt ast.Stmt, inner *ast.FuncStmt) map[string][]ast.Stmt {
	out := map[string][]ast.Stmt{}
	add := func(name string, s ast.Stmt) { out[name] = append(out[name], s) }
	params := func(typeParams []ast.TypeParam, params []ast.Param) {
		for _, p := range typeParams {
			add(p.Name, &ast.AliasStmt{Name: p.Name, TypeParams: []ast.TypeParam{p}})
		}
		for _, p := range params {
			add(p.Name, &ast.VarStmt{Name: p.Name, TypeAnn: p.TypeAnn})
		}
	}
	eachNode(reflect.ValueOf(stmt), func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncStmt:
			if n == inner {
				return false
			}
			if n != stmt {
				add(n.Name, n)
			}
			params(n.TypeParams, n.Params)
		case *ast.LambdaExpr:
			params(nil, n.Params)
		case *ast.VarStmt:
			if n != stmt {
				add(n.Name, n)
			}
		case *ast.DestructStmt:
			if n != stmt {
				for _, name := range patternNames(n.Pattern) {
					add(name, n)
				}
			}
		case *ast.MatchExpr:
			for _, a := range n.Arms {
				from := &ast.ExprStmt{Expr: &ast.MatchExpr{Subject: n.Subject, Arms: []ast.MatchArm{{Pattern: a.Pattern}}}}
				for _, name := range patternNames(a.Pattern) {
					add(name, from)
				}
			}
		}
		return true
	})
	return out
}

// renameTypes gives each type of prog, a program just parsed, the name renames
// has for it, wherever it is written.
func renameTypes(prog *ast.Program, renames map[string]string) {
	if len(renames) == 0 {
		return
	}
	set := func(name *string) {
		if to := renames[*name]; to != "" {
			*name = to
		}
	}
	eachNode(reflect.ValueOf(prog.Stmts), func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			set(&n.Name)
		case *ast.NamedType:
			if n.Pkg == "" {
				set(&n.Name)
			}
		case *ast.ConstructorPattern:
			set(&n.Name)
		case *ast.StructStmt:
			set(&n.Name)
		case *ast.AliasStmt:
			set(&n.Name)
		case *ast.NewTypeStmt:
			set(&n.Name)
		}
		return true
	})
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
