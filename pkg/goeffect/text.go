package goeffect

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// Text answers why the String method of the type name of the package path may
// have effects, or nil: a Go value held whole is shown as what it says where it
// has none, in a pure function too (runtime/rt, ShownByString).
//
// It is judged as a function is, but in one respect: it may read a package
// variable of plain memory (numbers, texts, a big.Int, no map) that a function of its
// package may change, where the use is a plain read of it (plainRead). So it cannot
// itself change one, and neither can a pure function, and while only those run what it says stays the same; what an effect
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
	if recv := fn.Signature().Recv(); recv != nil && isPointer(recv.Type()) {
		// What it is called on is the value that is held, not a copy of it.
		w.taken(types.NewPointer(tn.Type()), "it is a method of")
	}
	if w.effect == nil && maybeWritten(tn.Type()) {
		w.fail("", "it is a method of a value that another goroutine may be changing as it is read")
	}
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

// maybeWritten reports whether a value of type t holds a map, a lock, an atomic
// or a channel. Reading a map as another goroutine changes it ends the program,
// and to show a value is no call that the program wrote, so the String of such a
// one is not run for it.
func maybeWritten(t types.Type) bool {
	return holds(t, func(t types.Type) bool {
		if n, ok := types.Unalias(t).(*types.Named); ok && (pkgPath(n) == "sync" || pkgPath(n) == "sync/atomic") {
			return true
		}
		return isMap(t) || isChan(t)
	})
}

func isMap(t types.Type) bool {
	_, ok := t.Underlying().(*types.Map)
	return ok
}

func isChan(t types.Type) bool {
	_, ok := t.Underlying().(*types.Chan)
	return ok
}

// plain reports whether nothing that is put in memory of type t later can be
// run, and reading it as it is put there cannot end the program: it holds no
// function, channel or interface, and no map. A slice may be read as another
// goroutine changes it: the text may then be wrong, as that of a number may, and
// the read may panic, which is recovered from where the value is shown
// (saysItself in runtime/rt), as what ends a program that reads a map is not.
func plain(t types.Type) bool {
	return !holds(t, func(t types.Type) bool {
		if isMap(t) {
			return true
		}
		_, isParam := types.Unalias(t).(*types.TypeParam)
		return isParam || types.IsInterface(t) || isFuncOrChan(t)
	})
}

// plainRead reports whether the use of a package variable at id, parents being
// the nodes around it, does no more than read numbers and texts out of it: it
// changes nothing, and gives no one a hold of the memory. The uses are those
// listed here, and any other is not one.
func plainRead(p *pkg, id *ast.Ident, parents []ast.Node) bool {
	var e ast.Expr = id
	i := len(parents) - 1
	if i >= 0 {
		if sel, ok := parents[i].(*ast.SelectorExpr); ok && sel.Sel == id {
			e = sel // written pkg.Var
			i--
		}
	}
	// The part of the variable that is used.
part:
	for ; i >= 0; i-- {
		switch up := parents[i].(type) {
		case *ast.ParenExpr:
			e = up
		case *ast.StarExpr:
			e = up
		case *ast.IndexExpr:
			if up.X != e {
				break part
			}
			e = up
		case *ast.SelectorExpr:
			if s := p.info.Selections[up]; s == nil || s.Kind() != types.FieldVal {
				break part
			}
			e = up
		default:
			break part
		}
	}
	if i < 0 {
		return false
	}
	t := typeOf(p, e)
	flat := isFlat(t)
	switch up := parents[i].(type) {
	case *ast.BinaryExpr:
		return true
	case *ast.UnaryExpr:
		return flat && up.Op != token.AND
	case *ast.IndexExpr, *ast.ReturnStmt, *ast.ValueSpec, *ast.CompositeLit, *ast.KeyValueExpr,
		*ast.IfStmt, *ast.ForStmt, *ast.SwitchStmt, *ast.CaseClause:
		return flat
	case *ast.AssignStmt:
		return flat && slices.Contains(up.Rhs, e)
	case *ast.SliceExpr:
		b, ok := t.Underlying().(*types.Basic)
		return ok && (up.X != e || b.Info()&types.IsString != 0)
	case *ast.RangeStmt:
		if up.X != e {
			return false
		}
		el := elem(t)
		return flat || el != nil && isFlat(el)
	case *ast.SelectorExpr:
		// A method of it, which is given a copy, or is known to change nothing.
		s := p.info.Selections[up]
		if s == nil || s.Kind() != types.MethodVal {
			return false
		}
		fn := s.Obj().(*types.Func)
		if i > 0 && isBig(fn) && slices.Contains(bigTells, fn.Name()) {
			call, ok := parents[i-1].(*ast.CallExpr)
			return ok && call.Fun == up
		}
		return flat && !takesPointer(s)
	case *ast.CallExpr:
		if b := p.builtin(up); b == "len" || b == "cap" {
			return true
		}
		at := slices.Index(up.Args, e)
		if at < 0 || flat {
			return at >= 0
		}
		sel, ok := up.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		s := p.info.Selections[sel]
		if s == nil || s.Kind() != types.MethodVal {
			return false
		}
		return readsArgument(s.Obj().(*types.Func), at)
	}
	return false
}

// isFlat reports whether a copy of a value of type t shares no memory with it but
// that of texts, which nothing changes: a number, a text, and arrays and structs of
// them.
func isFlat(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() != types.UnsafePointer && u.Kind() != types.Invalid
	case *types.Array:
		return isFlat(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if !isFlat(f.Type()) {
				return false
			}
		}
		return true
	}
	return false
}

// bigReads are the methods of big.Int that read the numbers they are given, and
// neither change them nor keep them, and bigPair those of which the last is one
// they change.
var (
	bigReads = []string{"Abs", "Add", "And", "AndNot", "Cmp", "CmpAbs", "Div", "Exp", "Lsh", "Mod", "ModInverse", "ModSqrt", "Mul",
		"Neg", "Not", "Or", "Quo", "Rem", "Rsh", "Set", "SetBit", "Sqrt", "Sub", "Xor"}
	bigPair = []string{"QuoRem", "DivMod"}
	// bigTells are those that tell a number or a text of what they are called on.
	bigTells = []string{"Bit", "BitLen", "Cmp", "CmpAbs", "Int64", "IsInt64", "IsUint64", "Sign", "String", "Text",
		"TrailingZeroBits", "Uint64"}
	// bigGives are those that give what they are called on, or nil.
	bigGives = append([]string{"Binomial", "MulRange", "SetInt64", "SetUint64", "SetBytes"},
		slices.DeleteFunc(slices.Clone(bigReads), func(name string) bool { return name == "Cmp" || name == "CmpAbs" })...)
)

// isBig reports whether fn is a method of big.Int.
func isBig(fn *types.Func) bool {
	name, _ := stdName(fn)
	return fn.Pkg() != nil && fn.Pkg().Path() == "math/big" && name == "Int."+fn.Name()
}

// readsArgument reports whether fn, of the standard library, is known to leave
// what its argument i leads to as it is.
func readsArgument(fn *types.Func, i int) bool {
	return isBig(fn) && (slices.Contains(bigReads, fn.Name()) || slices.Contains(bigPair, fn.Name()) && i < 2)
}
