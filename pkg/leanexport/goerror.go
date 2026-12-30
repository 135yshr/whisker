package leanexport

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go error that goreader reads is nil or one of the module's sentinel
// errors (goreader.Sentinel): the Go the reader reads makes no error of its
// own and wraps none. It is written as Whisker.GoError, an inductive of nil
// and of each sentinel error the functions written can return or the program
// names, under its name in Go (password.ErrInvalidLength), declared after the
// namespace. == and != of two Go errors compare the constructors, as
// errors.Is compares two errors none of which wraps another.
//
// A Go function of several results gives their product (A × B), and a
// return gives the tuple of its values. A Whisker call of one is what the
// bridge makes of it: a tuple of the results, or, where the last one is an
// error, Ok of the other where the error is nil and Err of the error where it
// is not, as verify reads it. An error alone is Ok of () where it is nil, and
// for a method Ok of its receiver, as the bridge makes it.
//
// A method of a struct of the module is a definition that takes the receiver
// as its first parameter, named as Go names it (password.Password.String),
// inside the namespace of the structure.

// sentinelCtor is a constructor of GoError: the sentinel's key, its import
// path and name, the constructor's name, and the sentinel's message.
type sentinelCtor struct {
	key, name, message string
}

// goErrorDecl declares GoError, named goErrorName, inside the file's
// namespace.
func (e *exporter) goErrorDecl(made, parsed bool) string {
	var b strings.Builder
	b.WriteString("-- A Go error: nil, or a sentinel error of the module, which is the same only as itself.\n")
	b.WriteString("inductive " + e.goErrorName + " where\n")
	b.WriteString("  | nil\n")
	if made {
		fmt.Fprintf(&b, "  | %s (message : %s) -- errors.New of a message a function makes: no sentinel error\n", madeCtor, e.bytes)
	}
	if parsed {
		fmt.Fprintf(&b, "  | %s (range : Bool) (message : %s) -- strconv's *NumError, which wraps ErrRange or else ErrSyntax\n", parseCtor, e.bytes)
	}
	for _, s := range e.sentinels {
		fmt.Fprintf(&b, "  | %s -- errors.New(%s)\n", s.name, strconv.Quote(s.message))
	}
	b.WriteString("  deriving Repr, Inhabited, DecidableEq\n")
	return b.String()
}

// sentinelTerm answers the constructor of GoError of a sentinel error, the
// variable goName of the package pkgName at path, and makes it one once.
func (e *exporter) sentinelTerm(pkgName, path, goName, message string) (string, *unsupported) {
	key := path + "." + goName
	for _, s := range e.sentinels {
		if s.key == key {
			return e.goError + "." + s.name, nil
		}
	}
	full, why := e.goName(pkgName, path, goName)
	if why != "" {
		return "", unsup("%s", why)
	}
	e.sentinels = append(e.sentinels, sentinelCtor{key: key, name: full, message: message})
	return e.goError + "." + full, nil
}

// goSentinel answers the constructor of a sentinel error a Go function names.
func (e *exporter) goSentinel(s *goreader.Sentinel) (string, *unsupported) {
	pkg, _, _ := strings.Cut(s.Qualified, ".")
	return e.sentinelTerm(pkg, s.Pkg, s.Name, s.Message)
}

// holdsGoError reports whether x, a term of the type typ, is a value that may
// hold a Go error.
func (t *fnTranslator) holdsGoError(x ast.Expr, typ string) bool {
	if strings.Contains(typ, t.e.goError) {
		return true
	}
	ty := t.e.info.ExprTypes[x]
	if ty == nil {
		return false
	}
	lean, why := t.e.leanType(ty)
	return why == "" && strings.Contains(lean, t.e.goError)
}

