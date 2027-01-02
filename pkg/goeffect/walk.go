package goeffect

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/constant"
	"go/printer"
	"go/token"
	"go/types"
	"go/version"
	"slices"
	"strconv"
	"strings"
)

// walk judges one function: it follows what the function calls, and keeps what
// can only be judged once all of it is known.
//
// Whether a write reaches memory that outlives the call is told by types. The
// memory a package variable that is read, or an argument, leads to is a set of
// types (roots), and a write through a slice, a map or a pointer that was not
// made in the function that writes is one of a type (writes): Go has no other
// name for memory of one type than a reference to it or to what holds it, so a
// write and a root whose types do not meet are of different memory.
type walk struct {
	// made says that the caller makes what is given (see Analyzer.Generic).
	made bool
	// given, where it is set, is told of each value that is given to something,
	// and nothing else is done with it.
	given func(p *pkg, pos token.Pos, to, from types.Type)
	a     *Analyzer
	p     *pkg
	// starting says that what runs when a program starts is judged, which may
	// change package variables.
	starting bool
	// writesOnly says that only the writes are asked for, so that no other
	// effect ends the walk.
	writesOnly bool
	// text says that the text of a value is judged (see Text).
	text   bool
	effect *Effect
	work   []*item
	// named and unnamed are what namedTypes and unnamedTypes answered, and
	// keysAsked says that anyKey was asked.
	named     []*types.Named
	unnamed   []*types.Struct
	keysAsked bool
	funcs     map[*types.Func]bool
	vars      map[*types.Var]bool
	inits     map[*pkg]bool
	dynamics  []dynamic
	// stds are the types of the standard library that a value is used of, and
	// stdsSeen the types that were looked through for them.
	stds     []stdUsed
	stdsSeen map[types.Type]bool
	// sites are the uses of a method of an interface that the packages write,
	// promoted says, by a place in dynamics, for which others it is called too,
	// and asked are the sites that behind looked at.
	sites    []site
	promoted map[int][]int
	asked    map[siteOf]bool
	writes   []write
	roots    memory
	// opaque is where a method of an unknown type of the standard library is
	// called that may change what it is called on.
	opaque *Effect
	// opaqueAny says that such a method may change what a slice or a map holds.
	opaqueAny bool
	// assigns says that it may give what a pointer points at another value.
	assigns bool
	// unwraps says that the errors an error joins are asked of it.
	unwraps bool
	// swaps is where sort orders a slice it is handed in an interface, whose
	// elements it gives other values whatever their methods leave as they are.
	swaps *Effect
	// unsafe is the first use of package unsafe, where it is allowed (see Reach).
	unsafe *Effect
	// recompiles is where an interface is called by the name of a method that
	// changes a regexp.Regexp, which the other methods leave as it is.
	recompiles *Effect

	// visited are the nodes walked, for their source.
	visited []*item

	strings map[string]bool
	runes   map[rune]bool
	ints    map[int64]bool
}

// item is a function, or the value of a package variable, to walk.
type item struct {
	p    *pkg
	node ast.Node
	// init says that the node runs when the program starts.
	init bool
	// given are the values each local variable is given, and unknown those that
	// are given one that is not told: a parameter, say.
	given   map[*types.Var][]ast.Expr
	unknown map[*types.Var]bool
	judging map[*types.Var]bool
	// called are the names of functions that are called where they are
	// written, whose call is judged with its arguments.
	called map[*ast.Ident]bool
	// calls are the calls of a method of an interface, by its name there.
	calls map[*ast.Ident]*ast.CallExpr
	// lent are the calls whose result is given to a function that leaves it as
	// it is and keeps nothing of it.
	lent map[ast.Expr]bool
}

// dynamic is a value of an interface whose methods may be called: those named,
// or all when names is nil.
type dynamic struct {
	iface *types.Interface
	names []string
}

// site is a use of fn, the method of an interface that dynamics has at the place d.
type site struct {
	d  int
	fn *types.Func
	it *item
	at string
	// call is the call of it, and nil where the method is used as a value.
	call *ast.CallExpr
}

// siteOf is a method of the standard library at a place in walk.sites, or nil for
// one that is not known.
type siteOf struct {
	fn   *types.Func
	site int
}

// write is a write of memory reached through a reference: path are the types
// of what is written and of what holds it, up to what the reference leads to,
// the last.
type write struct {
	at      string
	path    []types.Type
	isSlice bool
}

func newWalk(a *Analyzer, p *pkg) *walk {
	return &walk{a: a, p: p, funcs: map[*types.Func]bool{}, vars: map[*types.Var]bool{}, inits: map[*pkg]bool{},
		strings: map[string]bool{}, runes: map[rune]bool{}, ints: map[int64]bool{}}
}

func (w *walk) fail(at, format string, args ...any) {
	if w.effect == nil {
		w.effect = &Effect{At: at, What: fmt.Sprintf(format, args...)}
	}
}

// odd is fail for an effect that is no write of memory.
func (w *walk) odd(at, format string, args ...any) {
	if !w.writesOnly {
		w.fail(at, format, args...)
	}
}

func (w *walk) judgment() *Judgment {
	return &Judgment{Strings: sortedKeys(w.strings), Runes: sortedKeys(w.runes), Ints: sortedKeys(w.ints), Source: w.source()}
}

