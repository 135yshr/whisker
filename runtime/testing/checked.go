package rttesting

import (
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/135yshr/whisker/runtime/rt"
)

// A record with requires clauses has a TypeDecl.Check, which panics as making
// the value does when a clause does not hold. A generated or a decoded value
// is put through it, so that none is handed on that no program could make.

// clauseTries is how many values of a record with clauses are drawn, for one
// that meets them, before the input being made is given up.
const clauseTries = 100

// unmetClauses is what a generator panics with when it drew no value of a
// type that meets its clauses, and checkDecoded when a value it was given does
// not: the input it was part of is dropped, as one a function's requires
// refuses is.
type unmetClauses struct {
	// clause is the clause that refused the last value, and of which type.
	clause string
}

// meets puts v through check. It answers "" when every clause holds, and
// which did not otherwise. Anything else that stops the check, a clause that
// overflows say, is a failure of the program and goes on up.
func meets(typ string, check func(rt.Value), v rt.Value) (refused string) {
	defer func() {
		if r := recover(); r != nil {
			violation, ok := rt.AsViolation(r)
			if !ok || violation.Kind != rt.KindRequires || violation.Function != typ {
				panic(r)
			}
			refused = violation.Clause + " of " + typ
		}
	}()
	check(v)
	return ""
}

// onlyMet narrows g, the generator of the record decl, to the values that meet
// its clauses.
func onlyMet(g *Gen, decl TypeDecl) {
	draw, shrink := g.Generate, g.Shrink
	g.Generate = func(r *rand.Rand, i int) rt.Value {
		refused := ""
		for try := range clauseTries {
			// Past the edge asked for, the fields are drawn.
			if try > 0 {
				i = edgeSkip + try
			}
			v := draw(r, i)
			if refused = meets(decl.Type, decl.Check, v); refused == "" {
				return v
			}
		}
		panic(unmetClauses{refused})
	}
	// Shrinking does not leave the values that can be made. One whose check
	// stops on a failure of its own is not offered either: raised from here,
	// that failure would take the place of the one being shrunk.
	g.Shrink = func(v rt.Value) []rt.Value {
		var out []rt.Value
		for _, c := range shrink(v) {
			if holds(decl.Check, c) {
				out = append(out, c)
			}
		}
		return out
	}
}

// holds reports whether check passes v: it does not when a clause does not
// hold, nor when checking stops some other way.
func holds(check func(rt.Value), v rt.Value) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()
	check(v)
	return true
}

// drawInput runs draw, which makes the arguments of one input. When a type's
// clauses could not be met, or refuse a value it was given, unmet names one and
// there is no input. fail is a clause that stopped with a failure of its own.
func drawInput(draw func() []rt.Value) (args []rt.Value, unmet string, fail *Failure) {
	fail = callProp(func(...rt.Value) rt.Value {
		defer func() {
			if r := recover(); r != nil {
				u, ok := r.(unmetClauses)
				if !ok {
					panic(r)
				}
				unmet = u.clause
			}
		}()
		args = draw()
		return rt.NewUnit()
	}, nil)
	return args, unmet, fail
}

// checkDecoded puts every record with clauses in v, a value of the type named,
// through its check, what a value holds before the value itself, as a program
// that made it would have. A record its own clause refuses panics with
// unmetClauses, which drawInput answers as unmet; anything else that stops a
// check is a failure of the program, as in meets.
func checkDecoded(typeName string, v rt.Value) {
	if n, ok := parseType(typeName); ok {
		checkNode(n, v)
	}
}

func checkNode(n *typeNode, v rt.Value) {
	switch x := v.(type) {
	case *rt.List:
		checkElems(n, x.Items)
	case *rt.Tuple:
		for i, el := range x.Elems {
			if i < len(n.elems) {
				checkNode(n.elems[i], el)
			}
		}
	case *rt.Map:
		if len(n.elems) == 1 {
			for _, key := range slices.Sorted(maps.Keys(x.Items)) {
				checkNode(n.elems[0], x.Items[key])
			}
		}
	case *rt.Struct:
		if n.kind == "named" {
			checkDeclared(n.name, x)
		}
	}
}

func checkElems(n *typeNode, items []rt.Value) {
	if len(n.elems) != 1 {
		return
	}
	for _, item := range items {
		checkNode(n.elems[0], item)
	}
}

func checkDeclared(name string, x *rt.Struct) {
	declMu.Lock()
	decl, ok := declared[name]
	declMu.Unlock()
	if !ok {
		return
	}
	fields := decl.Fields
	for _, variant := range decl.Variants {
		if variant.Name == x.TypeName {
			fields = variant.Fields
		}
	}
	for _, f := range fields {
		checkDecoded(f.Type, x.Fields[f.Name])
	}
	if decl.Check != nil {
		if refused := meets(decl.Type, decl.Check, x); refused != "" {
			panic(unmetClauses{refused})
		}
	}
}
