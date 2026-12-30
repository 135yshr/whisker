package leanexport

import (
	"math/big"
	"slices"

	"github.com/135yshr/whisker/pkg/goreader"
)

// A loop with only a condition is written as a definition with no termination
// proof (gowhile.go), which a proof then has to give. What Lean leaves to be
// shown at a call of the definition by itself is less than the text says: it
// has the conditions of the ifs ahead of the call and the values bound by a
// plain let of one name, but not
//
//   - what a name bound by ← or by a let of several names holds: what a call
//     that can stop gives, and the results of a call taken apart;
//   - what a check of the file (`if ... then .error .index` in a do) has seen,
//     as the index being below the length.
//
// Where the loop's end rests on one of these, no measure exists and the loop's
// theorem cannot be proved, though the Go ends. Such a loop is written into
// Whisker.Run (run.go), whose theorem follows the code step by step and has
// them all. Two signs are taken for it, of a variable the condition reads (and
// of what such a variable is computed from):
//
//  1. it takes its next value from a call that can stop, or from several
//     values at once, and no if in the loop orders what it takes or compares
//     it with 0, which would keep that in the goal;
//  2. the condition is i < n or i > n with n no constant, an iteration may
//     step i by other than one step of 1, and no if in the loop orders i: past
//     the last int, i wraps around, which only the checks would rule out.
//
// Every other loop is written as a definition, as before.

var one = big.NewInt(1)

// endsUnseen reports whether the loop s is one whose definition cannot be shown
// to end by one of the two signs above. calls are the functions of which it is
// so only if they can stop, which is known once every definition is written.
func (t *goTranslator) endsUnseen(s *goreader.While) (unseen bool, calls []string) {
	// read are the variables the loop's end rests on.
	read := map[string]bool{}
	if !s.NoCond {
		varsOf(s.Cond, read)
	}
	if len(read) == 0 {
		// It ends where an if of the body says so.
		for _, a := range s.Accs {
			read[a] = true
		}
		eachStmt(s.Body, func(st goreader.Stmt) {
			if i, ok := st.(*goreader.If); ok {
				varsOf(i.Cond, read)
			}
		})
	}
	for changed := true; changed; {
		changed = false
		eachStmt(s.Body, func(st goreader.Stmt) {
			a, ok := st.(*goreader.Assign)
			if !ok || !slices.ContainsFunc(a.Targets, func(n string) bool { return read[n] }) {
				return
			}
			before := len(read)
			for _, v := range a.Values {
				varsOf(v, read)
			}
			changed = changed || len(read) > before
		})
	}
	ordered := orderedIn(s.Body)
	eachStmt(s.Body, func(st goreader.Stmt) {
		a, ok := st.(*goreader.Assign)
		if !ok {
			return
		}
		for i, n := range a.Targets {
			if !read[n] || ordered[n] {
				continue
			}
			if len(a.Targets) > 1 {
				unseen = true
				continue
			}
			t.boundBy(a.Values[i], &unseen, &calls)
		}
	})
	return unseen || stepsPast(s, ordered), calls
}

// boundBy notes whether the value x is bound by ← where it is written: unseen
// is set where it is for certain, and calls gathers the functions it is if they
// can stop.
func (t *goTranslator) boundBy(x goreader.Expr, unseen *bool, calls *[]string) {
	eachExpr(x, func(x goreader.Expr) {
		switch x := x.(type) {
		case *goreader.Call:
			g := t.e.goRegister(x.Func)
			if g.model == nil {
				*calls = append(*calls, g.name)
			} else if g.model.model.stops {
				*unseen = true
			}
		case *goreader.Binary:
			// The right side of && and || with a check is a do of its own.
			if (x.Op == "&&" || x.Op == "||") && checked(x.Y) {
				*unseen = true
			}
		}
	})
}

// checked reports whether x reads an element or a part, whose check stops.
func checked(x goreader.Expr) bool {
	found := false
	eachExpr(x, func(x goreader.Expr) {
		switch x.(type) {
		case *goreader.Index, *goreader.Slice:
			found = true
		}
	})
	return found
}

// stepsPast reports the second sign of endsUnseen.
func stepsPast(s *goreader.While, ordered map[string]bool) bool {
	if s.NoCond {
		return false
	}
	// assigned are the names the body gives a value: a step by one of them is
	// not known to be 1.
	assigned := map[string]bool{}
	eachStmt(s.Body, func(st goreader.Stmt) {
		if a, ok := st.(*goreader.Assign); ok {
			for _, n := range a.Targets {
				assigned[n] = true
			}
		}
	})
	var past func(c goreader.Expr) bool
	past = func(c goreader.Expr) bool {
		b, ok := c.(*goreader.Binary)
		if !ok {
			return false
		}
		switch b.Op {
		case "&&":
			return past(b.X) || past(b.Y)
		case "<", ">":
		default:
			return false
		}
		for _, side := range [][2]goreader.Expr{{b.X, b.Y}, {b.Y, b.X}} {
			i, ok := side[0].(*goreader.Var)
			if !ok || !assigned[i.Name] || ordered[i.Name] {
				continue
			}
			if _, constant := side[1].(*goreader.Lit); constant {
				continue
			}
			if manySteps(s.Body, i.Name, assigned) {
				return true
			}
		}
		return false
	}
	return past(s.Cond)
}

