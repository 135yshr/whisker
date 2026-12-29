package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
)

// A table is a package variable that is read as its value: it is declared at
// the top level of a package of the module with a value written out of
// constants alone,
//
//	var units = map[string]int{"kb": 1000, "mb": 1000000}
//
// and nothing in the module writes it or shares it with what could. It is then
// the same from the start of a run to its end, and a use of it is a use of
// what is written.
//
// Whether something could write it is told from every use of it, in its own
// package and, of an exported one, in every package of the module (see
// tableUses). A use is taken only where it is known to be a read:
//
//   - of a value that holds no reference (a number, a bool, a string, a
//     struct or an array of those): any use of it as a value, which copies it,
//     but not an assignment to it, its address, the call of a method with a
//     pointer receiver, or a slice of an array;
//   - of one that holds a reference (a slice, a map, a pointer, or what holds
//     one): an index, a field or what it points at, which is looked at in
//     turn, len, a comparison with nil, a range, the declaration of a variable
//     that holds it, a copy or an append from it of elements that hold none,
//     or a call of a function of the module it is handed to;
//     the variable a range or a declaration makes of it, and the parameter it
//     is handed to, are used only so in turn.
//
// Anything else may keep it or write it, and refuses the variable: so does a
// use that is only not recognized.
//
// The linker writes a string variable given to it (go build -ldflags -X), so a
// variable of type string is not a table.
//
// An exported variable is named by what imports its package too, a Whisker
// program among it, whose uses are not looked at. It is a table only where
// nothing can be reached through it to write: its type holds, all the way down,
// no slice, map, pointer, interface, func or chan, and no named type in it has a
// method with a pointer receiver (see writableThrough). What is had of it is
// then a copy.

// maxTable is the most constants a table holds in all, its zero values among
// them.
const maxTable = 1024

// Table is a package variable read as what is written for it (see table.go).
type Table struct {
	// Pkg is the import path of its package, Name its name, and Qualified how
	// a message names it.
	Pkg, Name, Qualified string
	At                   Pos
	// Value is what is written: a Composite, or a Ref of one, of constants all
	// the way down. It is shared by every use.
	Value Expr
}

// TableRef is a use of a table that is a composite value: its Value. One that
// is a number or a bool is read as the constant it is.
type TableRef struct {
	Table *Table
	T     Type
	At    Pos
}

// Type implements Expr.
func (e *TableRef) Type() Type { return e.T }

// Pos implements Expr.
func (e *TableRef) Pos() Pos { return e.At }

type tableResult struct {
	t   *Table
	why string
	at  Pos
}

// notTable starts what is said of a package variable that is neither a
// sentinel error nor a table.
const notTable = "a package variable is not read, but for a sentinel error (var ErrX = errors.New(\"...\")) or a value written out of constants that nothing in the module writes: "

// tableRef reads the package variable v of p as a table.
func (t *fn) tableRef(pos token.Pos, p *pkgData, v *types.Var) Expr {
	res := t.r.table(p, v)
	if res.t == nil {
		t.reject(pos, "%s", res.why)
	}
	t.f.Hard = true
	if !slices.Contains(t.f.Tables, res.t) {
		t.f.Tables = append(t.f.Tables, res.t)
	}
	if l, ok := res.t.Value.(*Lit); ok {
		c := *l
		c.At = t.pos(pos)
		return &c
	}
	return &TableRef{Table: res.t, T: res.t.Value.Type(), At: t.pos(pos)}
}

// table reads v, a package variable of p, as a table, once.
func (r *Reader) table(p *pkgData, v *types.Var) tableResult {
	if res, ok := r.tables[v]; ok {
		return res
	}
	res := r.readTable(p, v)
	r.tables[v] = res
	return res
}

