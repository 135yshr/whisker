package goreader

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
	"path"
	"slices"
	"strings"
)

// stop is what a translation panics with to end at the first thing it cannot
// read; readFunc turns it back into a Rejection.
type stop struct{ rej *Rejection }

// fn is a function being read.
type fn struct {
	r    *Reader
	p    *pkgData
	f    *Func
	decl *ast.FuncDecl
	// names gives each local variable a name that is unique in the function.
	names map[*types.Var]string
	taken map[string]int
	// named are the result variables of a function that names them.
	named   []*Var
	temps   int
	callees map[*Func]bool
	// loop is the loop being read, nil outside one, and rangeStrings is set
	// where the loop about to be read ranges over a slice whose elements are or
	// hold strings, which it is then said to read (see For.Strings).
	loop         *loopFrame
	rangeStrings bool
	// jumps are the loops and the switches being read, the innermost last,
	// and leaves the jumps out of the loop last read (see jump.go).
	jumps  []*jumpTarget
	leaves []leave
	// fallen counts the clauses read again after one that falls through.
	fallen int
	// sentinels are the sentinel errors the function names.
	sentinels map[*Sentinel]bool
	// regexps are the local variables set to a Regexp, and its pattern (see
	// regexp.go).
	regexps map[*types.Var]string
	// place is the function's place on the reader's stack, and low the
	// lowest place of a function being read that its read reached (see
	// Reader.read).
	place, low int
	// writes is set for a method read as writing what its receiver points
	// at (see Func.WritesRecv); recv is then its receiver, and recvName the
	// name of what the receiver points at.
	writes   bool
	recv     *types.Var
	recvName string
	// ifaces are the parameters that are interfaces with a model, and
	// noCalls is set where one of their methods may not be called: the bound
	// of a loop, which Go works out again at each iteration.
	ifaces  map[*types.Var]Type
	noCalls bool
	// held is set once a parameter is, or holds, an interface that has a
	// model (see takes).
	held bool
	// through are the pointer variables that are read as what they point at,
	// as they are written through: parameters and pointers of the function's
	// own (see pointer.go).
	through map[*types.Var]bool
	// stoodIn are the variables whose address a pointer of the function's own
	// is given, which holds what they do from there on (see deadAfter).
	stoodIn map[*types.Var]standIn
	// lowering is the call of a function that writes through a pointer that
	// is being read as a statement, and outs the variables the call read
	// last writes.
	lowering *ast.CallExpr
	outs     []*types.Var
	// localPtrs are the local pointers that are read as which variable they
	// point at (see localptr.go).
	localPtrs map[*types.Var]*localPtr
	// funcVars are the local variables that hold functions (see funcvar.go),
	// and chosen what each call of one that has been read gave.
	funcVars map[*types.Var]*funcVar
	chosen   map[*ast.CallExpr]Expr
	// ctx is the parameter that is a context (see Func.Context), nil when the
	// function has none.
	ctx *types.Var
	// own are the slices and maps the function writes to or appends to, which
	// share their elements with nothing (see checkWrites).
	own map[*types.Var]bool
	// buffers are the local variables that are a strings.Builder or a
	// bytes.Buffer, and bufMakes those that are the []byte one is made of
	// (see buffer.go).
	buffers  map[*types.Var]bufferType
	bufMakes map[*types.Var]bool
	// freshGrows are the calls of Grow that are reached with their buffer as
	// it was made, having held and grown nothing (see freshGrow).
	freshGrows map[*ast.CallExpr]bool
}

// writesRecv ends the name given Reader.read of a method to be read as
// writing what its receiver points at (see Func.WritesRecv).
const writesRecv = "\x00writes"

func (t *fn) reject(pos token.Pos, format string, args ...any) {
	panic(stop{&Rejection{At: t.r.display(pos), Reason: fmt.Sprintf(format, args...), Via: []string{t.f.Qualified}}})
}

// readFunc reads the function name of the package importPath.
func (r *Reader) readFunc(importPath, name, key string, place int) (res result) {
	name, writes := strings.CutSuffix(name, writesRecv)
	p := r.pkg(importPath)
	qualified := path.Base(importPath) + "." + name
	// go/types folds constants with the sizes of some target: with none known,
	// a constant such as ^uint(0)>>63 would be another target's.
	if r.sizes == nil {
		return result{rej: &Rejection{At: Pos{File: importPath}, Reason: "the target architecture is not known", Via: []string{qualified}}}
	}
	if errors.Is(p.err, errCgo) {
		return result{rej: &Rejection{At: p.at, Reason: p.err.Error(), Via: []string{qualified}}}
	}
	if p.err != nil {
		return result{rej: &Rejection{At: p.at, Reason: "the package cannot be read: " + p.err.Error(), Via: []string{qualified}}}
	}
	if p.dot != nil {
		return result{rej: &Rejection{At: *p.dot, Reason: "a dot import is not read", Via: []string{qualified}}}
	}
	decl := p.decls[name]
	if decl == nil {
		what := "function"
		if strings.Contains(name, ".") {
			what = "method"
		}
		return result{rej: &Rejection{At: Pos{File: importPath}, Reason: "there is no " + what + " " + name, Via: []string{qualified}}}
	}
	f := &Func{Pkg: importPath, Name: name, Qualified: p.types.Name() + "." + name, At: r.display(decl.Pos())}
	t := &fn{r: r, p: p, f: f, decl: decl, names: make(map[*types.Var]string), taken: make(map[string]int), callees: make(map[*Func]bool), sentinels: make(map[*Sentinel]bool), place: place, low: place, writes: writes}
	r.active[key] = f
	defer func() {
		delete(r.active, key)
		if v := recover(); v != nil {
			s, ok := v.(stop)
			if !ok {
				panic(v)
			}
			res = result{rej: s.rej}
		}
	}()
	t.signature()
	if writes {
		t.recvUses()
	}
	// A named result starts at zero.
	for _, v := range t.named {
		f.Body = append(f.Body, &Assign{Targets: []string{v.Name}, Values: []Expr{zeroOf(v.T, f.At)}, At: f.At})
	}
	t.findBuffers(decl)
	t.findThrough(decl)
	t.findLocalPointers(decl)
	t.findFuncVars(decl)
	t.checkWrites(decl)
	f.Body = append(f.Body, t.block(decl.Body.List)...)
	if p.info.Defs[decl.Name].(*types.Func).Signature().Results().Len() == 0 && runsOn(f.Body) {
		// A function that returns nothing ends where its body does.
		f.Body = append(f.Body, &Return{Values: t.withRecv(nil, f.At), At: f.At})
	}
	f.Body = t.syncPointers(f.Body)
	if f.Recursive && (t.held || f.CallsModel) {
		t.reject(decl.Name.Pos(), "a function that calls itself and takes an interface is not read")
	}
	f.Imports = importsOf(p, decl)
	return result{f: f, low: t.low}
}

