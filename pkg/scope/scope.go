// Package scope finds the names a Whisker syntax tree uses and what binds them.
// It reads the tree as it was parsed, before the checker rewrites it.
package scope

import (
	"fmt"
	"reflect"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
)

// EachPart calls visit with each exported field of a struct of the tree, but
// for those that hold again what another field holds: once the checker has read
// a program, an arm of a match in a function's last position has its body
// twice, and a `?` keeps what it was made of. A walk that went into both would
// take twice as long for each `?` in a row, and find everything twice.
func EachPart(v reflect.Value, visit func(reflect.Value)) {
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

// EachNode calls found with each node of the tree of v that has type T, and
// goes inside it when found answers true.
func EachNode[T any](v reflect.Value, found func(T) bool) {
	switch v.Kind() {
	case reflect.Interface:
		EachNode(v.Elem(), found)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if n, ok := v.Interface().(T); ok && !found(n) {
			return
		}
		EachNode(v.Elem(), found)
	case reflect.Struct:
		EachPart(v, func(f reflect.Value) { EachNode(f, found) })
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			EachNode(v.Index(i), found)
		}
	}
}

// Bound is a name bound around a place of the tree, and those bound around it,
// the nearest first. A type parameter is one of the types, which are named
// apart from values: a parameter R can be of a type R.
type Bound struct {
	Key string // see TypeKey
	// By is what binds it, as it is compared, and In what is bound around
	// that; nil where only the name matters.
	By ast.Stmt
	In *Bound
	Up *Bound
}

// TypeKey is the key of a type, which is apart from that of a value of the name.
func TypeKey(name string) string { return "type " + name }

// Find is the nearest name of that key, nil when none is bound.
func (b *Bound) Find(key string) *Bound {
	for ; b != nil; b = b.Up {
		if b.Key == key {
			return b
		}
	}
	return nil
}

func (b *Bound) with(key string, by ast.Stmt) *Bound {
	return &Bound{Key: key, By: by, In: b, Up: b}
}

// params is b with what a function or a type binds for what is inside it.
func (b *Bound) params(typeParams []ast.TypeParam, params []ast.Param) *Bound {
	in := b
	for _, p := range typeParams {
		in = in.with(TypeKey(p.Name), &ast.AliasStmt{Name: p.Name, TypeParams: []ast.TypeParam{p}})
	}
	around := in // which the types of the parameters are read in
	for _, p := range params {
		in = in.with(p.Name, &ast.VarStmt{Name: p.Name, TypeAnn: p.TypeAnn})
		in.In = around
	}
	return in
}

func (b *Bound) pattern(p ast.Pattern, by ast.Stmt) *Bound {
	in := b
	for _, n := range ast.PatternBindings(p) {
		in = in.with(n.Name, by)
		in.In = b
	}
	return in
}

// Walk goes through node, which is where in is bound, and calls use with
// each name written in it, by key, and what is bound there; the name can be
// changed. It calls fn, when not nil, with each function declared inside a
// block, and what is bound around it.
func Walk(node any, in *Bound, use func(key string, name *string, in *Bound), fn func(*ast.FuncStmt, *Bound)) {
	Rewrite(node, in, use, fn, nil, nil)
}

// Rewrite is Walk that also calls member, when not nil, with each member of a
// name (`m.x`) and what is bound there, and call with each call, before what is
// inside it. What member answers, when not nil, takes the member's place and is
// not gone into.
func Rewrite(node any, in *Bound, use func(key string, name *string, in *Bound), fn func(*ast.FuncStmt, *Bound), member func(*ast.MemberExpr, *Bound) ast.Expr, call func(*ast.CallExpr, *Bound)) {
	var walk func(v reflect.Value, in *Bound)
	of := func(node any, in *Bound) { walk(reflect.ValueOf(node), in) }
	block := func(stmts []ast.Stmt, in *Bound) {
		// A function is known in the whole of its block.
		known := map[*ast.FuncStmt]*Bound{}
		for _, s := range stmts {
			if f, ok := s.(*ast.FuncStmt); ok {
				in = in.with(f.Name, f)
				known[f] = in
			}
		}
		for _, s := range stmts {
			if f, ok := s.(*ast.FuncStmt); ok {
				known[f].In = in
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
	walk = func(v reflect.Value, in *Bound) {
		switch v.Kind() {
		case reflect.Interface:
			if m, ok := v.Interface().(*ast.MemberExpr); ok && member != nil && v.CanSet() {
				if _, ofName := m.Object.(*ast.Ident); ofName {
					if to := member(m, in); to != nil {
						v.Set(reflect.ValueOf(to))
						return
					}
				}
			}
			walk(v.Elem(), in)
			return
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i), in)
			}
			return
		case reflect.Struct:
			EachPart(v, func(f reflect.Value) { walk(f, in) })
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
				use(TypeKey(n.Pkg), &n.Pkg, nil)
			} else {
				use(TypeKey(n.Name), &n.Name, in)
			}
			of(n.Args, in)
		case *ast.ConstructorPattern:
			use(n.Name, &n.Name, nil) // a constructor, whatever is bound
			of(n.Args, in)
		case *ast.InvariantStmt:
			use(n.Pkg, &n.Pkg, in)
			of(&n.Cond, in)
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
			of(&n.Body, in)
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
			of(&n.Subject, in)
			for i := range n.Arms {
				a := &n.Arms[i]
				of(&a.Pattern, in)
				arm := in.pattern(a.Pattern, &ast.ExprStmt{Expr: &ast.MatchExpr{Subject: n.Subject, Arms: []ast.MatchArm{{Pattern: a.Pattern}}}})
				of(&a.Guard, arm)
				of(&a.Body, arm)
				if a.Tail != nil && member != nil {
					// It holds what Body does, in statements of its own.
					a.Tail = ast.ArmReturn(a.Body)
				}
			}
		case *ast.IfStmt:
			of(&n.Condition, in)
			block(n.Body, in)
			block(n.ElseBody, in)
		case *ast.BlockExpr:
			block(n.Stmts, in)
		case *ast.CallExpr:
			if call != nil {
				call(n, in)
			}
			walk(v.Elem(), in)
		default:
			walk(v.Elem(), in)
		}
	}
	of(node, in)
}