func (r *Reader) readTable(p *pkgData, v *types.Var) tableResult {
	at := r.display(v.Pos())
	refuse := func(format string, args ...any) tableResult {
		return tableResult{why: notTable + fmt.Sprintf(format, args...), at: at}
	}
	if b, ok := v.Type().Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		return refuse("%s is a string, which the linker may be told to set (-ldflags -X): declare it a const", v.Name())
	}
	e := valueOf(p, v)
	if e == nil {
		return refuse("%s is declared without a value of its own", v.Name())
	}
	if bad := notConstant(p.info, e); bad != nil {
		return refuse("the value of %s is not made of constants alone (%s)", v.Name(), r.display(bad.Pos()))
	}
	// Counted from the syntax and the types, before the value is built: the
	// zero values of a few constants can be more than memory holds.
	if writtenCells(p.info, e, v.Type(), maxTable) > maxTable {
		return refuse("%s holds more than %d constants, counting the zero values", v.Name(), maxTable)
	}
	if where, why := r.tableUses(p, v); why != "" {
		return refuse("%s %s at %s", v.Name(), why, where)
	}
	if v.Exported() {
		if through := writableThrough(v.Type(), map[*types.Named]bool{}); through != "" {
			return refuse("%s is exported and %s, through which what imports it can change it: unexport it", v.Name(), through)
		}
	}
	value, rej := r.tableValue(p, v, e)
	if rej != nil {
		return refuse("the value of %s is not read (%s): %s", v.Name(), rej.At, rej.Reason)
	}
	return tableResult{t: &Table{
		Pkg: p.types.Path(), Name: v.Name(), Qualified: p.types.Name() + "." + v.Name(), At: at, Value: value,
	}}
}

// valueOf is what the declaration of v, a package variable of p, gives it, or
// nil where it gives none or the results of one call.
func valueOf(p *pkgData, v *types.Var) ast.Expr {
	for _, f := range p.files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if p.info.Defs[n] == v && len(vs.Values) == len(vs.Names) {
						return vs.Values[i]
					}
				}
			}
		}
	}
	return nil
}

// notConstant is the first expression in e that is neither a constant, nil, nor
// a composite literal, or the address of one, of those; nil where there is
// none.
func notConstant(info *types.Info, e ast.Expr) ast.Expr {
	e = ast.Unparen(e)
	if tv, ok := info.Types[e]; ok && tv.Value != nil || isNil(info, e) {
		return nil
	}
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		if lit, ok := ast.Unparen(u.X).(*ast.CompositeLit); ok {
			return notConstant(info, lit)
		}
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return e
	}
	_, isStruct := pointee(info.TypeOf(lit)).Underlying().(*types.Struct)
	for _, el := range lit.Elts {
		if kv, isKV := el.(*ast.KeyValueExpr); isKV {
			if !isStruct {
				if bad := notConstant(info, kv.Key); bad != nil {
					return bad
				}
			}
			el = kv.Value
		}
		if bad := notConstant(info, el); bad != nil {
			return bad
		}
	}
	return nil
}

// pointee is what t points at where it is a pointer, and t otherwise: go/types
// gives a literal whose &T is left out, as in []*T{{}}, the pointer type.
func pointee(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// writtenCells counts the constants that e, made of constants alone (see
// notConstant) and put where a value of the type t goes, is read as, its zero
// values among them: each element, field and key of a value written out, and of
// those not written. It counts as far as one past most, and builds nothing.
func writtenCells(info *types.Info, e ast.Expr, t types.Type, most int) int {
	e = ast.Unparen(e)
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = ast.Unparen(u.X)
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		// A constant or nil.
		return 1
	}
	if isTime(pointee(t)) {
		return 1
	}
	n := 0
	switch u := pointee(t).Underlying().(type) {
	case *types.Struct:
		written := make([]bool, u.NumFields())
		for i, el := range lit.Elts {
			at := i
			if kv, isKV := el.(*ast.KeyValueExpr); isKV {
				key, _ := kv.Key.(*ast.Ident)
				for j := range u.NumFields() {
					if key != nil && u.Field(j).Name() == key.Name {
						at = j
					}
				}
				el = kv.Value
			}
			if at >= len(written) || n > most {
				break
			}
			written[at] = true
			n += writtenCells(info, el, u.Field(at).Type(), most)
		}
		for i := range written {
			if !written[i] && n <= most {
				n += zeroCells(u.Field(i).Type(), most)
			}
		}
	case *types.Map:
		for _, el := range lit.Elts {
			if kv, isKV := el.(*ast.KeyValueExpr); isKV && n <= most {
				n += 1 + writtenCells(info, kv.Value, u.Elem(), most)
			}
		}
	case *types.Slice, *types.Array:
		var elem types.Type
		var length int64
		if a, ok := u.(*types.Array); ok {
			elem, length = a.Elem(), a.Len()
		} else {
			elem = u.(*types.Slice).Elem()
		}
		next, written := int64(0), int64(0)
		for _, el := range lit.Elts {
			if kv, isKV := el.(*ast.KeyValueExpr); isKV {
				i, ok := constant.Int64Val(constant.ToInt(info.Types[kv.Key].Value))
				if !ok || i < 0 || i >= int64(most) {
					return most + 1
				}
				next, el = i, kv.Value
			}
			if n > most {
				break
			}
			n += writtenCells(info, el, elem, most)
			next++
			written++
			length = max(length, next)
		}
		if gap := length - written; gap > 0 && n <= most {
			per := zeroCells(elem, most)
			if gap > int64(most/per) {
				return most + 1
			}
			n += int(gap) * per
		}
	}
	return min(max(n, 1), most+1)
}