// source is Judgment.Source.
func (w *walk) source() string {
	parts := map[string]bool{}
	qualified := func(p *types.Package) string { return p.Path() }
	seen := map[types.Type]bool{}
	var typed func(t types.Type)
	typed = func(t types.Type) {
		if t == nil || seen[t] {
			return
		}
		seen[t] = true
		switch t := types.Unalias(t).(type) {
		case *types.Named:
			for arg := range t.TypeArgs().Types() {
				typed(arg)
			}
			if o := t.Obj(); o.Pkg() != nil && !w.isStd(o.Pkg()) {
				parts[fmt.Sprintf("type %s %s", types.TypeString(t, qualified), types.TypeString(t.Underlying(), qualified))] = true
				// What an assertion on a value of it finds.
				parts[fmt.Sprintf("methods %s\n%s", types.TypeString(t, qualified), methodsOf(t, qualified))] = true
				typed(t.Underlying())
			}
		case *types.Pointer:
			typed(t.Elem())
		case *types.Slice:
			typed(t.Elem())
		case *types.Array:
			typed(t.Elem())
		case *types.Map:
			typed(t.Key())
			typed(t.Elem())
		case *types.Struct:
			for f := range t.Fields() {
				typed(f.Type())
			}
		case *types.Tuple:
			for v := range t.Variables() {
				typed(v.Type())
			}
		case *types.Signature:
			typed(t.Params())
			typed(t.Results())
		}
	}
	// mentioned takes in the types of the expressions within n.
	mentioned := func(p *pkg, n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				typed(p.info.TypeOf(e))
			}
			return true
		})
	}
	written := func(p *pkg, nodes ...ast.Node) {
		var b strings.Builder
		b.WriteString(p.path + "\n")
		for _, n := range nodes {
			switch d := n.(type) {
			case *ast.FuncDecl:
				bare := *d
				bare.Doc = nil
				n = &bare
			case *ast.ValueSpec:
				bare := *d
				bare.Doc, bare.Comment = nil, nil
				n = &bare
			}
			b.WriteString(p.versionAt(n.Pos()))
			if err := printer.Fprint(&b, p.fset, n); err != nil {
				fmt.Fprintf(&b, "not printed: %v", err)
			}
			b.WriteString("\n")
			// Which package a name is of is written in the imports of the file.
			ast.Inspect(n, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if o := p.info.ObjectOf(id); o != nil && o.Pkg() != nil && o.Parent() == o.Pkg().Scope() {
						fmt.Fprintf(&b, "%s.%s\n", o.Pkg().Path(), o.Name())
					}
				}
				return true
			})
		}
		parts[b.String()] = true
	}
	for p := range w.inits {
		inits := make([]ast.Node, len(p.inits))
		for i, d := range p.inits {
			inits[i] = d
		}
		written(p, inits...) // in the order they run
		for _, d := range inits {
			mentioned(p, d)
		}
	}
	for _, it := range w.visited {
		written(it.p, it.node)
		mentioned(it.p, it.node)
		ast.Inspect(it.node, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			switch o := it.p.info.ObjectOf(id).(type) {
			case *types.Const:
				if o.Pkg() != nil {
					parts[fmt.Sprintf("const %s.%s %s = %s", o.Pkg().Path(), o.Name(), types.TypeString(o.Type(), qualified), o.Val().ExactString())] = true
				}
			case *types.Var:
				// Which variable has which value.
				if isPackageVar(o) {
					if p := w.a.pkgs[o.Pkg().Path()]; p != nil && p.values[o] != nil {
						written(p, p.values[o])
						mentioned(p, p.values[o])
					}
				}
			case *types.TypeName:
				typed(o.Type())
			}
			return true
		})
	}
	h := sha256.New()
	for _, part := range sortedKeys(parts) {
		fmt.Fprintf(h, "%d\n%s\n", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// methodsOf writes the methods of a value of t and of a pointer to one, by
// their names and types, which of the two each is of included.
func methodsOf(t *types.Named, qualified types.Qualifier) string {
	list := func(vars *types.Tuple) string {
		var out []string
		for v := range vars.Variables() {
			out = append(out, types.TypeString(v.Type(), qualified))
		}
		return "(" + strings.Join(out, ", ") + ")"
	}
	var b strings.Builder
	values := types.NewMethodSet(t)
	for sel := range types.NewMethodSet(types.NewPointer(t)).Methods() {
		fn := sel.Obj().(*types.Func)
		sig := fn.Type().(*types.Signature)
		of := "pointer"
		if values.Lookup(fn.Pkg(), fn.Name()) != nil {
			of = "value"
		}
		fmt.Fprintf(&b, "%s %s %s %v %s\n", of, fn.Id(), list(sig.Params()), sig.Variadic(), list(sig.Results()))
	}
	return b.String()
}

// versionAt says what the version of Go of the file that pos is in changes of
// how its code runs: the one a build constraint names, and whether a loop has
// one variable for all its turns, as before Go 1.22.
func (p *pkg) versionAt(pos token.Pos) string {
	for _, f := range p.files {
		if pos < f.FileStart || pos >= f.FileEnd {
			continue
		}
		named := p.info.FileVersions[f]
		effective := named
		if effective == "" && p.language != "" {
			effective = "go" + p.language
		}
		shared := version.IsValid(effective) && version.Compare(effective, "go1.22") < 0
		return fmt.Sprintf("go %q %v\n", named, shared)
	}
	return ""
}

// taken notes a parameter of type t: what it leads to is the caller's.
func (w *walk) taken(t types.Type, what string) {
	if shared := copied(t); shared != nil {
		w.fail("", "%s a copy of a %s, which shares memory with the caller's", what, types.TypeString(shared, (*types.Package).Name))
		return
	}
	seen := t
	if w.made {
		// Its type parameters are given types with no method.
		seen = withoutParams(t)
	}
	if foreign := foreignType(seen); foreign != "" {
		w.fail("", "%s a value of %s, and what that does is not known", what, foreign)
		return
	}
	w.roots.add(t)
}

func (w *walk) queue(p *pkg, n ast.Node) {
	w.work = append(w.work, &item{p: p, node: n, init: w.starting})
}

// reach walks fn, once.
func (w *walk) reach(fn *types.Func) {
	fn = fn.Origin()
	if w.funcs[fn] {
		return
	}
	w.funcs[fn] = true
	if fn.Pkg() == nil {
		return // Error of error
	}
	p, ok := w.a.pkgs[fn.Pkg().Path()]
	if !ok || p.types != fn.Pkg() {
		w.stdValue(fn, "")
		return
	}
	d := p.decls[fn]
	switch {
	case d == nil:
		w.fail(p.at(fn.Pos()), "%s has no body that is read", fn.Name())
	case d.Body == nil:
		w.fail(p.at(fn.Pos()), "%s is not written in Go", fn.Name())
	default:
		w.queue(p, d)
	}
}

// finish walks what is left, follows the interfaces to a fixed point, and
// compares the writes with what outlives the call.
func (w *walk) finish() {
	w.follow()
	if w.effect == nil && !w.starting {
		w.effect = w.changesOf(&w.roots)
	}
}

// follow walks what is left, and the methods that a value of an interface may
// have, to a fixed point.
func (w *walk) follow() {
	named, unnamed := w.namedTypes(), w.unnamedTypes()
	for done := 0; ; {
		for len(w.work) > 0 && w.effect == nil {
			it := w.work[0]
			w.work = w.work[1:]
			w.visit(it)
		}
		if w.effect != nil {
			return
		}
		if done == len(w.dynamics) {
			// What a method of the standard library is given may be called too.
			w.behind()
			if done == len(w.dynamics) && len(w.work) == 0 {
				return
			}
			continue
		}
		for ; done < len(w.dynamics); done++ {
			d := w.dynamics[done]
			reach := func(t types.Type) {
				if !d.maybe(t) {
					return
				}
				for _, inner := range w.reachMethods(t, d.names) {
					if inner != done && !slices.Contains(w.promoted[inner], done) {
						if w.promoted == nil {
							w.promoted = map[int][]int{}
						}
						w.promoted[inner] = append(w.promoted[inner], done)
					}
				}
			}
			for _, t := range named {
				reach(t)
			}
			for _, t := range unnamed {
				reach(t)
			}
		}
	}
}

// changesOf answers a write noted that may be of m, or nil.
func (w *walk) changesOf(m *memory) *Effect {
	name := func(t types.Type) string { return types.TypeString(t, (*types.Package).Name) }
	if m.anError {
		// An error is a value of any type that has the method.
		if w.unwraps {
			m.lead(errorType) // the list of those that errors.Join joined
		}
		for _, t := range w.namedTypes() {
			if (dynamic{iface: errorType.Underlying().(*types.Interface)}).maybe(t) {
				if holds(t, isFuncOrChan) || holds(t, isOpenInterface) {
					return &Effect{What: fmt.Sprintf("it uses an error that outlives the call, which may be a %s, and what that holds is not told by its type", name(t))}
				}
				m.add(types.NewPointer(t))
			}
		}
		for _, t := range w.unnamedTypes() {
			if (dynamic{iface: errorType.Underlying().(*types.Interface)}).maybe(t) {
				if holds(t, isFuncOrChan) || holds(t, isOpenInterface) {
					return &Effect{What: fmt.Sprintf("it uses an error that outlives the call, which may be a %s, and what that holds is not told by its type", name(t))}
				}
				m.add(types.NewPointer(t))
			}
		}
		// To change one of the standard library, it has to be asserted to be one.
		for _, s := range w.stds {
			if (dynamic{iface: errorType.Underlying().(*types.Interface)}).maybe(s.t) {
				m.add(types.NewPointer(s.t))
			}
		}
	}
	for _, wr := range w.writes {
		if t := m.meets(wr); t != nil {
			return &Effect{At: wr.at, What: fmt.Sprintf("it changes a %s, which may be one that outlives the call", name(t))}
		}
	}
	if w.swaps != nil {
		if t := m.any(true, true); t != nil {
			return &Effect{At: w.swaps.At, What: fmt.Sprintf("%s, which may change a %s that outlives the call", w.swaps.What, name(t))}
		}
	}
	if w.recompiles != nil {
		if t := m.regexp(); t != nil {
			return &Effect{At: w.recompiles.At, What: fmt.Sprintf("%s, which may change a %s that outlives the call", w.recompiles.What, name(t))}
		}
	}
	if w.opaque != nil {
		t := m.changeable()
		if t == nil && w.opaqueAny {
			t = m.any(w.assigns, false)
		}
		if t != nil {
			return &Effect{At: w.opaque.At, What: fmt.Sprintf("%s, which may change a %s that outlives the call", w.opaque.What, name(t))}
		}
	}
	return nil
}

// mayCall notes, once, that the methods named of a value of iface may be called,
// or all of them when names is nil, and answers its place in dynamics.
func (w *walk) mayCall(iface *types.Interface, names []string) int {
	at := slices.IndexFunc(w.dynamics, func(d dynamic) bool {
		return types.Identical(d.iface, iface) && (names == nil) == (d.names == nil) && slices.Equal(names, d.names)
	})
	if at < 0 {
		at = len(w.dynamics)
		w.dynamics = append(w.dynamics, dynamic{iface, names})
	}
	return at
}

// reachMethods walks the methods of t named in names, or all of them, and
// answers the places in dynamics of those that are of an interface t embeds.
func (w *walk) reachMethods(t types.Type, names []string) (embedded []int) {
	set := types.NewMethodSet(types.NewPointer(t))
	for sel := range set.Methods() {
		fn := sel.Obj().(*types.Func)
		if names != nil && !slices.Contains(names, fn.Name()) {
			continue
		}
		if recv := fn.Type().(*types.Signature).Recv(); recv != nil && types.IsInterface(recv.Type()) {
			embedded = append(embedded, w.mayCall(recv.Type().Underlying().(*types.Interface), []string{fn.Name()}))
			continue
		}
		w.reach(fn)
	}
	return embedded
}

// visit walks one item.
func (w *walk) visit(it *item) {
	it.prepare()
	w.visited = append(w.visited, it)
	p := it.p
	var parents []ast.Node
	ints := map[int64]bool{}
	ast.Inspect(it.node, func(n ast.Node) bool {
		if n == nil {
			parents = parents[:len(parents)-1]
			return true
		}
		if w.effect != nil {
			return false
		}
		if e, ok := n.(ast.Expr); ok {
			if b, ok := typeOf(p, e).(*types.Basic); ok && b.Kind() == types.UnsafePointer {
				w.fail(p.at(n.Pos()), "it uses unsafe")
				return false
			}
			w.usesStd(p, e)
		}
		if e, ok := n.(ast.Expr); ok && len(parents) > 0 && copies(p, e, parents[len(parents)-1]) {
			if shared := copied(typeOf(p, e)); shared != nil {
				w.note(write{at: p.at(n.Pos()), path: []types.Type{shared}})
			}
		}
		if lit, ok := n.(*ast.FuncLit); ok && it.init && !w.starting && n != it.node {
			// It runs when it is called, not when the program starts.
			w.work = append(w.work, &item{p: p, node: lit})
			return false
		}
		switch n := n.(type) {
		case *ast.GoStmt:
			w.odd(p.at(n.Pos()), "it starts a goroutine")
		case *ast.ReturnStmt:
			w.returnHands(it, n, parents)
		case *ast.ValueSpec:
			if n.Type != nil {
				w.givesAll(it, typeOf(p, n.Type), n.Values)
			}
		case *ast.CaseClause:
			// switch x := v.(type) gives each case a copy.
			if x := p.info.Implicits[n]; x != nil {
				if shared := copied(x.Type()); shared != nil {
					w.note(write{at: p.at(n.Pos()), path: []types.Type{shared}})
				}
			}
		case *ast.CompositeLit:
			w.literalHands(it, n)
			w.literalGives(it, n)
		case *ast.SelectStmt, *ast.SendStmt:
			w.odd(p.at(n.Pos()), "it uses a channel")
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				w.addressHands(it, n)
			}
			if n.Op == token.ARROW {
				w.odd(p.at(n.Pos()), "it uses a channel")
			}
		case *ast.RangeStmt:
			switch underlying(p, n.X).(type) {
			case *types.Map:
				if w.starting {
					break // only what is read later may differ, and is judged then
				}
				w.odd(p.at(n.Pos()), "it ranges over a map, whose order differs from run to run")
			case *types.Chan:
				w.odd(p.at(n.Pos()), "it uses a channel")
			case *types.Interface:
				if !w.starting && !rangesInOrder(typeOf(p, n.X)) {
					w.odd(p.at(n.Pos()), "it ranges over a value whose type is not told, which may be a map")
				}
			}
			if n.Tok == token.ASSIGN {
				w.rangeHands(it, n)
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if e != nil {
						w.write(it, e)
					}
				}
			}
		case *ast.AssignStmt:
			w.assignHands(it, n)
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					w.write(it, l)
				}
			}
		case *ast.IncDecStmt:
			w.write(it, n.X)
		case *ast.CallExpr:
			w.converts(it, n)
			w.callGives(it, n)
			w.call(it, n)
		case *ast.SelectorExpr:
			w.selector(it, n)
		case *ast.Ident:
			w.ident(it, n, parents)
		case *ast.BasicLit:
			w.literal(n, ints)
		}
		if w.effect != nil {
			return false
		}
		parents = append(parents, n)
		return true
	})
	// A table of numbers says nothing of what a branch turns on.
	if len(ints) <= maxInts {
		for i := range ints {
			w.ints[i] = true
		}
	}
}

