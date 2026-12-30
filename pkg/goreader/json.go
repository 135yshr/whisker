package goreader

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The functions Marshal, MarshalIndent, Unmarshal and Valid of encoding/json
// are modeled by verify, as the functions of strings are (see std.go): a call
// of one is a Call of a Func the reader makes for it, whose body returns a Std.
// What they do depends on the type of the value they are given, which is read
// here into a JSONType: how encoding/json encodes a value of it, and decodes
// into one.
//
// Go 1.27 builds encoding/json on encoding/json/v2 (GOEXPERIMENT=jsonv2 is
// on by default): what is modeled is what that does, with the options
// encoding/json gives it.
//
// The types read are bool, the integer types, string, the structs of the
// module, slices and arrays of these, pointers to them (as the reader reads
// pointers), maps from strings to them (as the reader reads maps), and the
// types of the module whose underlying type is one of them. A struct's
// fields are read as fields says. A type of the module with a MarshalJSON or
// MarshalText method declared on it, with a value receiver, is encoded by
// that method, read as any function is; one with an UnmarshalJSON or
// UnmarshalText method declared on it, with a pointer receiver, is decoded by
// that method, read as writing what its receiver points at (see
// Func.WritesRecv). Everything else is refused: an interface, a float, a
// slice of bytes (which encoding/json writes in base64), a slice of slices, a
// type of another package (time.Time, json.Number, ...), MarshalJSON or
// MarshalText with a pointer receiver, UnmarshalJSON or UnmarshalText with a
// value receiver, and a method an embedded field gives.
//
// Unmarshal decodes into a variable: it is read only as
//
//	err := json.Unmarshal(data, &x)
//
// (or =, or with no err, or in an if statement's init) where x is a local
// variable declared with no value (var x T) or as T{}, that nothing names
// between its declaration and the call, and that is declared in the loop the
// call is in, if any. x holds its zero value then: encoding/json decodes into
// the value it is given, which can hold elements past a slice's length, and
// verify models the decoding from the zero value. The call is read as
//
//	x, err = <Unmarshal>(data, x)

// JSONKind is what encoding/json makes of a type.
type JSONKind int

// The kinds encoding/json's model reads.
const (
	JSONBool JSONKind = iota + 1
	// JSONInt is a signed integer, JSONUint an unsigned one: T says how wide.
	JSONInt
	JSONUint
	JSONString
	JSONStruct
	JSONSlice
	// JSONArray is an array: T.Len elements of Elem.
	JSONArray
	// JSONPointer is a pointer to an Elem: null when it is nil. Decoding
	// null makes it nil, and anything else is decoded into what it points
	// at, made first when it is nil.
	JSONPointer
	// JSONMap is a map from strings to Elem: null when it is nil, and an
	// object of its keys, sorted by their bytes, otherwise. Decoding null
	// makes it nil; an object adds its members to the map, made first when
	// it is nil, each decoded into a zero value.
	JSONMap
)

// JSONType is how encoding/json encodes a value of a type, and decodes into
// one.
type JSONType struct {
	Kind JSONKind
	// T is the type as the reader reads it.
	T Type
	// Reflect is how reflect writes the type (its String method), as
	// encoding/json's errors name it: main.Order, []main.Item, int. Name is
	// its Name method: the name of a defined or a basic type, "" for any
	// other.
	Reflect, Name string
	// Key is the type's identity: the type written with the path of each
	// package, as two packages of one name hold two types of one Reflect.
	Key string
	// Fields are the fields of a struct that encoding/json encodes, in the
	// order it encodes them.
	Fields []JSONField
	// Elem is the type of the elements of a slice or an array, what a
	// pointer points at, or the values of a map.
	Elem *JSONType
	// MarshalJSON is the method MarshalJSON of a type of the module that
	// declares one with a value receiver, read; MarshalText the method
	// MarshalText of one that declares no MarshalJSON. A value of the type is
	// encoded by the method. Neither is read for a plan of decoding.
	MarshalJSON, MarshalText *Func
	// UnmarshalJSON is the method UnmarshalJSON of a struct type that
	// declares one with a pointer receiver, read as writing what its
	// receiver points at (see Func.WritesRecv); UnmarshalText the method
	// UnmarshalText of one that declares no UnmarshalJSON. A value of the
	// type is decoded by the method. Neither is read for a plan of encoding.
	UnmarshalJSON, UnmarshalText *Func
}