// signature reads what the function takes and gives.
func (t *fn) signature() {
	d := t.decl
	if d.Type.TypeParams != nil {
		t.reject(d.Name.Pos(), "a generic function is not read")
	}
	if d.Body == nil {
		t.reject(d.Name.Pos(), "a function without a body is not read")
	}
	obj := t.p.info.Defs[d.Name].(*types.Func)
	sig := obj.Type().(*types.Signature)
	if sig.Variadic() {
		t.reject(d.Name.Pos(), "a variadic function is not read")
	}
	// writes says which parameters are written through, the receiver first.
	written := t.r.written(obj)
	if t.writes {
		written = nil
	}
	at := 0
	out := func() bool {
		at++
		return at <= len(written) && written[at-1]
	}
	if sig.Results().Len() == 0 && written == nil {
		t.reject(d.Name.Pos(), "a function that returns nothing is not read")
	}
	if recv := sig.Recv(); recv != nil {
		if d.Recv.List[0].Type != nil {
			if _, generic := ast.Unparen(d.Recv.List[0].Type).(*ast.IndexExpr); generic {
				t.reject(d.Name.Pos(), "a method of a generic type is not read")
			}
		}
		ty := t.param(recv)
		t.takes(recv.Pos(), ty)
		if !receiverRead(ty) {
			t.reject(recv.Pos(), "a method of anything but a struct is read only with a value receiver of a type whose underlying type is a string, an integer, a bool or an array")
		}
		if ty.Kind != Struct && ty.Kind != PointerKind {
			t.newForm()
		}
		if out() {
			t.inoutParam(recv)
		}
		t.f.Recv = &t.f.Params[len(t.f.Params)-1]
		if t.writes {
			if HoldsModel(ty) {
				t.reject(recv.Pos(), "%s decodes into a struct that holds an interface that has a model, which is not read", t.f.Qualified)
			}
			if ty.Kind != PointerKind {
				t.reject(recv.Pos(), "%s has a value receiver, which is not read: what encoding/json decodes into is not written", t.f.Qualified)
			}
			// The receiver is read as what it points at, which nothing else
			// shares (see recvUses).
			t.f.WritesRecv = true
			t.recv = recv
			if t.f.Recv.Name == "_" {
				// recv# is no Go name.
				t.f.Recv.Name = "recv#"
			}
			t.recvName = t.f.Recv.Name
			t.f.Recv.Type = *ty.Elem
		}
	}
	for v := range sig.Params().Variables() {
		wr := out()
		if v == sig.Params().At(0) && isContextType(v.Type()) {
			t.ctx = v
			t.f.Context = true
			continue
		}
		if ty, ok := t.r.modeledType(v.Type()); ok {
			t.ifaceParam(v, ty)
			continue
		}
		if b, ok := bufferTypeOf(v.Type()); ok && b.pointer && wr {
			t.bufferParam(v)
			continue
		}
		ty := t.param(v)
		if ty.Kind == Error {
			t.reject(v.Pos(), "a parameter of type error is not read")
		}
		t.takes(v.Pos(), ty)
		if wr {
			t.inoutParam(v)
		}
	}
	for _, p := range t.f.InOut {
		t.newForm()
		t.f.Results = append(t.f.Results, Param{Type: t.f.Params[p].Type})
	}
	for i := range sig.Results().Len() {
		v := sig.Results().At(i)
		ty, why := t.r.convertType(v.Type())
		if why != "" {
			t.reject(v.Pos(), "%s", why)
		}
		if ty.Kind == Error && i != sig.Results().Len()-1 {
			t.reject(v.Pos(), "an error is read only as the last result")
		}
		res := Param{Type: ty}
		if v.Name() == "_" {
			t.reject(v.Pos(), "a result named _ is not read")
		}
		if v.Name() != "" {
			res.Name = t.name(v)
			t.named = append(t.named, &Var{Name: res.Name, T: ty, At: t.f.At})
		}
		t.f.Results = append(t.f.Results, res)
	}
	if t.writes {
		if len(t.f.Results) != 1 || t.f.Results[0].Type.Kind != Error {
			t.reject(d.Name.Pos(), "%s does not give just an error", t.f.Qualified)
		}
		t.f.Results = append([]Param{{Type: t.f.Recv.Type}}, t.f.Results...)
	}
}

// receiverRead reports whether a method with a receiver of the type ty is
// read: a struct or a pointer to one, or a value of its own of another type,
// which is then as any first parameter.
func receiverRead(ty Type) bool {
	switch ty.Kind {
	case Struct, Int, UInt, Bool, ArrayKind:
		return true
	case String:
		return !ty.Bytes
	case PointerKind:
		return ty.Elem.Kind == Struct
	}
	return false
}

// ifaceParam reads a parameter that is a modeled interface.
func (t *fn) ifaceParam(v *types.Var, ty Type) {
	t.takes(v.Pos(), ty)
	name := "_"
	if v.Name() != "" && v.Name() != "_" {
		name = t.name(v)
	}
	if t.ifaces == nil {
		t.ifaces = map[*types.Var]Type{}
	}
	t.ifaces[v] = ty
	t.f.Params = append(t.f.Params, Param{Name: name, Type: ty})
}

// param reads a parameter, or the receiver, into the function's parameters.
func (t *fn) param(v *types.Var) Type {
	ty, why := t.r.convertType(v.Type())
	if why != "" {
		t.reject(v.Pos(), "%s", why)
	}
	name := v.Name()
	if name == "" || name == "_" {
		t.f.Params = append(t.f.Params, Param{Name: "_", Type: ty})
		return ty
	}
	t.f.Params = append(t.f.Params, Param{Name: t.name(v), Type: ty})
	return ty
}