// copies reports whether e, a part of up, is a value that is copied: read from
// where it is kept, or given by a call.
func copies(p *pkg, e ast.Expr, up ast.Node) bool {
	switch e.(type) {
	case *ast.StarExpr, *ast.IndexExpr, *ast.SelectorExpr, *ast.CallExpr, *ast.TypeAssertExpr:
	case *ast.Ident:
		// A parameter is a copy, and so is what a range gives.
		if _, isField := up.(*ast.Field); isField {
			return true
		}
	default:
		return false
	}
	if tv, ok := p.info.Types[e]; ok && !tv.IsValue() {
		return false
	}
	switch up := up.(type) {
	case *ast.SelectorExpr, *ast.ParenExpr, *ast.Field, *ast.ValueSpec, *ast.StarExpr:
		vs, ok := up.(*ast.ValueSpec)
		return ok && slices.Contains(vs.Values, e)
	case *ast.UnaryExpr:
		return up.Op != token.AND
	case *ast.IndexExpr:
		return up.X != e
	case *ast.KeyValueExpr:
		return up.Value == e
	case *ast.AssignStmt:
		return slices.Contains(up.Rhs, e)
	case *ast.RangeStmt:
		return up.Value == e || up.X == e
	}
	return true
}

// rangesInOrder reports whether each type that t, a type parameter, stands for
// is a slice, an array, a text or a number.
func rangesInOrder(t types.Type) bool {
	tp, ok := types.Unalias(t).(*types.TypeParam)
	if !ok {
		return false
	}
	iface, ok := tp.Constraint().Underlying().(*types.Interface)
	if !ok || iface.NumEmbeddeds() != 1 {
		return false
	}
	ordered := func(t types.Type) bool {
		switch t.Underlying().(type) {
		case *types.Slice, *types.Array, *types.Basic:
			return true
		}
		return false
	}
	for e := range iface.EmbeddedTypes() {
		u, ok := e.(*types.Union)
		if !ok {
			return ordered(e)
		}
		for t := range u.Terms() {
			if !ordered(t.Type()) {
				return false
			}
		}
	}
	return true
}