// JSONField is a field of a struct as encoding/json encodes it.
type JSONField struct {
	// Name is the key it is written with.
	Name string
	// Index is the index of the Go field in the struct.
	Index int
	// OmitEmpty and Quoted say whether the tag says omitempty, and string
	// (of a bool, an integer or a string).
	OmitEmpty, Quoted bool
	// QuotedNull0 is set for a string with the tag option string, built
	// with Go 1.27.0: a quoted string whose value is null leaves the field
	// as it is, and the bare text null is an error. From Go 1.27.1 on, only
	// the bare text null leaves it, and a quoted "null" is the string.
	QuotedNull0 bool
	T           *JSONType
}

// quotedNullOf says how the Go toolchain of the version v reads the tag
// option string on a string (see JSONField.QuotedNull0), and whether that is
// known: of Go 1.27 only.
func quotedNullOf(v string) (go1270, ok bool) {
	rest, found := strings.CutPrefix(v, "go1.27.")
	if !found {
		return false, false
	}
	n := 0
	for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
		n++
	}
	if n == 0 || n < len(rest) && rest[n] != ' ' {
		return false, false
	}
	return rest[:n] == "0", true
}

// jsonV2 reports whether a build with the GOEXPERIMENT value x has
// encoding/json written on encoding/json/v2, as Go 1.27, which the build's
// go.mod asks for, has it by default: the items are read in order, none turns
// every experiment off, and nojsonv2 this one.
func jsonV2(x string) bool {
	on := true
	for item := range strings.SplitSeq(x, ",") {
		switch strings.TrimSpace(item) {
		case "none", "nojsonv2":
			on = false
		case "jsonv2":
			on = true
		}
	}
	return on
}

// rejectJSONv1 refuses encoding/json when the build turns jsonv2 off.
func (t *fn) rejectJSONv1(pos token.Pos) {
	if x := t.r.cfg.GOEXPERIMENT; !jsonV2(x) {
		t.reject(pos, "encoding/json is not read when the module is built with GOEXPERIMENT=%s: it is then the encoding/json of Go 1.24, which is not modeled", x)
	}
}

// jsonRefused says why a function of encoding/json that is not modeled is
// refused, where there is more to say than that it is not.
var jsonRefused = map[string]string{
	"NewDecoder": "a Decoder is not modeled",
	"NewEncoder": "an Encoder is not modeled",
	"Compact":    "json.Compact writes to a bytes.Buffer, which is not modeled",
	"Indent":     "json.Indent writes to a bytes.Buffer, which is not modeled",
	"HTMLEscape": "json.HTMLEscape writes to a bytes.Buffer, which is not modeled",
}