// zeroCells counts the constants of the zero value of t, as writtenCells does.
func zeroCells(t types.Type, most int) int {
	if isTime(t) {
		return 1
	}
	switch u := t.Underlying().(type) {
	case *types.Array:
		if u.Len() == 0 {
			return 1
		}
		per := zeroCells(u.Elem(), most)
		if u.Len() > int64(most/per) {
			return most + 1
		}
		return int(u.Len()) * per
	case *types.Struct:
		n := 0
		for f := range u.Fields() {
			if n > most {
				break
			}
			n += zeroCells(f.Type(), most)
		}
		return min(max(n, 1), most+1)
	}
	return 1
}

// isTime reports whether t is time.Time, whose zero is one value.
func isTime(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Time"
}

// writableThrough says what a value of the type t holds through which it could
// be changed by what is handed it or names it, to follow "x is exported and",
// or "" where there is nothing: a copy of it is then a value of its own.
func writableThrough(t types.Type, seen map[*types.Named]bool) string {
	t = types.Unalias(t)
	if n, ok := t.(*types.Named); ok {
		if seen[n] {
			return ""
		}
		seen[n] = true
		for m := range n.Methods() {
			if _, byPointer := m.Signature().Recv().Type().(*types.Pointer); byPointer {
				return "holds a " + n.Obj().Name() + ", which has a method with a pointer receiver"
			}
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Kind() != types.UnsafePointer {
			return ""
		}
		return "holds an unsafe.Pointer"
	case *types.Array:
		return writableThrough(u.Elem(), seen)
	case *types.Struct:
		for f := range u.Fields() {
			if through := writableThrough(f.Type(), seen); through != "" {
				return through
			}
		}
		return ""
	case *types.Slice:
		return "holds a slice"
	case *types.Map:
		return "holds a map"
	case *types.Pointer:
		return "holds a pointer"
	case *types.Interface:
		return "holds an interface"
	case *types.Signature:
		return "holds a func"
	case *types.Chan:
		return "holds a chan"
	}
	return "holds what is not known to be copied"
}

// tableValue reads e, made of constants alone (see notConstant), the value of
// v.
func (r *Reader) tableValue(p *pkgData, v *types.Var, e ast.Expr) (value Expr, rej *Rejection) {
	t := &fn{r: r, p: p, f: &Func{Qualified: p.types.Name() + "." + v.Name()}}
	defer func() {
		if x := recover(); x != nil {
			s, ok := x.(stop)
			if !ok {
				panic(x)
			}
			value, rej = nil, s.rej
		}
	}()
	return t.valueFor(e, t.convert(e.Pos(), v.Type())), nil
}

// tableUse walks what is made of a table, or of what it holds: the variables
// that hold some of it, each looked at once.
type tableUse struct {
	r    *Reader
	seen map[*types.Var]bool
	// left are the variables still to look at, with their packages.
	left []heldVar
}

type heldVar struct {
	p *pkgData
	v *types.Var
}

// tableUses looks at every use of v, a package variable of p, in the module,
// and answers where one is not known to be a read, and what it is; "" where
// every one is.
func (r *Reader) tableUses(p *pkgData, v *types.Var) (where, why string) {
	u := &tableUse{r: r, seen: map[*types.Var]bool{}}
	if at, why := u.within(p, v); why != "" {
		return r.display(at).String(), why
	}
	if v.Exported() {
		users, err := r.users(p, v)
		if err != nil {
			return p.types.Path(), "may be written where it is not seen (" + err.Error() + "), it is said"
		}
		for _, o := range users {
			if at, why := u.within(o, v); why != "" {
				return r.display(at).String(), why
			}
		}
	}
	for len(u.left) > 0 {
		h := u.left[len(u.left)-1]
		u.left = u.left[:len(u.left)-1]
		if at, why := u.within(h.p, h.v); why != "" {
			return r.display(at).String(), fmt.Sprintf("is held by %s, which %s", h.v.Name(), why)
		}
	}
	return "", ""
}

// users are the packages of the module, but p, that import p and write the
// name of v, an exported variable of it, checked.
func (r *Reader) users(p *pkgData, v *types.Var) ([]*pkgData, error) {
	if err := r.list(v.Name()); err != nil {
		return nil, err
	}
	var out []*pkgData
	for _, other := range r.listed.paths {
		if other == p.types.Path() {
			continue
		}
		files, _, err := r.parseOnly(other)
		if err != nil {
			return nil, fmt.Errorf("the package %s cannot be read: %w", other, err)
		}
		if !slices.ContainsFunc(files, func(f *ast.File) bool {
			locals, dot := importedAs(f, p.types.Path(), p.types.Name())
			return (dot || len(locals) > 0) && names(f, v.Name())
		}) {
			continue
		}
		o := r.pkg(other)
		if o.err != nil {
			return nil, fmt.Errorf("the package %s cannot be read: %w", other, o.err)
		}
		out = append(out, o)
	}
	return out, nil
}

// names reports whether the file writes name somewhere.
func names(f *ast.File, name string) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// within looks at every use of v in p.
func (u *tableUse) within(p *pkgData, v *types.Var) (at token.Pos, why string) {
	for _, f := range p.files {
		if v.Pkg() == p.types && !isPackageVar(v) && (v.Pos() < f.FileStart || v.Pos() >= f.FileEnd) {
			continue
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if why != "" {
				return false
			}
			stack = append(stack, n)
			if id, ok := n.(*ast.Ident); ok && p.info.Uses[id] == v {
				if w := u.use(p, v, stack); w != "" {
					at, why = id.Pos(), w
				}
			}
			return true
		})
		if why != "" {
			return at, why
		}
	}
	return token.NoPos, ""
}

