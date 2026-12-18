package goreader

import (
	"fmt"
	"reflect"
	"slices"
)

// Go evaluates the function calls of an expression first, left to right, and
// its other operands after them, as gc does: in 1/n + b(n), b(n) is called
// before n is divided by, so where both would panic it is b's panic that
// happens. The model evaluates an expression left to right, so a statement
// in which an operand that may panic comes before a call has its calls
// hoisted into assignments of their own in front of it, in their order. make
// is a call of the runtime to gc, and is ordered with the calls. An && or ||
// that calls or may panic is held as a unit at its place among the calls;
// the calls of its right side are hoisted into a branch that runs only where
// the left side lets the right side run.

// hoistCalls hoists the calls of the statements of body, and of the blocks
// in them, where an operand that may panic comes before a call.
func (t *fn) hoistCalls(body []Stmt) []Stmt {
	var out []Stmt
	for _, s := range body {
		switch s := s.(type) {
		case *Assign:
			pre, vals := t.hoistList(s.Values, s.At)
			out = append(out, pre...)
			if pre != nil {
				c := *s
				c.Values = vals
				s = &c
			}
			out = append(out, s)
		case *Return:
			pre, vals := t.hoistList(s.Values, s.At)
			out = append(out, pre...)
			if pre != nil {
				c := *s
				c.Values = vals
				s = &c
			}
			out = append(out, s)
		case *If:
			pre, cond := t.hoistList([]Expr{s.Cond}, s.At)
			out = append(out, pre...)
			c := *s
			c.Cond = cond[0]
			c.Then = t.hoistCalls(s.Then)
			c.Else = t.hoistCalls(s.Else)
			out = append(out, &c)
		case *For:
			// The start is its own statement, evaluated before the bound
			// is first compared: a call in the bound is hoisted after the
			// start, which is then held in a variable of its own.
			c := *s
			pre, from := t.hoistList([]Expr{s.From}, s.At)
			out = append(out, pre...)
			c.From = from[0]
			pre, to := t.hoistList([]Expr{s.To}, s.At)
			if pre != nil {
				name := t.hoistName()
				out = append(out, &Assign{Targets: []string{name}, Values: []Expr{c.From}, At: s.At})
				c.From = &Var{Name: name, T: s.VarType, At: s.At}
				out = append(out, pre...)
				c.To = to[0]
			}
			c.Body = t.hoistCalls(s.Body)
			out = append(out, &c)
		default:
			out = append(out, s)
		}
	}
	return out
}

// hoistList is the assignments that hoist the calls of vals, evaluated in
// order, and vals with each hoisted call replaced by its variable; nil and
// vals where nothing needs hoisting.
func (t *fn) hoistList(vals []Expr, at Pos) ([]Stmt, []Expr) {
	panicky := false
	need := false
	for _, v := range vals {
		scan(v, &panicky, &need)
	}
	if !need {
		return nil, vals
	}
	h := &hoister{t: t, at: at}
	out := make([]Expr, len(vals))
	for i, v := range vals {
		// A call that is a whole value of several results is the
		// statement's only value: nothing is evaluated beside it.
		out[i] = h.expr(v)
	}
	return h.pre, out
}

