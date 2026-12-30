package goreader

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// The functions of unicode, unicode/utf8 and strings below are not read from
// their source, which works by tables and loops over bytes: verify models
// them (see pkg/verify/std.go). A call of one is a Call of a Func the reader
// makes for it, whose body returns a Std, so that its arguments are evaluated
// once and its results taken apart as any call's are. A table of the unicode
// package, or a function, given to it is part of the Func made, which is made
// for each call.

// stdFuncs are the functions that are modeled, by package.
var stdFuncs = map[string][]string{
	"unicode": {
		"IsControl", "IsDigit", "IsGraphic", "IsLetter", "IsLower", "IsMark", "IsNumber", "IsPrint",
		"IsPunct", "IsSpace", "IsSymbol", "IsTitle", "IsUpper",
		"ToLower", "ToTitle", "ToUpper", "To", "SimpleFold", "Is", "In", "IsOneOf",
	},
	"unicode/utf8": {
		"DecodeRune", "DecodeRuneInString", "DecodeLastRune", "DecodeLastRuneInString", "RuneLen",
		"RuneCount", "RuneCountInString", "Valid", "ValidString", "ValidRune", "FullRune",
		"FullRuneInString", "RuneStart", "AppendRune", "EncodeRune",
	},
	"strings": {
		"Contains", "ContainsAny", "ContainsRune", "HasPrefix", "HasSuffix", "Index", "IndexByte",
		"IndexRune", "IndexAny", "LastIndex", "LastIndexByte", "LastIndexAny", "Count",
		"Compare", "EqualFold",
		"Cut", "CutPrefix", "CutSuffix", "TrimPrefix", "TrimSuffix", "Trim", "TrimLeft", "TrimRight", "TrimSpace",
		"Split", "SplitN", "SplitAfter", "SplitAfterN", "Fields", "Join",
		"Repeat", "Replace", "ReplaceAll", "ToUpper", "ToLower", "ToTitle", "ToValidUTF8", "Clone",
		"ContainsFunc", "IndexFunc", "LastIndexFunc", "TrimFunc", "TrimLeftFunc", "TrimRightFunc", "FieldsFunc", "Map",
	},
}

// unicodeFuncArgs are the functions of the unicode package that may be given
// to a function of strings, as unicode.IsSpace to strings.TrimFunc.
var unicodeFuncArgs = []string{
	"IsControl", "IsDigit", "IsGraphic", "IsLetter", "IsLower", "IsMark", "IsNumber", "IsPrint",
	"IsPunct", "IsSpace", "IsSymbol", "IsTitle", "IsUpper", "ToLower", "ToTitle", "ToUpper", "SimpleFold",
}

// stdRefused says why a function of a modeled package that is not modeled
// is refused, where there is more to say than that it is not.
var stdRefused = map[string]string{
	"strings.NewReplacer":    "a Replacer is not modeled",
	"strings.Replacer":       "a Replacer is not modeled",
	"strings.Reader":         "a Reader is not modeled",
	"strings.Builder":        "a Builder is not modeled",
	"unicode.SpecialCase":    "a SpecialCase is not modeled",
	"strings.NewReader":      "a Reader is not modeled",
	"strings.Title":          "strings.Title is deprecated and not modeled",
	"strings.ToUpperSpecial": "a SpecialCase is not modeled",
	"strings.ToLowerSpecial": "a SpecialCase is not modeled",
	"strings.ToTitleSpecial": "a SpecialCase is not modeled",
	"strings.Lines":          "a function that gives an iterator is not modeled",
	"strings.SplitSeq":       "a function that gives an iterator is not modeled",
	"strings.SplitAfterSeq":  "a function that gives an iterator is not modeled",
	"strings.FieldsSeq":      "a function that gives an iterator is not modeled",
	"strings.FieldsFuncSeq":  "a function that gives an iterator is not modeled",
}

// IsStd reports whether the function name of the package importPath is
// modeled.
func IsStd(importPath, name string) bool {
	return slices.Contains(stdFuncs[importPath], name)
}

// stdPackage reports whether importPath is a package some of whose functions
// are modeled.
func stdPackage(importPath string) bool {
	_, ok := stdFuncs[importPath]
	return ok
}