// manySteps reports whether an iteration of the body may add to the variable n,
// or take from it, more than once, or an amount other than 1 that is a
// constant or a variable the body gives a value.
func manySteps(body []goreader.Stmt, n string, assigned map[string]bool) bool {
	found := false
	// walk answers the most steps of n a path through list that goes on can
	// have made, and whether any goes on.
	var walk func(list []goreader.Stmt, steps int) (int, bool)
	walk = func(list []goreader.Stmt, steps int) (int, bool) {
		for _, s := range list {
			switch s := s.(type) {
			case *goreader.Assign:
				for i, target := range s.Targets {
					if target != n || len(s.Targets) != len(s.Values) {
						continue
					}
					b, ok := s.Values[i].(*goreader.Binary)
					if !ok || b.Op != "+" && b.Op != "-" {
						continue
					}
					amount := b.Y
					if v, ok := b.X.(*goreader.Var); !ok || v.Name != n {
						if v, ok := b.Y.(*goreader.Var); !ok || v.Name != n || b.Op != "+" {
							continue
						}
						amount = b.X
					}
					switch a := amount.(type) {
					case *goreader.Lit:
						if a.Int == nil || a.Int.CmpAbs(one) != 0 {
							found = true
						}
					case *goreader.Var:
						found = found || assigned[a.Name]
					}
					steps++
					found = found || steps > 1
				}
			case *goreader.If:
				then, on := walk(s.Then, steps)
				other, on2 := walk(s.Else, steps)
				switch {
				case on && on2:
					steps = max(then, other)
				case on:
					steps = then
				case on2:
					steps = other
				default:
					return steps, false
				}
			case *goreader.Continue, *goreader.Break, *goreader.Return, *goreader.Panic:
				return steps, false
			}
		}
		return steps, true
	}
	walk(body, 0)
	return found
}

// orderedIn are the variables that an if of list orders (<, <=, >, >=) or
// compares with 0.
func orderedIn(list []goreader.Stmt) map[string]bool {
	out := map[string]bool{}
	zero := func(x goreader.Expr) bool {
		l, ok := x.(*goreader.Lit)
		return ok && l.Int != nil && l.Int.Sign() == 0
	}
	eachStmt(list, func(s goreader.Stmt) {
		i, ok := s.(*goreader.If)
		if !ok {
			return
		}
		eachExpr(i.Cond, func(x goreader.Expr) {
			b, ok := x.(*goreader.Binary)
			if !ok {
				return
			}
			switch b.Op {
			case "<", "<=", ">", ">=":
			case "==", "!=":
				if !zero(b.X) && !zero(b.Y) {
					return
				}
			default:
				return
			}
			varsOf(b.X, out)
			varsOf(b.Y, out)
		})
	})
	return out
}

// varsOf adds the variables x reads to into.
func varsOf(x goreader.Expr, into map[string]bool) {
	eachExpr(x, func(x goreader.Expr) {
		if v, ok := x.(*goreader.Var); ok {
			into[v.Name] = true
		}
	})
}

// eachStmt calls f of every statement of list, those inside an if or a loop
// too.
func eachStmt(list []goreader.Stmt, f func(goreader.Stmt)) {
	for _, s := range list {
		f(s)
		switch s := s.(type) {
		case *goreader.If:
			eachStmt(s.Then, f)
			eachStmt(s.Else, f)
		case *goreader.For:
			eachStmt(s.Body, f)
		case *goreader.While:
			eachStmt(s.Body, f)
		}
	}
}

// eachExpr calls f of x and of every expression inside it that a Go function
// reads a value by.
func eachExpr(x goreader.Expr, f func(goreader.Expr)) {
	if x == nil {
		return
	}
	f(x)
	var inner []goreader.Expr
	switch x := x.(type) {
	case *goreader.Unary:
		inner = []goreader.Expr{x.X}
	case *goreader.Binary:
		inner = []goreader.Expr{x.X, x.Y}
	case *goreader.Convert:
		inner = []goreader.Expr{x.X}
	case *goreader.Runes:
		inner = []goreader.Expr{x.X}
	case *goreader.RunesString:
		inner = []goreader.Expr{x.X}
	case *goreader.RuneWidth:
		inner = []goreader.Expr{x.X}
	case *goreader.ByteString:
		inner = []goreader.Expr{x.X}
	case *goreader.Call:
		inner = x.Args
	case *goreader.Len:
		inner = []goreader.Expr{x.X}
	case *goreader.Index:
		inner = []goreader.Expr{x.X, x.I}
	case *goreader.Slice:
		inner = []goreader.Expr{x.X, x.Lo, x.Hi}
	case *goreader.Composite:
		inner = x.Fields
	case *goreader.Append:
		inner = append([]goreader.Expr{x.X}, x.Elems...)
	case *goreader.Make:
		inner = []goreader.Expr{x.N, x.Cap, x.Held}
	case *goreader.Update:
		inner = []goreader.Expr{x.X, x.I, x.V}
	case *goreader.Lookup:
		inner = []goreader.Expr{x.X, x.K}
	case *goreader.Delete:
		inner = []goreader.Expr{x.X, x.K}
	case *goreader.Ref:
		inner = []goreader.Expr{x.X}
	case *goreader.Deref:
		inner = []goreader.Expr{x.X}
	case *goreader.IsNil:
		inner = []goreader.Expr{x.X}
	case *goreader.Select:
		inner = []goreader.Expr{x.X}
	}
	for _, e := range inner {
		eachExpr(e, f)
	}
}