// local reports whether v is declared inside the function being read, as
// a parameter, a result or a local variable. A package variable is not, however
// it was reached: a dot import makes it look like one of this package's.
func (t *fn) local(v *types.Var) bool {
	return v.Pkg() == t.p.types && !v.IsField() && t.decl.Pos() <= v.Pos() && v.Pos() < t.decl.End()
}

// name is the name a local variable is known by in the representation.
func (t *fn) name(v *types.Var) string {
	if n, ok := t.names[v]; ok {
		return n
	}
	base := v.Name()
	t.taken[base]++
	n := base
	if c := t.taken[base]; c > 1 {
		n = fmt.Sprintf("%s#%d", base, c)
	}
	t.names[v] = n
	return n
}

func (t *fn) pos(p token.Pos) Pos { return t.r.display(p) }

// typeOf is the type that is read for what go/types says e has. The position
// is worked out only for a refusal: on the left spine of a long expression it
// is not cheap.
func (t *fn) typeOf(e ast.Expr) Type {
	tv, ok := t.p.info.Types[e]
	if !ok {
		t.reject(e.Pos(), "this expression is not read")
	}
	rt, why := t.r.convertType(tv.Type)
	if why != "" {
		t.reject(e.Pos(), "%s", why)
	}
	return rt
}

// newForm notes that the function has a form that was not read before. What
// reads one calls this, and nothing else: a contract over it that is not
// decided is then skipped, as it was, and is hard to prove (see Func.ReadsNew).
func (t *fn) newForm() { t.f.New = true }

func (t *fn) convert(pos token.Pos, ty types.Type) Type {
	rt, why := t.r.convertType(ty)
	if why != "" {
		t.reject(pos, "%s", why)
	}
	if rt.Large() {
		t.newForm()
	}
	return rt
}

// block reads statements, flattened: a variable has a name no other has, so a
// block needs no scope of its own.
func (t *fn) block(list []ast.Stmt) []Stmt {
	return t.appendBlock(nil, list)
}

// appendBlock appends the statements of list to out. A block inside is
// appended to the same out, so nested blocks are not copied at every level.
func (t *fn) appendBlock(out []Stmt, list []ast.Stmt) []Stmt {
	for _, s := range list {
		if b, ok := s.(*ast.BlockStmt); ok {
			out = t.appendBlock(out, b.List)
			continue
		}
		out = append(out, t.stmt(s)...)
	}
	return out
}

func (t *fn) stmt(s ast.Stmt) []Stmt {
	switch s := s.(type) {
	case *ast.EmptyStmt:
		return nil
	case *ast.BlockStmt:
		return t.block(s.List)
	case *ast.ReturnStmt:
		return t.ret(s)
	case *ast.AssignStmt:
		return t.assign(s)
	case *ast.IncDecStmt:
		op := "+"
		if s.Tok == token.DEC {
			op = "-"
		}
		x := t.expr(s.X)
		one := &Lit{Int: big.NewInt(1), T: x.Type(), At: t.pos(s.Pos())}
		v := &Binary{Op: op, X: x, Y: one, T: x.Type(), At: t.pos(s.Pos())}
		if ix, ok := ast.Unparen(s.X).(*ast.IndexExpr); ok {
			return []Stmt{t.writeElement(ix, v, true, t.pos(s.Pos()))}
		}
		if t.writesThrough(s.X) {
			return []Stmt{t.writeThrough(s.X, v, t.pos(s.Pos()))}
		}
		return []Stmt{&Assign{Targets: []string{t.target(s.X)}, Values: []Expr{v}, At: t.pos(s.Pos())}}
	case *ast.DeclStmt:
		return t.decl1(s)
	case *ast.IfStmt:
		return t.ifStmt(s)
	case *ast.SwitchStmt:
		return t.switchStmt(s, "")
	case *ast.ExprStmt:
		if call, ok := t.outCall(s.X); ok {
			stmt, _ := t.lower(call, nil)
			return []Stmt{stmt}
		}
		if out, ok := t.bufferStmt(s.X); ok {
			return out
		}
		return []Stmt{t.exprStmt(s)}
	case *ast.ForStmt:
		return t.loopStmt("", func(to *jumpTarget) []Stmt { return t.forStmt(s, to) })
	case *ast.RangeStmt:
		return t.loopStmt("", func(*jumpTarget) []Stmt { return t.rangeStmt(s) })
	case *ast.GoStmt:
		t.reject(s.Pos(), "a go statement is not read")
	case *ast.DeferStmt:
		t.reject(s.Pos(), "defer is not read")
	case *ast.SelectStmt:
		t.reject(s.Pos(), "select is not read")
	case *ast.SendStmt:
		t.reject(s.Pos(), "channels are not read")
	case *ast.TypeSwitchStmt:
		t.reject(s.Pos(), "a type switch is not read")
	case *ast.LabeledStmt:
		return t.labeled(s)
	case *ast.BranchStmt:
		return t.branch(s)
	}
	t.reject(s.Pos(), "this statement is not read")
	return nil
}