// IsStdPackage reports whether importPath is a package of the standard
// library some of whose functions are modeled: strings, unicode and
// unicode/utf8.
func IsStdPackage(importPath string) bool { return stdPackage(importPath) }

// Std is what a function of the standard library that is modeled gives:
// Pkg is its import path and Name its name. Args are the values it is given,
// in the order of its parameters, without the tables and the functions:
// Tables are the names of the tables of the unicode package it is given
// (unicode.Is, In, IsOneOf), and Funcs the functions (strings.IndexFunc and
// the like). T are the types of its results.
type Std struct {
	Pkg, Name string
	// Pattern is, of the package regexp, the pattern matched with, a
	// constant (see regexp.go).
	Pattern string
	// Bits is the bit size of strconv's ParseInt, ParseUint and Atoi, the
	// size of int where 0 is written.
	Bits int
	// Format is, of fmt.Sprintf, the format in its parts: the arguments are
	// the operands of those that have a verb, in order.
	Format []FormatPart
	// JSON is, of encoding/json's Marshal, MarshalIndent and Unmarshal, how
	// the type of the value is encoded and decoded (see json.go).
	JSON   *JSONType
	Args   []Expr
	Tables []string
	Funcs  []StdFunc
	T      []Type
	At     Pos
	// Most is, of strings.Repeat, the longest string Go makes on the target
	// (see Make.Most): past it, Go panics. It is 0 of every other function.
	Most uint64
	// Stricter is set of a strings.Repeat whose Most is below what Go
	// allocates, on WebAssembly: a longer one may not panic.
	Stricter bool
}

// FormatPart is a run of a format that is written as it is, Text, or a verb
// with no flags: s, v, d or q.
type FormatPart struct {
	Text string
	Verb byte
}

// StdFunc is a function given to a function of strings: one of the unicode
// package that is modeled, by its name, or a function of the module, read.
type StdFunc struct {
	Unicode string
	Func    *Func
}

func (e *Std) Type() Type { return e.T[0] }
func (e *Std) Pos() Pos   { return e.At }

