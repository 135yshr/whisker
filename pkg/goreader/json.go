package goreader

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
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
// The types read are bool, the integer types, string, the structs of the
// module, slices of these, and the types of the module whose underlying type
// is one of them. A struct's fields are those encoding/json's typeFields
// finds, with their tags: a name, omitempty, string and "-". A type of the
// module with a MarshalJSON or MarshalText method declared on it, with a value
// receiver, is encoded by that method, read as any function is. Everything
// else is refused: a map, an array, a pointer that may be nil, an interface,
// a float, a slice of bytes (which encoding/json writes in base64), a slice
// of slices, a type of another package (time.Time, json.Number, ...), a method
// with a pointer receiver or one an embedded field gives, and UnmarshalJSON
// and UnmarshalText, which write through their receiver.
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
	// Fields are the fields of a struct that encoding/json encodes, in the
	// order it encodes them.
	Fields []JSONField
	// Elem is the type of the elements of a slice.
	Elem *JSONType
	// MarshalJSON is the method MarshalJSON of a type of the module that
	// declares one with a value receiver, read; MarshalText the method
	// MarshalText of one that declares no MarshalJSON. A value of the type is
	// encoded by the method. Neither is read for a plan of decoding.
	MarshalJSON, MarshalText *Func
}

// JSONField is a field of a struct as encoding/json encodes it.
type JSONField struct {
	// Name is the key it is written with, and Folded the key folded as
	// encoding/json folds a key it decodes that names no field exactly.
	Name, Folded string
	// Index are the indexes of the Go fields from the struct to the field:
	// one, or more for a field of an embedded struct. Through are the Go names
	// of the embedded fields on the way, which encoding/json's errors name.
	Index   []int
	Through []string
	// OmitEmpty and Quoted say whether the tag says omitempty, and string
	// (of a bool, an integer or a string).
	OmitEmpty, Quoted bool
	T                 *JSONType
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
		g.Name = name + "." + plan.Reflect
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
		for _, m := range []*Func{p.MarshalJSON, p.MarshalText} {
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
	if call.Ellipsis.IsValid() {
		t.reject(call.Pos(), "a call with ... is not read")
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
	if _, isPtr := vt.Underlying().(*types.Pointer); isPtr {
		t.reject(call.Args[1].Pos(), "json.Unmarshal into a pointer is not read: it may be nil")
	}
	plan := t.jsonPlan(call.Args[1].Pos(), vt, true)
	x := &Var{Name: t.name(obj), T: plan.T, At: at}
	errT := t.convert(call.Pos(), types.Universe.Lookup("error").Type())
	std := &Std{Pkg: "encoding/json", Name: "Unmarshal", JSON: plan, T: []Type{plan.T, errT}, At: at}
	g := &Func{Pkg: "encoding/json", Name: "Unmarshal." + plan.Reflect, Qualified: "json.Unmarshal", At: at}
	for i, a := range []Expr{data, x} {
		p := Param{Name: fmt.Sprintf("a%d", i), Type: a.Type()}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: p.Type, At: at})
	}
	for _, ty := range std.T {
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	c := &Call{Func: g, Args: []Expr{data, x}, Results: std.T, At: at}
	return &Assign{Targets: []string{x.Name, errTarget}, Values: []Expr{c}, At: at}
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
			for _, id := range n.Names {
				if t.p.info.Defs[id] == v && len(n.Values) == 0 {
					declEnd = n.End()
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE || len(n.Lhs) != len(n.Rhs) {
				break
			}
			for i, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok && t.p.info.Defs[id] == v {
					if lit, ok := ast.Unparen(n.Rhs[i]).(*ast.CompositeLit); ok && len(lit.Elts) == 0 {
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
					if !(p.Pos() <= v.Pos() && v.Pos() < p.End()) {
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
	spell := reflectString(ty)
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
		if pl.open[spell] {
			pl.reject("encoding/json of %s, which holds itself, is not read", spell)
		}
		pl.open[spell] = true
		defer delete(pl.open, spell)
	}
	out := &JSONType{Reflect: spell}
	if n, ok := ty.(*types.Named); ok {
		out.Name = n.Obj().Name()
	} else if b, ok := ty.(*types.Basic); ok {
		out.Name = types.Typ[b.Kind()].Name()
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
		if pl.decode || out.MarshalJSON == nil && out.MarshalText == nil {
			out.Fields = pl.fields(ty, u)
		}
	case *types.Slice:
		if b, ok := u.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Uint8 {
			pl.reject("encoding/json of a []byte, which it writes in base64, is not read")
		}
		if _, ok := u.Elem().Underlying().(*types.Slice); ok {
			pl.reject("encoding/json of a slice of slices is not read")
		}
		out.Kind = JSONSlice
		out.Elem = pl.plan(u.Elem())
	case *types.Map:
		pl.reject("encoding/json of a map is not read")
	case *types.Array:
		pl.reject("encoding/json of an array is not read")
	case *types.Pointer:
		pl.reject("encoding/json of a pointer is not read: it may be nil")
	case *types.Interface:
		pl.reject("encoding/json of an interface is not read: the value it holds is not known")
	default:
		pl.reject("encoding/json of %s is not read", spell)
	}
	out.T = pl.t.convert(pl.pos, ty)
	return out
}

// methods reads the methods of ty that encoding/json calls: MarshalJSON or
// MarshalText, declared on ty with a value receiver; the others are refused.
func (pl *jsonPlanner) methods(ty types.Type, out *JSONType) {
	vals := types.NewMethodSet(ty)
	ptrs := types.NewMethodSet(types.NewPointer(ty))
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
			if pl.decode {
				pl.reject("json.Unmarshal into %s, which has the method %s, is not read: it writes through its receiver", out.Reflect, m)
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
		f := pl.t.readMethod(pl.pos, fo, out.Reflect)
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
// calls: it has no loop and does not call itself.
func (t *fn) readMethod(pos token.Pos, fo *types.Func, of string) *Func {
	recv := fo.Type().(*types.Signature).Recv().Type()
	named, ok := types.Unalias(recv).(*types.Named)
	if !ok {
		t.reject(pos, "%s.%s is not read", of, fo.Name())
	}
	name := named.Obj().Name() + "." + fo.Name()
	key := fo.Pkg().Path() + "\x00" + name
	if t.r.active[key] != nil {
		t.reject(pos, "%s.%s encodes a value of its own type, which is not read", of, fo.Name())
	}
	res := t.r.read(fo.Pkg().Path(), name)
	if res.rej != nil {
		rej := *res.rej
		rej.Via = append([]string{t.f.Qualified}, rej.Via...)
		panic(stop{&rej})
	}
	if res.f.Loops || res.f.Recursive {
		t.reject(pos, "%s, which encoding/json calls, is read only when it has no loop and does not call itself", res.f.Qualified)
	}
	return res.f
}

// fields ports encoding/json's typeFields: the fields of the struct ty,
// those of embedded structs promoted as Go promotes them, and of two with
// one name, the one Go's rules (and the tags) make dominant, or neither.
func (pl *jsonPlanner) fields(ty types.Type, st *types.Struct) []JSONField {
	type field struct {
		JSONField
		tag bool
		typ types.Type
	}
	type level struct {
		typ     types.Type
		st      *types.Struct
		index   []int
		through []string
	}
	key := func(t types.Type) string { return types.TypeString(unaliased(t), nil) }
	var current []level
	next := []level{{typ: ty, st: st}}
	var count, nextCount map[string]int
	visited := map[string]bool{}
	var fields []field
	for len(next) > 0 {
		current, next = next, nil
		count, nextCount = nextCount, map[string]int{}
		for _, f := range current {
			if visited[key(f.typ)] {
				continue
			}
			visited[key(f.typ)] = true
			for i := range f.st.NumFields() {
				sf := f.st.Field(i)
				ft := sf.Type()
				_, isPtr := ft.Underlying().(*types.Pointer)
				if sf.Embedded() {
					if isPtr {
						pl.reject("encoding/json of %s, which embeds a pointer, is not read: it may be nil", reflectString(f.typ))
					}
					if _, isStruct := ft.Underlying().(*types.Struct); !sf.Exported() && !isStruct {
						continue
					}
				} else if !sf.Exported() {
					continue
				}
				tag := reflectTagGet(f.st.Tag(i), "json")
				if tag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if !isValidJSONTag(name) {
					name = ""
				}
				if tagHas(opts, "omitzero") {
					pl.reject("the json tag omitzero is not read (on %s.%s)", reflectString(f.typ), sf.Name())
				}
				if isPtr {
					pl.reject("encoding/json of %s, whose field %s is a pointer, is not read: it may be nil", reflectString(f.typ), sf.Name())
				}
				index := append(slices.Clone(f.index), i)
				fst, ftIsStruct := ft.Underlying().(*types.Struct)
				if name != "" || !sf.Embedded() || !ftIsStruct {
					tagged := name != ""
					if name == "" {
						name = sf.Name()
					}
					quoted := false
					if tagHas(opts, "string") {
						if b, ok := ft.Underlying().(*types.Basic); ok && b.Info()&(types.IsBoolean|types.IsInteger|types.IsString|types.IsFloat) != 0 {
							quoted = true
						}
					}
					fields = append(fields, field{JSONField: JSONField{
						Name:      name,
						Folded:    foldJSONName(name),
						Index:     index,
						Through:   slices.Clone(f.through),
						OmitEmpty: tagHas(opts, "omitempty"),
						Quoted:    quoted,
					}, tag: tagged, typ: ft})
					if count[key(f.typ)] > 1 {
						// Two embedded structs of one type at one depth
						// give each field twice, and the two annihilate.
						fields = append(fields, fields[len(fields)-1])
					}
					continue
				}
				nextCount[key(ft)]++
				if nextCount[key(ft)] == 1 {
					next = append(next, level{typ: ft, st: fst, index: index, through: append(slices.Clone(f.through), sf.Name())})
				}
			}
		}
	}
	slices.SortFunc(fields, func(a, b field) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		if c := cmp.Compare(len(a.Index), len(b.Index)); c != 0 {
			return c
		}
		if a.tag != b.tag {
			if a.tag {
				return -1
			}
			return +1
		}
		return slices.Compare(a.Index, b.Index)
	})
	var out []field
	for advance, i := 0, 0; i < len(fields); i += advance {
		for advance = 1; i+advance < len(fields) && fields[i+advance].Name == fields[i].Name; advance++ {
		}
		fs := fields[i : i+advance]
		if len(fs) > 1 && len(fs[0].Index) == len(fs[1].Index) && fs[0].tag == fs[1].tag {
			continue
		}
		out = append(out, fs[0])
	}
	slices.SortFunc(out, func(a, b field) int { return slices.Compare(a.Index, b.Index) })
	res := make([]JSONField, len(out))
	for i, f := range out {
		f.T = pl.plan(f.typ)
		if f.Quoted && (f.T.MarshalJSON != nil || f.T.MarshalText != nil) {
			pl.reject("the json tag string on a field of %s, which has a method MarshalJSON or MarshalText, is not read", f.T.Reflect)
		}
		res[i] = f.JSONField
	}
	return res
}

// reflectTagGet is reflect.StructTag.Get.
func reflectTagGet(tag, key string) string {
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
			return value
		}
	}
	return ""
}

// tagHas is encoding/json's tagOptions.Contains.
func tagHas(opts, name string) bool {
	for opts != "" {
		var o string
		o, opts, _ = strings.Cut(opts, ",")
		if o == name {
			return true
		}
	}
	return false
}

// isValidJSONTag is encoding/json's isValidTag.
func isValidJSONTag(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c):
		case !unicode.IsLetter(c) && !unicode.IsDigit(c):
			return false
		}
	}
	return true
}

// foldJSONName is encoding/json's foldName.
func foldJSONName(s string) string {
	var out []byte
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			out = append(out, c)
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		out = utf8.AppendRune(out, FoldRune(r))
		i += n
	}
	return string(out)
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