func (t *fn) ret(s *ast.ReturnStmt) []Stmt {
	at := t.pos(s.Pos())
	if len(s.Results) == 0 {
		// A bare return gives the named results.
		vals := make([]Expr, len(t.named))
		for i, v := range t.named {
			c := *v
			c.At = at
			vals[i] = &c
		}
		return []Stmt{&Return{Values: t.withRecv(vals, at), At: at}}
	}
	results := t.f.Results[len(t.f.InOut):]
	if t.writes {
		results = results[1:]
	}
	var before []Stmt
	if len(s.Results) == 1 {
		before = t.chooseIn(s.Results[0])
	}
	// lowered are the values of the calls that write through a pointer, by
	// their place among what is returned.
	lowered := map[int]Expr{}
	for i, e := range s.Results {
		call, wrap, converted, ok := t.convertedOutCall(e)
		if !ok {
			continue
		}
		t.onlyWrite(s, i, call)
		n := t.goResults(call)
		keep := make([]bool, n)
		for j := range keep {
			keep[j] = true
		}
		if converted && n != 1 {
			t.reject(e.Pos(), "this return is not read")
		}
		stmt, vals := t.lower(call, keep)
		before = append(before, stmt)
		if converted {
			vals[0] = wrap(vals[0])
		}
		if len(s.Results) == 1 && n == len(results) {
			for j, v := range vals {
				lowered[j] = v
			}
			return append(before, &Return{Values: t.withRecv(vals, at), At: at})
		}
		if n != 1 {
			t.reject(e.Pos(), "this return is not read")
		}
		lowered[i] = vals[0]
	}
	vals := make([]Expr, len(s.Results))
	for i, e := range s.Results {
		switch v := lowered[i]; {
		case v != nil:
			vals[i] = v
		case len(s.Results) == len(results):
			vals[i] = t.returnValue(e, results[i].Type)
		default:
			vals[i] = t.expr(e)
		}
	}
	// What a call of several results gives is taken apart before what goes
	// in front of it.
	if len(vals) == 1 && len(results) > 1 && (len(t.f.InOut) > 0 || t.writes) {
		c, ok := vals[0].(*Call)
		if !ok {
			t.reject(s.Pos(), "this return is not read")
		}
		names := make([]string, len(results))
		vals = make([]Expr, len(results))
		for i := range names {
			t.temps++
			names[i] = fmt.Sprintf("call#%d", t.temps)
			vals[i] = &Var{Name: names[i], T: c.Results[i], At: at}
		}
		before = append(before, &Assign{Targets: names, Values: []Expr{c}, At: at})
	}
	return append(before, &Return{Values: t.withRecv(vals, at), At: at})
}

// onlyWrite refuses a return of the call at i, which writes through a pointer,
// where another value returned could be read before the call or after it: one
// that is not a constant, nil or a variable the call does not write.
func (t *fn) onlyWrite(s *ast.ReturnStmt, i int, call *ast.CallExpr) {
	roots := t.outRoots(call)
	for j, e := range s.Results {
		if j == i || isNil(t.p.info, e) || t.p.info.Types[e].Value != nil {
			continue
		}
		if v := t.usedVar(e); v != nil && t.local(v) && !slices.Contains(roots, v) && !t.through[v] {
			continue
		}
		t.reject(e.Pos(), "a return of a call that writes through a pointer and of what may be read before it or after it is not read: assign the result of the call first")
	}
}

// returnValue reads e, returned where a value of the type want goes: a pointer
// of the function's own, or &v of a variable of it, is a pointer to what it
// holds, which nothing writes after.
func (t *fn) returnValue(e ast.Expr, want Type) Expr {
	if want.Kind != PointerKind {
		return t.valueFor(e, want)
	}
	if v := t.usedVar(e); v != nil && t.through[v] {
		return &Ref{X: t.expr(e), T: want, At: t.pos(e.Pos())}
	}
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if v := t.usedVar(u.X); v != nil && t.local(v) && !isPointerType(v.Type()) && !t.through[v] {
			if _, isBuffer := t.buffers[v]; !isBuffer {
				t.newForm()
				return &Ref{X: t.expr(u.X), T: want, At: t.pos(e.Pos())}
			}
		}
	}
	return t.valueFor(e, want)
}

// withRecv is what a return gives, the values vals: of a method read as
// writing what its receiver points at, after what it points at.
func (t *fn) withRecv(vals []Expr, at Pos) []Expr {
	if !t.writes {
		if len(t.f.InOut) == 0 {
			return vals
		}
		return append(t.outValues(at), vals...)
	}
	return append([]Expr{&Var{Name: t.recvName, T: t.f.Recv.Type, At: at}}, vals...)
}

// valueFor reads e where a value of type want is expected: nil is read there
// when want is error, as the error that is none, a slice, as the empty
// slice, or a pointer or a map, as nil.
func (t *fn) valueFor(e ast.Expr, want Type) Expr {
	if isNil(t.p.info, e) {
		if want.Kind == SliceKind {
			return &Composite{T: want, Zero: true, At: t.pos(e.Pos())}
		}
		if want.Kind == PointerKind || want.Kind == MapKind || want.Kind == InterfaceKind {
			return &Nil{T: want, At: t.pos(e.Pos())}
		}
		if want.Kind != Error {
			t.reject(e.Pos(), "nil is not read, but as an error, a slice, a pointer or a map")
		}
		return &Lit{Int: new(big.Int), T: want, At: t.pos(e.Pos())}
	}
	if want.Kind == InterfaceKind {
		x, ok := t.ifaceRef(e)
		if !ok || x.Type().Key != want.Key {
			t.reject(e.Pos(), "a field that is an interface that has a model is read only when it is given nil, or an interface of that type the function was handed")
		}
		return x
	}
	x := t.expr(e)
	if want.Kind == Error && x.Type().Kind != Error {
		// A value of a type of the module's that has an Error method, put
		// where an error goes: what is read of an error is nil or a
		// sentinel.
		t.reject(e.Pos(), "an error of the type %s is not read: an error type of the module is not read, only nil and its sentinel errors", x.Type().Go)
	}
	return x
}

// isNil reports whether e is the predeclared nil.
func isNil(info *types.Info, e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = info.Uses[id].(*types.Nil)
	return ok
}

// writeElement reads xs[i] = v, which assigns xs the slice with the element
// at i replaced by v. With again, v reads xs[i] itself, as xs[i] += 1 does:
// the index is then read twice, so it has to be a variable or a constant,
// which reads the same both times.
func (t *fn) writeElement(ix *ast.IndexExpr, v Expr, again bool, at Pos) Stmt {
	if again {
		_, isVar := ast.Unparen(ix.Index).(*ast.Ident)
		if tv, ok := t.p.info.Types[ix.Index]; !isVar && (!ok || tv.Value == nil) {
			t.reject(ix.Index.Pos(), "an element of a slice written with an operator is read only at an index that is a variable or a constant")
		}
	}
	x := t.expr(ix.X)
	if x.Type().Bytes {
		t.reject(ix.Pos(), "writing to a slice of bytes is not read")
	}
	i := t.expr(ix.Index)
	name := t.target(ix.X)
	return &Assign{Targets: []string{name}, Values: []Expr{&Update{X: x, I: i, V: v, T: x.Type(), At: t.pos(ix.Lbrack)}}, At: at}
}

