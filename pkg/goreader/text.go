package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Calls of errors, fmt and strconv that make an error or a string are not read
// from their source: verify models them (see pkg/verify/gotext.go), as a Std
// of a Func made for each call (see stdCall). Only a call from Go is read so:
// from Whisker these packages are Go that is not read, as before.
//
// fmt is read with a constant format of the verbs %s, %v, %d and %% alone,
// without flags, width, precision or argument index, and %q in Errorf, whose
// message is what is least said of. An operand is a string, an integer, a
// bool or an error: a value of a type with a String, Error, Format or
// GoString method would be written by it, and is refused unless its type is
// error itself. Fprintf is read only into a buffer of the function, as a
// write of what Sprintf gives (see buffer.go).
//
// An error errors.New or fmt.Errorf makes is a new one, equal in Go to nothing
// but itself, which the model, holding its message, does not tell: binary and
// switchStmt refuse to compare two errors unless one is nil or a sentinel
// error, which a made error is never.

// textFuncs are the functions read here, by package.
var textFuncs = map[string][]string{
	"errors":  {"New"},
	"fmt":     {"Errorf", "Sprintf", "Fprintf"},
	"strconv": {"Itoa", "FormatInt", "FormatUint", "FormatBool", "Atoi", "ParseInt", "ParseUint", "ParseBool"},
}

var errorType = Type{Kind: Error, Go: "error"}

// textCall reads the call e of fo, a function of one of textFuncs' packages.
func (t *fn) textCall(e *ast.CallExpr, fo *types.Func) Expr {
	path, name := fo.Pkg().Path(), fo.Name()
	q := fo.Pkg().Name() + "." + name
	if e.Ellipsis.IsValid() {
		t.reject(e.Pos(), "passing a slice to %s with ... is not read", q)
	}
	switch q {
	case "errors.New":
		msg := t.expr(e.Args[0])
		return t.modelledCall(e, &Std{Pkg: path, Name: name}, q, []Expr{msg}, errorType)
	case "fmt.Errorf":
		return t.errorf(e)
	case "fmt.Sprintf":
		return t.sprintf(e, q, 0)
	case "fmt.Fprintf":
		// One into a buffer is read where the statement is (see buffer.go).
		t.reject(e.Pos(), "fmt.Fprintf is read only into a strings.Builder or a bytes.Buffer of the function, as a statement or the value of an assignment")
	}
	if path == "strconv" {
		return t.strconvCall(e, name)
	}
	t.reject(e.Pos(), "a call of %s is not read", q)
	return nil
}

// strconvCall reads the call e of the function name of strconv: the base of
// one that takes a base has to be 10, and the bit size of ParseInt and
// ParseUint 0, 8, 16, 32 or 64, each a constant. What a parse gives on failure
// is exact too: see the model.
func (t *fn) strconvCall(e *ast.CallExpr, name string) Expr {
	q := "strconv." + name
	sig := t.p.info.TypeOf(e.Fun).(*types.Signature)
	if len(e.Args) != sig.Params().Len() {
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	std := &Std{Pkg: "strconv", Name: name}
	intBits := int(t.r.sizes.Sizeof(types.Typ[types.Int])) * 8
	switch name {
	case "FormatInt", "FormatUint":
		if base, ok := t.constantInt(e.Args[1]); !ok || base != 10 {
			t.reject(e.Args[1].Pos(), "%s is read only with the constant base 10", q)
		}
	case "ParseInt", "ParseUint":
		if base, ok := t.constantInt(e.Args[1]); !ok || base != 10 {
			t.reject(e.Args[1].Pos(), "%s is read only with the constant base 10: a base 0, which reads prefixes and underscores, and any other are not", q)
		}
		bits, ok := t.constantInt(e.Args[2])
		if !ok || bits != 0 && bits != 8 && bits != 16 && bits != 32 && bits != 64 {
			t.reject(e.Args[2].Pos(), "%s is read only with a constant bit size of 0, 8, 16, 32 or 64", q)
		}
		std.Bits = int(bits)
		if bits == 0 {
			std.Bits = intBits
		}
	case "Atoi":
		std.Bits = intBits
	}
	// The value, the only one of the arguments that is not a constant the
	// model is made for.
	arg := t.expr(e.Args[0])
	var res []Type
	for i := range sig.Results().Len() {
		ty := errorType
		if r := sig.Results().At(i).Type(); !isErrorType(r) {
			ty = t.convert(e.Pos(), r)
		}
		res = append(res, ty)
	}
	return t.modelledCall(e, std, q, []Expr{arg}, res...)
}

// constantInt is the value of e, when it is an integer constant.
func (t *fn) constantInt(e ast.Expr) (int64, bool) {
	tv, ok := t.p.info.Types[e]
	if !ok || tv.Value == nil {
		return 0, false
	}
	v := constant.ToInt(tv.Value)
	if v.Kind() != constant.Int {
		return 0, false
	}
	return constant.Int64Val(v)
}

// errorf reads fmt.Errorf: the error errors.New makes of what Sprintf gives.
func (t *fn) errorf(e *ast.CallExpr) Expr {
	format := t.formatOf(e, "fmt.Errorf", 0)
	var msg Expr
	if len(e.Args) == 1 && !strings.Contains(format, "%") {
		msg = &Lit{T: stringType, Str: format, At: t.pos(e.Pos())}
	} else {
		msg = t.sprintf(e, "fmt.Errorf", 0)
	}
	return t.modelledCall(e, &Std{Pkg: "errors", Name: "New"}, "errors.New", []Expr{msg}, errorType)
}

// sprintf reads the string the call e of q makes of the format at, its
// argument at, and the operands after it.
func (t *fn) sprintf(e *ast.CallExpr, q string, at int) Expr {
	if e.Ellipsis.IsValid() {
		t.reject(e.Pos(), "passing a slice to %s with ... is not read", q)
	}
	format := t.formatOf(e, q, at)
	parts, why := formatParts(format, q == "fmt.Errorf")
	if why != "" {
		t.reject(e.Args[at].Pos(), "%s is read only with the verbs %%s, %%v, %%d and %%%%, without flags or width, and %%q in fmt.Errorf: the format %q has %s", q, format, why)
	}
	operands := e.Args[at+1:]
	var verbs []byte
	for _, p := range parts {
		if p.Verb != 0 {
			verbs = append(verbs, p.Verb)
		}
	}
	if len(verbs) != len(operands) {
		t.reject(e.Pos(), "%s is read only with an operand for each verb: the format %q has %d, and %d are given", q, format, len(verbs), len(operands))
	}
	var args []Expr
	for i, a := range operands {
		t.formatOperand(a, q, verbs[i])
		args = append(args, t.expr(a))
	}
	std := &Std{Pkg: "fmt", Name: "Sprintf", Format: parts}
	return t.modelledCall(e, std, "fmt.Sprintf", args, stringType)
}

// formatParts splits a format into what is written as it is and the verbs,
// with q among them where quoted is set. why says what of it is not read.
func formatParts(format string, quoted bool) (parts []FormatPart, why string) {
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, FormatPart{Text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			text.WriteByte(format[i])
			continue
		}
		i++
		if i == len(format) {
			return nil, "a % at its end"
		}
		switch c := format[i]; {
		case c == '%':
			text.WriteByte('%')
		case c == 's' || c == 'v' || c == 'd' || c == 'q' && quoted:
			flush()
			parts = append(parts, FormatPart{Verb: c})
		default:
			r, _ := utf8.DecodeRuneInString(format[i:])
			return nil, "%" + string(r)
		}
	}
	flush()
	return parts, ""
}