// isPackageVar reports whether v is declared at the top level of its package.
func isPackageVar(v *types.Var) bool { return v.Pkg() != nil && v.Parent() == v.Pkg().Scope() }

// use says what the use of v that ends stack, the nodes from the file down to
// its name, is where it is not known to be a read, and "" where it is.
func (u *tableUse) use(p *pkgData, v *types.Var, stack []ast.Node) string {
	const written, shared = "is written", "is used other than to be read"
	i := len(stack) - 1
	x := stack[i].(ast.Expr)
	if s, ok := stack[i-1].(*ast.SelectorExpr); ok && s.Sel == x {
		// lib.Table.
		i--
		x = s
	}
	whole := true
	for ; ; i-- {
		ty := p.info.TypeOf(x)
		if ty == nil || i == 0 {
			return shared
		}
		switch q := stack[i-1].(type) {
		case *ast.ParenExpr:
			x = q
			continue
		case *ast.StarExpr:
			x, whole = q, false
			continue
		case *ast.IndexExpr:
			if q.X == x {
				x, whole = q, false
				continue
			}
		case *ast.SelectorExpr:
			sel, ok := p.info.Selections[q]
			if !ok {
				return shared
			}
			if sel.Kind() == types.FieldVal {
				x, whole = q, false
				continue
			}
			return u.method(ty, sel, stack[:i])
		case *ast.UnaryExpr:
			if q.Op == token.AND {
				return "has its address taken"
			}
		case *ast.SliceExpr:
			if q.X == x && !isStringType(ty) {
				return "is sliced"
			}
		case *ast.IncDecStmt:
			return written
		case *ast.AssignStmt:
			for j, l := range q.Lhs {
				if l == x {
					// A variable that holds some of the table may be given
					// something else, which writes the variable alone.
					if whole && !isPackageVar(v) {
						return ""
					}
					return written
				}
				// v, ok := m[k] gives v some of the table, and ok none.
				if len(q.Lhs) == len(q.Rhs) && q.Rhs[j] == x && !refFree(ty) || j == 0 && isTuple(ty) && !refFree(ty) {
					return u.holds(p, l)
				}
			}
		case *ast.ValueSpec:
			if !refFree(ty) {
				for j, e := range q.Values {
					if e == x && (len(q.Values) == len(q.Names) || isTuple(ty)) {
						return u.holds(p, q.Names[j])
					}
				}
			}
		case *ast.RangeStmt:
			if q.X != x {
				return written
			}
			return u.ranged(p, q, ty)
		case *ast.CallExpr:
			if q.Fun == x {
				return shared
			}
			if id, ok := ast.Unparen(q.Fun).(*ast.Ident); ok {
				if b, ok := p.info.Uses[id].(*types.Builtin); ok && readsArg(b.Name(), q, x, ty) {
					return ""
				}
			}
			if !refFree(ty) {
				return u.handed(p, q, x)
			}
		case *ast.BinaryExpr:
			if (q.Op == token.EQL || q.Op == token.NEQ) && (isNil(p.info, q.X) || isNil(p.info, q.Y)) {
				return ""
			}
		}
		// A value that holds no reference is copied by any other use.
		if refFree(ty) {
			return ""
		}
		return shared
	}
}

