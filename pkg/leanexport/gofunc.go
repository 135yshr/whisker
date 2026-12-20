package leanexport

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
)

// A Go function of the user's module that the checker found read whole
// (goreader) is written as a definition too, named as Go names it (lib.Clamp),
// of Go's own types: its integers are Lean's of the same width and sign, which
// wrap around as Go's do. What Go panics on (a division by zero, a panic, a nil
// pointer) has a value in Lean, so a proof speaks of what a Go function returns
// when it returns.

const noteGo = "-- The Go functions are written as Go runs them: each integer has its Go width and wraps around as Go's does.\n" +
	"-- Where Go panics (a division by zero, a panic), Lean gives a value (0, or the type's default) instead: a proof\n" +
	"-- here speaks of what a Go function returns when it returns. A Whisker integer handed to a narrower Go one is cut\n" +
	"-- to its width here, where the program stops because it does not fit."

// goSource is what the Go packages a program was checked with offer when they
// read the module's functions: each as it was read.
type goSource interface {
	ReadGo(path, name string) (*goreader.Func, *goreader.Rejection)
}

// goFunc is a Go function the file may define: what was read, its name in
// Lean, and why it cannot be written when it cannot.
type goFunc struct {
	f    *goreader.Func
	name string
	why  string
}

// goPackages registers, before anything is translated, every Go function a
// pure function of the program calls or its contract does, and every one
// those reach, so that each is translated once and in the order it is met.
func (e *exporter) goPackages(prog *ast.Program) {
	e.goByMember = map[*ast.MemberExpr]*goFunc{}
	e.goByFunc = map[*goreader.Func]*goFunc{}
	e.goPkgNames = map[string]string{}
	src, _ := e.info.GoPackages.(goSource)
	for _, s := range prog.Stmts {
		fn, ok := s.(*ast.FuncStmt)
		if !ok || fn.Effect || len(fn.TypeParams) > 0 {
			continue
		}
		for n := range ast.Preorder(fn) {
			m, ok := n.(*ast.MemberExpr)
			if !ok {
				continue
			}
			member, ok := e.info.GoReadFuncs[m]
			if !ok {
				continue
			}
			if src == nil || member.Func == nil {
				e.goByMember[m] = &goFunc{why: "the Go function was read, but what was read is not at hand"}
				continue
			}
			f, rej := src.ReadGo(member.Path, member.Name)
			if rej != nil {
				e.goByMember[m] = &goFunc{why: rej.Error()}
				continue
			}
			e.goByMember[m] = e.goRegister(f)
			for _, c := range f.Reached() {
				e.goRegister(c)
			}
		}
	}
}

// goRegister gives a Go function its Lean name, once.
func (e *exporter) goRegister(f *goreader.Func) *goFunc {
	if g, ok := e.goByFunc[f]; ok {
		return g
	}
	pkg, _, _ := strings.Cut(f.Qualified, ".")
	g := &goFunc{f: f, name: goIdent(pkg) + "." + goIdent(f.Name)}
	if other, ok := e.goPkgNames[pkg]; ok && other != f.Pkg {
		g.why = fmt.Sprintf("the Go packages %s and %s are both named %s", other, f.Pkg, pkg)
	} else {
		e.goPkgNames[pkg] = f.Pkg
	}
	if f.Recv != nil && g.why == "" {
		g.why = "it is a method, which is not supported"
	}
	e.goByFunc[f] = g
	e.goOrder = append(e.goOrder, g)
	return g
}

// goIdent writes a Go name as a Lean identifier: in «guillemets» when Lean
// reserves it or it has a character Lean's names do not (x#2, the name the
// reader gives a second x).
func goIdent(n string) string {
	for _, r := range n {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "«" + n + "»"
		}
	}
	return name(n)
}

// goType writes a Go type as Lean's.
func goType(t goreader.Type) (string, *unsupported) {
	switch t.Kind {
	case goreader.Int:
		if t.Signed {
			return fmt.Sprintf("Int%d", t.Bits), nil
		}
		return fmt.Sprintf("UInt%d", t.Bits), nil
	case goreader.UInt:
		return "UInt64", nil
	case goreader.Bool:
		return "Bool", nil
	case goreader.String:
		if t.Bytes {
			return "", unsup("the Go type %s, a slice of bytes, is not supported", t.Go)
		}
		// Lean's String, as Whisker's is: what Lean cannot say of one, a byte
		// or a part cut at a byte, is not translated.
		return "String", nil
	}
	return "", unsup("the Go type %s is not supported", t.Go)
}

