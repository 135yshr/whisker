package goreader

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math/big"
	"slices"
	"strings"
)

// A Break or a Continue is of the innermost loop, and nothing that is read
// leaves a switch, as a switch is read as a chain of ifs. Any other jump of Go
// is read as what comes to the same with those two:
//
//   - a break that leaves a switch goes on after it: the statements the switch
//     has after the if the break is in are run on the paths that do not break
//     alone, in the branch that goes on where only one does, and otherwise
//     under a flag, a variable of its own that is false before the switch and
//     that the break sets (see leaveSwitch);
//   - a break or a continue with a label, out of the innermost loop, sets a
//     flag that is false before that loop and breaks it; after each loop it
//     goes through, the flag is tested, and what goes on from there is the
//     next break, or, in the loop or the switch it names, that break or
//     continue itself (see leaveLoops);
//   - a fallthrough goes on into the next clause, in the order written: a
//     clause that ends in one is read with the statements of the next one
//     after its own (see clauseBody).
//
// goto is not read.

// jumpTarget is a loop or a switch being read, which a break or a continue may
// name.
type jumpTarget struct {
	label string
	// loop says it is a loop, and in is that loop's frame, or, of a switch,
	// the frame of the loop it is in, nil outside one.
	loop bool
	in   *loopFrame
	// post reads the statements a continue runs before the next iteration,
	// those of a loop read as a While; nil for none.
	post func() []Stmt
}

// leave is a jump out of a loop to a target outside it: a break of it, or a
// continue. flag is the variable set where it is taken.
type leave struct {
	to   *jumpTarget
	brk  bool
	flag string
	at   Pos
}

// leaveSwitch is a break out of the switch to. It is in no function read:
// switchStmt takes it out.
type leaveSwitch struct{ to *jumpTarget }

func (*leaveSwitch) stmt() {}

var boolType = Type{Kind: Bool, Go: "bool"}

// Carries says what a loop that carries accs (For.Accs, While.Accs) does, for a
// message: it assigns the first variable of them, or, where they are flags
// alone, is left by a jump to a loop or a switch it is inside of.
func Carries(accs []string) string {
	offset := false
	for _, n := range accs {
		switch {
		case strings.HasPrefix(n, "range#"):
			// The offset the reader keeps for a range over a string.
			offset = true
		case !strings.HasPrefix(n, "break#") && !strings.HasPrefix(n, "continue#"):
			return "assigns " + n + ", declared outside it"
		}
	}
	if offset {
		return "names the byte offset of a range over a string"
	}
	return "is left by a break or a continue of what it is inside of"
}

// setFlag assigns the flag name.
func setFlag(name string, on bool, at Pos) Stmt {
	return &Assign{Targets: []string{name}, Values: []Expr{&Lit{Bool: on, T: boolType, At: at}}, At: at}
}

// branch reads break and continue.
func (t *fn) branch(s *ast.BranchStmt) []Stmt {
	if s.Tok != token.BREAK && s.Tok != token.CONTINUE {
		t.reject(s.Pos(), "%s is not read", s.Tok)
	}
	for _, to := range slices.Backward(t.jumps) {
		if s.Label != nil && to.label != s.Label.Name || s.Tok == token.CONTINUE && !to.loop {
			continue
		}
		return t.jump(to, s.Tok == token.BREAK, t.pos(s.Pos()))
	}
	t.reject(s.Pos(), "%s is not read", s.Tok)
	return nil
}

// jump reads a break of to, or a continue of it, from the loop being read.
func (t *fn) jump(to *jumpTarget, brk bool, at Pos) []Stmt {
	if t.loop == to.in {
		switch {
		case !to.loop:
			t.f.Hard = true
			return []Stmt{&leaveSwitch{to: to}}
		case brk:
			return []Stmt{&Break{At: at}}
		case to.post != nil:
			return append(to.post(), &Continue{At: at})
		}
		return []Stmt{&Continue{At: at}}
	}
	i := slices.IndexFunc(t.loop.leaves, func(l leave) bool { return l.to == to && l.brk == brk })
	if i < 0 {
		// break and continue are keywords, so no variable has a name that
		// starts so.
		word := "continue"
		if brk {
			word = "break"
		}
		t.temps++
		i = len(t.loop.leaves)
		t.loop.leave(leave{to: to, brk: brk, flag: fmt.Sprintf("%s#%d", word, t.temps), at: at})
	}
	return []Stmt{setFlag(t.loop.leaves[i].flag, true, at), &Break{At: at}}
}

// leave notes a jump that goes through the loop f, which carries its flag.
func (f *loopFrame) leave(l leave) {
	f.leaves = append(f.leaves, l)
	f.accs = append(f.accs, l.flag)
	f.accVars = append(f.accVars, nil)
}