// maxInts is how many numbers one function or variable may name for them to be
// taken for the values its branches turn on.
const maxInts = 64

func (w *walk) literal(n *ast.BasicLit, ints map[int64]bool) {
	switch n.Kind {
	case token.STRING:
		if s, err := strconv.Unquote(n.Value); err == nil {
			w.strings[s] = true
		}
	case token.CHAR:
		if r, _, _, err := strconv.UnquoteChar(n.Value[1:len(n.Value)-1], '\''); err == nil {
			w.runes[r] = true
		}
	case token.INT:
		if i, ok := constant.Int64Val(constant.MakeFromLiteral(n.Value, n.Kind, 0)); ok {
			ints[i] = true
		}
	}
}

func typeOf(p *pkg, e ast.Expr) types.Type {
	t := p.info.TypeOf(e)
	if t == nil {
		return types.Typ[types.Invalid]
	}
	return t
}

// underlying is the type e has at its core.
func underlying(p *pkg, e ast.Expr) types.Type { return typeOf(p, e).Underlying() }

// ident looks at a name where it is used: a package variable, a function, or
// what only package unsafe and the builtins have.
func (w *walk) ident(it *item, id *ast.Ident, parents []ast.Node) {
	p := it.p
	switch obj := p.info.Uses[id].(type) {
	case *types.Var:
		if isPackageVar(obj) {
			w.packageVar(it, id, obj, parents)
		}
	case *types.Func:
		if it.called[id] {
			return
		}
		if recv := obj.Type().(*types.Signature).Recv(); recv != nil {
			return // looked at with its selector
		}
		if w.isStd(obj.Pkg()) {
			w.stdValue(obj, p.at(id.Pos()))
			return
		}
		w.reach(obj)
	case *types.Builtin:
		switch {
		case obj.Pkg() == types.Unsafe:
			w.fail(p.at(id.Pos()), "it uses unsafe")
		case obj.Name() == "print" || obj.Name() == "println":
			w.odd(p.at(id.Pos()), "it prints")
		case obj.Name() == "recover":
			w.odd(p.at(id.Pos()), "it uses recover")
		case obj.Name() == "close":
			w.odd(p.at(id.Pos()), "it uses a channel")
		}
	case *types.TypeName:
		if obj.Pkg() == types.Unsafe {
			w.fail(p.at(id.Pos()), "it uses unsafe")
		}
	}
}