// target is the name an assignment writes: a variable, or _.
func (t *fn) target(e ast.Expr) string {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		t.reject(e.Pos(), "an assignment to anything but a variable is not read")
	}
	if id.Name == "_" {
		return "_"
	}
	obj, ok := t.p.info.ObjectOf(id).(*types.Var)
	if !ok {
		t.reject(e.Pos(), "an assignment to anything but a variable is not read")
	}
	if t.writes && obj == t.recv {
		t.reject(e.Pos(), "an assignment to the receiver of %s is not read: it is written only through, as r.F = v or *r = v", t.f.Qualified)
	}
	if !t.local(obj) {
		t.reject(e.Pos(), "a package variable is not read")
	}
	// The type has to be one that is read, so that a later use is.
	t.convert(e.Pos(), obj.Type())
	return t.assigned(e.Pos(), id.Name, obj, t.name(obj))
}

// assigned is the name of the local variable obj, written by an assignment
// at pos: in a loop that it was declared outside of, it is one the loop
// gives on to the next turn.
func (t *fn) assigned(pos token.Pos, goName string, obj *types.Var, name string) string {
	if t.loop == nil {
		return name
	}
	// The index of a loop that counts is changed by nothing in it (see
	// counted and rangeKey).
	for l := t.loop; l != nil; l = l.outer {
		if obj.Pos() >= l.at && obj.Pos() < l.body.Pos() && !l.lowered && !l.own[obj] {
			t.reject(pos, "a loop that assigns %s, which the loop declares, is not read: %s", goName, searchLoop)
		}
	}
	t.carry(obj, name)
	return name
}

// carry notes that the loop being read assigns the variable obj: one declared
// outside its body, and that an iteration does not start by assigning, is one
// the loop gives on to the next turn.
func (t *fn) carry(obj *types.Var, name string) {
	l := t.loop
	if (obj.Pos() < l.body.Pos() || obj.Pos() >= l.body.End()) && !l.own[obj] && !slices.Contains(l.accs, name) {
		l.accs = append(l.accs, name)
		l.accVars = append(l.accVars, obj)
	}
}

// typeOfTarget is the type of what an assignment writes, for reading nil.
func (t *fn) typeOfTarget(e ast.Expr) (Type, bool) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || id.Name == "_" {
		return Type{}, false
	}
	obj, ok := t.p.info.ObjectOf(id).(*types.Var)
	if !ok {
		return Type{}, false
	}
	ty, why := t.r.convertType(obj.Type())
	return ty, why == ""
}

var assignOps = map[token.Token]string{
	token.ADD_ASSIGN: "+", token.SUB_ASSIGN: "-", token.MUL_ASSIGN: "*", token.QUO_ASSIGN: "/",
	token.REM_ASSIGN: "%", token.AND_ASSIGN: "&", token.OR_ASSIGN: "|", token.XOR_ASSIGN: "^",
	token.SHL_ASSIGN: "<<", token.SHR_ASSIGN: ">>", token.AND_NOT_ASSIGN: "&^",
}

func (t *fn) assign(s *ast.AssignStmt) []Stmt {
	at := t.pos(s.Pos())
	if op, ok := assignOps[s.Tok]; ok {
		x := t.expr(s.Lhs[0])
		y := t.operand(s.Tok, s.Rhs[0])
		v := &Binary{Op: op, X: x, Y: y, T: x.Type(), At: at}
		if ix, ok := ast.Unparen(s.Lhs[0]).(*ast.IndexExpr); ok {
			return []Stmt{t.writeElement(ix, v, true, at)}
		}
		if t.writesThrough(s.Lhs[0]) {
			return []Stmt{t.writeThrough(s.Lhs[0], v, at)}
		}
		return []Stmt{&Assign{Targets: []string{t.target(s.Lhs[0])}, Values: []Expr{v}, At: at}}
	}
	if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		if id, ok := ast.Unparen(s.Lhs[0]).(*ast.Ident); ok {
			if out, ok := t.pointerGiven(id, s.Rhs[0], at); ok {
				return out
			}
			if out, ok := t.funcGiven(id, s.Rhs[0], at); ok {
				return out
			}
			if before := t.chooseIn(s.Rhs[0]); before != nil {
				return append(before, t.assign1(s, at)...)
			}
		}
	}
	return t.assign1(s, at)
}

// assign1 is assign for an assignment that is no operator's, and gives no
// local pointer or function variable.
func (t *fn) assign1(s *ast.AssignStmt, at Pos) []Stmt {
	if len(s.Rhs) == 1 {
		if call, wrap, converted, ok := t.convertedOutCall(s.Rhs[0]); ok {
			return t.outAssign(s.Lhs, call, wrap, converted, at)
		}
		if id, ok := s.Lhs[0].(*ast.Ident); ok && len(s.Lhs) == 1 {
			if out, ok := t.ownDef(id, s.Rhs[0], at); ok {
				return out
			}
		}
	}
	if out, ok := t.bufferAssign(s.Lhs, s.Rhs, at); ok {
		return out
	}
	for _, e := range s.Lhs {
		if t.writesThrough(e) {
			if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
				t.reject(s.Pos(), "an assignment of several values that writes through a pointer is not read")
			}
			if _, ok := t.unmarshalCall(s.Rhs[0]); ok {
				t.reject(s.Pos(), "json.Unmarshal into what the receiver points at is not read")
			}
			return []Stmt{t.writeThrough(e, t.valueFor(s.Rhs[0], t.typeOf(e)), at)}
		}
	}
	if ix, ok := ast.Unparen(s.Lhs[0]).(*ast.IndexExpr); ok {
		if len(s.Lhs) != 1 {
			t.reject(s.Pos(), "an assignment of several values that writes an element of a slice is not read")
		}
		return []Stmt{t.writeElement(ix, t.valueFor(s.Rhs[0], t.typeOf(ix)), false, at)}
	}
	if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		if call, ok := t.unmarshalCall(s.Rhs[0]); ok {
			return []Stmt{t.unmarshal(call, t.target(s.Lhs[0]), at)}
		}
	}
	if names, ok := idents(s.Lhs); ok {
		if out, ok := t.regexpDef(s.Pos(), names, s.Rhs); ok {
			return out
		}
	}
	for _, e := range s.Lhs[1:] {
		if _, ok := ast.Unparen(e).(*ast.IndexExpr); ok {
			t.reject(s.Pos(), "an assignment of several values that writes an element of a slice is not read")
		}
	}
	if len(s.Lhs) == 2 && len(s.Rhs) == 1 {
		if l, ok := t.lookup(s.Rhs[0]); ok {
			return []Stmt{&Assign{Targets: []string{t.target(s.Lhs[0]), t.target(s.Lhs[1])}, Values: []Expr{l}, At: at}}
		}
	}
	// The values are read before the targets are named: in x := x + 1 inside
	// a new scope, the x on the right is the outer one.
	vals := make([]Expr, len(s.Rhs))
	for i, e := range s.Rhs {
		if ty, ok := t.typeOfTarget(s.Lhs[i%len(s.Lhs)]); ok && len(s.Lhs) == len(s.Rhs) {
			vals[i] = t.valueFor(e, ty)
			continue
		}
		vals[i] = t.expr(e)
	}
	targets := make([]string, len(s.Lhs))
	for i, e := range s.Lhs {
		targets[i] = t.target(e)
	}
	return []Stmt{&Assign{Targets: targets, Values: vals, At: at}}
}

