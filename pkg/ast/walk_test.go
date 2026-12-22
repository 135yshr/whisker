package ast_test

import (
	"testing"

	"github.com/135yshr/whisker/pkg/ast"
)

// Preorder visits the keys and the values of a dict literal, as it visits the
// items of a list literal.
func TestPreorderVisitsADictLiteral(t *testing.T) {
	t.Parallel()
	key := &ast.StringLit{Value: "k"}
	call := &ast.CallExpr{Fn: &ast.Ident{Name: "f"}}
	m := &ast.MapLit{Keys: []ast.Expr{key}, Vals: []ast.Expr{call}}
	seen := map[ast.Node]bool{}
	for n := range ast.Preorder(&ast.VarStmt{Name: "d", Value: m}) {
		seen[n] = true
	}
	if !seen[key] || !seen[call] || !seen[call.Fn] {
		t.Errorf("the dict's key and value were not visited: %v", seen)
	}
}