// loopStmt reads with read a loop, named label ("" for none), with the flags
// of the jumps out of it: false before it and tested after it.
func (t *fn) loopStmt(label string, read func(to *jumpTarget) []Stmt) []Stmt {
	to := &jumpTarget{label: label, loop: true}
	t.jumps = append(t.jumps, to)
	loop := read(to)
	t.jumps = t.jumps[:len(t.jumps)-1]
	leaves := t.leaves
	t.leaves = nil
	var before, after []Stmt
	for _, l := range leaves {
		var then []Stmt
		if t.loop == l.to.in {
			before = append(before, setFlag(l.flag, false, l.at))
			then = t.jump(l.to, l.brk, l.at)
		} else {
			// It goes on through the loop this one is in.
			t.loop.leave(l)
			then = []Stmt{&Break{At: l.at}}
		}
		after = append(after, &If{Cond: &Var{Name: l.flag, T: boolType, At: l.at}, Then: then, At: l.at})
	}
	return slices.Concat(before, loop, after)
}

// leaving takes the breaks out of the switch to out of list, what the switch
// was read as.
func (t *fn) leaving(list []Stmt, to *jumpTarget, at Pos) []Stmt {
	if !leaves(list, to) {
		return list
	}
	if out, ok := pushed(list, nil, to); ok {
		return out
	}
	t.temps++
	flag := fmt.Sprintf("break#%d", t.temps)
	return append([]Stmt{setFlag(flag, false, at)}, flagged(list, to, flag, at)...)
}

// leaves reports whether list breaks out of the switch to. A loop in it does
// not: it sets a flag, tested after it.
func leaves(list []Stmt, to *jumpTarget) bool {
	return slices.ContainsFunc(list, func(s Stmt) bool {
		switch s := s.(type) {
		case *leaveSwitch:
			return s.to == to
		case *If:
			return leaves(s.Then, to) || leaves(s.Else, to)
		}
		return false
	})
}

// runsOn reports whether what follows list may be run: false only where a
// statement of it surely ends the function, the iteration, the loop or a
// switch.
func runsOn(list []Stmt) bool {
	return !slices.ContainsFunc(list, func(s Stmt) bool {
		switch s := s.(type) {
		case *Return, *Panic, *Break, *Continue, *leaveSwitch:
			return true
		case *If:
			return !runsOn(s.Then) && !runsOn(s.Else)
		}
		return false
	})
}

// pushed is list, then rest, without the breaks out of the switch to: what
// follows an if that breaks goes into its branch that runs on. It is not ok
// where both run on, as what follows would be written twice.
func pushed(list, rest []Stmt, to *jumpTarget) (out []Stmt, ok bool) {
	for i, s := range list {
		switch s := s.(type) {
		case *leaveSwitch:
			if s.to == to {
				return slices.Clone(list[:i]), true
			}
		case *If:
			if !leaves([]Stmt{s}, to) {
				continue
			}
			after := slices.Concat(list[i+1:], rest)
			var then, other []Stmt
			if len(after) > 0 {
				thenOn, otherOn := runsOn(s.Then), runsOn(s.Else)
				if thenOn && otherOn {
					return nil, false
				}
				if thenOn {
					then = after
				} else if otherOn {
					other = after
				}
			}
			c := *s
			if c.Then, ok = pushed(s.Then, then, to); !ok {
				return nil, false
			}
			if c.Else, ok = pushed(s.Else, other, to); !ok {
				return nil, false
			}
			return append(slices.Clone(list[:i]), &c), true
		}
	}
	if len(rest) == 0 {
		return list, true
	}
	after, ok := pushed(rest, nil, to)
	return slices.Concat(list, after), ok
}

// flagged is list with each break out of the switch to set flag, and what
// follows an if that may have set it run only where it is not set.
func flagged(list []Stmt, to *jumpTarget, flag string, at Pos) []Stmt {
	for i, s := range list {
		switch s := s.(type) {
		case *leaveSwitch:
			if s.to == to {
				return append(slices.Clone(list[:i]), setFlag(flag, true, at))
			}
		case *If:
			if !leaves([]Stmt{s}, to) {
				continue
			}
			c := *s
			c.Then, c.Else = flagged(s.Then, to, flag, at), flagged(s.Else, to, flag, at)
			out := append(slices.Clone(list[:i]), &c)
			if i+1 < len(list) {
				out = append(out, &If{
					Cond: &Unary{Op: "!", X: &Var{Name: flag, T: boolType, At: at}, T: boolType, At: at},
					Then: flagged(list[i+1:], to, flag, at),
					At:   at,
				})
			}
			return out
		}
	}
	return list
}