// decl1 reads a declaration inside a function.
func (t *fn) decl1(s *ast.DeclStmt) []Stmt {
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok {
		t.reject(s.Pos(), "this declaration is not read")
	}
	switch gd.Tok {
	case token.CONST:
		// A constant is its value wherever it is used.
		return nil
	case token.VAR:
		var out []Stmt
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			at := t.pos(vs.Pos())
			if len(vs.Names) == 1 && len(vs.Values) <= 1 {
				var value ast.Expr
				if len(vs.Values) == 1 {
					value = vs.Values[0]
				}
				if stmts, ok := t.pointerGiven(vs.Names[0], value, at); ok {
					out = append(out, stmts...)
					continue
				}
				if stmts, ok := t.funcGiven(vs.Names[0], value, at); ok {
					out = append(out, stmts...)
					continue
				}
				if value != nil {
					out = append(out, t.chooseIn(value)...)
				}
			}
			if len(vs.Values) == 1 {
				if call, wrap, converted, ok := t.convertedOutCall(vs.Values[0]); ok {
					lhs := make([]ast.Expr, len(vs.Names))
					for i, n := range vs.Names {
						lhs[i] = n
					}
					out = append(out, t.outAssign(lhs, call, wrap, converted, at)...)
					continue
				}
				if len(vs.Names) == 1 {
					if stmts, ok := t.ownDef(vs.Names[0], vs.Values[0], at); ok {
						out = append(out, stmts...)
						continue
					}
				}
			}
			if stmts, ok := t.bufferSpec(vs, at); ok {
				out = append(out, stmts...)
				continue
			}
			if len(vs.Values) == 0 {
				targets := t.targets(vs.Names)
				vals := make([]Expr, len(vs.Names))
				for i, n := range vs.Names {
					ty := t.convert(n.Pos(), t.p.info.ObjectOf(n).Type())
					vals[i] = t.zero(ty, n.Pos(), at)
				}
				out = append(out, &Assign{Targets: targets, Values: vals, At: at})
				continue
			}
			if len(vs.Names) == 1 && len(vs.Values) == 1 {
				if call, ok := t.unmarshalCall(vs.Values[0]); ok {
					out = append(out, t.unmarshal(call, t.target(vs.Names[0]), at))
					continue
				}
			}
			if stmts, ok := t.regexpDef(vs.Pos(), vs.Names, vs.Values); ok {
				out = append(out, stmts...)
				continue
			}
			if len(vs.Names) == 2 && len(vs.Values) == 1 {
				if l, ok := t.lookup(vs.Values[0]); ok {
					out = append(out, &Assign{Targets: t.targets(vs.Names), Values: []Expr{l}, At: at})
					continue
				}
			}
			// The values are read before the names are taken.
			vals := make([]Expr, len(vs.Values))
			for i, e := range vs.Values {
				if ty, ok := t.typeOfTarget(vs.Names[i%len(vs.Names)]); ok && len(vs.Values) == len(vs.Names) {
					vals[i] = t.valueFor(e, ty)
					continue
				}
				vals[i] = t.expr(e)
			}
			out = append(out, &Assign{Targets: t.targets(vs.Names), Values: vals, At: at})
		}
		return out
	}
	t.reject(s.Pos(), "a type declaration inside a function is not read")
	return nil
}

// lookup reads v, ok := m[k] of a map m, where e is m[k].
func (t *fn) lookup(e ast.Expr) (Expr, bool) {
	ix, ok := ast.Unparen(e).(*ast.IndexExpr)
	if !ok || !t.isMap(ix.X) {
		return nil, false
	}
	x := t.expr(ix.X)
	k := t.expr(ix.Index)
	return &Lookup{X: x, K: k, T: *x.Type().Elem, At: t.pos(ix.Lbrack)}, true
}

// idents are es, when each is a name.
func idents(es []ast.Expr) ([]*ast.Ident, bool) {
	out := make([]*ast.Ident, len(es))
	for i, e := range es {
		id, ok := e.(*ast.Ident)
		if !ok {
			return nil, false
		}
		out[i] = id
	}
	return out, true
}

func (t *fn) targets(names []*ast.Ident) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = t.target(n)
	}
	return out
}

// zero is the zero value of ty, which pos makes: false, 0, "", nil for an
// error, a pointer or a map, or a struct of zeros.
func (t *fn) zero(ty Type, pos token.Pos, at Pos) Expr {
	return zeroOf(ty, at)
}

func zeroOf(ty Type, at Pos) Expr {
	switch ty.Kind {
	case Bool, String:
		return &Lit{T: ty, At: at}
	case Struct:
		fields := make([]Expr, len(ty.Fields))
		for i, f := range ty.Fields {
			fields[i] = zeroOf(f.Type, at)
		}
		return &Composite{Fields: fields, T: ty, At: at}
	case SliceKind:
		// nil: the empty slice, and nil (see Composite.Zero).
		return &Composite{T: ty, Zero: true, At: at}
	case PointerKind, MapKind, InterfaceKind:
		return &Nil{T: ty, At: at}
	case TimeKind, LocationKind:
		return timeZero(ty, at)
	case ArrayKind:
		elems := make([]Expr, ty.Len)
		for i := range elems {
			elems[i] = zeroOf(*ty.Elem, at)
		}
		return &Composite{Fields: elems, T: ty, At: at}
	}
	return &Lit{Int: new(big.Int), T: ty, At: at}
}