// jsonCall reads a call of the function, or with recv the method, fo of
// encoding/json.
func (t *fn) jsonCall(e *ast.CallExpr, fo *types.Func, recv ast.Expr) Expr {
	at := t.pos(e.Pos())
	name := fo.Name()
	t.rejectJSONv1(e.Pos())
	if recv != nil || fo.Type().(*types.Signature).Recv() != nil {
		t.reject(e.Pos(), "a call of a method of encoding/json is not read: only Marshal, MarshalIndent, Unmarshal and Valid are modeled")
	}
	if why, ok := jsonRefused[name]; ok {
		t.reject(e.Pos(), "a call of json.%s is not read: %s", name, why)
	}
	switch name {
	case "Unmarshal":
		t.reject(e.Pos(), "json.Unmarshal is read only as a statement, err := json.Unmarshal(data, &x), of a local variable x that holds its zero value")
	case "Marshal", "MarshalIndent", "Valid":
	default:
		t.reject(e.Pos(), "a call of json.%s is not read: only Marshal, MarshalIndent, Unmarshal and Valid are modeled", name)
	}
	if e.Ellipsis.IsValid() {
		t.reject(e.Pos(), "a call with ... is not read")
	}
	std := &Std{Pkg: "encoding/json", Name: name, At: at}
	g := &Func{Pkg: "encoding/json", Qualified: "json." + name, At: at}
	var args []Expr
	param := func(x Expr) {
		p := Param{Name: fmt.Sprintf("a%d", len(g.Params)), Type: x.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
		args = append(args, x)
	}
	if name == "Valid" {
		param(t.bytesArg(e.Args[0], "json.Valid"))
		std.T = []Type{t.convert(e.Pos(), types.Typ[types.Bool])}
		g.Name = name
	} else {
		v := e.Args[0]
		vt := t.p.info.TypeOf(v)
		if u, ok := ast.Unparen(v).(*ast.UnaryExpr); ok && u.Op == token.AND {
			// &x and &T{...} are encoded as x and T{...} are: a pointer
			// that is not nil is encoded as what it points at.
			v = u.X
			vt = t.p.info.TypeOf(v)
			if _, isComposite := ast.Unparen(v).(*ast.CompositeLit); !isComposite {
				id, isIdent := ast.Unparen(v).(*ast.Ident)
				if !isIdent {
					t.reject(u.Pos(), "json.%s of &x is read only of a variable x or a composite literal", name)
				}
				if obj, ok := t.p.info.Uses[id].(*types.Var); !ok || !t.local(obj) {
					t.reject(u.Pos(), "json.%s of &x is read only of a local variable x", name)
				}
			}
		}
		if _, isIface := vt.Underlying().(*types.Interface); isIface {
			t.reject(v.Pos(), "json.%s of an interface is not read: encoding/json encodes the value it holds, which is not known", name)
		}
		plan := t.jsonPlan(v.Pos(), vt, false)
		std.JSON = plan
		param(t.valueFor(v, plan.T))
		if name == "MarshalIndent" {
			param(t.expr(e.Args[1]))
			param(t.expr(e.Args[2]))
		}
		std.T = []Type{t.bytesType(e.Pos()), t.convert(e.Pos(), types.Universe.Lookup("error").Type())}
		g.Name = name + "." + jsonSymbol(plan.Key)
		t.jsonCalls(g, plan)
	}
	for _, ty := range std.T {
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	return &Call{Func: g, Args: args, Results: std.T, At: at}
}

// bytesType is the type []byte, read.
func (t *fn) bytesType(pos token.Pos) Type {
	return t.convert(pos, types.NewSlice(types.Typ[types.Byte]))
}

// bytesArg reads e, given to q as a []byte.
func (t *fn) bytesArg(e ast.Expr, q string) Expr {
	x := t.expr(e)
	if x.Type().Kind != String || !x.Type().Bytes {
		t.reject(e.Pos(), "%s is read only of a []byte", q)
	}
	return x
}

// jsonCalls notes the methods a plan reads as functions g calls, and so the
// function being read does.
func (t *fn) jsonCalls(g *Func, plan *JSONType) {
	seen := map[*Func]bool{}
	var walk func(*JSONType)
	walk = func(p *JSONType) {
		for _, m := range []*Func{p.MarshalJSON, p.MarshalText, p.UnmarshalJSON, p.UnmarshalText} {
			if m == nil || seen[m] {
				continue
			}
			seen[m] = true
			g.Calls = append(g.Calls, m)
			if !t.callees[m] {
				t.callees[m] = true
				t.f.Calls = append(t.f.Calls, m)
			}
			for _, s := range m.Sentinels {
				if !t.sentinels[s] {
					t.sentinels[s] = true
					t.f.Sentinels = append(t.f.Sentinels, s)
				}
			}
		}
		if p.Elem != nil {
			walk(p.Elem)
		}
		for _, f := range p.Fields {
			walk(f.T)
		}
	}
	walk(plan)
}

// jsonSymbol is key written with letters, digits and dots only, as it is part
// of the symbols the model makes: every other character is _ and its code, so
// two keys are two symbols.
func jsonSymbol(key string) string {
	var b strings.Builder
	for _, r := range key {
		if r == '.' || r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "_%x_", r)
		}
	}
	return b.String()
}