// scan walks e in the order Go evaluates it, left to right, and sets need
// when a call comes after an operand that may panic (*panicky).
func scan(e Expr, panicky, need *bool) {
	if e == nil || reflect.ValueOf(e).IsNil() {
		return
	}
	switch e := e.(type) {
	case *Call:
		// What the call's own arguments panic on comes before it either
		// way; an operand before the call does not.
		before := *panicky
		for _, a := range e.Args {
			scan(a, panicky, need)
		}
		if before {
			*need = true
		}
		return
	case *Make:
		// make is a call of the runtime to gc, evaluated in order with
		// the calls: before an operand that is not a call.
		before := *panicky
		children(e, func(c Expr) { scan(c, panicky, need) })
		if before {
			*need = true
		}
		return
	case *Binary:
		if isLogic(e) {
			// gc evaluates && and || where they are among the calls: the
			// left side, then the right side where the left lets it run.
			// One that calls or may panic is a unit like a call; within
			// it, the left side is ordered on its own, and the right side
			// is left as it is.
			if !weighs(e) {
				return
			}
			if *panicky {
				*need = true
			}
			inner := false
			scan(e.X, &inner, need)
			// The right side, where it runs, is ordered on its own too.
			inner = false
			scan(e.Y, &inner, need)
			*panicky = true
			return
		}
	}
	if c, ok := e.(*Composite); ok && c.Order != nil && weighs(c) {
		// The model evaluates a struct's fields in their order; the calls
		// of one written in another order are hoisted in the order written.
		// Two operands that are not calls and may both panic are still
		// evaluated in the order of the fields.
		*need = true
	}
	children(e, func(c Expr) { scan(c, panicky, need) })
	if mayPanic(e) {
		*panicky = true
	}
}

// mayPanic reports whether evaluating e itself, its operands aside, may
// panic in Go.
func mayPanic(e Expr) bool {
	switch e := e.(type) {
	case *Binary:
		switch e.Op {
		case "/", "%", "<<", ">>":
			return true
		}
	case *Index, *Slice, *Deref, *Update:
		return true
	}
	return false
}

// hoister rewrites expressions with their calls hoisted into pre.
type hoister struct {
	t   *fn
	at  Pos
	pre []Stmt
}

func (h *hoister) expr(e Expr) Expr {
	if e == nil || reflect.ValueOf(e).IsNil() {
		return e
	}
	switch x := e.(type) {
	case *Call:
		c := *x
		c.Args = make([]Expr, len(x.Args))
		for i, a := range x.Args {
			c.Args[i] = h.expr(a)
		}
		if len(x.Results) != 1 {
			return &c
		}
		name := h.t.hoistName()
		h.pre = append(h.pre, &Assign{Targets: []string{name}, Values: []Expr{&c}, At: h.at})
		return &Var{Name: name, T: x.Results[0], At: x.At}
	case *Binary:
		if isLogic(x) {
			if !weighs(x) {
				return x
			}
			// The left side's calls come first, then the whole is held in
			// a variable of its own, at its place among the calls; the
			// right side still runs only where the left side lets it.
			c := *x
			c.X = h.expr(x.X)
			name := h.t.hoistName()
			// The right side's calls, where they need hoisting, are
			// hoisted into a branch that runs only where the left side
			// lets the right side run: #call := x; if #call { #call = y }
			// for &&, and if !#call for ||.
			need, inner := false, false
			scan(x.Y, &inner, &need)
			if !need {
				h.pre = append(h.pre, &Assign{Targets: []string{name}, Values: []Expr{&c}, At: h.at})
				return &Var{Name: name, T: x.T, At: x.At}
			}
			v := &Var{Name: name, T: x.T, At: x.At}
			h.pre = append(h.pre, &Assign{Targets: []string{name}, Values: []Expr{c.X}, At: h.at})
			right := &hoister{t: h.t, at: h.at}
			y := right.expr(x.Y)
			right.pre = append(right.pre, &Assign{Targets: []string{name}, Values: []Expr{y}, At: h.at})
			var cond Expr = v
			if x.Op == "||" {
				cond = &Unary{Op: "!", X: v, T: x.T, At: x.At}
			}
			h.pre = append(h.pre, &If{Cond: cond, Then: right.pre, At: h.at})
			return v
		}
	case *Make:
		m := mapChildren(x, h.expr)
		name := h.t.hoistName()
		h.pre = append(h.pre, &Assign{Targets: []string{name}, Values: []Expr{m}, At: h.at})
		return &Var{Name: name, T: x.T, At: x.At}
	case *Composite:
		return h.composite(x)
	}
	return mapChildren(e, h.expr)
}

// isLogic reports whether e is && or ||.
func isLogic(e *Binary) bool { return e.Op == "&&" || e.Op == "||" }