func (t *fn) ifStmt(s *ast.IfStmt) []Stmt {
	var out []Stmt
	if s.Init != nil {
		out = append(out, t.stmt(s.Init)...)
	}
	st := &If{Cond: t.expr(s.Cond), Then: t.block(s.Body.List), At: t.pos(s.Pos())}
	if s.Else != nil {
		st.Else = t.stmt(s.Else)
	}
	return append(out, st)
}

// switchStmt reads a value switch or a tagless one as an if chain. The cases
// are tried in order, the default last wherever it was written. label names it,
// "" for none.
func (t *fn) switchStmt(s *ast.SwitchStmt, label string) []Stmt {
	var out []Stmt
	if s.Init != nil {
		out = append(out, t.stmt(s.Init)...)
	}
	var tag Expr
	// A sentinel switched on may be compared with any error.
	tagSentinel := false
	if s.Tag != nil {
		te := t.expr(s.Tag)
		tagSentinel = isSentinel(te)
		// A case compares with ==, which binary refuses for structs and
		// pointers to them: Go compares a pointer by its address.
		if k := te.Type().Kind; k == Struct || k == PointerKind || k == ArrayKind || k == TimeKind || k == LocationKind {
			t.reject(s.Tag.Pos(), "comparing structs, arrays or pointers is not read")
		}
		// The tag is evaluated once, whatever it is.
		t.temps++
		// switch is a keyword, so no variable has a name that starts so.
		name := fmt.Sprintf("switch#%d", t.temps)
		out = append(out, &Assign{Targets: []string{name}, Values: []Expr{te}, At: t.pos(s.Pos())})
		tag = &Var{Name: name, T: te.Type(), At: t.pos(s.Pos())}
	}
	type clause struct {
		cond Expr
		body []Stmt
		at   Pos
	}
	var clauses []clause
	var deflt []Stmt
	to := &jumpTarget{label: label, in: t.loop}
	t.jumps = append(t.jumps, to)
	defer func() { t.jumps = t.jumps[:len(t.jumps)-1] }()
	for i, c := range s.Body.List {
		cc := c.(*ast.CaseClause)
		body := t.clauseBody(s.Body.List, i)
		if cc.List == nil {
			deflt = body
			continue
		}
		var cond Expr
		for _, e := range cc.List {
			v := t.expr(e)
			one := v
			if tag != nil && tag.Type().Kind == Error && !tagSentinel && !isNil(t.p.info, e) && !isSentinel(v) {
				t.reject(e.Pos(), "comparing two errors is read only where one is nil or a sentinel error of the module")
			}
			if tag != nil {
				one = &Binary{Op: "==", X: tag, Y: v, T: Type{Kind: Bool, Go: "bool"}, At: t.pos(e.Pos())}
			}
			if cond == nil {
				cond = one
			} else {
				cond = &Binary{Op: "||", X: cond, Y: one, T: Type{Kind: Bool, Go: "bool"}, At: t.pos(e.Pos())}
			}
		}
		clauses = append(clauses, clause{cond, body, t.pos(cc.Pos())})
	}
	chain := deflt
	for i := len(clauses) - 1; i >= 0; i-- {
		chain = []Stmt{&If{Cond: clauses[i].cond, Then: clauses[i].body, Else: chain, At: clauses[i].at}}
	}
	return append(out, t.leaving(chain, to, t.pos(s.Pos()))...)
}

// exprStmt reads the expressions that stand as a statement: panic with a
// constant, and delete(m, k).
func (t *fn) exprStmt(s *ast.ExprStmt) Stmt {
	if call, ok := t.unmarshalCall(s.X); ok {
		return t.unmarshal(call, "_", t.pos(s.Pos()))
	}
	call, ok := ast.Unparen(s.X).(*ast.CallExpr)
	if ok && t.isBuiltin(call, "delete") {
		// checkWrites has seen that it deletes from a map of the
		// function's own.
		at := t.pos(s.Pos())
		m := t.expr(call.Args[0])
		k := t.expr(call.Args[1])
		return &Assign{Targets: []string{t.target(call.Args[0])}, Values: []Expr{&Delete{X: m, K: k, T: m.Type(), At: at}}, At: at}
	}
	if ok {
		if id, isID := ast.Unparen(call.Fun).(*ast.Ident); isID {
			if b, isB := t.p.info.Uses[id].(*types.Builtin); isB && b.Name() == "panic" {
				tv := t.p.info.Types[call.Args[0]]
				if tv.Value == nil {
					t.reject(call.Pos(), "panic with a value that is not a constant is not read")
				}
				// Printing a panic calls Error or String of a named type,
				// which is code of the user's that is not read.
				if _, basic := types.Unalias(tv.Type).(*types.Basic); !basic {
					t.reject(call.Pos(), "panic with a value of a named type is not read")
				}
				msg := tv.Value.ExactString()
				if tv.Value.Kind() == constant.String {
					msg = constant.StringVal(tv.Value)
				}
				return &Panic{Message: msg, At: t.pos(s.Pos())}
			}
		}
	}
	if ok {
		if sel, isSel := ast.Unparen(call.Fun).(*ast.SelectorExpr); isSel {
			if _, isIface := t.ifaceRef(sel.X); isIface {
				if x, isCall := t.expr(call).(*IfaceCall); isCall {
					targets := make([]string, len(x.Results))
					for i := range targets {
						targets[i] = "_"
					}
					return &Assign{Targets: targets, Values: []Expr{x}, At: x.At}
				}
			}
		}
		// time.Sleep and the like are called for what they do: say so.
		t.timeEffect(call)
	}
	t.reject(s.Pos(), "a statement that is only an expression is not read")
	return nil
}

// isRecv reports whether e is the receiver of a method read as writing what
// its receiver points at.
func (t *fn) isRecv(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	return ok && t.writes && t.p.info.Uses[id] == t.recv
}

// isRoot reports whether e is a pointer that is written through: the receiver
// of a method read as writing what its receiver points at, or a variable of
// through.
func (t *fn) isRoot(e ast.Expr) bool {
	if t.isRecv(e) {
		return true
	}
	v := t.usedVar(e)
	return v != nil && t.through[v]
}

