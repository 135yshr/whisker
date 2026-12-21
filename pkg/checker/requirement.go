package checker

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
)

// checkRequirementIDs holds the requirement IDs of a file's clauses to being
// one per clause: an ID names one requirement, and the theorem of its clause
// is named after it, so two clauses may not share one, nor have two IDs that
// become the same name in Lean (PASSWORD-2 and PASSWORD_2). A theorem is never
// renamed to tell them apart; the file is refused instead, naming both.
func (c *Checker) checkRequirementIDs(prog *ast.Program) {
	type clause struct {
		id, where string
	}
	byID := map[string]clause{}
	byName := map[string]clause{}
	note := func(fn *ast.FuncStmt, kind string, e ast.Expr, id string) {
		if id == "" {
			return
		}
		here := clause{id, fmt.Sprintf("the %s clause of %s at line %d", kind, fn.Name, e.Pos().Line)}
		if first, ok := byID[id]; ok {
			c.addError(e.Pos(), "requirement ID %q is given to two clauses, %s and %s: an ID names one clause", id, first.where, here.where)
			return
		}
		byID[id] = here
		n := ast.TheoremName(id)
		if first, ok := byName[n]; ok {
			c.addError(e.Pos(), "requirement IDs %q (%s) and %q (%s) both become the theorem name %s in Lean: change one of them",
				first.id, first.where, id, here.where, n)
			return
		}
		byName[n] = here
	}
	for n := range ast.Preorder(prog) {
		fn, ok := n.(*ast.FuncStmt)
		if !ok {
			continue
		}
		for i, e := range fn.Requires {
			note(fn, "requires", e, fn.RequiresID(i))
		}
		for i, e := range fn.Ensures {
			note(fn, "ensures", e, fn.EnsuresID(i))
		}
	}
}