// formatOperand refuses the operand a of the verb of a call of q that is not written
// as the model writes it.
func (t *fn) formatOperand(a ast.Expr, q string, verb byte) {
	tv := t.p.info.Types[a]
	if tv.IsNil() {
		t.reject(a.Pos(), "an operand of %s that is nil is not read", q)
	}
	ty := tv.Type
	if types.Identical(ty, types.Universe.Lookup("error").Type()) {
		if verb != 's' && verb != 'v' {
			t.reject(a.Pos(), "an error is read as an operand of %s only with %%s and %%v", q)
		}
		return
	}
	methods := types.NewMethodSet(ty)
	for i := range methods.Len() {
		switch m := methods.At(i).Obj().Name(); m {
		case "String", "Error", "Format", "GoString":
			t.reject(a.Pos(), "an operand of %s of the type %s, which has a method %s that would write it, is not read", q, types.TypeString(ty, func(p *types.Package) string { return p.Name() }), m)
		}
	}
	if b, ok := ty.Underlying().(*types.Basic); ok {
		switch info := b.Info(); {
		case info&types.IsString != 0 && (verb == 's' || verb == 'v' || verb == 'q'):
			return
		case info&types.IsInteger != 0 && b.Kind() != types.Uintptr && (verb == 'd' || verb == 'v'):
			return
		case info&types.IsBoolean != 0 && verb == 'v':
			return
		}
	}
	t.reject(a.Pos(), "an operand of %s of the type %s with %%%c is not read: a string is read with %%s and %%v, an integer with %%d and %%v, a bool with %%v and an error with %%s and %%v", q, types.TypeString(ty, func(p *types.Package) string { return p.Name() }), verb)
}

// formatOf is the constant format, the argument at of the call e of q.
func (t *fn) formatOf(e *ast.CallExpr, q string, at int) string {
	tv, ok := t.p.info.Types[e.Args[at]]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		t.reject(e.Args[at].Pos(), "%s is read only with a constant format", q)
	}
	return constant.StringVal(tv.Value)
}

// modelledCall is the call e of the function q that std models, which is given
// the values args and gives one result of the type res: a Call of a Func made
// for it, so that the arguments are evaluated once, as stdCall's.
func (t *fn) modelledCall(e *ast.CallExpr, std *Std, q string, args []Expr, res ...Type) Expr {
	at := t.pos(e.Pos())
	std.At = at
	std.T = res
	g := &Func{Pkg: std.Pkg, Name: std.Name, Qualified: q, At: at}
	for i, a := range args {
		p := Param{Name: fmt.Sprintf("a%d", i), Type: a.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
		g.Name += "." + strconv.Itoa(int(p.Type.Kind))
	}
	if std.Bits != 0 {
		g.Name += "." + strconv.Itoa(std.Bits)
	}
	if std.Format != nil {
		// A function for each format, and for each width and signedness of
		// its integers.
		for _, p := range g.Params {
			g.Name += fmt.Sprintf(".%d.%t", p.Type.Bits, p.Type.Signed)
		}
		for _, p := range std.Format {
			g.Name += fmt.Sprintf(".%x.%x", p.Text, p.Verb)
		}
	}
	for _, r := range res {
		g.Results = append(g.Results, Param{Type: r})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	// A message is often not proved anything of (see Func.HardToProve).
	t.f.Hard = true
	return &Call{Func: g, Args: args, Results: std.T, At: at}
}