func (w *walk) isStd(tp *types.Package) bool {
	if tp == nil {
		return true
	}
	p, ok := w.a.pkgs[tp.Path()]
	return !ok || p.types != tp
}

// selector looks at x.M where M is a method: which functions it may be.
func (w *walk) selector(it *item, x *ast.SelectorExpr) {
	s := it.p.info.Selections[x]
	if s == nil || s.Kind() == types.FieldVal {
		return
	}
	fn := s.Obj().(*types.Func)
	at := it.p.at(x.Sel.Pos())
	if recv := fn.Type().(*types.Signature).Recv(); types.IsInterface(recv.Type()) {
		iface, ok := recv.Type().Underlying().(*types.Interface)
		if !ok {
			w.fail(at, "it calls %s of a type that is not known", fn.Name())
			return
		}
		w.sites = append(w.sites, site{w.mayCall(iface, []string{fn.Name()}), fn, it, at, it.calls[x.Sel]})
		w.unwraps = w.unwraps || fn.Name() == "Unwrap" && holds(fn.Type().(*types.Signature).Results(), isError)
		if !slices.Contains(stillMethods, fn.Name()) {
			if w.opaque == nil {
				w.opaque = &Effect{At: at, What: "it calls " + fn.Name() + " of an interface"}
			}
			w.opaqueAny = w.opaqueAny || slices.Contains(sliceMethods, fn.Name())
		}
		if (fn.Name() == "UnmarshalText" || fn.Name() == "Longest") && w.recompiles == nil {
			w.recompiles = &Effect{At: at, What: "it calls " + fn.Name() + " of an interface"}
		}
		return
	}
	if !w.isStd(fn.Pkg()) {
		w.reach(fn)
		return
	}
	if !it.called[x.Sel] {
		w.stdValue(fn, at)
	}
	switch {
	case s.Kind() != types.MethodVal:
		if !it.called[x.Sel] && !stdKeeps(fn) {
			w.fail(at, "it uses %s.%s as a value, and what it is given is not known", fn.Pkg().Name(), fn.Name())
		}
	case takesPointer(s):
		if !stdKeeps(fn) {
			w.through(it, x, s, []types.Type{deref(fn.Type().(*types.Signature).Recv().Type())})
		}
	case !slices.Contains(readingMethods, fn.Name()):
		// url.Values.Set changes the map it is called on.
		if len(s.Index()) == 1 {
			w.changes(it, x.X)
			return
		}
		switch recv := fn.Type().(*types.Signature).Recv().Type(); u := recv.Underlying().(type) {
		case *types.Slice:
			w.note(write{at: at, path: []types.Type{u.Elem()}, isSlice: true})
		case *types.Map:
			w.note(write{at: at, path: []types.Type{recv}})
		default:
			w.changesInside(at, recv)
		}
	}
}

func deref(t types.Type) types.Type {
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		return ptr.Elem()
	}
	return t
}

// packageVar looks at a package variable that is read: it must be one nothing
// changes, and what it holds is memory that outlives the call.
func (w *walk) packageVar(it *item, id *ast.Ident, v *types.Var, parents []ast.Node) {
	at := it.p.at(id.Pos())
	if w.isStd(v.Pkg()) {
		if by := it.p.written[v]; by != nil {
			w.odd(at, "it uses %s.%s, and %s %s", v.Pkg().Name(), v.Name(), by.At, by.What)
		} else if !stdVarKnown(v) {
			w.odd(at, "it uses %s.%s, which is not known to stay as it is", v.Pkg().Name(), v.Name())
		}
		if !isError(v.Type()) { // each is one that errors.New made
			w.roots.add(v.Type())
		}
		return
	}
	p := w.a.pkgs[v.Pkg().Path()]
	if w.writesOnly {
		return
	}
	// The String of a held value may read a variable that others change (Text).
	mayRead := w.text && plain(v.Type()) && plainRead(it.p, id, parents)
	if !w.starting && !it.init {
		by := p.written[v]
		if by == nil {
			by = it.p.written[v]
		}
		if by != nil && !mayRead {
			w.fail(at, "it uses the package variable %s, and %s %s", v.Name(), by.At, by.What)
			return
		}
	}
	if !w.starting && !it.init {
		if by := w.a.changedBy(p, v); by != nil && !mayRead {
			w.fail(at, "it uses the package variable %s, and what that leads to may be changed (%s)", v.Name(), by.Error())
			return
		}
		w.leadsTo(it, at, id, v, p, parents)
	}
	if w.vars[v] || w.effect != nil {
		return
	}
	w.vars[v] = true
	if vs := p.values[v]; vs != nil {
		w.valueGives(p, vs)
		for _, e := range vs.Values {
			_, isLit := ast.Unparen(e).(*ast.FuncLit)
			w.work = append(w.work, &item{p: p, node: e, init: !isLit})
		}
	}
	if p.byInit[v] && !w.inits[p] {
		w.inits[p] = true
		for _, d := range p.inits {
			w.work = append(w.work, &item{p: p, node: d, init: true})
		}
	}
}

