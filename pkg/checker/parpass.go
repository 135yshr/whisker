package checker

import (
	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// The functions given to parMap and par2 .. par8 are checked as verify -strict
// checks them, with or without -strict: what cannot be shown to have no side
// effects counts as having them (see effects.go). Without -strict the checker
// lets a pure function call a value of unknown type or a method of a Go value,
// and the type of the function says nothing of it; a function that reaches
// par2 through a name, a parameter, a binding or a field would then be taken
// as pure. So a program that calls one of them is checked once more, strictly,
// and only what that check says of the calls of parMap and par2 .. par8 is
// kept.
//
// Two things a strict check would refuse, and this one has to see through:
//
//   - a named function declared pure whose body calls what cannot be shown
//     pure. Strictly it is an error in the function; here the function is
//     taken as having effects, so that what calls it, or hands it to par2,
//     has them too;
//   - a function that cannot be shown pure put where a function type is
//     written without the effect marker: a parameter, a binding, a field, a
//     result. Strictly it is an error where it is put; here the written type
//     is taken as having effects, so that what is read back from it has them
//     too.
//
// Each is found as the check goes, and may be used above where it is found, so
// the check is run again until it finds nothing new.

// parPass is what the strict check of the calls of parMap and par2 .. par8
// has found so far.
type parPass struct {
	// doubted are the named functions declared pure that call what cannot be
	// shown to have no side effects.
	doubted map[*ast.FuncStmt]bool
	// tainted are the function types written without the effect marker that
	// were given a function that cannot be shown to have none.
	tainted map[*ast.FuncTypeExpr]bool
	// errs are the errors about the calls of parMap and par2 .. par8.
	errs []*TypeError
}

// found is how many things the pass has found.
func (p *parPass) found() int { return len(p.doubted) + len(p.tainted) }

// checkParStrictly checks prog again, strictly, as many times as it takes, and
// adds what the last check said of the calls of parMap and par2 .. par8.
func (c *Checker) checkParStrictly(prog *ast.Program) {
	pass := &parPass{doubted: map[*ast.FuncStmt]bool{}, tainted: map[*ast.FuncTypeExpr]bool{}}
	for {
		before := pass.found()
		pass.errs = nil
		s := newChecker()
		s.strict = true
		s.testFile = c.testFile
		s.goPackages, s.info.GoPackages = c.goPackages, c.goPackages
		s.goMemberErrors = c.goMemberErrors
		s.par = pass
		s.check(prog)
		if pass.found() == before {
			break
		}
	}
	for _, e := range pass.errs {
		c.addError(e.Pos, "%s", e.Message)
	}
}

// parError reports a call of parMap or par2 .. par8 that takes a function not
// shown to be pure. In the strict check it is kept for the program's own check.
func (c *Checker) parError(pos token.Position, format string, args ...any) {
	before := len(c.errors)
	c.addError(pos, format, args...)
	if c.par != nil && len(c.errors) > before {
		c.par.errs = append(c.par.errs, c.errors[len(c.errors)-1])
	}
}

// doubt notes, in the strict check of the calls of parMap and par2 .. par8, a
// named function declared pure that does something with effects.
func (c *Checker) doubt(f *fnContext) {
	if c.par != nil && f.decl != nil {
		c.par.doubted[f.decl] = true
	}
}

// doubted reports whether the strict check takes fn, declared pure, as having
// effects.
func (c *Checker) doubted(fn *ast.FuncStmt) bool {
	return c.par != nil && c.par.doubted[fn]
}

// taint notes, in the strict check of the calls of parMap and par2 .. par8, a
// function type written without the effect marker that was given a function
// that cannot be shown to have none.
func (c *Checker) taint(want types.Type) {
	if c.par == nil {
		return
	}
	if ft, ok := types.Unwrap(want).(types.FuncType); ok && !ft.Effect {
		if written, isWritten := ft.Written.(*ast.FuncTypeExpr); isWritten && written != nil {
			c.par.tainted[written] = true
		}
	}
}

// tainted reports whether the strict check takes the function type written as
// t as having effects.
func (c *Checker) tainted(t *ast.FuncTypeExpr) bool {
	return c.par != nil && c.par.tainted[t]
}

// joinEffects is the type of a value that is either of two of the same type: a
// function that has effects in either has them.
func joinEffects(a, b types.Type) types.Type {
	fa, aok := types.Unwrap(a).(types.FuncType)
	fb, bok := types.Unwrap(b).(types.FuncType)
	if !aok || !bok || fa.Effect || !fb.Effect {
		return a
	}
	fa.Effect = true
	return fa
}
