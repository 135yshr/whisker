package linter

import (
	"iter"
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
)

// clauses are the contract clauses of a function: its requires and ensures.
// They are written between the signature and the body, and see its parameters.
func clauses(fn *ast.FuncStmt) []ast.Expr {
	return slices.Concat(fn.Requires, fn.Ensures)
}

// preorder is ast.Preorder, which reads a function's body but not its contract
// clauses, with the clauses.
func preorder(root ast.Node) iter.Seq[ast.Node] {
	return func(yield func(ast.Node) bool) {
		for node := range ast.Preorder(root) {
			if !yield(node) {
				return
			}
			fn, ok := node.(*ast.FuncStmt)
			if !ok {
				continue
			}
			for _, clause := range clauses(fn) {
				for inner := range preorder(clause) {
					if !yield(inner) {
						return
					}
				}
			}
		}
	}
}