// unmarshalCall answers e when it is a call of json.Unmarshal.
func (t *fn) unmarshalCall(e ast.Expr) (*ast.CallExpr, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil, false
	}
	fo, ok := t.p.info.Uses[sel.Sel].(*types.Func)
	if !ok || fo.Pkg() == nil || fo.Pkg().Path() != "encoding/json" || fo.Name() != "Unmarshal" {
		return nil, false
	}
	return call, true
}

// unmarshal reads err = json.Unmarshal(data, &x), with errTarget the target
// of the error, "_" when it is not kept, as x, err = <Unmarshal>(data, x).
func (t *fn) unmarshal(call *ast.CallExpr, errTarget string, at Pos) Stmt {
	t.rejectJSONv1(call.Pos())
	if call.Ellipsis.IsValid() {
		t.reject(call.Pos(), "a call with ... is not read")
	}
	if len(call.Args) != 2 {
		t.reject(call.Pos(), "json.Unmarshal is read only with its two arguments written out")
	}
	data := t.bytesArg(call.Args[0], "json.Unmarshal")
	var obj *types.Var
	if u, ok := ast.Unparen(call.Args[1]).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if id, ok := ast.Unparen(u.X).(*ast.Ident); ok {
			obj, _ = t.p.info.Uses[id].(*types.Var)
		}
	}
	if obj == nil || !t.local(obj) {
		t.reject(call.Args[1].Pos(), "json.Unmarshal is read only into &x, of a local variable x")
	}
	t.zeroAt(obj, call)
	vt := obj.Type()
	if _, isIface := vt.Underlying().(*types.Interface); isIface {
		t.reject(call.Args[1].Pos(), "json.Unmarshal into an interface is not read")
	}
	plan := t.jsonPlan(call.Args[1].Pos(), vt, true)
	x := &Var{Name: t.name(obj), T: plan.T, At: at}
	errT := t.convert(call.Pos(), types.Universe.Lookup("error").Type())
	std := &Std{Pkg: "encoding/json", Name: "Unmarshal", JSON: plan, T: []Type{plan.T, errT}, At: at}
	g := &Func{Pkg: "encoding/json", Name: "Unmarshal." + jsonSymbol(plan.Key), Qualified: "json.Unmarshal", At: at}
	for i, a := range []Expr{data, x} {
		p := Param{Name: fmt.Sprintf("a%d", i), Type: a.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
	}
	for _, ty := range std.T {
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	t.jsonCalls(g, plan)
	c := &Call{Func: g, Args: []Expr{data, x}, Results: std.T, At: at}
	return &Assign{Targets: []string{x.Name, errTarget}, Values: []Expr{c}, At: at}
}

// emptyStruct answers whether e is T{} of a struct type T: its zero value. A
// slice or a map written out empty is not nil, so it is not its zero value.
func (t *fn) emptyStruct(e ast.Expr) bool {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 0 {
		return false
	}
	_, isStruct := t.p.info.TypeOf(lit).Underlying().(*types.Struct)
	return isStruct
}

// zeroAt rejects the call of json.Unmarshal into &v unless v holds its zero
// value there: v is declared with no value, or as T{}, nothing names it
// between its declaration and the call, and every loop the call is in holds
// the declaration too.
func (t *fn) zeroAt(v *types.Var, call *ast.CallExpr) {
	var declEnd token.Pos
	ast.Inspect(t.decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, id := range n.Names {
				if t.p.info.Defs[id] == v && (len(n.Values) == 0 || len(n.Values) == len(n.Names) && t.emptyStruct(n.Values[i])) {
					declEnd = n.End()
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE || len(n.Lhs) != len(n.Rhs) {
				break
			}
			for i, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok && t.p.info.Defs[id] == v {
					if t.emptyStruct(n.Rhs[i]) {
						declEnd = n.End()
					}
				}
			}
		}
		return true
	})
	if declEnd == token.NoPos {
		t.reject(call.Pos(), "json.Unmarshal into &%s is read only when %s is declared with no value, var %s T, or as T{}", v.Name(), v.Name(), v.Name())
	}
	if declEnd > call.Pos() {
		t.reject(call.Pos(), "json.Unmarshal into &%s is not read here", v.Name())
	}
	named := false
	ast.Inspect(t.decl.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && t.p.info.Uses[id] == v && id.Pos() > declEnd && id.Pos() < call.Args[1].Pos() {
			named = true
		}
		return true
	})
	if named {
		t.reject(call.Pos(), "json.Unmarshal into &%s is read only where %s holds its zero value: nothing may name it between its declaration and the call", v.Name(), v.Name())
	}
	outside := false
	var path []ast.Node
	ast.Inspect(t.decl.Body, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		path = append(path, n)
		if n == ast.Node(call) {
			for _, p := range path {
				switch p.(type) {
				case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
					if v.Pos() < p.Pos() || v.Pos() >= p.End() {
						outside = true
					}
				}
			}
		}
		return true
	})
	if outside {
		t.reject(call.Pos(), "json.Unmarshal into &%s is read only where %s is declared in the loop the call is in", v.Name(), v.Name())
	}
}