// stdCall reads the call e of fo, a function of a modeled package.
func (t *fn) stdCall(e *ast.CallExpr, fo *types.Func) Expr {
	at := t.pos(e.Pos())
	path, name := fo.Pkg().Path(), fo.Name()
	q := fo.Pkg().Name() + "." + name
	if !IsStd(path, name) {
		if why, ok := stdRefused[q]; ok {
			t.reject(e.Pos(), "a call of %s is not read: %s", q, why)
		}
		t.reject(e.Pos(), "a call of %s is not read: of %s, only the functions verify models are", q, path)
	}
	sig := fo.Type().(*types.Signature)
	if len(e.Args) == 1 && sig.Params().Len() > 1 && (!sig.Variadic() || sig.Params().Len() != 2) {
		// unicode.In(r), with no tables, is one argument for two
		// parameters, and is read.
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	if len(e.Args) == 1 && sig.Params().Len() > 1 {
		if tv, ok := t.p.info.Types[e.Args[0]]; ok {
			if tup, ok := tv.Type.(*types.Tuple); ok && tup.Len() > 1 {
				t.reject(e.Pos(), "passing the results of a call as arguments is not read")
			}
		}
	}
	if sig.Variadic() && e.Ellipsis.IsValid() {
		t.reject(e.Pos(), "passing a slice to %s with ... is not read", q)
	}
	std := &Std{Pkg: path, Name: name, Most: t.r.mostRepeated(path, name), At: at}
	std.Stricter = std.Most != 0 && t.r.cfg.GOARCH == "wasm"
	g := &Func{Pkg: path, Qualified: q, At: at}
	var args []Expr
	for i, a := range e.Args {
		pi := min(i, sig.Params().Len()-1)
		pt := sig.Params().At(pi).Type()
		if sig.Variadic() && pi == sig.Params().Len()-1 {
			pt = pt.(*types.Slice).Elem()
		}
		switch {
		case isRangeTable(pt):
			std.Tables = append(std.Tables, t.unicodeTable(a))
		case isRangeTables(pt):
			lit, ok := ast.Unparen(a).(*ast.CompositeLit)
			if !ok {
				t.reject(a.Pos(), "the tables given to %s are read only as a composite literal of tables of the unicode package", q)
			}
			for _, el := range lit.Elts {
				std.Tables = append(std.Tables, t.unicodeTable(el))
			}
		case isFunc(pt):
			std.Funcs = append(std.Funcs, t.stdFunc(a, q))
		default:
			ty := t.noBytes(a.Pos(), pt)
			p := Param{Name: fmt.Sprintf("a%d", len(g.Params)), Type: ty}
			g.Params = append(g.Params, p)
			std.Args = append(std.Args, &Var{Name: p.Name, T: ty, At: at})
			args = append(args, t.valueFor(a, ty))
		}
	}
	for i := range sig.Results().Len() {
		ty := t.noBytes(e.Pos(), sig.Results().At(i).Type())
		std.T = append(std.T, ty)
		g.Results = append(g.Results, Param{Type: ty})
	}
	// The Func is named after what it is given that is not a value, so that
	// two calls of strings.IndexFunc with two functions are two functions.
	g.Name = name
	for _, tb := range std.Tables {
		g.Name += "." + tb
	}
	for _, f := range std.Funcs {
		if f.Func != nil {
			g.Name += "." + f.Func.Qualified
			g.Calls = append(g.Calls, f.Func)
			if !t.callees[f.Func] {
				t.callees[f.Func] = true
				t.f.Calls = append(t.f.Calls, f.Func)
			}
			continue
		}
		g.Name += ".unicode." + f.Unicode
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	return &Call{Func: g, Args: args, Results: std.T, At: at}
}

// unicodeTable reads a table of the unicode package, as unicode.Han: its name.
func (t *fn) unicodeTable(e ast.Expr) string {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if ok {
		if v, ok := t.p.info.Uses[sel.Sel].(*types.Var); ok && v.Pkg() != nil && v.Pkg().Path() == "unicode" && isRangeTable(v.Type()) {
			return v.Name()
		}
	}
	t.reject(e.Pos(), "a table is read only as a table of the unicode package, as unicode.Han")
	return ""
}

// stdFunc reads a function given to the function q of strings: a function of
// the unicode package that is modeled, or one of the module, by its name,
// that calls nothing and has no loop.
func (t *fn) stdFunc(e ast.Expr, q string) StdFunc {
	var obj types.Object
	switch f := ast.Unparen(e).(type) {
	case *ast.Ident:
		obj = t.p.info.Uses[f]
	case *ast.SelectorExpr:
		obj = t.p.info.Uses[f.Sel]
	}
	fo, ok := obj.(*types.Func)
	if !ok || fo.Pkg() == nil || fo.Type().(*types.Signature).Recv() != nil {
		t.reject(e.Pos(), "the function given to %s is read only as a function of the unicode package or of the module, by its name", q)
	}
	if fo.Pkg().Path() == "unicode" {
		if !slices.Contains(unicodeFuncArgs, fo.Name()) {
			t.reject(e.Pos(), "unicode.%s given to %s is not read", fo.Name(), q)
		}
		return StdFunc{Unicode: fo.Name()}
	}
	if !t.r.InModule(fo.Pkg().Path()) {
		t.reject(e.Pos(), "the function given to %s is read only as a function of the unicode package or of the module", q)
	}
	key := fo.Pkg().Path() + "\x00" + fo.Name()
	if t.r.active[key] != nil {
		t.reject(e.Pos(), "the function %s given to %s calls the function it is given in, which is not read", fo.Name(), q)
	}
	res := t.r.read(fo.Pkg().Path(), fo.Name())
	if res.rej != nil {
		rej := *res.rej
		rej.Via = append([]string{t.f.Qualified}, rej.Via...)
		panic(stop{&rej})
	}
	if res.f.Recursive || res.f.Loops || len(res.f.Calls) > 0 || len(res.f.InOut) > 0 {
		t.reject(e.Pos(), "the function %s given to %s is read only when it calls nothing and has no loop", res.f.Qualified, q)
	}
	return StdFunc{Func: res.f}
}

func isRangeTable(ty types.Type) bool {
	p, ok := ty.(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := types.Unalias(p.Elem()).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "unicode" && n.Obj().Name() == "RangeTable"
}

func isRangeTables(ty types.Type) bool {
	s, ok := ty.(*types.Slice)
	return ok && isRangeTable(s.Elem())
}

func isFunc(ty types.Type) bool {
	_, ok := ty.Underlying().(*types.Signature)
	return ok
}

// readStd makes the Func of a function of the standard library that is
// modeled, for a call from Whisker: one that is given only values, no table
// and no function.
func (r *Reader) readStd(importPath, name string) (*Func, *Rejection) {
	p, err := r.importLocked(importPath)
	if err != nil {
		return nil, &Rejection{Reason: err.Error(), Via: []string{name}}
	}
	q := p.Name() + "." + name
	fo, ok := p.Scope().Lookup(name).(*types.Func)
	if !ok {
		return nil, &Rejection{Reason: fmt.Sprintf("%s is not a function", q), Via: []string{q}}
	}
	sig := fo.Type().(*types.Signature)
	g := &Func{Pkg: importPath, Name: name, Qualified: q}
	std := &Std{Pkg: importPath, Name: name, Most: r.mostRepeated(importPath, name)}
	std.Stricter = std.Most != 0 && r.cfg.GOARCH == "wasm"
	for i := range sig.Params().Len() {
		pt := sig.Params().At(i).Type()
		if sig.Variadic() || isRangeTable(pt) || isRangeTables(pt) || isFunc(pt) {
			return nil, &Rejection{Reason: fmt.Sprintf("%s is given a table or a function, and is modeled only when it is called from Go", q), Via: []string{q}}
		}
		ty, why := r.convertType(pt)
		if why != "" {
			return nil, &Rejection{Reason: why, Via: []string{q}}
		}
		p := Param{Name: fmt.Sprintf("a%d", i), Type: ty}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: ty})
	}
	for i := range sig.Results().Len() {
		ty, why := r.convertType(sig.Results().At(i).Type())
		if why != "" {
			return nil, &Rejection{Reason: why, Via: []string{q}}
		}
		std.T = append(std.T, ty)
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}}}
	return g, nil
}