// writesThrough reports whether the assignment to e writes through a pointer
// (see isRoot): e is *r, or a field of it, or of a field of it, and so on.
func (t *fn) writesThrough(e ast.Expr) bool {
	if !t.writes && len(t.through) == 0 {
		return false
	}
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.StarExpr:
			return t.isRoot(x.X)
		case *ast.SelectorExpr:
			if t.isRoot(x.X) {
				return true
			}
			e = x.X
		default:
			return false
		}
	}
}

// writeThrough reads the assignment of v to e, which writes through the
// receiver (see writesThrough): what the receiver points at becomes a struct
// that is what it was but for the field written, the field of a field so on.
// Only fields of what the receiver points at are written so, and fields of
// those that are structs: a field reached through a pointer, or one of an
// embedded struct, is refused.
func (t *fn) writeThrough(e ast.Expr, v Expr, at Pos) Stmt {
	var fields []int
	x := ast.Unparen(e)
	for {
		sx, ok := x.(*ast.SelectorExpr)
		if !ok {
			break
		}
		sel, ok := t.p.info.Selections[sx]
		if !ok || sel.Kind() != types.FieldVal {
			t.reject(e.Pos(), "an assignment to anything but a variable is not read")
		}
		if len(sel.Index()) != 1 {
			t.reject(sx.Sel.Pos(), "writing a field of an embedded struct is not read")
		}
		if sel.Indirect() && !t.isRoot(sx.X) {
			t.reject(sx.Sel.Pos(), "writing through a pointer is not read here: %s writes only through a parameter or its receiver that is a pointer, or a pointer of its own", t.f.Qualified)
		}
		fields = append(fields, sel.Index()[0])
		x = ast.Unparen(sx.X)
	}
	if st, ok := x.(*ast.StarExpr); ok {
		x = st.X
	}
	if !t.isRoot(x) {
		t.reject(e.Pos(), "writing through a pointer is not read here: %s writes only through a parameter or its receiver that is a pointer, or a pointer of its own", t.f.Qualified)
	}
	slices.Reverse(fields)
	root := t.expr(x)
	var name string
	if t.isRecv(x) {
		name = t.assigned(x.Pos(), t.recv.Name(), t.recv, t.recvName)
	} else {
		v := t.usedVar(x)
		name = t.assigned(x.Pos(), v.Name(), v, t.name(v))
	}
	return &Assign{Targets: []string{name}, Values: []Expr{withField(root, fields, v, at)}, At: at}
}

// withField is the struct x with the field at idx, a field of a field and
// so on, v.
func withField(x Expr, idx []int, v Expr, at Pos) Expr {
	if len(idx) == 0 {
		return v
	}
	ty := x.Type()
	fields := make([]Expr, len(ty.Fields))
	for i, f := range ty.Fields {
		sel := &Select{X: x, Field: i, T: f.Type, At: at}
		if i == idx[0] {
			fields[i] = withField(sel, idx[1:], v, at)
			continue
		}
		fields[i] = sel
	}
	return &Composite{Fields: fields, T: ty, At: at}
}

// recvUses refuses a method read as writing what its receiver points at
// where the receiver is used but as *r or r.F: anything else, such as
// passing the receiver on, or calling a method of it, would share what it
// points at with what the method does not write.
func (t *fn) recvUses() {
	var stack []ast.Node
	ast.Inspect(t.decl.Body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if id, ok := n.(*ast.Ident); ok && t.p.info.Uses[id] == t.recv {
			ok := false
			switch p := stack[len(stack)-1].(type) {
			case *ast.StarExpr:
				ok = p.X == id
			case *ast.SelectorExpr:
				sel, found := t.p.info.Selections[p]
				ok = p.X == id && found && sel.Kind() == types.FieldVal
			}
			if !ok {
				t.reject(id.Pos(), "the receiver of %s is used but as *%s or %s.F, which is not read: what it points at would be shared", t.f.Qualified, id.Name, id.Name)
			}
		}
		stack = append(stack, n)
		return true
	})
}

// typePackages adds to out the packages of the named types t is built from:
// t itself, and what it is a pointer, slice, array, map or channel of, or a
// function or struct made of.
func typePackages(t types.Type, out []*types.Package) []*types.Package {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		out = append(out, t.Obj().Pkg())
		for arg := range t.TypeArgs().Types() {
			out = typePackages(arg, out)
		}
	case *types.Pointer:
		out = typePackages(t.Elem(), out)
	case *types.Slice:
		out = typePackages(t.Elem(), out)
	case *types.Array:
		out = typePackages(t.Elem(), out)
	case *types.Chan:
		out = typePackages(t.Elem(), out)
	case *types.Map:
		out = typePackages(t.Elem(), typePackages(t.Key(), out))
	case *types.Signature:
		for v := range t.Params().Variables() {
			out = typePackages(v.Type(), out)
		}
		for v := range t.Results().Variables() {
			out = typePackages(v.Type(), out)
		}
	case *types.Struct:
		for f := range t.Fields() {
			out = typePackages(f.Type(), out)
		}
	}
	return out
}

// importsOf lists the import paths of the packages other than p whose names
// decl uses, in its signature or its body, and of the types the aliases it
// uses stand for, sorted. A constant is not one: it
// is read as its value, whether it is named where it is declared or through a
// constant of p, and nothing of its package is run.
func importsOf(p *pkgData, decl *ast.FuncDecl) []string {
	var out []string
	ast.Inspect(decl, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		obj := p.info.Uses[id]
		if obj == nil || obj.Pkg() == nil {
			return true
		}
		if _, isConst := obj.(*types.Const); isConst {
			return true
		}
		add := func(pkg *types.Package) {
			if pkg != nil && pkg != p.types && !slices.Contains(out, pkg.Path()) {
				out = append(out, pkg.Path())
			}
		}
		add(obj.Pkg())
		// An alias, of p's or another package's, names the types it stands
		// for, which may be of packages that are named nowhere else.
		if tn, isType := obj.(*types.TypeName); isType && tn.IsAlias() {
			for _, pkg := range typePackages(tn.Type(), nil) {
				add(pkg)
			}
		}
		return true
	})
	slices.Sort(out)
	return out
}