// jsonPlan reads how encoding/json encodes a value of ty, and, with decode,
// decodes into one; pos is what a refusal points at.
func (t *fn) jsonPlan(pos token.Pos, ty types.Type, decode bool) *JSONType {
	pl := &jsonPlanner{t: t, pos: pos, decode: decode, open: map[string]bool{}}
	return pl.plan(ty)
}

type jsonPlanner struct {
	t      *fn
	pos    token.Pos
	decode bool
	open   map[string]bool
}

func (pl *jsonPlanner) reject(format string, args ...any) {
	pl.t.reject(pl.pos, format, args...)
}

func (pl *jsonPlanner) plan(ty types.Type) *JSONType {
	ty = types.Unalias(ty)
	spell, key := reflectString(ty), types.TypeString(ty, nil)
	if n, ok := ty.(*types.Named); ok {
		if n.Obj().Pkg() == nil {
			pl.reject("encoding/json of %s is not read", spell)
		}
		if !pl.t.r.InModule(n.Obj().Pkg().Path()) {
			pl.reject("encoding/json of %s is not read: it is a type of %s, outside the module", spell, n.Obj().Pkg().Path())
		}
		if n.TypeArgs().Len() > 0 {
			pl.reject("generics are not read")
		}
		if pl.open[key] {
			pl.reject("encoding/json of %s, which holds itself, is not read", spell)
		}
		pl.open[key] = true
		defer delete(pl.open, key)
	}
	out := &JSONType{Reflect: spell, Key: key}
	if u, ok := ty.Underlying().(*types.Pointer); ok {
		// A pointer is encoded as null or as what it points at, whose
		// methods are what encoding/json calls.
		out.Kind = JSONPointer
		out.Elem = pl.plan(u.Elem())
		out.T = pl.t.convert(pl.pos, ty)
		return out
	}
	switch n := ty.(type) {
	case *types.Named:
		out.Name = n.Obj().Name()
	case *types.Basic:
		out.Name = types.Typ[n.Kind()].Name()
	}
	pl.methods(ty, out)
	switch u := ty.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			out.Kind = JSONBool
		case u.Info()&types.IsString != 0:
			out.Kind = JSONString
		case u.Kind() == types.Uintptr:
			pl.reject("encoding/json of a uintptr is not read")
		case u.Info()&types.IsUnsigned != 0:
			out.Kind = JSONUint
		case u.Info()&types.IsInteger != 0:
			out.Kind = JSONInt
		case u.Info()&types.IsFloat != 0:
			pl.reject("encoding/json of floating point is not read")
		default:
			pl.reject("encoding/json of %s is not read", spell)
		}
	case *types.Struct:
		if out.Name == "" {
			pl.reject("encoding/json of a struct with no name is not read")
		}
		out.Kind = JSONStruct
		if pl.decode && out.UnmarshalJSON == nil && out.UnmarshalText == nil || !pl.decode && out.MarshalJSON == nil && out.MarshalText == nil {
			out.Fields = pl.fields(ty, u)
		}
	case *types.Slice:
		if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Uint8 {
			pl.reject("encoding/json of a []byte, which it writes in base64, is not read")
		}
		if isSeq(u.Elem()) {
			pl.reject("encoding/json of a slice of slices or of arrays is not read")
		}
		out.Kind = JSONSlice
		out.Elem = pl.plan(u.Elem())
	case *types.Map:
		// The keys are strings without methods, as the reader reads a map.
		out.Kind = JSONMap
		out.Elem = pl.plan(u.Elem())
	case *types.Array:
		// An array of bytes is written as numbers, as any other is.
		if isSeq(u.Elem()) {
			pl.reject("encoding/json of an array of slices or of arrays is not read")
		}
		out.Kind = JSONArray
		out.Elem = pl.plan(u.Elem())
	case *types.Interface:
		pl.reject("encoding/json of an interface is not read: the value it holds is not known")
	default:
		pl.reject("encoding/json of %s is not read", spell)
	}
	out.T = pl.t.convert(pl.pos, ty)
	if pl.decode && decodedByMethod(out) {
		// Not how the type is encoded, which has the key alone.
		out.Key += unmarshalMark
	}
	return out
}