// errorFree reports whether no value of x, a term of the type typ, holds a Go
// error: compared with it, no two errors are. A constructor, a list or a tuple
// holds what its parts do, so that None, [] and Ok(n) of an Int hold none
// whatever their type says of the other variants; anything else holds what
// mayHoldGoError says of it.
func (t *fnTranslator) errorFree(x ast.Expr, typ string) bool {
	all := func(xs []ast.Expr) bool {
		return !slices.ContainsFunc(xs, func(x ast.Expr) bool { return !t.errorFree(x, "") })
	}
	switch x := x.(type) {
	case *ast.Ident:
		if t.e.info.VariantRefs[x] {
			return true
		}
	case *ast.ListLit:
		return all(x.Items)
	case *ast.TupleLit:
		return all(x.Elems)
	case *ast.CallExpr:
		if id, ok := x.Fn.(*ast.Ident); ok && !t.e.info.FuncRefs[id] && !t.e.info.TakenByBinding[id] {
			if _, _, isCtor := t.e.ctorOf(id.Name); isCtor {
				return all(x.Args)
			}
		}
	}
	return !t.mayHoldGoError(x, typ)
}

// mayHoldGoError reports whether x, a term of the type typ, may hold a Go
// error: by its own type, or by that of anything it is made of. The checker's
// type of an `if` or a match may be of one branch alone, as Result[Unit,
// String] is of `if c { Err("s") } else { lib.f() }`, whose other branch holds
// a Go error, and what is taken out of such a value has a type that is not
// known in full. So what has no such type may hold one, unless its parts are
// written out, each of which is asked in turn. What gives a number or a Bool
// holds none.
func (t *fnTranslator) mayHoldGoError(x ast.Expr, typ string) bool {
	// Nothing read here is a type the file uses.
	using := t.e.using
	t.e.using = nil
	defer func() { t.e.using = using }()
	if t.holdsGoError(x, typ) {
		return true
	}
	skip := map[ast.Node]bool{}
	under := func(n ast.Node) {
		for u := range ast.Preorder(n) {
			skip[u] = true
		}
	}
	for n := range ast.Preorder(x) {
		y, ok := n.(ast.Expr)
		if !ok || skip[n] {
			continue
		}
		// What is called gives what the call does, which is asked itself.
		if call, ok := y.(*ast.CallExpr); ok {
			under(call.Fn)
		}
		ty := t.e.info.ExprTypes[y]
		switch types.Unwrap(ty).(type) {
		case types.IntType, types.UIntType, types.BoolType, types.FloatType, types.RuneType:
			under(n)
			continue
		}
		var vt string
		if id, ok := y.(*ast.Ident); ok {
			vt = t.vars[id.Name]
		}
		if t.holdsGoError(y, vt) || !t.madeOfParts(y) && !knownInFull(ty) {
			return true
		}
	}
	return false
}

// madeOfParts reports whether what x gives is what the expressions inside it
// give, so that its own type says nothing they do not.
func (t *fnTranslator) madeOfParts(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.IntLit, *ast.UIntLit, *ast.RuneLit, *ast.FloatLit, *ast.StringLit, *ast.BoolLit, *ast.UnitLit,
		*ast.UnaryExpr, *ast.BinaryExpr, *ast.ListLit, *ast.TupleLit, *ast.IfStmt, *ast.MatchExpr, *ast.BlockExpr:
		return true
	case *ast.Ident:
		return t.e.info.VariantRefs[x]
	case *ast.CallExpr:
		if id, ok := x.Fn.(*ast.Ident); ok && !t.e.info.FuncRefs[id] && !t.e.info.TakenByBinding[id] {
			_, _, isCtor := t.e.ctorOf(id.Name)
			return isCtor
		}
	}
	return false
}

// knownInFull reports whether ty says of every part of a value what it is.
func knownInFull(ty types.Type) bool {
	all := func(ts []types.Type) bool {
		return !slices.ContainsFunc(ts, func(t types.Type) bool { return !knownInFull(t) })
	}
	switch tt := types.Unwrap(ty).(type) {
	case nil, types.AnyType, types.TypeVar, *types.TypeVar:
		return false
	case types.ListType:
		return knownInFull(tt.Elem)
	case types.MapType:
		return knownInFull(tt.Val)
	case types.TupleType:
		return all(tt.Elems)
	case types.StructType:
		return all(tt.Args)
	case types.SumType:
		return all(tt.Args)
	}
	return true
}