// leadsTo notes what the package variable v, read at id, gives the function a
// hold of. A use that takes only a number or a text out of it gives none.
func (w *walk) leadsTo(it *item, at string, id *ast.Ident, v *types.Var, p *pkg, parents []ast.Node) {
	var e ast.Expr = id
	i := len(parents) - 1
	if i >= 0 {
		if sel, ok := parents[i].(*ast.SelectorExpr); ok && sel.Sel == id {
			e = sel // written pkg.Var
			i--
		}
	}
	whole := true
	for ; i >= 0; i-- {
		switch up := parents[i].(type) {
		case *ast.ParenExpr:
			e = up
			continue
		case *ast.StarExpr:
			e, whole = up, false
			continue
		case *ast.IndexExpr:
			if up.X == e {
				e, whole = up, false
				continue
			}
		case *ast.SelectorExpr:
			if s := it.p.info.Selections[up]; s != nil && s.Kind() == types.FieldVal {
				e, whole = up, false
				continue
			}
		case *ast.BinaryExpr:
			return // a comparison
		case *ast.CallExpr:
			if up.Fun == e {
				break
			}
			if b := it.p.builtin(up); b == "len" || b == "cap" {
				return
			}
		case *ast.RangeStmt:
			if up.X == e {
				if el := elem(typeOf(it.p, e)); el != nil && !holds(el, isReference) {
					return
				}
			}
		}
		break
	}
	t := typeOf(it.p, e)
	if shared := copied(t); shared != nil {
		w.roots.lead(shared)
	}
	if !holds(t, isReference) {
		return
	}
	if holds(v.Type(), isFuncOrChan) && (p.byInit[v] || makesFunc(p, v)) {
		w.fail(at, "it uses the package variable %s, which holds a function that may keep something between calls", v.Name())
		return
	}
	if whole && types.IsInterface(t) {
		// What an interface leads to is told by what it was given.
		if t = p.given(v); t == nil {
			w.fail(at, "it uses the package variable %s, and what it holds is not told by its type", v.Name())
			return
		}
		if shared := copied(t); shared != nil {
			w.roots.lead(shared)
		}
		if holds(t, isFuncOrChan) && makesFunc(p, v) {
			w.fail(at, "it uses the package variable %s, which holds a function that may keep something between calls", v.Name())
			return
		}
	}
	if holds(t, isOpenInterface) {
		w.fail(at, "it uses the package variable %s, and what it holds is not told by its type", v.Name())
		return
	}
	w.roots.add(t)
}

// given is the type of the one value that the package variable v, an interface,
// is ever given, or nil. An error that is a text alone leads to nothing: it is
// given as a string.
func (p *pkg) given(v *types.Var) types.Type {
	vs := p.values[v]
	if p.byInit[v] || vs == nil || len(vs.Values) != len(vs.Names) {
		return nil
	}
	for i, name := range vs.Names {
		if p.info.Defs[name] != v {
			continue
		}
		e := ast.Unparen(vs.Values[i])
		t := typeOf(p, e)
		if isError(t) && p.isTextError(e, 0) {
			return types.Typ[types.String]
		}
		return t
	}
	return nil
}

// isTextError reports whether e, an error, is one that holds nothing but texts:
// one errors.New makes, a variable of the standard library, or one fmt.Errorf
// makes of values that are basic or such errors.
func (p *pkg) isTextError(e ast.Expr, depth int) bool {
	used := func(e ast.Expr) types.Object {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return p.info.Uses[x]
		case *ast.SelectorExpr:
			return p.info.Uses[x.Sel]
		}
		return nil
	}
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok {
		fn, ok := used(call.Fun).(*types.Func)
		if !ok || fn.Pkg() == nil {
			return false
		}
		switch fn.Pkg().Path() + "." + fn.Name() {
		case "errors.New":
			return true
		case "fmt.Errorf":
			errs := 0
			for _, arg := range call.Args {
				if isError(typeOf(p, arg)) {
					errs++
				}
			}
			// One of more than one error keeps a list of them.
			return errs <= 1 && !slices.ContainsFunc(call.Args, func(arg ast.Expr) bool {
				_, isBasic := typeOf(p, arg).Underlying().(*types.Basic)
				return !isBasic && (!isError(typeOf(p, arg)) || !p.isTextError(arg, depth))
			})
		}
		return false
	}
	v, ok := used(e).(*types.Var)
	switch {
	case !ok || !isPackageVar(v) || depth > 10:
		return false
	case v.Pkg() != p.types:
		return stdPackages[v.Pkg().Path()] != nil
	}
	vs := p.values[v]
	if vs == nil || p.byInit[v] || p.written[v] != nil || len(vs.Values) != len(vs.Names) {
		return false
	}
	for i, name := range vs.Names {
		if p.info.Defs[name] == v {
			return p.isTextError(vs.Values[i], depth+1)
		}
	}
	return false
}

// makesFunc reports whether the value of v holds a function that may hold
// variables of its own: one that a call gives, that another variable has, or a
// method of a value.
func makesFunc(p *pkg, v *types.Var) bool {
	made := false
	called := map[*ast.SelectorExpr]bool{}
	if vs := p.values[v]; vs != nil {
		for _, e := range vs.Values {
			ast.Inspect(e, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					return false
				case *ast.CallExpr:
					if x, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr); ok {
						called[x] = true
					}
					if !p.info.Types[n.Fun].IsType() && holds(typeOf(p, n), func(t types.Type) bool { return isFuncOrChan(t) || types.IsInterface(t) }) {
						made = true
					}
				case *ast.Ident:
					if u, ok := p.info.Uses[n].(*types.Var); ok && holds(u.Type(), isFuncOrChan) {
						made = true
					}
				case *ast.SelectorExpr:
					if s := p.info.Selections[n]; s != nil && s.Kind() == types.MethodVal && !called[n] {
						made = true
					}
				}
				return true
			})
		}
	}
	return made
}