// unmarshalMark ends the key of a plan of decoding where a method decodes a
// value, of the type or of one it holds: the plan is not the type's plan of
// encoding read backwards.
const unmarshalMark = " (with UnmarshalJSON or UnmarshalText)"

// decodedByMethod reports whether a method decodes a value of the plan jt, or
// one it holds.
func decodedByMethod(jt *JSONType) bool {
	if jt.UnmarshalJSON != nil || jt.UnmarshalText != nil || strings.HasSuffix(jt.Key, unmarshalMark) {
		return true
	}
	if jt.Elem != nil && decodedByMethod(jt.Elem) {
		return true
	}
	for _, f := range jt.Fields {
		if decodedByMethod(f.T) {
			return true
		}
	}
	return false
}

// methods reads the methods of ty that encoding/json calls: MarshalJSON or
// MarshalText, declared on ty with a value receiver; the others are refused.
func (pl *jsonPlanner) methods(ty types.Type, out *JSONType) {
	vals := types.NewMethodSet(ty)
	ptrs := types.NewMethodSet(types.NewPointer(ty))
	for _, m := range []string{"MarshalJSONTo", "UnmarshalJSONFrom", "AppendText"} {
		if ptrs.Lookup(nil, m) != nil {
			pl.reject("encoding/json of %s, which has the method %s, is not read", out.Reflect, m)
		}
	}
	for _, m := range []string{"MarshalJSON", "MarshalText", "UnmarshalJSON", "UnmarshalText"} {
		sel := ptrs.Lookup(nil, m)
		if sel == nil {
			continue
		}
		fo := sel.Obj().(*types.Func)
		if !jsonMethodSig(m, fo.Type().(*types.Signature)) {
			// Not the method of the interface encoding/json looks for.
			continue
		}
		if strings.HasPrefix(m, "Unmarshal") {
			if !pl.decode || m == "UnmarshalText" && out.UnmarshalJSON != nil {
				// Encoding does not call it; UnmarshalJSON comes first.
				continue
			}
			if len(sel.Index()) > 1 {
				pl.reject("%s has the method %s of an embedded field, which is not read", out.Reflect, m)
			}
			if _, isPtr := fo.Signature().Recv().Type().(*types.Pointer); !isPtr {
				pl.reject("%s.%s has a value receiver, which is not read: what json.Unmarshal decodes into is not written", out.Reflect, m)
			}
			if _, isStruct := ty.Underlying().(*types.Struct); !isStruct {
				pl.reject("%s.%s is a method of a type that is not a struct, which is not read", out.Reflect, m)
			}
			f := pl.t.readMethod(pl.pos, fo, out.Reflect, true)
			if m == "UnmarshalJSON" {
				out.UnmarshalJSON = f
			} else {
				out.UnmarshalText = f
			}
			continue
		}
		if pl.decode || m == "MarshalText" && out.MarshalJSON != nil {
			// Decoding does not call it; MarshalJSON comes first.
			continue
		}
		if len(sel.Index()) > 1 {
			pl.reject("%s has the method %s of an embedded field, which is not read", out.Reflect, m)
		}
		if vals.Lookup(nil, m) == nil {
			pl.reject("%s.%s has a pointer receiver, which is not read: encoding/json calls it only where the value can be addressed", out.Reflect, m)
		}
		if _, isStruct := fo.Signature().Recv().Type().Underlying().(*types.Struct); !isStruct {
			pl.reject("%s.%s is a method of a type that is not a struct, which is not read", out.Reflect, m)
		}
		f := pl.t.readMethod(pl.pos, fo, out.Reflect, false)
		if m == "MarshalJSON" {
			out.MarshalJSON = f
		} else {
			out.MarshalText = f
		}
	}
}