// errorsCompared says why a comparison of x with y, the terms of the types xt
// and yt, is not written: each may hold a Go error. It is nil where one of
// them holds none.
func (t *fnTranslator) errorsCompared(of, x ast.Expr, xt string, y ast.Expr, yt string) *unsupported {
	if t.errorFree(x, xt) || t.errorFree(y, yt) {
		return nil
	}
	return unsup("%s compares two values that may each hold a Go error: the program compares their messages, where the file's GoError tells the errors apart", shown(of))
}

// errorIs writes x == pkg.errX or x != pkg.errX of a Go error held from a Go
// call (see checker.TypeInfo.GoErrorIs): the two constructors of GoError
// compared, as the Go the reader reads wraps no error.
func (t *fnTranslator) errorIs(e *ast.BinaryExpr, parent int) (term, typ string, bad *unsupported) {
	var sides [2]string
	for i, x := range []ast.Expr{e.Left, e.Right} {
		s, err := t.goErrorOf(x)
		if err != nil {
			return "", "", err
		}
		sides[i] = s
	}
	op := "=="
	if e.Op == token.NEQ {
		op = "!="
	}
	out := sides[0] + " " + op + " " + sides[1]
	for i := range sides {
		ranged, wraps := t.e.wrappedBy(sides[i])
		if !wraps {
			continue
		}
		other := sides[1-i]
		out = fmt.Sprintf("(match %s with | %s.%s %t _ => true | _ => %s == %s)", other, t.e.goError, parseCtor, ranged, other, sides[i])
		if e.Op == token.NEQ {
			out = "(!" + out + ")"
		}
		return out, "Bool", nil
	}
	if parent > binPrec(e.Op) {
		out = "(" + out + ")"
	}
	return out, "Bool", nil
}

// goErrorOf writes a side of errorIs: a sentinel error, or a Go error held
// from a Go call.
func (t *fnTranslator) goErrorOf(x ast.Expr) (string, *unsupported) {
	if m, ok := x.(*ast.MemberExpr); ok {
		if s, isSentinel := t.e.info.GoSentinels[m]; isSentinel {
			return t.e.programSentinel(s)
		}
	}
	if !types.IsHeldError(t.e.info.ExprTypes[x]) {
		return "", unsup("%s is compared with a sentinel error, and is not a Go error held from a Go call, which is not written yet", shown(x))
	}
	t.heldError = true
	s, _, err := t.expr(x, precAtom)
	t.heldError = false
	return s, err
}

// programSentinel answers the constructor of a sentinel error the program
// names: of a package of the Go functions written, as a Go error held from
// one of them is.
func (e *exporter) programSentinel(m types.GoMember) (string, *unsupported) {
	for pkg, path := range e.goPkgNames {
		if path == m.Path {
			// Another name of an error of the standard library's is that
			// error, as the Go functions written name it.
			if m.SentinelPkg != "" {
				return e.sentinelTerm(m.SentinelPkgName, m.SentinelPkg, m.SentinelName, m.Message)
			}
			return e.sentinelTerm(pkg, path, m.Name, m.Message)
		}
	}
	return "", unsup("the sentinel error %s is of the Go package %s, none of whose functions is written here", m.Name, m.Path)
}

// heldErrorUse says why a Go error held from Go, or a sentinel error, used
// other than compared with a sentinel is not written: the program reads it as
// its message there.
func heldErrorUse(shown string) *unsupported {
	return unsup("the Go error %s is read as its message, which is not written yet: a Go error is written only where it is compared with a sentinel error (== or !=)", shown)
}

// goResults is the Lean type of what a Go function gives: its one result, or
// the product of its results.
func (e *exporter) goResults(ts []goreader.Type) (string, *unsupported) {
	parts := make([]string, len(ts))
	for i, rt := range ts {
		lt, err := e.goType(rt)
		if err != nil {
			return "", err
		}
		parts[i] = lt
	}
	return strings.Join(parts, " × "), nil
}

