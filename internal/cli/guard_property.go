package cli

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/scope"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/verify"
)

// guardProperties reports the properties that were loosened: one that is gone,
// one whose parameters changed, and an assertion of one that is gone or
// changed. An assertion is compared with what leads to it (the conditions, the
// arms and the bindings), since a narrower condition asks less of fewer
// inputs; its message is not compared. Whether a change asks less cannot be
// told, so every change is reported.
func guardProperties(file string, oldFns map[string]*ast.FuncStmt, order []string, newFns map[string]*ast.FuncStmt, newOrder []string) (out, notes []string) {
	for _, name := range order {
		of := oldFns[name]
		if !verify.IsProperty(of) {
			continue
		}
		nf, ok := newFns[name]
		if !ok {
			if to := renamedProperty(of, oldFns, newFns, newOrder); to != "" {
				notes = append(notes, fmt.Sprintf("%s: %s: renamed to %s", file, name, to))
			} else {
				out = append(out, fmt.Sprintf("%s: %s: removed, it was a property", file, name))
			}
			continue
		}
		if !sameSignature(of, nf) {
			out = append(out, fmt.Sprintf("%s: %s: parameters of the property changed", file, name))
		}
		for _, lost := range lostAssertions(of, nf) {
			out = append(out, fmt.Sprintf("%s: %s: assertion removed or changed: %s", file, name, lost))
		}
	}
	return out, notes
}

// renamedProperty is the one new property that asks the same as of, which is
// gone, of the same inputs, or "" when there is not one: of under another name.
func renamedProperty(of *ast.FuncStmt, oldFns, newFns map[string]*ast.FuncStmt, newOrder []string) string {
	var same []string
	for _, cand := range newOrder {
		c := newFns[cand]
		if _, existed := oldFns[cand]; !existed && verify.IsProperty(c) && sameSignature(of, c) &&
			len(lostAssertions(of, c)) == 0 {
			same = append(same, cand)
		}
	}
	if len(same) != 1 || len(assertions(of)) == 0 {
		return ""
	}
	return same[0]
}

// assertionSite is one assertion of a property: what is compared, and what is
// shown of it.
type assertionSite struct{ key, shown string }

// lostAssertions answers each assertion of old that now does not make
// (counting repeats).
func lostAssertions(old, now *ast.FuncStmt) []string {
	have := map[string]int{}
	for _, a := range assertions(now) {
		have[a.key]++
	}
	var lost []string
	for _, a := range assertions(old) {
		if have[a.key] == 0 {
			lost = append(lost, a.shown)
			continue
		}
		have[a.key]--
	}
	return lost
}

// assertions are the assertions of a property, each with what leads to it.
func assertions(fn *ast.FuncStmt) []assertionSite {
	var found []assertionSite
	var stmts func(context []string, list []ast.Stmt)
	var expr func(context []string, e ast.Expr)
	// site records an assertion that e is, and reports whether it is one.
	site := func(context []string, e ast.Expr) bool {
		var callee ast.Expr
		var args []ast.Expr
		switch e := e.(type) {
		case *ast.CallExpr:
			callee, args = e.Fn, e.Args
		case *ast.PipeExpr:
			callee = e.Right
			if c, ok := e.Right.(*ast.CallExpr); ok {
				callee, args = c.Fn, c.Args
			}
			args = append([]ast.Expr{e.Left}, args...)
		}
		id, ok := callee.(*ast.Ident)
		if !ok {
			return false
		}
		checked := 0
		switch id.Name {
		case "assert", "assertNot", "assertViolates":
			checked = 1
		case "assertEq":
			checked = 2
		default:
			return false
		}
		key := []string{strings.Join(context, ";"), id.Name}
		for _, a := range args[:min(checked, len(args))] {
			key = append(key, shape(a))
		}
		found = append(found, assertionSite{key: strings.Join(key, " "), shown: ast.ExprString(e)})
		return true
	}
	expr = func(context []string, e ast.Expr) {
		if site(context, e) {
			return
		}
		switch e := e.(type) {
		case *ast.IfStmt:
			stmts(context, []ast.Stmt{e})
		case *ast.BlockExpr:
			stmts(context, e.Stmts)
		case *ast.MatchExpr:
			// An arm is reached past the arms before it, so they are part
			// of what leads to it.
			expr(context, e.Subject)
			arms := append(slices.Clone(context), "match "+shape(e.Subject))
			for _, a := range e.Arms {
				if a.Guard != nil {
					expr(append(slices.Clone(arms), "arm "+shape(a.Pattern)), a.Guard)
				}
				arms = append(arms, "arm "+shape(a.Pattern)+" "+shape(a.Guard))
				expr(arms, a.Body)
			}
		default:
			// An assertion anywhere else is compared with the whole of
			// what it is in.
			var inside []string
			for n := range ast.Preorder(e) {
				if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, "assert") {
					inside = append(inside, id.Name)
				}
			}
			if len(inside) > 0 {
				found = append(found, assertionSite{key: strings.Join(context, ";") + " " + shape(e), shown: ast.ExprString(e)})
			}
		}
	}
	stmts = func(context []string, list []ast.Stmt) {
		context = slices.Clone(context)
		for _, s := range list {
			switch s := s.(type) {
			case *ast.IfStmt:
				expr(context, s.Condition)
				cond := shape(s.Condition)
				stmts(append(context, "if "+cond), s.Body)
				stmts(append(context, "else "+cond), s.ElseBody)
			case *ast.ExprStmt:
				expr(context, s.Expr)
			case *ast.ReturnStmt:
				if s.Value != nil {
					expr(context, s.Value)
				}
			case *ast.VarStmt:
				expr(context, s.Value)
				context = append(context, shape(s))
			case *ast.DestructStmt:
				expr(context, s.Value)
				context = append(context, shape(s))
			default:
				context = append(context, shape(s))
			}
		}
	}
	stmts(nil, fn.Body)
	return found
}

// shape writes a node of the tree without its positions, so that two are equal
// when they say the same wherever they are written.
func shape(node any) string { return shapeNamed(node, "") }

// shapeNamed is shape with self, when not "", left out wherever it is written:
// two types that say the same but for their own names have the same one.
func shapeNamed(node any, self string) string {
	var b strings.Builder
	writeShape(&b, reflect.ValueOf(node), self)
	return b.String()
}

func writeShape(b *strings.Builder, v reflect.Value, self string) {
	if !v.IsValid() {
		return
	}
	switch v.Type() {
	case reflect.TypeFor[token.Token](), reflect.TypeFor[token.Position]():
		return
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			b.WriteString("-")
			return
		}
		writeShape(b, v.Elem(), self)
	case reflect.Struct:
		b.WriteString(v.Type().Name())
		b.WriteString("{")
		scope.EachPart(v, func(f reflect.Value) {
			writeShape(b, f, self)
			b.WriteString(",")
		})
		b.WriteString("}")
	case reflect.Slice, reflect.Array:
		b.WriteString("[")
		for i := range v.Len() {
			writeShape(b, v.Index(i), self)
			b.WriteString(",")
		}
		b.WriteString("]")
	case reflect.String:
		if self != "" && v.String() == self {
			b.WriteString("self")
			return
		}
		fmt.Fprintf(b, "%q", v.String())
	default:
		fmt.Fprint(b, v.Interface())
	}
}