// jsonMethodSig reports whether sig is the signature encoding/json's
// interface for the method m has.
func jsonMethodSig(m string, sig *types.Signature) bool {
	isBytes := func(t types.Type) bool { return types.Identical(t, types.NewSlice(types.Typ[types.Byte])) }
	isErr := func(t types.Type) bool { return types.Identical(t, types.Universe.Lookup("error").Type()) }
	switch m {
	case "MarshalJSON", "MarshalText":
		return sig.Params().Len() == 0 && sig.Results().Len() == 2 && isBytes(sig.Results().At(0).Type()) && isErr(sig.Results().At(1).Type())
	}
	return sig.Params().Len() == 1 && sig.Results().Len() == 1 && isBytes(sig.Params().At(0).Type()) && isErr(sig.Results().At(0).Type())
}

// readMethod reads the method fo of a type of the module, which encoding/json
// calls: it has no loop and does not call itself. With writes, it is read as
// writing what its receiver points at (see Func.WritesRecv).
func (t *fn) readMethod(pos token.Pos, fo *types.Func, of string, writes bool) *Func {
	recv := types.Unalias(fo.Type().(*types.Signature).Recv().Type())
	if p, isPtr := recv.(*types.Pointer); isPtr {
		recv = types.Unalias(p.Elem())
	}
	named, ok := recv.(*types.Named)
	if !ok {
		t.reject(pos, "%s.%s is not read", of, fo.Name())
	}
	name := named.Obj().Name() + "." + fo.Name()
	if writes {
		name += writesRecv
	}
	key := fo.Pkg().Path() + "\x00" + name
	if t.r.active[key] != nil {
		t.reject(pos, "%s.%s encodes or decodes a value of its own type, which is not read", of, fo.Name())
	}
	res := t.r.read(fo.Pkg().Path(), name)
	if res.rej != nil {
		rej := *res.rej
		rej.Via = append([]string{t.f.Qualified}, rej.Via...)
		panic(stop{&rej})
	}
	if len(res.f.InOut) > 0 {
		t.reject(pos, "%s, which encoding/json calls, writes through a pointer, which is not read", res.f.Qualified)
	}
	if res.f.Loops || res.f.Recursive {
		t.reject(pos, "%s, which encoding/json calls, is read only when it has no loop and does not call itself", res.f.Qualified)
	}
	return res.f
}