func isGoInt(t goreader.Type) bool { return t.Kind == goreader.Int || t.Kind == goreader.UInt }

func isGoSigned(t goreader.Type) bool { return t.Kind == goreader.Int && t.Signed }

// goBits is the width of an integer type.
func goBits(t goreader.Type) int {
	if t.Kind == goreader.UInt {
		return 64
	}
	return t.Bits
}

// convertInt writes x, of the Lean integer type from (signed or not), as one
// of the type to, keeping the low bits or extending the sign, as Go converts.
// x is an atom.
func convertInt(x, from string, fromSigned bool, to string) string {
	if from == to {
		return x
	}
	// Through Int from a signed type and Nat from an unsigned one; ofInt and
	// ofNat keep the low bits.
	if fromSigned {
		return fmt.Sprintf("%s.ofInt %s.toInt", to, x)
	}
	return fmt.Sprintf("%s.ofNat %s.toNat", to, x)
}

// atom parenthesizes a term that is not one.
func atom(s string) string {
	if !strings.ContainsAny(s, " \n") || (strings.HasPrefix(s, "(") && closesAtEnd(s)) {
		return s
	}
	return "(" + s + ")"
}

// closesAtEnd reports whether the parenthesis s opens with closes at its end.
// A parenthesis in a string or a character literal is not one.
func closesAtEnd(s string) bool {
	depth := 0
	var quote rune
	escaped := false
	for i, r := range s {
		switch {
		case escaped:
			escaped = false
		case quote != 0 && r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			depth--
			if depth == 0 && i != len(s)-1 {
				return false
			}
		}
	}
	return depth == 0
}

// goTranslate writes every registered Go function, or says why it cannot be.
func (e *exporter) goTranslate(bodies map[string]*body, reasons map[string]string) {
	// A call registers what it calls, which goPackages registered already.
	for i := 0; i < len(e.goOrder); i++ {
		g := e.goOrder[i]
		if g.why != "" {
			reasons[g.name] = g.why
			continue
		}
		b, err := e.goBody(g)
		if err != nil {
			reasons[g.name] = err.reason
			continue
		}
		bodies[g.name] = b
	}
}

// goTranslator writes one Go function.
type goTranslator struct {
	e *exporter
	g *goFunc
	b *body
}

func (e *exporter) goBody(g *goFunc) (*body, *unsupported) {
	t := &goTranslator{e: e, g: g, b: &body{calls: map[string]bool{}, goDef: true}}
	for _, p := range g.f.Params {
		lt, err := goType(p.Type)
		if err != nil {
			return nil, unsup("parameter %s: %s", p.Name, err.reason)
		}
		t.b.params = append(t.b.params, param{name: goIdent(p.Name), typ: lt})
	}
	if len(g.f.Results) != 1 {
		return nil, unsup("it has %d results, and only one is supported", len(g.f.Results))
	}
	ret, err := goType(g.f.Results[0].Type)
	if err != nil {
		return nil, unsup("its result: %s", err.reason)
	}
	t.b.ret = ret
	term, err := t.stmts(g.f.Body)
	if err != nil {
		return nil, err
	}
	t.b.term = term
	return t.b, nil
}

// maxGoTerm bounds a definition: an if whose branches run on is written with
// what follows it in each, which doubles that much.
const maxGoTerm = 1 << 20