// readsArg reports whether the builtin name, called as call, only reads its
// argument x, of the type ty: len and cap, and copy and append where x is what
// they copy from, of elements that hold no reference.
func readsArg(name string, call *ast.CallExpr, x ast.Expr, ty types.Type) bool {
	switch name {
	case "len", "cap":
		return true
	case "copy":
		if call.Args[0] == x {
			return false
		}
	case "append":
		if call.Args[0] == x || !call.Ellipsis.IsValid() {
			return false
		}
	default:
		return false
	}
	s, ok := ty.Underlying().(*types.Slice)
	return ok && refFree(s.Elem())
}

// holds is a use that gives some of the table, which holds a reference, to the
// variable l: one declared there, whose own uses are looked at in turn.
func (u *tableUse) holds(p *pkgData, l ast.Expr) string {
	id, ok := l.(*ast.Ident)
	if !ok {
		return "is given to something that is not a variable"
	}
	if id.Name == "_" {
		return ""
	}
	v, ok := p.info.Defs[id].(*types.Var)
	if !ok || isPackageVar(v) {
		return "is given to " + id.Name + ", which is not declared there in a function"
	}
	u.hold(p, v)
	return ""
}

func (u *tableUse) hold(p *pkgData, v *types.Var) {
	if !u.seen[v] {
		u.seen[v] = true
		u.left = append(u.left, heldVar{p, v})
	}
}

// ranged is a use of a value of the type ty as what the range q ranges over.
func (u *tableUse) ranged(p *pkgData, q *ast.RangeStmt, ty types.Type) string {
	var key, elem types.Type
	under := ty.Underlying()
	if ptr, ok := under.(*types.Pointer); ok {
		under = ptr.Elem().Underlying()
	}
	switch c := under.(type) {
	case *types.Slice:
		elem = c.Elem()
	case *types.Array:
		elem = c.Elem()
	case *types.Map:
		key, elem = c.Key(), c.Elem()
	case *types.Basic:
		// An integer or a string.
		return ""
	default:
		return "is used other than to be read"
	}
	for _, g := range []struct {
		to ast.Expr
		ty types.Type
	}{{q.Key, key}, {q.Value, elem}} {
		if g.to == nil || g.ty == nil || refFree(g.ty) {
			continue
		}
		if why := u.holds(p, g.to); why != "" {
			return why
		}
	}
	return ""
}