// fields reads the fields of the struct ty as encoding/json/v2's
// makeStructFields finds them under the options of encoding/json: the exported
// fields, in the order they are declared, but those tagged "-". Of a tag, a
// name is read that needs no escaping, and the options omitempty and string,
// the latter of a bool, an integer or a string with no method encoding/json
// calls; anything else in a tag is refused, as is an embedded field, a field
// whose name another field has, and a struct with no field encoding/json
// writes but which has fields (encoding/json/v2 has more to say of those).
func (pl *jsonPlanner) fields(ty types.Type, st *types.Struct) []JSONField {
	var out []JSONField
	seen := map[string]string{}
	of := reflectString(ty)
	for i := range st.NumFields() {
		sf := st.Field(i)
		tag, hasTag := reflectTagLookup(st.Tag(i), "json")
		if tag == "-" {
			continue
		}
		if sf.Embedded() {
			pl.reject("encoding/json of %s, which embeds %s, is not read", of, sf.Name())
		}
		if !sf.Exported() {
			continue
		}
		name := sf.Name()
		var omitEmpty, quoted bool
		if hasTag && tag != "" {
			opts := tag
			if !strings.HasPrefix(tag, ",") {
				n := strings.IndexAny(tag, ",\\'\"`")
				if n < 0 {
					n = len(tag)
				}
				if n < len(tag) && tag[n] != ',' {
					pl.reject("the json tag %q of %s.%s, which quotes the name, is not read", tag, of, sf.Name())
				}
				name, opts = tag[:n], tag[n:]
			}
			for opts != "" {
				var o string
				o, opts, _ = strings.Cut(opts[1:], ",")
				if opts != "" {
					opts = "," + opts
				}
				switch o {
				case "omitempty":
					omitEmpty = true
				case "string":
					quoted = true
				default:
					pl.reject("the option %q of the json tag of %s.%s is not read: only omitempty and string are", o, of, sf.Name())
				}
			}
		}
		if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool {
			return r < ' ' || strings.ContainsRune("\"\\<>&\u2028\u2029", r)
		}) {
			pl.reject("the JSON name %q of %s.%s, which encoding/json escapes, is not read", name, of, sf.Name())
		}
		if other, ok := seen[name]; ok {
			pl.reject("the fields %s and %s of %s have one JSON name, %q, which is not read", other, sf.Name(), of, name)
		}
		seen[name] = sf.Name()
		f := JSONField{Name: name, Index: i, OmitEmpty: omitEmpty, Quoted: quoted, T: pl.plan(sf.Type())}
		if quoted {
			if k := f.T.Kind; k != JSONBool && k != JSONInt && k != JSONUint && k != JSONString {
				pl.reject("the json tag string on %s.%s, of %s, is not read: only of a bool, an integer or a string", of, sf.Name(), f.T.Reflect)
			}
			if f.T.MarshalJSON != nil || f.T.MarshalText != nil {
				pl.reject("the json tag string on %s.%s, whose type %s has a method MarshalJSON or MarshalText, is not read", of, sf.Name(), f.T.Reflect)
			}
			if f.T.Kind == JSONString && pl.decode {
				v := pl.t.r.cfg.GoVersion
				go1270, ok := quotedNullOf(v)
				if !ok {
					pl.reject("the json tag string on %s.%s, a string, is not read when the module is built with %s: what encoding/json does with it changed in Go 1.27.1, and is modeled for Go 1.27", of, sf.Name(), cmp.Or(v, "a Go of a version not known"))
				}
				f.QuotedNull0 = go1270
			}
		}
		out = append(out, f)
	}
	if len(out) == 0 && st.NumFields() > 0 {
		pl.reject("encoding/json of %s, which has no field it writes, is not read", of)
	}
	return out
}

// reflectTagLookup is reflect.StructTag.Lookup.
func reflectTagLookup(tag, key string) (string, bool) {
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := tag[:i]
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		qvalue := tag[:i+1]
		tag = tag[i+1:]
		if key == name {
			value, err := strconv.Unquote(qvalue)
			if err != nil {
				break
			}
			return value, true
		}
	}
	return "", false
}

// FoldRune is encoding/json's foldRune: the least of the runes
// unicode.SimpleFold goes round from r.
func FoldRune(r rune) rune {
	for {
		r2 := unicode.SimpleFold(r)
		if r2 <= r {
			return r2
		}
		r = r2
	}
}

// isSeq reports whether t is a slice or an array.
func isSeq(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Slice, *types.Array:
		return true
	}
	return false
}

// reflectString is how reflect writes the type t.
func reflectString(t types.Type) string {
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		if u.Obj().Pkg() == nil {
			return u.Obj().Name()
		}
		return u.Obj().Pkg().Name() + "." + u.Obj().Name()
	case *types.Basic:
		return types.Typ[u.Kind()].Name()
	case *types.Slice:
		return "[]" + reflectString(u.Elem())
	case *types.Pointer:
		return "*" + reflectString(u.Elem())
	}
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}