// stmts writes a run of statements as one term. An if is written with the
// statements after it in each branch, as a branch that does not return runs on
// into them.
func (t *goTranslator) stmts(list []goreader.Stmt) (string, *unsupported) {
	for i, s := range list {
		rest := list[i+1:]
		switch s := s.(type) {
		case *goreader.Return:
			if len(s.Values) != 1 {
				return "", unsup("%s: it returns %d results, and only one is supported", s.At, len(s.Values))
			}
			x, _, err := t.expr(s.Values[0], 0)
			return x, err
		case *goreader.Panic:
			return "panic! " + leanString(s.Message), nil
		case *goreader.Assign:
			if len(s.Targets) != len(s.Values) {
				return "", unsup("%s: it takes apart the results of a call, and a Go function of several results is not supported", s.At)
			}
			var names, typs, vals []string
			for j, target := range s.Targets {
				v, _, err := t.expr(s.Values[j], 0)
				if err != nil {
					return "", err
				}
				ty, err := goType(s.Values[j].Type())
				if err != nil {
					return "", unsup("%s: %s", s.At, err.reason)
				}
				if target == "_" {
					// A discarded value binds nothing, and changes nothing a
					// Go function returns when it returns.
					continue
				}
				names = append(names, goIdent(target))
				typs = append(typs, ty)
				vals = append(vals, v)
			}
			after, err := t.stmts(rest)
			if err != nil {
				return "", err
			}
			switch len(names) {
			case 0:
				return after, nil
			case 1:
				return fmt.Sprintf("let %s : %s := %s\n%s", names[0], typs[0], vals[0], after), nil
			}
			return fmt.Sprintf("let (%s) : %s := (%s)\n%s", strings.Join(names, ", "), strings.Join(typs, " × "), strings.Join(vals, ", "), after), nil
		case *goreader.If:
			cond, _, err := t.expr(s.Cond, 0)
			if err != nil {
				return "", err
			}
			then, err := t.stmts(slices.Concat(s.Then, rest))
			if err != nil {
				return "", err
			}
			other, err := t.stmts(slices.Concat(s.Else, rest))
			if err != nil {
				return "", err
			}
			out := fmt.Sprintf("if %s then\n%s\nelse\n%s", cond, indent(then), indent(other))
			if len(out) > maxGoTerm {
				return "", unsup("%s: it has too many branches that run on to be written out", s.At)
			}
			return out, nil
		case *goreader.For:
			return "", unsup("%s: it has a loop, which is not supported", s.At)
		default:
			return "", unsup("it has a statement (%T) that is not supported", s)
		}
	}
	return "", unsup("a path through it ends without returning")
}

// Lean's precedences, for the operators written here. A bitwise operator is
// given one just above the comparisons, below Lean's own for it, and its
// operands are parenthesized whenever they are operators, as Go's and Lean's
// precedences of them differ.
var goBinOps = map[string]struct {
	lean string
	prec int
}{
	"||": {"||", 30}, "&&": {"&&", 35},
	"==": {"==", 50}, "!=": {"!=", 50}, "<": {"<", 50}, "<=": {"<=", 50}, ">": {">", 50}, ">=": {">=", 50},
	"+": {"+", 65}, "-": {"-", 65}, "*": {"*", 70}, "/": {"/", 70}, "%": {"%", 70},
	"&": {"&&&", precBits}, "|": {"|||", precBits}, "^": {"^^^", precBits}, "&^": {"&&&", precBits},
}

const precBits = 51