// weighs reports whether evaluating e calls a function (make among them) or
// may panic.
func weighs(e Expr) bool {
	if e == nil || reflect.ValueOf(e).IsNil() {
		return false
	}
	switch e.(type) {
	case *Call, *Make:
		return true
	}
	if mayPanic(e) {
		return true
	}
	found := false
	eachChild(e, func(c Expr) { found = found || weighs(c) })
	return found
}

// children calls f with each operand of e in the order Go evaluates them:
// of a map literal key, value, key, value; of a struct literal in the order
// it is written; of anything else in the order of its fields.
func children(e Expr, f func(Expr)) {
	c, ok := e.(*Composite)
	if !ok {
		eachChild(e, f)
		return
	}
	for _, i := range compositeOrder(c) {
		if i < 0 {
			f(c.Keys[-i-1])
			continue
		}
		f(c.Fields[i])
	}
}

// compositeOrder is the order Go evaluates the operands of c in: an index i
// of Fields as i, an index i of Keys as -i-1.
func compositeOrder(c *Composite) []int {
	var out []int
	switch {
	case len(c.Keys) > 0:
		for i := range c.Fields {
			out = append(out, -i-1, i)
		}
	case c.Order != nil:
		seen := make([]bool, len(c.Fields))
		for _, i := range c.Order {
			out = append(out, i)
			seen[i] = true
		}
		// The fields not written are zero values: nothing to evaluate.
		for i := range c.Fields {
			if !seen[i] {
				out = append(out, i)
			}
		}
	default:
		for i := range c.Fields {
			out = append(out, i)
		}
	}
	return out
}

// composite is c with its operands rewritten in the order Go evaluates them.
func (h *hoister) composite(c *Composite) Expr {
	cp := *c
	cp.Fields = slices.Clone(c.Fields)
	cp.Keys = slices.Clone(c.Keys)
	for _, i := range compositeOrder(c) {
		if i < 0 {
			cp.Keys[-i-1] = h.expr(c.Keys[-i-1])
			continue
		}
		cp.Fields[i] = h.expr(c.Fields[i])
	}
	return &cp
}

// hoistName is a new name for a hoisted value: no Go name has a #.
func (t *fn) hoistName() string {
	t.taken["#call"]++
	return fmt.Sprintf("#call%d", t.taken["#call"])
}

var exprType = reflect.TypeFor[Expr]()

// eachChild calls f with each operand of e, in the order of its fields.
func eachChild(e Expr, f func(Expr)) {
	v := reflect.ValueOf(e).Elem()
	for i := range v.NumField() {
		fv := v.Field(i)
		switch {
		case fv.Type() == exprType:
			if !fv.IsNil() {
				f(fv.Interface().(Expr))
			}
		case fv.Kind() == reflect.Slice && fv.Type().Elem() == exprType:
			for j := range fv.Len() {
				if !fv.Index(j).IsNil() {
					f(fv.Index(j).Interface().(Expr))
				}
			}
		}
	}
}

// mapChildren is a copy of e with each operand replaced by f of it.
func mapChildren(e Expr, f func(Expr) Expr) Expr {
	src := reflect.ValueOf(e).Elem()
	cp := reflect.New(src.Type())
	cp.Elem().Set(src)
	v := cp.Elem()
	for i := range v.NumField() {
		fv := v.Field(i)
		switch {
		case fv.Type() == exprType:
			if !fv.IsNil() {
				fv.Set(reflect.ValueOf(f(fv.Interface().(Expr))))
			}
		case fv.Kind() == reflect.Slice && fv.Type().Elem() == exprType:
			n := reflect.MakeSlice(fv.Type(), fv.Len(), fv.Len())
			for j := range fv.Len() {
				x := fv.Index(j)
				if !x.IsNil() {
					n.Index(j).Set(reflect.ValueOf(f(x.Interface().(Expr))))
				}
			}
			fv.Set(n)
		}
	}
	return cp.Interface().(Expr)
}