// maxFallen is the most clauses read again after one that falls through to
// them, in a function.
const maxFallen = 200

// clauseBody reads the statements of the i-th clause of a switch, and, where
// they end in a fallthrough, those of the next one after them.
func (t *fn) clauseBody(clauses []ast.Stmt, i int) []Stmt {
	list := clauses[i].(*ast.CaseClause).Body
	for len(list) > 0 {
		if _, empty := list[len(list)-1].(*ast.EmptyStmt); !empty {
			break
		}
		list = list[:len(list)-1]
	}
	if len(list) > 0 {
		if b, ok := list[len(list)-1].(*ast.BranchStmt); ok && b.Tok == token.FALLTHROUGH {
			t.fallen++
			t.f.Hard = true
			if t.fallen > maxFallen {
				t.reject(b.Pos(), "a function with more than %d clauses to fall through to is not read", maxFallen)
			}
			return append(t.block(list[:len(list)-1]), t.clauseBody(clauses, i+1)...)
		}
	}
	return t.block(list)
}

// labeled reads a statement with a label: a loop or a switch, which a break or
// a continue may name.
func (t *fn) labeled(s *ast.LabeledStmt) []Stmt {
	t.f.Hard = true
	switch b := s.Stmt.(type) {
	case *ast.ForStmt:
		return t.loopStmt(s.Label.Name, func(to *jumpTarget) []Stmt { return t.forStmt(b, to) })
	case *ast.RangeStmt:
		return t.loopStmt(s.Label.Name, func(*jumpTarget) []Stmt { return t.rangeStmt(b) })
	case *ast.SwitchStmt:
		return t.switchStmt(b, s.Label.Name)
	}
	t.reject(s.Pos(), "a label on anything but a loop or a switch is not read")
	return nil
}

// change is how a statement may change a variable.
type change int

const (
	unchanged change = iota
	// elements is an assignment to an element of the slice or the array it
	// is, which leaves its length as it was.
	elements
	changed
)

// changes says how the statements of body, a loop's, may change the variable
// v.
func (t *fn) changes(body *ast.BlockStmt, v *types.Var) change {
	most := unchanged
	assigned := func(e ast.Expr) {
		if e == nil {
			return
		}
		how := changed
		x := ast.Unparen(e)
		if ix, ok := x.(*ast.IndexExpr); ok {
			if id, ok := ast.Unparen(ix.X).(*ast.Ident); ok && !t.isMap(id) {
				how = elements
			}
		}
		for {
			switch y := x.(type) {
			case *ast.IndexExpr:
				x = ast.Unparen(y.X)
				continue
			case *ast.SelectorExpr:
				x = ast.Unparen(y.X)
				continue
			case *ast.StarExpr:
				x = ast.Unparen(y.X)
				continue
			case *ast.Ident:
				if t.p.info.ObjectOf(y) == v {
					most = max(most, how)
				}
			}
			return
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				assigned(l)
			}
		case *ast.IncDecStmt:
			assigned(n.X)
		case *ast.RangeStmt:
			assigned(n.Key)
			assigned(n.Value)
		case *ast.UnaryExpr:
			if n.Op == token.AND && t.reads(n.X, v) {
				most = changed
			}
		case *ast.CallExpr:
			if t.isBuiltin(n, "delete") || t.isBuiltin(n, "clear") {
				assigned(n.Args[0])
			}
			if t.writesBuffer(n, v) || slices.Contains(t.outRoots(n), v) {
				most = changed
			}
		}
		return true
	})
	return most
}

// lengthOnly reports whether e reads the variable v only as len(v).
func (t *fn) lengthOnly(e ast.Expr, v *types.Var) bool {
	only := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if t.isBuiltin(n, "len") && t.isVar(n.Args[0], v) {
				return false
			}
		case *ast.Ident:
			if t.p.info.Uses[n] == v {
				only = false
			}
		}
		return only
	})
	return only
}

// steady reports whether e, the bound of a loop whose body is body, is the
// same before each iteration: the body changes no variable it reads, but for
// the elements of one whose length alone it reads.
func (t *fn) steady(e ast.Expr, body *ast.BlockStmt) bool {
	same := true
	ast.Inspect(e, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || !same {
			return same
		}
		if v, ok := t.p.info.Uses[id].(*types.Var); ok && !v.IsField() {
			how := t.changes(body, v)
			same = how == unchanged || how == elements && t.lengthOnly(e, v)
		}
		return same
	})
	return same
}

// zeroLit is the constant 0 of the type ty.
func zeroLit(ty Type, at Pos) Expr { return &Lit{Int: new(big.Int), T: ty, At: at} }