// call looks at a call for what it does with its arguments: a builtin that
// changes one, or a function of the standard library. What a function of a
// module does is looked at where it is named.
func (w *walk) call(it *item, n *ast.CallExpr) {
	p := it.p
	fun := ast.Unparen(n.Fun)
	if tv := p.info.Types[fun]; tv.IsType() {
		return
	}
	switch p.builtin(n) {
	case "copy", "append", "clear", "delete":
		if len(n.Args) > 0 {
			w.changes(it, n.Args[0])
		}
		return
	case "panic":
		// What a panic is given is written out when the program says why it
		// stopped.
		if len(n.Args) == 1 {
			w.written(typeOf(p, n.Args[0]), map[types.Type]bool{})
		}
		return
	case "":
	default:
		return
	}
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(x.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(x.X)
	}
	var id *ast.Ident
	switch x := fun.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		if s := p.info.Selections[x]; s != nil && s.Kind() != types.MethodVal {
			return
		}
		id = x.Sel
	default:
		return
	}
	fn, ok := p.info.Uses[id].(*types.Func)
	if !ok {
		return
	}
	if recv := fn.Type().(*types.Signature).Recv(); recv != nil && types.IsInterface(recv.Type()) {
		it.calls[id] = n
		if fillsArgument(fn.Name()) {
			for _, arg := range n.Args {
				if t := typeOf(p, arg); isReference(t) && !isFuncOrChan(t) && !types.IsInterface(t) {
					w.changes(it, arg)
				}
			}
		}
		return
	}
	if !w.isStd(fn.Pkg()) {
		return
	}
	it.called[id] = true
	w.stdCall(it, fn, n)
}

// changes notes that what the reference e leads to is changed.
func (w *walk) changes(it *item, e ast.Expr) {
	t := typeOf(it.p, e)
	switch u := t.Underlying().(type) {
	case *types.Slice:
		w.byReference(it, e, []types.Type{u.Elem()}, true)
	case *types.Map:
		w.byReference(it, e, []types.Type{t}, false)
	case *types.Pointer:
		w.byReference(it, e, []types.Type{u.Elem()}, false)
	case *types.Interface:
		// Of a type parameter this stands for what is not told, and meets any.
		if _, isParam := types.Unalias(t).(*types.TypeParam); isParam {
			w.byReference(it, e, []types.Type{t}, false)
			return
		}
		w.fail(it.p.at(e.Pos()), "it changes a value whose type is not told")
	default:
		w.changesInside(it.p.at(e.Pos()), t)
	}
}

// changesInside notes that a method of the standard library may change what a
// value of its type t leads to: memory that only it knows of, or for package
// reflect any.
func (w *walk) changesInside(at string, t types.Type) {
	if isClosed(t) || !holds(t, isReference) {
		return
	}
	if n, ok := types.Unalias(t).(*types.Named); ok && pkgPath(n) != "reflect" {
		w.note(write{at: at, path: []types.Type{t}})
		return
	}
	if w.opaque == nil {
		w.opaque = &Effect{At: at, What: "it calls a method of a " + types.TypeString(t, (*types.Package).Name)}
	}
	w.opaqueAny, w.unwraps, w.assigns = true, true, true
}

// write notes that e is given a value.
func (w *walk) write(it *item, e ast.Expr) {
	p := it.p
	path := []types.Type{typeOf(p, e)}
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			w.writeVar(it, x)
			return
		case *ast.SelectorExpr:
			s := p.info.Selections[x]
			if s == nil {
				w.writeVar(it, x.Sel)
				return
			}
			w.through(it, x, s, path)
			return
		case *ast.IndexExpr:
			t := typeOf(p, x.X)
			switch u := t.Underlying().(type) {
			case *types.Array:
				path = append(path, t)
				e = x.X
				continue
			case *types.Slice:
				w.byReference(it, x.X, path, true)
			case *types.Pointer:
				w.byReference(it, x.X, append(path, u.Elem()), false)
			case *types.Map:
				w.byReference(it, x.X, []types.Type{t}, false)
			default:
				w.fail(p.at(e.Pos()), "it changes a value whose type is not told")
			}
			return
		case *ast.StarExpr:
			w.byReference(it, x.X, path, false)
			return
		default:
			return
		}
	}
}

func (w *walk) writeVar(it *item, id *ast.Ident) {
	v, _ := it.p.info.ObjectOf(id).(*types.Var)
	if !isPackageVar(v) || (it.init || w.starting) && !w.isStd(v.Pkg()) {
		return
	}
	if w.isStd(v.Pkg()) {
		w.odd(it.p.at(id.Pos()), "it changes the variable %s.%s", v.Pkg().Name(), v.Name())
		return
	}
	w.odd(it.p.at(id.Pos()), "it changes the package variable %s", v.Name())
}

// through notes a write of path, which is in the field x names or in what the
// method x names is called on, with the fields embedded on the way there.
func (w *walk) through(it *item, x *ast.SelectorExpr, s *types.Selection, path []types.Type) {
	cur := s.Recv()
	pointer, embedded := isPointer(cur), false
	cur = deref(cur)
	holders := []types.Type{cur}
	for _, i := range s.Index()[:len(s.Index())-1] {
		st, ok := cur.Underlying().(*types.Struct)
		if !ok {
			break
		}
		cur = st.Field(i).Type()
		if isPointer(cur) {
			cur, holders, embedded = deref(cur), nil, true
		}
		holders = append(holders, cur)
	}
	slices.Reverse(holders)
	path = append(path, holders...)
	switch {
	case embedded:
		w.note(write{at: it.p.at(x.Pos()), path: path})
	case pointer:
		w.byReference(it, x.X, path, false)
	default:
		w.writeWithin(it, x.X, path)
	}
}

// writeWithin is write of a part of e, whose types are path.
func (w *walk) writeWithin(it *item, e ast.Expr, path []types.Type) {
	n := len(w.writes)
	w.write(it, e)
	for i := n; i < len(w.writes); i++ {
		w.writes[i].path = append(slices.Clone(path), w.writes[i].path...)
	}
}

// byReference notes a write through the reference e, unless what e leads to was
// made here.
func (w *walk) byReference(it *item, e ast.Expr, path []types.Type, isSlice bool) {
	if it.init && isPackageVar(it.p.rootVar(e)) || it.fresh(e) {
		return
	}
	w.note(write{at: it.p.at(e.Pos()), path: path, isSlice: isSlice})
}

func (w *walk) note(wr write) {
	if !w.starting {
		w.writes = append(w.writes, wr)
	}
}

