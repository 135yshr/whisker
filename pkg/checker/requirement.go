package checker

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
)

// checkRequirementIDs holds the requirement IDs of a file's clauses to being
// one per clause: an ID names one requirement, and the theorem of its clause
// is named after it, so two clauses may not share one, nor have two IDs that
// become the same name in Lean (PASSWORD-2 and PASSWORD_2). A theorem is never
// renamed to tell them apart; the file is refused instead, naming both. Each file
// a program imports has theorems, and so IDs, of its own.
func (c *Checker) checkRequirementIDs(prog *ast.Program) {
	type clause struct {
		id, where string
	}
	type key struct{ file, name string }
	byID := map[key]clause{}
	byName := map[key]clause{}
	file := "" // the file imported that is being read
	note := func(owner, kind string, e ast.Expr, id string) {
		if id == "" {
			return
		}
		// A line that starts with `-- whisker:` is a marker of a proof file
		// (see leanprove.ReadMarked), and an ID is written in comments there.
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(id)), "whisker:") {
			c.addError(e.Pos(), `requirement ID %q starts with "whisker:", as the markers of a Lean proof file do: change it`, id)
		}
		here := clause{id, fmt.Sprintf("the %s clause of %s at line %d", kind, owner, e.Pos().Line)}
		if first, ok := byID[key{file, id}]; ok {
			c.addError(e.Pos(), "requirement ID %q is given to two clauses, %s and %s: an ID names one clause", id, first.where, here.where)
			return
		}
		byID[key{file, id}] = here
		n := key{file, ast.TheoremName(id)}
		if first, ok := byName[n]; ok {
			c.addError(e.Pos(), "requirement IDs %q (%s) and %q (%s) both become the theorem name %s in Lean: change one of them",
				first.id, first.where, id, here.where, ast.TheoremName(id))
			return
		}
		byName[n] = here
	}
	// ast.Preorder walks a function's body but not its clauses, so the
	// clauses are walked here too: a function declared in a lambda in a
	// clause has its IDs counted as any other's.
	var visit func(ast.Node)
	visit = func(root ast.Node) {
		for n := range ast.Preorder(root) {
			switch n := n.(type) {
			case *ast.StructStmt:
				// Preorder goes into a type's clauses itself.
				for i, e := range n.Requires {
					note(n.Name, "requires", e, n.RequiresID(i))
				}
			case *ast.FuncStmt:
				for i, e := range n.Requires {
					note(n.Name, "requires", e, n.RequiresID(i))
					visit(e)
				}
				for i, e := range n.Ensures {
					note(n.Name, "ensures", e, n.EnsuresID(i))
					visit(e)
				}
			}
		}
	}
	for _, s := range prog.Stmts {
		file = ""
		if prog.Imported[s] {
			file = s.Pos().File + ":"
		}
		visit(s)
	}
}