// expr writes an expression; parent is the precedence of where it stands.
func (t *goTranslator) expr(x goreader.Expr, parent int) (term, typ string, err *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	switch x := x.(type) {
	case *goreader.Lit:
		switch {
		case x.T.Kind == goreader.Bool:
			return fmt.Sprint(x.Bool), "Bool", nil
		case x.T.Kind == goreader.String && !x.T.Bytes:
			return leanString(x.Str), "String", nil
		case isGoInt(x.T) && x.Int != nil:
			ty, _ := goType(x.T)
			s := x.Int.String()
			if x.Int.Sign() < 0 {
				s = "(" + s + ")"
			}
			return s, ty, nil
		}
		return "", "", unsup("%s: the constant %s is not supported", x.At, x.T.Go)
	case *goreader.Var:
		ty, err := goType(x.T)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		return goIdent(x.Name), ty, nil
	case *goreader.Unary:
		ty, err := goType(x.T)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		op := map[string]string{"-": "-", "^": "~~~", "!": "!"}[x.Op]
		if op == "" {
			return "", "", unsup("%s: the operator %s is not supported", x.At, x.Op)
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if strings.HasPrefix(v, "-") {
			v = "(" + v + ")"
		}
		return wrap(op+v, 1000), ty, nil
	case *goreader.Binary:
		return t.binary(x, parent)
	case *goreader.Convert:
		from, err := goType(x.X.Type())
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		to, err := goType(x.T)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if from == to || !isGoInt(x.T) {
			return v, to, nil
		}
		return wrap(convertInt(v, from, isGoSigned(x.X.Type()), to), precApp), to, nil
	case *goreader.Call:
		if len(x.Results) != 1 {
			return "", "", unsup("%s: a call of %s, which has %d results, is not supported", x.At, x.Func.Qualified, len(x.Results))
		}
		callee := t.e.goRegister(x.Func)
		t.b.calls[callee.name] = true
		if callee == t.g {
			t.b.recursive = true
		}
		parts := []string{callee.name}
		for _, a := range x.Args {
			s, _, err := t.expr(a, precAtom)
			if err != nil {
				return "", "", err
			}
			parts = append(parts, s)
		}
		ty, err := goType(x.Results[0])
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		return wrap(strings.Join(parts, " "), precApp), ty, nil
	case *goreader.Len:
		v, vt, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if vt != "String" {
			return "", "", unsup("%s: the length of a %s is not supported", x.At, x.X.Type().Go)
		}
		ty, err := goType(x.T)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		// Go's len of a string is its length in bytes, its UTF-8's.
		return wrap(fmt.Sprintf("%s.ofNat %s.utf8ByteSize", ty, v), precApp), ty, nil
	case *goreader.Index:
		if x.X.Type().Kind == goreader.String {
			return "", "", unsup("%s: a byte of a string is not supported: Lean's String holds characters, not bytes", x.At)
		}
	case *goreader.Slice:
		if x.X.Type().Kind == goreader.String {
			return "", "", unsup("%s: a part of a string is not supported: Go cuts it at a byte, which may be inside a character", x.At)
		}
	case *goreader.Runes:
		return "", "", unsup("%s: the runes of a string are not supported: a Rune is any int32, and Lean's Char only a code point", x.At)
	case *goreader.RunesString:
		return "", "", unsup("%s: a string of runes is not supported: a Rune is any int32, and Lean's Char only a code point", x.At)
	}
	return "", "", unsup("%s: the Go expression (%T) is not supported", x.Pos(), x)
}

// binary writes x op y. A shift is written as Go makes it: by a count of the
// width or more, a left shift and an unsigned right shift are 0, and a signed
// right shift is -1 or 0 by the sign, where Lean takes the count modulo the
// width.
func (t *goTranslator) binary(x *goreader.Binary, parent int) (term, typ string, bad *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	ty, err := goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	if x.Op == "<<" || x.Op == ">>" {
		return t.shift(x, ty, parent)
	}
	op, ok := goBinOps[x.Op]
	if !ok {
		return "", "", unsup("%s: the operator %s is not supported", x.At, x.Op)
	}
	lp, rp := op.prec, op.prec+1
	if op.prec == precBits {
		lp, rp = precAtom, precAtom
	}
	l, _, err := t.expr(x.X, lp)
	if err != nil {
		return "", "", err
	}
	r, _, err := t.expr(x.Y, rp)
	if err != nil {
		return "", "", err
	}
	if x.Op == "/" || x.Op == "%" {
		t.b.divides = true
	}
	if x.Op == "&^" {
		r = "~~~" + r
	}
	if x.Op == "+" && x.T.Kind == goreader.String {
		return wrap(l+" ++ "+r, op.prec), ty, nil
	}
	return wrap(l+" "+op.lean+" "+r, op.prec), ty, nil
}

func (t *goTranslator) shift(x *goreader.Binary, ty string, parent int) (term, typ string, bad *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	op := "<<<"
	if x.Op == ">>" {
		op = ">>>"
	}
	v, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	w := goBits(x.T)
	// What a count of the width or more makes.
	over := "0"
	if x.Op == ">>" && isGoSigned(x.T) {
		over = fmt.Sprintf("if %s < 0 then -1 else 0", v)
	}
	if lit, ok := x.Y.(*goreader.Lit); ok && lit.Int != nil {
		if lit.Int.Sign() < 0 {
			return "", "", unsup("%s: a shift by a negative count", x.At)
		}
		if lit.Int.IsInt64() && lit.Int.Int64() < int64(w) {
			return wrap(v+" "+op+" "+lit.Int.String(), precBits), ty, nil
		}
		return wrap(over, 0), ty, nil
	}
	if !isGoInt(x.Y.Type()) {
		return "", "", unsup("%s: a shift by a count of the type %s", x.At, x.Y.Type().Go)
	}
	c, _, err := t.expr(x.Y, precAtom)
	if err != nil {
		return "", "", err
	}
	n := c + ".toNat"
	if isGoSigned(x.Y.Type()) {
		// A negative count panics in Go.
		n = c + ".toInt.toNat"
	}
	return wrap(fmt.Sprintf("if %s < %d then %s %s %s.ofNat %s else %s", n, w, v, op, ty, n, over), 0), ty, nil
}

// goCall writes a call, in a Whisker function, of the Go function the member
// m names: each argument as the Go parameter's type, as the bridge hands it
// over, and the result as the Whisker type it comes back as.
func (t *fnTranslator) goCall(e *ast.CallExpr, m *ast.MemberExpr, parent int) (term, typ string, bad *unsupported) {
	written := ast.ExprString(e.Fn)
	g := t.e.goByMember[m]
	if g == nil || g.f == nil {
		why := "it was not read"
		if g != nil {
			why = g.why
		}
		return "", "", unsup("a call of %s is not supported: %s", written, why)
	}
	f := g.f
	if len(e.Args) != len(f.Params) || len(f.Results) != 1 {
		return "", "", unsup("the call %s is not fully applied, or gives several results", ast.ExprString(e))
	}
	t.b.calls[g.name] = true
	parts := []string{g.name}
	for i, a := range e.Args {
		s, at, err := t.expr(a, precAtom)
		if err != nil {
			return "", "", err
		}
		wt := at
		if ty, ok := t.e.info.ExprTypes[a]; ok {
			if lt, why := leanType(ty); why == "" {
				wt = lt
			}
		}
		if at == "" && wt != "" {
			// A literal has no type Lean sees until it is told.
			s = fmt.Sprintf("(%s : %s)", s, wt)
		}
		gs, err := toGo(s, wt, f.Params[i].Type)
		if err != nil {
			return "", "", unsup("parameter %s of %s: %s", f.Params[i].Name, written, err.reason)
		}
		parts = append(parts, atom(gs))
	}
	call := strings.Join(parts, " ")
	rt := ""
	if ty, ok := t.e.info.ExprTypes[e]; ok {
		if lt, why := leanType(ty); why == "" {
			rt = lt
		}
	}
	out, err := fromGo(call, f.Results[0].Type, rt)
	if err != nil {
		return "", "", unsup("the result of %s: %s", written, err.reason)
	}
	if parent > precApp {
		return "(" + out + ")", rt, nil
	}
	return out, rt, nil
}

// toGo writes the Whisker value s, of the Lean type wt, as the bridge hands
// it to a Go parameter of the type gt.
func toGo(s, wt string, gt goreader.Type) (string, *unsupported) {
	lt, err := goType(gt)
	if err != nil {
		return "", err
	}
	switch {
	case wt == lt:
		return s, nil
	case wt == "Int64" && isGoInt(gt):
		return convertInt(atom(s), "Int64", true, lt), nil
	case wt == "Nat" && lt == "UInt64":
		return "UInt64.ofNat " + atom(s), nil
	}
	return "", unsup("a %s is handed to a Go %s", wt, gt.Go)
}

// fromGo writes the Go result call, of the Go type gt, as the Whisker value
// of the Lean type wt the bridge makes of it: an integer is the same number.
func fromGo(call string, gt goreader.Type, wt string) (string, *unsupported) {
	lt, err := goType(gt)
	if err != nil {
		return "", err
	}
	switch {
	case wt == lt:
		return call, nil
	case wt == "Int64" && isGoInt(gt):
		return convertInt(atom(call), lt, isGoSigned(gt), "Int64"), nil
	case wt == "Nat" && isGoInt(gt) && !isGoSigned(gt):
		return atom(call) + ".toNat", nil
	}
	return "", unsup("a Go %s comes back as a %s", gt.Go, wt)
}

// goMember answers the member a call names when it is a Go function of the
// user's module that was read.
func (t *fnTranslator) goMember(e *ast.CallExpr) (*ast.MemberExpr, bool) {
	m, ok := e.Fn.(*ast.MemberExpr)
	if !ok {
		return nil, false
	}
	_, ok = t.e.info.GoReadFuncs[m]
	return m, ok
}
