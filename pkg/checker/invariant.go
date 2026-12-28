package checker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/types"
)

// GoInvariant is what the checker settled of an invariant of a Go loop: the
// function it names, and the variables in scope where the loop starts, by
// their Go names, with their types, which its condition was checked against.
type GoInvariant struct {
	Member types.GoMember
	Scope  map[string]types.Type
}

// checkInvariantStmt checks an invariant of a Go loop: it names a function of
// a package imported with import go, a loop with only a condition of it
// starts where it says, and its condition is a pure Bool of the variables in
// scope there. Without the Go packages, or where they cannot say what is in
// scope at a loop (types.GoLoops), the condition is not checked.
func (c *Checker) checkInvariantStmt(s *ast.InvariantStmt) {
	if c.bound(s.Pkg) || !c.goImports[s.Pkg] {
		c.addError(s.Token.Pos, "invariant %s at %q: %s is not a Go package imported with import go", s.Target(), s.At, s.Pkg)
		return
	}
	if c.goPackages == nil {
		return
	}
	member, err := c.goPackages.Member(c.info.ImportNames[s.Pkg], s.Func)
	if err != nil {
		c.addError(s.Token.Pos, "invariant %s at %q: %v", s.Target(), s.At, err)
		return
	}
	if member.Kind != types.GoFuncMember {
		c.addError(s.Token.Pos, "invariant %s at %q: %s is not a function", s.Target(), s.At, s.Target())
		return
	}
	for other, gi := range c.info.GoInvariants {
		if gi.Member.Path == member.Path && gi.Member.Name == member.Name && other.At == s.At {
			c.addError(s.Token.Pos, "invariant %s at %q: the loop already has an invariant, at %s; write both in one, joined with &&", s.Target(), s.At, other.Token.Pos)
			return
		}
	}
	loops, ok := c.goPackages.(types.GoLoops)
	if !ok {
		return
	}
	scope, err := loops.LoopScope(member.Path, member.Name, s.At)
	if err != nil {
		c.addError(s.AtPos, "invariant %s at %q: %v", s.Target(), s.At, err)
		return
	}
	c.pushScope()
	defer c.popScope()
	for name, t := range scope {
		c.define(name, t)
	}
	prev := c.inContractClause
	c.inContractClause = true
	// In an imported file a name of its top level was qualified before it was
	// known what is in scope at the loop, which comes first.
	for n := range ast.Preorder(s.Cond) {
		if id, ok := n.(*ast.Ident); ok {
			bare := dialect.Unqualified(id.Name)
			if _, inGo := scope[bare]; inGo && id.Token.Literal == bare {
				id.Name = bare
			}
		}
	}
	defer func() { c.inContractClause = prev }()
	t := types.Unwrap(c.inferExpr(s.Cond))
	if !types.IsAny(t) {
		if _, ok := t.(types.BoolType); !ok {
			c.addError(s.Cond.Pos(), "an invariant must be a bool, got %s in invariant %s at %q", t, s.Target(), s.At)
		}
	}
	c.info.GoInvariants[s] = GoInvariant{Member: member, Scope: scope}
}