// mostRepeated is Std.Most of the function name of the package path.
func (r *Reader) mostRepeated(path, name string) uint64 {
	if path != "strings" || name != "Repeat" {
		return 0
	}
	return r.mostMake(types.Typ[types.Uint8])
}

// Model reports whether f is the Func made for a call of a function that is
// modeled (see stdCall), and answers what it returns.
func Model(f *Func) (*Std, bool) {
	if len(f.Body) != 1 {
		return nil, false
	}
	r, ok := f.Body[0].(*Return)
	if !ok || len(r.Values) != 1 {
		return nil, false
	}
	s, ok := r.Values[0].(*Std)
	return s, ok
}

// StdNames are the functions of the package importPath that are modeled.
func StdNames(importPath string) []string {
	return slices.Clone(stdFuncs[importPath])
}

// refusedStd rejects x when it is a call of a function of a modeled package
// that is refused for a reason of its own (see stdRefused): the reason is
// said where x is not read for another, as a range over strings.Lines is.
func (t *fn) refusedStd(x ast.Expr) {
	call, ok := ast.Unparen(x).(*ast.CallExpr)
	if !ok {
		return
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	fo, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	if !ok || fo.Pkg() == nil || !stdPackage(fo.Pkg().Path()) {
		return
	}
	q := fo.Pkg().Name() + "." + fo.Name()
	if why, ok := stdRefused[q]; ok {
		t.reject(call.Pos(), "a call of %s is not read: %s", q, why)
	}
}

// noBytes reads the type ty of what a modeled function of strings, unicode,
// unicode/utf8 or regexp is given or gives: a slice of bytes is refused, as
// only encoding/json's functions are modeled with one.
func (t *fn) noBytes(pos token.Pos, ty types.Type) Type {
	out := t.convert(pos, ty)
	if out.Kind == String && out.Bytes {
		t.reject(pos, "a slice of bytes is not read here: of the standard library, only encoding/json's functions are modeled with one")
	}
	return out
}