// The bridge (runtime/rt) runs these methods of a Go value that a call gives,
// and no other, so these are all that are judged of it:
//
//   - Error of a trailing error that is not nil (resultOf and withOuts, by
//     HeldError in result.go);
//   - what fmt.Sprint runs of the key of a map, which names the entry (readGo,
//     case reflect.Map);
//   - what %v runs of a value panicked with (callAndRecover);
//   - Is and Unwrap of an error of the standard library's types only, where one
//     is compared (errorIs): nothing of a module's is run there.
//
// A value held whole is shown by its type alone, so its String is not run.
// Where a method is added to what the bridge calls, it is to be listed here.

// formattedMethods are what fmt runs of a value it writes with %v.
var formattedMethods = []string{"Error", "String", "Format"}

// anyInterface is the interface every value has, for a value whose type is not
// told.
var anyInterface = types.NewInterfaceType(nil, nil)

// converted notes the methods the bridge may run of what fn gives.
func (w *walk) converted(fn *types.Func) {
	seen := map[types.Type]bool{}
	sig := fn.Type().(*types.Signature)
	results := sig.Results()
	n := results.Len()
	failing := n > 0 && types.Implements(results.At(n-1).Type(), errorType.Underlying().(*types.Interface))
	for i := range n {
		if failing && i == n-1 {
			// The Error of a nil error is not run.
			if !w.neverFails(fn) {
				w.trailing(results.At(i).Type())
			}
			continue
		}
		w.read(results.At(i).Type(), seen)
	}
	// A method with no answer of its own gives back what it was called on.
	if recv := sig.Recv(); recv != nil && (n == 0 || n == 1 && failing) {
		w.read(recv.Type(), seen)
	}
}

// neverFails reports whether the last result of fn is nil wherever it returns:
// its results have no name, so that nothing sets them but a return, and each
// return writes nil for it.
func (w *walk) neverFails(fn *types.Func) bool {
	if fn.Pkg() == nil {
		return false
	}
	p, ok := w.a.pkgs[fn.Pkg().Path()]
	if !ok || p.types != fn.Pkg() {
		return false
	}
	d := p.decls[fn.Origin()]
	if d == nil || d.Body == nil || d.Type.Results == nil {
		return false
	}
	for _, f := range d.Type.Results.List {
		if len(f.Names) > 0 {
			return false
		}
	}
	n := fn.Type().(*types.Signature).Results().Len()
	never := true
	ast.Inspect(d.Body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			return false // its returns are its own
		case *ast.ReturnStmt:
			if len(node.Results) != n || !p.info.Types[node.Results[n-1]].IsNil() {
				never = false
			}
		}
		return true
	})
	return never
}

// trailing notes that Error is run of a trailing error of type t.
func (w *walk) trailing(t types.Type) {
	t = types.Unalias(t)
	if iface, ok := t.Underlying().(*types.Interface); ok {
		w.mayCall(iface, []string{"Error"})
		return
	}
	n, ok := types.Unalias(deref(t)).(*types.Named)
	if ok && n.Obj().Pkg() != nil && !w.isStd(n.Obj().Pkg()) {
		w.reachMethods(n, []string{"Error"})
		return
	}
	// The Error of a type of the standard library writes what the value holds,
	// and so does that of a struct that only embeds an error.
	w.written(t, map[types.Type]bool{})
}

// read notes what the bridge runs of a value of type t that it reads as a
// Whisker one: nothing but what names the keys of a map it holds (see
// fromGoWalk).
func (w *walk) read(t types.Type, seen map[types.Type]bool) {
	t = types.Unalias(t)
	if seen[t] {
		return
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Interface:
		w.boxed(u, seen)
	case *types.Pointer:
		w.read(u.Elem(), seen)
	case *types.Slice:
		w.read(u.Elem(), seen)
	case *types.Array:
		w.read(u.Elem(), seen)
	case *types.Map:
		w.written(u.Key(), map[types.Type]bool{})
		w.read(u.Elem(), seen)
	case *types.Struct:
		for f := range u.Fields() {
			if f.Exported() {
				w.read(f.Type(), seen)
			}
		}
	}
}

// written notes the methods fmt may run of a value of type t that it writes,
// and of what the value holds that fmt can ask: its exported fields and its
// elements.
func (w *walk) written(t types.Type, seen map[types.Type]bool) {
	t = types.Unalias(t)
	if seen[t] {
		return
	}
	seen[t] = true
	if tp, ok := t.(*types.TypeParam); ok {
		if !basicOnly(tp) {
			w.mayCall(anyInterface, formattedMethods)
		}
		return
	}
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
		if _, isIface := n.Underlying().(*types.Interface); !isIface {
			if !w.isStd(n.Obj().Pkg()) {
				w.reachMethods(n, formattedMethods)
			} else if types.Implements(types.NewPointer(n), errorType.Underlying().(*types.Interface)) {
				// What an error of the standard library says is what the
				// errors it holds say.
				w.mayCall(errorType.Underlying().(*types.Interface), []string{"Error"})
			}
		}
	}
	if st, ok := t.(*types.Struct); ok {
		// It has the methods of what it embeds, under a name or not.
		w.reachMethods(st, formattedMethods)
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		if types.Identical(t, errorType) {
			w.mayCall(u, []string{"Error", "Format"})
			return
		}
		w.mayCall(u, formattedMethods)
	case *types.Pointer:
		w.written(u.Elem(), seen)
	case *types.Slice:
		w.written(u.Elem(), seen)
	case *types.Array:
		w.written(u.Elem(), seen)
	case *types.Map:
		w.written(u.Key(), seen)
		w.written(u.Elem(), seen)
	case *types.Struct:
		w.writtenFields(u, seen)
	}
}

// writtenFields is written of the fields of a struct, those of one embedded
// under a name that is not exported included, whose own methods are not run.
func (w *walk) writtenFields(st *types.Struct, seen map[types.Type]bool) {
	for f := range st.Fields() {
		if f.Exported() {
			w.written(f.Type(), seen)
		} else if in, ok := f.Type().Underlying().(*types.Struct); ok && f.Embedded() && !seen[in] {
			seen[in] = true
			w.writtenFields(in, seen)
		}
	}
}