// method is a use of a value of the type ty as what sel, a method of it, is
// selected on; stack ends in the selector.
func (u *tableUse) method(ty types.Type, sel *types.Selection, stack []ast.Node) string {
	const shared = "has a method called that could write it"
	fo, ok := sel.Obj().(*types.Func)
	if !ok || fo.Signature().Recv() == nil {
		return shared
	}
	_, byPointer := fo.Signature().Recv().Type().(*types.Pointer)
	if refFree(ty) {
		// The receiver is a copy, or the address of what the table holds.
		if byPointer {
			return shared
		}
		return ""
	}
	_, isPointer := ty.Underlying().(*types.Pointer)
	if len(sel.Index()) != 1 || byPointer && !isPointer {
		return shared
	}
	call, ok := stack[len(stack)-2].(*ast.CallExpr)
	if !ok || call.Fun != stack[len(stack)-1] {
		return shared
	}
	return u.given(fo, fo.Signature().Recv())
}

// handed is a use of x, which holds a reference, as an argument of call: it
// has to be handed to a function of the module that only reads it.
func (u *tableUse) handed(p *pkgData, call *ast.CallExpr, x ast.Expr) string {
	const elsewhere = "is handed to what is not a function of the module"
	var fo *types.Func
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		fo, _ = p.info.Uses[f].(*types.Func)
	case *ast.SelectorExpr:
		if sel, ok := p.info.Selections[f]; ok && sel.Kind() == types.MethodExpr {
			// (*T).M(x, a) takes the receiver first, so its arguments are not
			// those of the parameters of M.
			return "is handed to " + sel.Obj().Name() + ", called as a method expression"
		}
		fo, _ = p.info.Uses[f.Sel].(*types.Func)
	}
	if fo == nil {
		return elsewhere
	}
	if fo.Pkg() == nil || !u.r.InModule(fo.Pkg().Path()) {
		return "is handed to " + fo.Name() + ", which is not a function of the module"
	}
	params := fo.Signature().Params()
	for i, a := range call.Args {
		if a != x {
			continue
		}
		if fo.Signature().Variadic() && i >= params.Len()-1 || i >= params.Len() {
			return "is handed to " + fo.Name() + " among arguments it takes any number of"
		}
		return u.given(fo, params.At(i))
	}
	return elsewhere
}

// given is what the function fo, handed some of the table as its parameter or
// receiver v, is told to be: one of the module, whose body is read for the
// uses of v.
func (u *tableUse) given(fo *types.Func, v *types.Var) string {
	if fo.Pkg() == nil || !u.r.InModule(fo.Pkg().Path()) {
		return "is handed to " + fo.Name() + ", which is not a function of the module"
	}
	if recv := fo.Signature().Recv(); recv != nil && types.IsInterface(recv.Type()) {
		return "is handed to a method of an interface"
	}
	if fo.Origin() != fo || fo.Signature().TypeParams().Len() > 0 || fo.Signature().RecvTypeParams().Len() > 0 {
		return "is handed to " + fo.Name() + ", which is generic"
	}
	p := u.r.pkg(fo.Pkg().Path())
	if p.err != nil {
		return "is handed to " + fo.Name() + ", whose package cannot be read"
	}
	for _, d := range p.decls {
		if p.info.Defs[d.Name] != fo {
			continue
		}
		if d.Body == nil {
			break
		}
		u.hold(p, v)
		return ""
	}
	return "is handed to " + fo.Name() + ", whose body is not known"
}

// refFree reports whether a value of the type t holds no reference to memory
// something else may hold too: copied, it is a value of its own. A string is
// one, as nothing writes its bytes.
func refFree(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() != types.UnsafePointer && u.Kind() != types.UntypedNil && u.Kind() != types.Invalid
	case *types.Array:
		return refFree(u.Elem())
	case *types.Tuple:
		for v := range u.Variables() {
			if !refFree(v.Type()) {
				return false
			}
		}
		return true
	case *types.Struct:
		for f := range u.Fields() {
			if !refFree(f.Type()) {
				return false
			}
		}
		return true
	}
	return false
}

// isTuple reports whether t is what v, ok := m[k] gives.
func isTuple(t types.Type) bool {
	_, ok := t.(*types.Tuple)
	return ok
}

func isStringType(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}
