package goeffect

import (
	"fmt"
	"go/types"
	"slices"
)

// Text answers why the String method of the type name of the package path may
// have effects, or nil: a Go value held whole is shown as what it says where it
// has none, in a pure function too (runtime/rt, ShownByString).
//
// It is judged as a function is, but in one respect: it may read a package
// variable of plain memory (numbers, texts, a big.Int) that a function of its
// package may change. It cannot itself change one, and neither can a pure
// function, so while only those run what it says stays the same; what an effect
// of the program changed is then seen in the text, as it is in what a pointer
// held leads to. A variable that may hold a function or a value of an interface
// is no such one: what is put there later is not read here.
func (a *Analyzer) Text(path, name string) *Effect {
	p := a.load(path)
	if p.err != nil {
		return &Effect{What: p.err.Error()}
	}
	tn, ok := p.types.Scope().Lookup(name).(*types.TypeName)
	if !ok {
		return &Effect{What: fmt.Sprintf("%s has no type %s", path, name)}
	}
	if !p.onlyOne(name) {
		// The program knows a type by its name when it runs.
		return &Effect{At: p.at(tn.Pos()), What: fmt.Sprintf("%s declares a type %s within a function too", path, name)}
	}
	fn, err := p.lookup(name + ".String")
	if err != nil {
		return &Effect{What: err.Error()}
	}
	w := newWalk(a, p)
	w.text = true
	w.taken(tn.Type(), "it is a method of")
	if w.effect != nil {
		w.effect.At = p.at(fn.Pos())
		return w.effect
	}
	w.reach(fn)
	w.finish()
	return w.effect
}

// onlyOne reports whether one type of the package is called name, those declared
// within functions counted.
func (p *pkg) onlyOne(name string) bool {
	n := 0
	for id, obj := range p.info.Defs {
		if _, isType := obj.(*types.TypeName); isType && id.Name == name {
			if _, isParam := types.Unalias(obj.Type()).(*types.TypeParam); !isParam {
				n++
			}
		}
	}
	return n == 1
}

// plain reports whether nothing that is put in memory of type t later can be
// run: it holds no function, channel or interface.
func plain(t types.Type) bool {
	return !holds(t, func(t types.Type) bool {
		_, isParam := types.Unalias(t).(*types.TypeParam)
		return isParam || types.IsInterface(t) || isFuncOrChan(t)
	})
}

// bigReads are the methods of big.Int that read the numbers they are given, and
// neither change them nor keep them, and bigPair those of which the last is one
// they change.
var (
	bigReads = []string{"Abs", "Add", "And", "AndNot", "Cmp", "CmpAbs", "Div", "Exp", "Lsh", "Mod", "ModInverse", "ModSqrt", "Mul",
		"Neg", "Not", "Or", "Quo", "Rem", "Rsh", "Set", "SetBit", "Sqrt", "Sub", "Xor"}
	bigPair = []string{"QuoRem", "DivMod"}
	// bigGives are those that give what they are called on, or nil.
	bigGives = append([]string{"Binomial", "MulRange", "SetInt64", "SetUint64", "SetBytes"},
		slices.DeleteFunc(slices.Clone(bigReads), func(name string) bool { return name == "Cmp" || name == "CmpAbs" })...)
)

// isBig reports whether fn is a method of big.Int.
func isBig(fn *types.Func) bool {
	name, _ := stdName(fn)
	return fn.Pkg().Path() == "math/big" && name == "Int."+fn.Name()
}

// readsArgument reports whether fn, of the standard library, is known to leave
// what its argument i leads to as it is.
func readsArgument(fn *types.Func, i int) bool {
	return isBig(fn) && (slices.Contains(bigReads, fn.Name()) || slices.Contains(bigPair, fn.Name()) && i < 2)
}
