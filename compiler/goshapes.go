package compiler

import (
	"cmp"
	"fmt"
	gotypes "go/types"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/compare"
	"github.com/135yshr/whisker/pkg/suggest"
)

// This file says how `whisker compare` calls a function: what each of its
// parameters is made from, by the parameter's type.

const (
	// maxShapeDepth is how many values deep a value is made.
	maxShapeDepth = 4
	// maxMakers is how many functions of the package a value of one type is
	// made by.
	maxMakers = 3
	// maxTypeParams is how many type parameters a function that is called may
	// have.
	maxTypeParams = 3
)

// GoCall is how a function that two versions of a package both have is called.
type GoCall struct {
	// Params are the types of the values of a call, and Shapes what each is
	// made as where it is not a plain one.
	Params   []suggest.Type
	Shapes   []*compare.Shape
	Operands []compare.Operand
	// Args says of each of Params which of the Go parameters it is for, -1 for
	// one of the receiver and -2 for one of no parameter.
	Args []int
	// Variadic says that the last operand is the parameter that repeats.
	Variadic bool
	// Observed is what the program that calls it is written from.
	Observed Observed
}

// Funcs are the keys of the exported functions, and of the exported methods of
// the exported types, generic ones included, in order.
func (v *GoVersion) Funcs() []string {
	var out []string
	scope := v.types.Scope()
	for _, name := range scope.Names() {
		switch obj := scope.Lookup(name).(type) {
		case *gotypes.Func:
			if obj.Exported() {
				out = append(out, name)
			}
		case *gotypes.TypeName:
			n, ok := gotypes.Unalias(obj.Type()).(*gotypes.Named)
			if !ok || !obj.Exported() || obj.IsAlias() || gotypes.IsInterface(n) {
				continue
			}
			for m := range gotypes.NewMethodSet(gotypes.NewPointer(n)).Methods() {
				if fn, ok := m.Obj().(*gotypes.Func); ok && fn.Exported() {
					out = append(out, name+"."+fn.Name())
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// Effect is what of the function key may reach outside the memory of the
// program, and where, and "" for one that is run.
func (v *GoVersion) Effect(key string) string {
	if within, _, effect := v.g.reach(v.Package.Path, key); !within {
		return effect.Error()
	}
	return ""
}

// planner makes the shapes of one call from the types of the older version,
// naming only functions that the newer one has too.
type planner struct {
	older, newer *GoVersion
	// making are the types a value is being made of, which no function is
	// taken that needs one of.
	making map[string]bool
	// used are the functions a recipe names, by the names it gives them.
	used map[string]Used
	// refused says, by a type, why a function that makes it is not called.
	refused map[string]string
}

// Plan is how the function key, which both have, is called, or why it cannot
// be: the reason names the argument no value can be made for.
func Plan(older, newer *GoVersion, key string) (call GoCall, why string) {
	p := &planner{older: older, newer: newer, making: map[string]bool{}, used: map[string]Used{}, refused: map[string]string{}}
	out := GoCall{Observed: Observed{Key: key}}
	fn := older.object(key)
	if fn == nil {
		return out, "it is not there to call"
	}
	name, method, isMethod := strings.Cut(key, ".")
	sig := fn.Signature()
	var recv gotypes.Type
	var targs []gotypes.Type
	switch {
	case isMethod:
		n, ok := older.types.Scope().Lookup(name).Type().(*gotypes.Named)
		if !ok {
			return out, "its receiver is not a type that can be named"
		}
		out.Observed.Expr = "(*lib." + name + ")." + method
		if n.TypeParams().Len() > 0 {
			inst, why := instantiate(n, n.TypeParams())
			if why != "" {
				return out, why
			}
			named := inst.typ.(*gotypes.Named)
			m, _, _ := gotypes.LookupFieldOrMethod(gotypes.NewPointer(named), false, older.types, method)
			f, ok := m.(*gotypes.Func)
			if !ok {
				return out, "it is not there to call"
			}
			sig, n, targs = f.Signature(), named, inst.args
			out.Observed.Expr = "(*lib." + name + typeArgs(targs) + ")." + method
		}
		recv = n
	default:
		out.Observed.Expr = "lib." + name
		if sig.TypeParams().Len() > 0 {
			inst, why := instantiate(sig, sig.TypeParams())
			if why != "" {
				return out, why
			}
			sig, targs = inst.typ.(*gotypes.Signature), inst.args
			out.Observed.Expr += typeArgs(targs)
		}
	}

	// whose marks the values added since from as for the parameter arg.
	whose := func(from, arg int) {
		for range len(out.Params) - from {
			out.Args = append(out.Args, arg)
		}
	}
	if recv != nil {
		if why := p.operand(&out, recv, true); why != "" {
			return out, "the receiver cannot be made: " + why
		}
		whose(0, -1)
		from := len(out.Params)
		p.history(&out, recv.(*gotypes.Named), targs)
		whose(from, -2)
		if sig.Results().Len() == 0 {
			p.reads(&out, recv.(*gotypes.Named), targs, method)
		}
	}
	params := sig.Params()
	for i := range params.Len() {
		v := params.At(i)
		// A context is always the background one.
		if isContext(v.Type()) {
			continue
		}
		from, repeats := len(out.Params), sig.Variadic() && i == params.Len()-1
		why := p.operand(&out, v.Type(), false)
		whose(from, i)
		if repeats {
			// One that no value is made for is given none.
			out.Variadic = why == ""
			continue
		}
		if why != "" {
			arg := fmt.Sprintf("argument %d", i+1)
			if v.Name() != "" && v.Name() != "_" {
				arg += " (" + v.Name() + " " + p.shown(v.Type()) + ")"
			} else {
				arg += " (" + p.shown(v.Type()) + ")"
			}
			return out, arg + " cannot be made: " + why
		}
	}
	for _, name := range sortedNames(p.used) {
		out.Observed.Uses = append(out.Observed.Uses, p.used[name])
	}
	return out, ""
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// shown is t as a reason names it.
func (p *planner) shown(t gotypes.Type) string {
	return gotypes.TypeString(t, func(q *gotypes.Package) string {
		if q == p.older.types {
			return ""
		}
		return q.Name()
	})
}

// operand adds what a parameter of the type t, or the receiver of the type t,
// is made from.
func (p *planner) operand(out *GoCall, t gotypes.Type, receiver bool) string {
	add := func(param suggest.Type, shape *compare.Shape) {
		out.Params = append(out.Params, param)
		out.Shapes = append(out.Shapes, shape)
	}
	written := func() {
		out.Operands = append(out.Operands, compare.Operand{})
		out.Observed.Makers = append(out.Observed.Makers, "")
		out.Observed.MakerValues = append(out.Observed.MakerValues, 0)
	}
	if plain, ok := describeGoValue(t); ok && !receiver {
		written()
		out.Observed.Recipe = append(out.Observed.Recipe, false)
		add(plain, nil)
		return ""
	}
	// A method is not called on nil: what it does then is seldom what differs.
	if ptr, ok := gotypes.Unalias(t).(*gotypes.Pointer); ok && receiver {
		t = ptr.Elem()
	}
	before := maps.Clone(p.used)
	shape, why := p.shape(t, 0)
	if shape == nil {
		return why
	}
	// One function that takes plain values alone, where nothing else makes the
	// type, is called by the program as it is.
	if maker, params, ok := p.onlyMaker(shape); ok {
		// The recipes of the operands before may name it.
		if _, named := before[maker]; !named {
			delete(p.used, maker)
		}
		out.Operands = append(out.Operands, compare.Operand{Maker: maker, N: len(params)})
		out.Observed.Makers = append(out.Observed.Makers, maker)
		out.Observed.MakerValues = append(out.Observed.MakerValues, len(params))
		out.Observed.Recipe = append(out.Observed.Recipe, false)
		for _, param := range params {
			add(param, nil)
		}
		return ""
	}
	written()
	out.Observed.Recipe = append(out.Observed.Recipe, true)
	add(suggest.Type{}, shape)
	return ""
}

// maxHistory is how many methods the calls made first on a receiver are of, and
// maxReads how many are called afterwards.
const maxHistory, maxReads = 6, 6

// unchanged reports whether the code of a call of fname is the same on both
// sides. Only such are called before or after the one compared: one that changed
// would be told as a difference of every method of its receiver, and is
// compared by itself.
func (p *planner) unchanged(fname string) bool {
	code := p.older.code(fname)
	return code != "" && code == p.newer.code(fname) && !p.older.waits(fname)
}

// methods are the exported methods of n that both versions have alike and may
// call.
func (p *planner) methods(n *gotypes.Named) (out []*gotypes.Func) {
	if n.Obj().Pkg() != p.older.types || gotypes.IsInterface(n) {
		return nil
	}
	for m := range gotypes.NewMethodSet(gotypes.NewPointer(n)).Methods() {
		fn, ok := m.Obj().(*gotypes.Func)
		if !ok || !fn.Exported() {
			continue
		}
		if p.callable(n.Obj().Name()+"."+fn.Name()) == "" {
			out = append(out, fn)
		}
	}
	return out
}

// history adds the calls of methods that may be made on the receiver first:
// those of a pointer to it, which may change it, the ones that give nothing or
// the receiver before the others.
func (p *planner) history(out *GoCall, n *gotypes.Named, targs []gotypes.Type) {
	type method struct {
		maker compare.Maker
		used  Used
		uses  map[string]Used
		rank  int
	}
	var all []method
	for _, fn := range p.methods(n) {
		sig := fn.Signature()
		if !p.unchanged(n.Obj().Name() + "." + fn.Name()) {
			continue
		}
		if _, pointer := gotypes.Unalias(sig.Recv().Type()).(*gotypes.Pointer); !pointer {
			continue
		}
		used := p.used
		p.used = map[string]Used{}
		m := method{maker: compare.Maker{Name: "." + fn.Name()}, rank: 2}
		usable := true
		params := sig.Params()
		for i := range params.Len() {
			t := params.At(i).Type()
			if isContext(t) || sig.Variadic() && i == params.Len()-1 {
				continue
			}
			shape, _ := p.shape(t, 2)
			if shape == nil {
				usable = false
				break
			}
			m.maker.Params = append(m.maker.Params, shape)
		}
		m.uses, p.used = p.used, used
		if !usable {
			continue
		}
		switch results := sig.Results(); {
		case results.Len() == 0:
			m.rank = 0
		case gotypes.Identical(results.At(0).Type(), sig.Recv().Type()):
			m.rank = 1
		case len(m.maker.Params) == 0:
			continue // it most likely only reads
		}
		expr := "(*lib." + n.Obj().Name()
		if len(targs) > 0 {
			expr += typeArgs(targs)
		}
		m.used = Used{Name: m.maker.Name, Expr: expr + ")." + fn.Name(), Key: n.Obj().Name() + "." + fn.Name()}
		all = append(all, m)
	}
	if len(all) == 0 {
		return
	}
	slices.SortStableFunc(all, func(a, b method) int { return cmp.Compare(a.rank, b.rank) })
	shape := &compare.Shape{Kind: compare.ShapeHistory}
	for _, m := range all[:min(len(all), maxHistory)] {
		shape.Makers = append(shape.Makers, m.maker)
		m.used.Aside = true
		p.used[m.used.Name] = m.used
		for name, u := range m.uses {
			if _, ok := p.used[name]; !ok {
				u.Aside = true
				p.used[name] = u
			}
		}
	}
	out.Observed.History = len(out.Operands)
	out.Operands = append(out.Operands, compare.Operand{History: true})
	out.Observed.Makers = append(out.Observed.Makers, "")
	out.Observed.MakerValues = append(out.Observed.MakerValues, 0)
	out.Observed.Recipe = append(out.Observed.Recipe, false)
	out.Params = append(out.Params, suggest.Type{})
	out.Shapes = append(out.Shapes, shape)
}

// reads adds the methods that show afterwards what a method that gives nothing
// did: those that take nothing and give something.
func (p *planner) reads(out *GoCall, n *gotypes.Named, targs []gotypes.Type, not string) {
	for _, fn := range p.methods(n) {
		sig := fn.Signature()
		if fn.Name() == not || !p.unchanged(n.Obj().Name()+"."+fn.Name()) || sig.Params().Len() > 0 || sig.Results().Len() == 0 || len(out.Observed.Reads) == maxReads {
			continue
		}
		expr := "(*lib." + n.Obj().Name()
		if len(targs) > 0 {
			expr += typeArgs(targs)
		}
		out.Observed.Reads = append(out.Observed.Reads, Used{Name: fn.Name(), Expr: expr + ")." + fn.Name(), Key: n.Obj().Name() + "." + fn.Name()})
	}
}

// onlyMaker is the one function of s, where it can be named as the maker of an
// operand.
func (p *planner) onlyMaker(s *compare.Shape) (string, []suggest.Type, bool) {
	if s.Kind == compare.ShapePointer {
		s = s.Elem
	}
	if s.Kind != compare.ShapeBuilt || len(s.Makers) != 1 || s.HasFields || s.Raw != nil || s.Zero {
		return "", nil, false
	}
	maker := s.Makers[0]
	used := p.used[maker.Name]
	// A generic one is called through its recipe, under a name of its own.
	if used.Key != maker.Name {
		return "", nil, false
	}
	params := make([]suggest.Type, len(maker.Params))
	for i, a := range maker.Params {
		if a.Kind != compare.ShapePlain {
			return "", nil, false
		}
		params[i] = a.Plain
	}
	fn := p.older.object(maker.Name)
	// makeOperand calls it with what it is written with and nothing else.
	for v := range fn.Signature().Params().Variables() {
		if isContext(v.Type()) {
			return "", nil, false
		}
	}
	if fn.Signature().Variadic() {
		return "", nil, false
	}
	return maker.Name, params, true
}

// shape is what a value of the type t is made as, or why none is.
func (p *planner) shape(t gotypes.Type, depth int) (made *compare.Shape, why string) {
	if depth > maxShapeDepth {
		return nil, "it holds values within values too deep to make"
	}
	name := p.shown(t)
	if plain, ok := describeGoValue(t); ok {
		s := &compare.Shape{Kind: compare.ShapePlain, Plain: plain}
		if plain.Named {
			s.Name = name
		}
		return s, ""
	}
	of := func(kind compare.ShapeKind) (*compare.Shape, string) {
		return &compare.Shape{Kind: kind, Name: name}, ""
	}
	t = gotypes.Unalias(t)
	if n, ok := t.(*gotypes.Named); ok && n.Obj().Pkg() != nil {
		switch n.Obj().Pkg().Path() + "." + n.Obj().Name() {
		case "time.Time":
			return of(compare.ShapeTime)
		case "time.Location":
			return of(compare.ShapeUTC)
		case "net/url.URL":
			return of(compare.ShapeURL)
		case "regexp.Regexp":
			return of(compare.ShapeRegexp)
		case "math/big.Int":
			return of(compare.ShapeBigInt)
		case "strings.Reader", "bytes.Reader", "bytes.Buffer":
			return of(compare.ShapeReader)
		case "context.Context":
			return of(compare.ShapeContext)
		}
	}
	switch u := t.Underlying().(type) {
	case *gotypes.Interface:
		return p.ofInterface(t, u, depth)
	case *gotypes.Pointer:
		elem, why := p.shape(u.Elem(), depth+1)
		if elem == nil {
			return nil, why
		}
		return &compare.Shape{Kind: compare.ShapePointer, Name: name, Elem: elem}, ""
	}
	if n, ok := t.(*gotypes.Named); ok {
		return p.ofNamed(n, depth)
	}
	return p.ofUnnamed(t, name, depth)
}

// ofUnnamed is the shape of a value of a type by what it is made of.
func (p *planner) ofUnnamed(t gotypes.Type, name string, depth int) (made *compare.Shape, why string) {
	switch u := t.Underlying().(type) {
	case *gotypes.Basic:
		plain, ok := describeGoValue(u)
		if !ok {
			return nil, "no value of " + u.Name() + " is made"
		}
		return &compare.Shape{Kind: compare.ShapePlain, Name: name, Plain: plain}, ""
	case *gotypes.Slice:
		elem, why := p.shape(u.Elem(), depth+1)
		if elem == nil {
			return nil, why
		}
		return &compare.Shape{Kind: compare.ShapeSlice, Name: name, Elem: elem}, ""
	case *gotypes.Array:
		if u.Len() > 64 {
			return nil, "it is an array of more than 64"
		}
		elem, why := p.shape(u.Elem(), depth+1)
		if elem == nil {
			return nil, why
		}
		return &compare.Shape{Kind: compare.ShapeArray, Name: name, Elem: elem, Len: int(u.Len())}, ""
	case *gotypes.Map:
		if _, basic := u.Key().Underlying().(*gotypes.Basic); !basic {
			return nil, "the keys of " + name + " are not made"
		}
		key, why := p.shape(u.Key(), depth+1)
		if key == nil {
			return nil, why
		}
		elem, why := p.shape(u.Elem(), depth+1)
		if elem == nil {
			return nil, why
		}
		return &compare.Shape{Kind: compare.ShapeMap, Name: name, Key: key, Elem: elem}, ""
	case *gotypes.Signature:
		for r := range u.Results().Variables() {
			if _, basic := r.Type().Underlying().(*gotypes.Basic); !basic && !gotypes.Identical(r.Type(), errorType) {
				return nil, "it is a function that gives a " + p.shown(r.Type())
			}
		}
		return &compare.Shape{Kind: compare.ShapeFunc, Name: name}, ""
	case *gotypes.Struct:
		s := &compare.Shape{Kind: compare.ShapeBuilt, Name: name}
		if !p.fields(s, u, depth) {
			return nil, name + " has fields it keeps to itself"
		}
		return s, ""
	case *gotypes.Chan:
		return nil, "it is a channel"
	}
	return nil, "no value of " + name + " is made"
}

// fields gives s the fields of st, where all of them are exported. One no
// value can be made for is left as it starts.
func (p *planner) fields(s *compare.Shape, st *gotypes.Struct, depth int) bool {
	for f := range st.Fields() {
		if !f.Exported() {
			return false
		}
	}
	s.HasFields = true
	for f := range st.Fields() {
		if shape, _ := p.shape(f.Type(), depth+1); shape != nil {
			s.Fields = append(s.Fields, compare.Field{Name: f.Name(), Shape: shape})
		}
	}
	return true
}

// ofNamed is the shape of a value of the named type n: what the functions of
// the package make, and what its fields or what it is made of allow besides.
func (p *planner) ofNamed(n *gotypes.Named, depth int) (made *compare.Shape, why string) {
	name := p.shown(n)
	id := gotypes.TypeString(n, func(q *gotypes.Package) string { return q.Path() })
	out := &compare.Shape{Kind: compare.ShapeBuilt, Name: name}
	again := p.making[id]
	p.making[id] = true
	defer func() { p.making[id] = again }()
	// A function that needs the type it makes would not end being looked for.
	if !again && n.Obj().Pkg() == p.older.types {
		out.Makers = p.makers(n, depth)
	}

	switch u := n.Underlying().(type) {
	case *gotypes.Struct:
		if n.Obj().Exported() {
			// A caller can write the zero value of any type it can name.
			out.Zero = !p.fields(out, u, depth)
		}
	default:
		if n.Obj().Exported() {
			var raw *compare.Shape
			if raw, why = p.ofUnnamed(u, name, depth); raw != nil {
				out.Raw = raw
			}
		}
	}
	if len(out.Makers) > 0 || out.HasFields || out.Raw != nil || out.Zero && n.Obj().Pkg() == p.older.types {
		return out, ""
	}
	switch {
	case why != "":
		return nil, why
	case p.refused[name] != "":
		return nil, name + " has fields it keeps to itself, and " + p.refused[name]
	case n.Obj().Pkg() != p.older.types:
		return nil, name + " is of another package and keeps its state to itself"
	}
	return nil, name + " has fields it keeps to itself, and no function of the package that can be called here makes one"
}

// callable is why the function fname of both versions is not called to make a
// value, or "".
func (p *planner) callable(fname string) string {
	if p.newer.object(fname) == nil {
		return "the newer version has none of that name"
	}
	if p.older.Function(fname).Signature != p.newer.Function(fname).Signature {
		return "its type changed"
	}
	for _, v := range []*GoVersion{p.older, p.newer} {
		if effect := v.Effect(fname); effect != "" {
			return "it may reach outside the program: " + effect
		}
	}
	return ""
}

// varies reports whether the function key may read the clock or a random number
// in one of the versions.
func (p *planner) varies(key string) bool {
	return key != "" && (p.older.Function(key).Varies != "" || p.newer.Function(key).Varies != "")
}

// writable reports whether a value of n is written out by code of another package.
func writable(n *gotypes.Named) bool {
	st, ok := n.Underlying().(*gotypes.Struct)
	if !ok {
		return n.Obj().Exported()
	}
	for f := range st.Fields() {
		if !f.Exported() {
			return false
		}
	}
	return n.Obj().Exported()
}

// makers are the functions of the package that make a value of n, the ones a
// value most likely comes from first.
func (p *planner) makers(n *gotypes.Named, depth int) []compare.Maker {
	type found struct {
		maker compare.Maker
		used  Used
		uses  map[string]Used
	}
	var all []found
	scope := p.older.types.Scope()
	for _, fname := range scope.Names() {
		fn, ok := scope.Lookup(fname).(*gotypes.Func)
		if !ok || !fn.Exported() || strings.HasPrefix(fname, "Must") {
			continue
		}
		sig := fn.Signature()
		name, expr := fname, "lib."+fname
		if sig.TypeParams().Len() > 0 {
			// It is given the type arguments of what it is to make.
			if n.TypeArgs().Len() != sig.TypeParams().Len() {
				continue
			}
			targs := slices.Collect(n.TypeArgs().Types())
			inst, err := gotypes.Instantiate(nil, sig, targs, true)
			if err != nil {
				continue
			}
			sig = inst.(*gotypes.Signature)
			name, expr = fname+typeArgs(targs), expr+typeArgs(targs)
		}
		results := sig.Results()
		count := results.Len()
		if count == 2 && gotypes.Identical(results.At(1).Type(), errorType) {
			count--
		}
		if count != 1 {
			continue
		}
		made := results.At(0).Type()
		if ptr, ok := gotypes.Unalias(made).(*gotypes.Pointer); ok {
			made = ptr.Elem()
		}
		if !gotypes.Identical(made, n) {
			continue
		}
		// Both versions have it, of the same type, and may call it.
		if why := p.callable(fname); why != "" {
			if id := p.shown(n); p.refused[id] == "" {
				p.refused[id] = fname + " makes one, but " + why
			}
			continue
		}
		used := p.used
		p.used = map[string]Used{}
		maker := compare.Maker{Name: name}
		usable := true
		params := sig.Params()
		for i := range params.Len() {
			t := params.At(i).Type()
			if isContext(t) || sig.Variadic() && i == params.Len()-1 {
				continue
			}
			shape, _ := p.shape(t, depth+1)
			if shape == nil {
				usable = false
				break
			}
			maker.Params = append(maker.Params, shape)
		}
		uses := p.used
		p.used = used
		if usable {
			all = append(all, found{maker, Used{Name: name, Expr: expr, Key: fname}, uses})
		}
	}
	// What a function that may give something else each time makes is made only
	// where a value has no other way: nothing it is given to could be compared.
	varies := func(f found) bool {
		return p.varies(f.used.Key) || slices.ContainsFunc(slices.Collect(maps.Values(f.uses)), func(u Used) bool { return p.varies(u.Key) })
	}
	if writable(n) || slices.ContainsFunc(all, func(f found) bool { return !varies(f) }) {
		all = slices.DeleteFunc(all, varies)
	}
	typ := n.Obj().Name()
	slices.SortStableFunc(all, func(a, b found) int {
		return cmp.Or(
			cmp.Compare(min(len(b.maker.Params), 1), min(len(a.maker.Params), 1)),
			cmp.Compare(makerRank(a.used.Key, typ), makerRank(b.used.Key, typ)),
			cmp.Compare(len(a.maker.Params), len(b.maker.Params)),
			strings.Compare(a.used.Key, b.used.Key))
	})
	var out []compare.Maker
	for _, f := range all[:min(len(all), maxMakers)] {
		out = append(out, f.maker)
		p.used[f.used.Name] = f.used
		for name, u := range f.uses {
			p.used[name] = u
		}
	}
	return out
}

// methodsOfStrings and methodsOfBuffer are the methods an interface may ask
// for that a *strings.Reader and a *bytes.Buffer have, with what they take and
// give.
var (
	readerMethods = map[string]string{
		"Read": "func(p []byte) (n int, err error)", "ReadAt": "func(b []byte, off int64) (n int, err error)",
		"ReadByte": "func() (byte, error)", "ReadRune": "func() (ch rune, size int, err error)",
		"Seek": "func(offset int64, whence int) (int64, error)", "UnreadByte": "func() error", "UnreadRune": "func() error",
		"WriteTo": "func(w io.Writer) (n int64, err error)", "Len": "func() int", "Size": "func() int64",
	}
	writerMethods = map[string]string{
		"Write": "func(p []byte) (n int, err error)", "WriteByte": "func(c byte) error",
		"WriteRune": "func(r rune) (n int, err error)", "WriteString": "func(s string) (n int, err error)",
		"Read": "func(p []byte) (n int, err error)", "Len": "func() int", "String": "func() string", "Bytes": "func() []byte",
	}
)

// bare is the type of a function without the names of what it takes and gives.
func bare(sig string) string {
	var out []string
	for _, f := range strings.FieldsFunc(sig, func(r rune) bool { return r == '(' || r == ')' || r == ',' }) {
		words := strings.Fields(f)
		if len(words) > 0 {
			out = append(out, words[len(words)-1])
		}
	}
	return strings.Join(out, " ")
}

// metBy reports whether each method iface asks for is one of has.
func metBy(iface *gotypes.Interface, has map[string]string) bool {
	for m := range iface.Methods() {
		want, ok := has[m.Name()]
		got := gotypes.TypeString(m.Type(), func(p *gotypes.Package) string { return p.Path() })
		if !ok || bare(got) != bare(want) {
			return false
		}
	}
	return true
}

// ofInterface is the shape of a value of the interface t.
func (p *planner) ofInterface(t gotypes.Type, iface *gotypes.Interface, depth int) (made *compare.Shape, why string) {
	name := p.shown(t)
	of := func(kind compare.ShapeKind) (*compare.Shape, string) {
		return &compare.Shape{Kind: kind, Name: name}, ""
	}
	switch {
	case !iface.IsMethodSet():
		return nil, name + " is a constraint, not a type of values"
	case iface.NumMethods() == 0:
		return of(compare.ShapeAny)
	case gotypes.Identical(t, errorType):
		return of(compare.ShapeError)
	case metBy(iface, readerMethods):
		return of(compare.ShapeReader)
	case metBy(iface, writerMethods):
		return of(compare.ShapeWriter)
	case metBy(iface, map[string]string{"String": "func() string"}):
		return of(compare.ShapeStringer)
	}
	// What the standard library has of its own interface, and what the package
	// makes that has the methods.
	out := &compare.Shape{Kind: compare.ShapeBuilt, Name: name}
	out.Makers = p.standard(t, iface, depth)
	standard := len(out.Makers)
	scope := p.older.types.Scope()
	for _, tn := range scope.Names() {
		obj, ok := scope.Lookup(tn).(*gotypes.TypeName)
		if !ok || obj.IsAlias() || len(out.Makers)-standard >= maxMakers {
			continue
		}
		n, ok := obj.Type().(*gotypes.Named)
		if !ok || gotypes.IsInterface(n) || n.TypeParams().Len() > 0 || !gotypes.Implements(gotypes.NewPointer(n), iface) {
			continue
		}
		if shape, _ := p.shape(n, depth+1); shape != nil {
			// One that is written field by field has no function that makes it.
			if obj.Exported() && len(shape.Makers) == 0 && shape.HasFields && len(out.Makers)-standard < maxMakers {
				typ, expr := tn, "func(v lib."+tn+") lib."+tn+" { return v }"
				if !gotypes.Implements(n, iface) {
					typ, expr = "*"+tn, "func(v lib."+tn+") *lib."+tn+" { return &v }"
				}
				// The wrapper is compiled with both versions.
				if p.newerMeets(tn, typ != tn, iface) {
					out.Makers = append(out.Makers, compare.Maker{Name: compare.AsMaker + typ, Params: []*compare.Shape{shape}})
					p.used[compare.AsMaker+typ] = Used{Name: compare.AsMaker + typ, Expr: expr}
				}
			}
			for _, m := range shape.Makers {
				// What it gives has the methods, as itself or by its pointer.
				if len(out.Makers)-standard < maxMakers {
					out.Makers = append(out.Makers, m)
				}
			}
		}
	}
	if len(out.Makers) > 0 {
		return out, ""
	}
	return nil, "no value of the interface " + name + " is made"
}

// newerMeets reports whether the newer version has a type name that meets iface
// as the older one does: by itself, or by its pointer where pointer is set. The
// types iface names are those of the older version, so each method is compared
// as it is written.
func (p *planner) newerMeets(name string, pointer bool, iface *gotypes.Interface) bool {
	obj, ok := p.newer.types.Scope().Lookup(name).(*gotypes.TypeName)
	if !ok || obj.IsAlias() {
		return false
	}
	n, ok := obj.Type().(*gotypes.Named)
	if !ok || n.TypeParams().Len() > 0 {
		return false
	}
	var t gotypes.Type = n
	if pointer {
		t = gotypes.NewPointer(n)
	}
	has := gotypes.NewMethodSet(t)
	for m := range iface.Methods() {
		found := has.Lookup(p.newer.types, m.Name())
		if found == nil {
			return false
		}
		w := typeWriter{}
		if fn, ok := found.Obj().(*gotypes.Func); !ok || w.signature(fn.Signature()) != w.signature(m.Signature()) {
			return false
		}
	}
	return true
}

// instance is a generic type or function with type arguments.
type instance struct {
	typ  gotypes.Type
	args []gotypes.Type
}

// representatives are the types a type parameter is tried with, in the order
// they are tried. None has a method, so a call runs no code that was not read.
func representatives() []gotypes.Type {
	str, num := gotypes.Typ[gotypes.String], gotypes.Typ[gotypes.Int]
	return []gotypes.Type{
		str, num, gotypes.Typ[gotypes.Float64], gotypes.Typ[gotypes.Bool],
		gotypes.NewSlice(num), gotypes.NewSlice(str), gotypes.NewMap(str, num),
		gotypes.Universe.Lookup("byte").Type(), gotypes.Universe.Lookup("rune").Type(),
		gotypes.Typ[gotypes.Uint], gotypes.NewSlice(gotypes.Universe.Lookup("byte").Type()),
	}
}

// instantiate gives of type arguments that satisfy the constraints of params.
func instantiate(of gotypes.Type, params *gotypes.TypeParamList) (made instance, why string) {
	if params.Len() > maxTypeParams {
		return instance{}, fmt.Sprintf("it has more than %d type parameters", maxTypeParams)
	}
	for tp := range params.TypeParams() {
		if iface, ok := tp.Constraint().Underlying().(*gotypes.Interface); ok && iface.NumMethods() > 0 {
			return instance{}, "its type parameter " + tp.Obj().Name() + " asks for methods, which no type it is tried with has"
		}
	}
	types := representatives()
	args := make([]gotypes.Type, params.Len())
	var try func(i int) (gotypes.Type, bool)
	try = func(i int) (gotypes.Type, bool) {
		if i == len(args) {
			out, err := gotypes.Instantiate(nil, of, args, true)
			return out, err == nil
		}
		for _, t := range types {
			args[i] = t
			if out, ok := try(i + 1); ok {
				return out, true
			}
		}
		return nil, false
	}
	out, ok := try(0)
	if !ok {
		return instance{}, "no type it is tried with satisfies its type parameters"
	}
	return instance{out, args}, ""
}

// typeArgs is the type arguments as Go writes them after a name.
func typeArgs(args []gotypes.Type) string {
	out := make([]string, len(args))
	for i, t := range args {
		out[i] = gotypes.TypeString(t, nil)
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// standard are the values of the standard library that meet the interface t of
// it: the exported types of the package that declares t which are written out in
// numbers and texts.
func (p *planner) standard(t gotypes.Type, iface *gotypes.Interface, depth int) (out []compare.Maker) {
	named, ok := gotypes.Unalias(t).(*gotypes.Named)
	if !ok || named.Obj().Pkg() == nil || !isStandard(named.Obj().Pkg().Path()) {
		return nil
	}
	of := named.Obj().Pkg()
	// Those with the most to vary come first.
	names := of.Scope().Names()
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(fieldCount(of, b), fieldCount(of, a)) })
	for _, tn := range names {
		obj, ok := of.Scope().Lookup(tn).(*gotypes.TypeName)
		if !ok || !obj.Exported() || obj.IsAlias() || len(out) >= maxStandard {
			continue
		}
		n, ok := obj.Type().(*gotypes.Named)
		if !ok || n.TypeParams().Len() > 0 || !plainlyWritten(n) || !gotypes.Implements(n, iface) {
			continue
		}
		shape, _ := p.shape(n, depth+1)
		if shape == nil {
			continue
		}
		alias := "std_" + strings.ReplaceAll(of.Path(), "/", "_")
		name := compare.AsMaker + of.Name() + "." + tn
		out = append(out, compare.Maker{Name: name, Params: []*compare.Shape{shape}})
		p.used[name] = Used{Name: name, Expr: "func(v " + alias + "." + tn + ") " + alias + "." + tn + " { return v }", Import: of.Path()}
	}
	return out
}

// maxStandard is how many types of the standard library stand for one of its
// interfaces.
const maxStandard = 6

// fieldCount is how many fields the type name of pkg has.
func fieldCount(pkg *gotypes.Package, name string) int {
	if obj, ok := pkg.Scope().Lookup(name).(*gotypes.TypeName); ok {
		if st, ok := obj.Type().Underlying().(*gotypes.Struct); ok {
			return st.NumFields()
		}
	}
	return 0
}

// isStandard reports whether path is a package of the standard library that a
// program may import.
func isStandard(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".") && !strings.Contains("/"+path+"/", "/internal/")
}

// plainlyWritten reports whether a value of t is written out in numbers and
// texts alone.
func plainlyWritten(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Basic:
		return u.Info()&(gotypes.IsBoolean|gotypes.IsNumeric|gotypes.IsString) != 0 && u.Info()&gotypes.IsComplex == 0
	case *gotypes.Struct:
		for f := range u.Fields() {
			if _, basic := f.Type().Underlying().(*gotypes.Basic); !f.Exported() || !basic {
				return false
			}
		}
		return u.NumFields() > 0
	}
	return false
}