// fromGoResults writes what the Go function f gives, x, as the Whisker value
// of the type w the bridge makes of it: its one result as fromGo writes it;
// several as a tuple; and a value and an error as a Result, Ok of the value
// where the error is nil and Err of the error where it is not, the value read
// only where the error is nil, as the bridge reads it; an error alone is a
// Result too, Ok of () or, for a method, of its receiver. recv is the
// receiver of a method, as the Whisker value it is, and empty for a function.
func (t *fnTranslator) fromGoResults(x string, f *goreader.Func, w types.Type, recv string) (string, *unsupported) {
	rs := make([]goreader.Type, len(f.Results))
	for i, r := range f.Results {
		rs[i] = r.Type
	}
	if len(rs) > 0 && rs[len(rs)-1].Kind == goreader.Error {
		return t.fromGoFails(x, rs, w, recv)
	}
	if len(rs) == 1 {
		return t.fromGo(x, rs[0], w)
	}
	tuple, ok := types.Unwrap(w).(types.TupleType)
	if !ok || len(tuple.Elems) != len(rs) {
		return "", unsup("its %d results are not read as a tuple of them", len(rs))
	}
	names := make([]string, len(rs))
	for i := range names {
		names[i] = t.st.freshName()
	}
	convs := make([]string, len(rs))
	var err *unsupported
	pre := t.st.aside(func() {
		for i := range rs {
			if convs[i], err = t.fromGo(names[i], rs[i], tuple.Elems[i]); err != nil {
				return
			}
		}
	})
	if err != nil {
		return "", err
	}
	if len(pre) == 0 {
		same := true
		for i := range names {
			same = same && convs[i] == names[i]
		}
		if same {
			return x, nil
		}
		return fmt.Sprintf("(match %s with | (%s) => (%s))", x, strings.Join(names, ", "), strings.Join(convs, ", ")), nil
	}
	// What the bridge checks of a result is checked of the result itself,
	// held under a name, each part a projection of it.
	held := x
	if !isName(x) {
		rt, _ := t.e.goResults(rs)
		held = t.st.bind(t.st.pureName()+" "+atom(x), rt)
	}
	for i := range rs {
		if convs[i], err = t.fromGo(projection(held, i, len(rs)), rs[i], tuple.Elems[i]); err != nil {
			return "", err
		}
	}
	return "(" + strings.Join(convs, ", ") + ")", nil
}

// fromGoFails writes what a Go function whose last result is an error gives,
// x of the Go types rs, as the Result of the type w the bridge makes of it.
// A value and an error are written, and an error alone; several values and an
// error are not, as verify does not read them either.
func (t *fnTranslator) fromGoFails(x string, rs []goreader.Type, w types.Type, recv string) (string, *unsupported) {
	if len(rs) > 2 {
		return "", unsup("only a call that gives one value and an error, or an error alone, is supported")
	}
	key, args, ok := t.e.dataKey(w)
	if !ok || key != prelude.Result || len(args) != 2 {
		return "", unsup("it is not read as a Result")
	}
	rt, why := t.e.leanType(w)
	if why != "" {
		return "", unsup("%s", why)
	}
	d := t.e.dataOf(prelude.Result)
	if len(rs) == 1 {
		return t.fromGoError(x, args[0], rt, d, recv)
	}
	v, er := t.st.freshName(), t.st.freshName()
	var conv string
	var err *unsupported
	pre := t.st.aside(func() { conv, err = t.fromGo(v, rs[0], args[0]) })
	if err != nil {
		return "", err
	}
	okArm := t.e.ctorName(d, prelude.Ok) + " " + atom(conv)
	errArm := t.e.ctorName(d, prelude.Err) + " " + er
	okPat := fmt.Sprintf("(%s, %s.nil)", v, t.e.goError)
	errPat := fmt.Sprintf("(_, %s)", er)
	if len(pre) == 0 {
		return fmt.Sprintf("(match %s with | %s => %s | %s => %s : %s)", x, okPat, okArm, errPat, errArm, rt), nil
	}
	// The bridge reads the value only where the error is nil: what it checks
	// of it stops the program only there.
	okM := t.st.monadic(pre, okArm)
	errM := t.st.pureName() + " " + atom(errArm)
	var m string
	if t.st.oneLine {
		m = fmt.Sprintf("match %s with | %s => %s | %s => %s", x, okPat, paren(okM), errPat, errM)
	} else {
		m = fmt.Sprintf("match %s with\n| %s =>\n%s\n| %s => %s", x, okPat, indent(okM), errPat, errM)
	}
	return t.st.bind(m, rt), nil
}

// fromGoError writes what a Go function that gives only an error gives, x, as
// the Result the bridge makes of it, of the Lean type rt: Ok where the error
// is nil and Err of it where it is not. What Ok holds is () for a function,
// and for a method its receiver recv, the value it was called on, as the
// bridge gives it; a method that writes what its receiver points at is not
// written (see goRegister), so the receiver is what it was.
func (t *fnTranslator) fromGoError(x string, ok types.Type, rt string, d *dataType, recv string) (string, *unsupported) {
	value := "()"
	if recv != "" {
		value = atom(recv)
	} else if _, unit := types.Unwrap(ok).(types.UnitType); !unit {
		return "", unsup("it is not read as a Result of Unit")
	}
	er := t.st.freshName()
	return fmt.Sprintf("(match %s with | %s.nil => %s %s | %s => %s %s : %s)", x, t.e.goError,
		t.e.ctorName(d, prelude.Ok), value, er, t.e.ctorName(d, prelude.Err), er, rt), nil
}

// projection writes the part i of the n parts of the product x, a name: a
// product of Lean is a pair nested to the right.
func projection(x string, i, n int) string {
	s := x + strings.Repeat(".2", i)
	if i < n-1 {
		s += ".1"
	}
	return s
}

// isName reports whether a term is a name, which a projection can follow.
func isName(s string) bool {
	return s != "" && !strings.ContainsAny(s, " ()\n")
}

// returned writes what a return gives: its one value, the tuple of its
// values, or a call of as many results as the function has, which gives
// them.
func (t *goTranslator) returned(s *goreader.Return) (string, *unsupported) {
	if len(s.Values) == 1 {
		if c, ok := s.Values[0].(*goreader.Call); ok && len(c.Results) == t.results && t.results > 1 {
			x, _, err := t.expr(c, 0)
			return x, err
		}
	}
	if len(s.Values) != t.results {
		return "", unsup("%s: it returns %d values, and the function has %d results", s.At, len(s.Values), t.results)
	}
	parts := make([]string, len(s.Values))
	for i, v := range s.Values {
		x, _, err := t.expr(v, 0)
		if err != nil {
			return "", err
		}
		parts[i] = x
	}
	if len(parts) == 1 {
		return parts[0], nil
	}
	return "(" + strings.Join(parts, ", ") + ")", nil
}

// takeApart writes an assignment of the results of a call to several names,
// `a, err := f(x)`, and the statements after it: a pattern of the product
// the call gives, with _ for a result not kept, or for one whose target is
// assigned again later in the assignment (x, x = f() keeps the last).
func (t *goTranslator) takeApart(s *goreader.Assign, after []goreader.Stmt) (string, *unsupported) {
	var c *goreader.Call
	if len(s.Values) == 1 {
		c, _ = s.Values[0].(*goreader.Call)
	}
	if c == nil || len(c.Results) != len(s.Targets) {
		return "", unsup("%s: it assigns %d values to %d names", s.At, len(s.Values), len(s.Targets))
	}
	v, ty, err := t.expr(c, 0)
	if err != nil {
		return "", err
	}
	pre := t.lines(t.st.take())
	pats := make([]string, len(s.Targets))
	var names []string
	inScope := len(t.scope)
	for i, target := range s.Targets {
		pats[i] = "_"
		if !kept(s.Targets, i) {
			continue
		}
		lt, terr := t.e.goType(c.Results[i])
		if terr != nil {
			t.scope = t.scope[:inScope]
			return "", unsup("%s: %s", s.At, terr.reason)
		}
		pats[i] = goIdent(target)
		names = append(names, pats[i])
		t.scope = append(t.scope, param{name: pats[i], typ: lt})
	}
	// What a condition settled of a name assigned here no longer holds
	// after it.
	outer := t.st.unsettle(names)
	next, err := t.stmts(after)
	t.scope = t.scope[:inScope]
	t.st.settled = outer
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return pre + next, nil
	}
	return fmt.Sprintf("%slet (%s) : %s := %s\n%s", pre, strings.Join(pats, ", "), ty, v, afterLet(next)), nil
}
