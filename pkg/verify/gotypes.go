package verify

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go string is a String of the solver's, as a Whisker one is: a sequence of
// bytes (see strings.go), so a string handed from one to the other is the same
// term. Its byte at an index is byte_at, a function the solver knows nothing
// of but what is stated of it: for the first bytesUnrolled indexes, that it is
// the character there (as toBytes says of its list), and, for each filter of
// the bytes of a string that keeps none, that no byte at an index in range
// passes (see byteFilterLemma). A fact about every index would tie each byte
// to str.at, a quantifier over the string's characters that the solver does
// not finish with.
//
// A struct of the module is a datatype of the solver's, one constructor of a
// selector per field. A pointer is one too, nil or a pointer to the value it
// points at: the reader reads no write through a pointer, no address of a
// variable and no comparison of two pointers, so a pointer is that value. A
// Go error is a GoError: a number and a message. nil is 0 and "", one of the
// module's sentinel errors (see goreader) its ID and message, and an error a
// modeled function of the standard library makes, as encoding/json does,
// errorMade and its message: a value no comparison the reader reads (with nil
// or a sentinel) finds equal to anything else.

// errorSort is the sort of a Go error.
var errorSort = sort{data: &dataSort{name: "GoError", same: "go:error", base: "GoError", show: "error", isStruct: true,
	variants: []variantSort{{name: "error", show: "error", ctor: "goerr", fields: []fieldSort{
		{name: "id", sel: "goerr_id", sort: sort{bits: 32}},
		{name: "msg", sel: "goerr_msg", sort: stringSort},
	}}}}}

// errorMade is the number of an error a modeled function makes.
const errorMade = 0xffffffff

// errorLit is the GoError of the number id and the message msg.
func errorLit(id int64, msg string) string {
	return fmt.Sprintf("(goerr %s %s)", bvLit(id, sort{bits: 32}), stringLit(msg))
}

// nilError is the GoError nil is.
var nilError = errorLit(0, "")

// errorMessage is the message of the GoError term err: "" for nil.
func errorMessage(err string) string { return "(goerr_msg " + err + ")" }

// isNilError is whether the GoError term err is nil.
func isNilError(err string) string {
	return fmt.Sprintf("(= (goerr_id %s) %s)", err, bvLit(0, sort{bits: 32}))
}

// GoTypeSource is what the Go packages may also offer verify: a type of the
// user's module as the reader reads a value of it, and the module's sentinel
// errors.
type GoTypeSource interface {
	ReadGoType(path, name string) (goreader.Type, *goreader.Rejection)
	Sentinel(path, name string) (*goreader.Sentinel, *goreader.Rejection)
}

// goSort is the sort of a Go value of type ty.
func (t *translator) goSort(ty goreader.Type) sort {
	t.newly = t.newly || ty.Large()
	switch ty.Kind {
	case goreader.Bool:
		return boolSort
	case goreader.String:
		t.usesStrings = true
		return stringSort
	case goreader.Error:
		t.usesStrings = true
		t.need(errorSort)
		return errorSort
	case goreader.TimeKind:
		t.useTime()
		return timeSort
	case goreader.LocationKind:
		t.useTime()
		return locSort
	case goreader.Struct, goreader.SliceKind, goreader.ArrayKind, goreader.PointerKind, goreader.MapKind, goreader.InterfaceKind:
		if t.sorts == nil {
			t.sorts = newSortReader(nil)
		}
		s := t.sorts.goField(ty)
		t.need(s)
		return s
	}
	return sort{bits: ty.Bits, signed: ty.Signed}
}

// goField is the sort of a Go value of type ty held in a struct or a slice:
// what goSort says, without declaring it.
func (r *sortReader) goField(ty goreader.Type) sort {
	switch ty.Kind {
	case goreader.Bool:
		return boolSort
	case goreader.String:
		return stringSort
	case goreader.Struct:
		return r.goData(ty)
	case goreader.SliceKind, goreader.ArrayKind:
		el := r.goField(*ty.Elem)
		return sort{elem: &el}
	case goreader.PointerKind:
		return r.goPtr(ty)
	case goreader.InterfaceKind:
		return r.goIface(ty)
	case goreader.MapKind:
		return r.goMap(ty)
	case goreader.TimeKind:
		return timeSort
	case goreader.LocationKind:
		return locSort
	}
	return sort{bits: ty.Bits, signed: ty.Signed}
}

// goPtr is the datatype of a pointer: nil, or a pointer to the value it
// points at, which nothing writes through (see goreader), built once for
// what it points at.
func (r *sortReader) goPtr(ty goreader.Type) sort {
	el := r.goField(*ty.Elem)
	same := "goptr:" + el.same()
	if s, ok := r.built[same]; ok {
		return s
	}
	name := "GoPtr_" + symbolPart(el.tag())
	show := "*" + ty.Elem.Go
	d := &dataSort{name: name, same: same, base: name, show: show, variants: []variantSort{
		{name: "nil", show: "nil", ctor: name + "_nil"},
		{name: "ptr", show: "&", ctor: name + "_ptr", fields: []fieldSort{{name: "deref", sel: name + "_deref", sort: el}}},
	}}
	r.built[same] = sort{data: d}
	return r.built[same]
}

// isGoPtr reports whether the sort is of a Go pointer.
func isGoPtr(s sort) bool {
	return s.data != nil && strings.HasPrefix(s.data.same, "goptr:")
}

// goIface is the datatype of an interface that has a model: nil, or the model,
// whose state is not in the value but in the call (see modelRun).
func (r *sortReader) goIface(ty goreader.Type) sort {
	same := "goiface:" + ty.Key
	if s, ok := r.built[same]; ok {
		return s
	}
	r.goStructs++
	name := fmt.Sprintf("GoIface%d_%s", r.goStructs, symbolPart(ty.Go))
	r.built[same] = sort{data: &dataSort{name: name, same: same, base: name, show: ty.Go, variants: []variantSort{
		{name: "nil", show: "nil", ctor: name + "_nil"},
		{name: "model", show: "the model of " + ty.Go, ctor: name + "_model"},
	}}}
	return r.built[same]
}

// isGoIface reports whether the sort is of an interface that has a model.
func isGoIface(s sort) bool {
	return s.data != nil && strings.HasPrefix(s.data.same, "goiface:")
}

// ifaceModel is the model as a value of the interface sort s.
func ifaceModel(s sort) string { return s.data.variants[1].ctor }

// ptrNil is the nil of the pointer or interface sort s.
func ptrNil(s sort) string { return s.data.variants[0].ctor }

// ptrTo is the pointer of the sort s to the value x.
func ptrTo(s sort, x string) string { return s.data.variants[1].build([]string{x}) }

// isNilPtr is whether x, of the pointer or interface sort s, is nil.
func isNilPtr(s sort, x string) string {
	return fmt.Sprintf("((_ is %s) %s)", ptrNil(s), x)
}

// deref is what the pointer x of the sort s points at, where it is not nil.
func deref(s sort, x string) val {
	f := s.data.variants[1].fields[0]
	return val{term: fmt.Sprintf("(%s %s)", f.sel, x), sort: f.sort}
}

// goData is the datatype of a struct of the module, built once for its Key.
func (r *sortReader) goData(ty goreader.Type) sort {
	same := "go:" + ty.Key
	if s, ok := r.built[same]; ok {
		return s
	}
	r.goStructs++
	show := strings.TrimPrefix(ty.Go, "*")
	name := fmt.Sprintf("Go%d_%s", r.goStructs, symbolPart(show))
	d := &dataSort{name: name, same: same, base: name, show: show, isStruct: true}
	v := variantSort{name: show, show: show, ctor: name}
	for _, f := range ty.Fields {
		v.fields = append(v.fields, fieldSort{name: f.Name, sel: name + "." + f.Name, sort: r.goField(f.Type)})
	}
	// Of a slice field, the model keeps two more: whether it is nil, and
	// the elements past its length that its array holds and encoding/json
	// would decode into (see jsondec.go). Nothing else reads them.
	for i, f := range ty.Fields {
		if f.Type.Kind == goreader.SliceKind {
			v.fields = append(v.fields,
				fieldSort{name: f.Name + "$nil", sel: name + "." + f.Name + "$nil", sort: boolSort, hidden: true, of: i},
				fieldSort{name: f.Name + "$tail", sel: name + "." + f.Name + "$tail", sort: v.fields[i].sort, hidden: true, of: i})
		}
	}
	d.variants = []variantSort{v}
	r.built[same] = sort{data: d}
	return r.built[same]
}

// symbolPart keeps the letters and digits of s, for a part of a symbol.
func symbolPart(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// goType is the sort of a value of the Go type g, a struct of the user's
// module that the reader reads; why says why it is not one.
func (r *sortReader) goType(g types.GoType) (s sort, why string) {
	var src GoTypeSource
	if r.info != nil {
		src, _ = r.info.GoPackages.(GoTypeSource)
	}
	if src == nil || g.Pointee != nil || g.Pkg == "" {
		return sort{}, fmt.Sprintf("the Go type %s is not supported", g)
	}
	ty, rej := src.ReadGoType(g.Pkg, g.Name)
	if rej != nil {
		return sort{}, fmt.Sprintf("the Go type %s is not supported: %s", g, rej.Error())
	}
	if ty.Kind != goreader.Struct {
		return sort{}, fmt.Sprintf("the Go type %s is not supported: only a struct of the module is", g)
	}
	return r.goData(ty), ""
}

// goZero is the zero value of a Go type: of an array, its elements' zero
// values, and of a pointer, nil. It also stands for the results of a
// function every path of which panics, which no run reaches.
func (t *translator) goZero(ty goreader.Type) val {
	s := t.goSort(ty)
	switch ty.Kind {
	case goreader.Bool:
		return val{term: "false", sort: s}
	case goreader.String:
		return val{term: `""`, sort: s}
	case goreader.Struct:
		fields := make([]val, len(ty.Fields))
		for i, f := range ty.Fields {
			fields[i] = t.goZero(f.Type)
		}
		return val{term: t.goBuild(s, fields), sort: s}
	case goreader.SliceKind:
		return val{term: nilOf(s), sort: s, isNil: "true"}
	case goreader.ArrayKind:
		if ty.Len == 0 {
			return val{term: nilOf(s), sort: s, isNil: "false"}
		}
		el := t.goZero(*ty.Elem)
		term := nilOf(s)
		for range ty.Len {
			term = fmt.Sprintf("(cons_%s %s %s)", s.smt(), el.term, term)
		}
		return val{term: term, sort: s, isNil: "false"}
	case goreader.Error:
		return val{term: nilError, sort: s}
	case goreader.PointerKind, goreader.InterfaceKind:
		return val{term: ptrNil(s), sort: s}
	case goreader.MapKind:
		return val{term: mapNil(s), sort: s}
	case goreader.TimeKind:
		return val{term: "(gotime 0 0 loc_utc)", sort: s}
	case goreader.LocationKind:
		return val{term: "loc_nil", sort: s}
	}
	return val{term: bvLit(0, s), sort: s}
}

// sentinel translates a member that names a sentinel error of the module:
// the String of its message, which is also the Go error it is, its ID and
// message, for == with a Go error (errorIs).
func (t *translator) sentinel(e *ast.MemberExpr, m types.GoMember) (val, error) {
	written := ast.ExprString(e)
	src, ok := t.info.GoPackages.(GoTypeSource)
	if !ok {
		return val{}, unsup("%s is not supported: the Go packages it was checked with are not at hand", written)
	}
	s, rej := src.Sentinel(m.Path, m.Name)
	if rej != nil {
		return val{}, unsup("%s is not supported: %s", written, rej.Error())
	}
	// Another name of an error of the standard library was not read before.
	t.newly = t.newly || s.Pkg != m.Path
	t.usesStrings = true
	t.need(errorSort)
	return val{term: stringLit(s.Message), sort: stringSort, goErr: sentinelErr(s)}, nil
}

// sentinelErr is the GoError term of a sentinel. A goErr that is one is known
// to be that sentinel, and no error the standard library made.
func sentinelErr(s *goreader.Sentinel) string {
	return errorLit(int64(s.ID), s.Message)
}

// isSentinelErr reports whether the GoError term e is a sentinel's.
func isSentinelErr(e string) bool {
	return strings.HasPrefix(e, "(goerr ") && !strings.HasPrefix(e, "(goerr "+bvLit(errorMade, sort{bits: 32})+" ") && e != nilError
}

// errorIs translates x == pkg.errX and x != pkg.errX, which compare two Go
// errors held from Go with errors.Is (see checker.TypeInfo.GoErrorIs). The
// Go the reader reads wraps no error, so one is another exactly when it is
// that sentinel, which its ID says; an error the standard library made may
// wrap one, and whether it does is left open. Where the Go error a value holds is not
// known (it came through something other than a binding or a match of the
// Go call's Result), the comparison is refused.
func (t *translator) errorIs(e *ast.BinaryExpr, env scope) (val, error) {
	var errs [2]string
	for i, side := range []ast.Expr{e.Left, e.Right} {
		v, err := t.expr(side, env, nil)
		if err != nil {
			return val{}, err
		}
		if v.goErr == "" {
			return val{}, unsup("%s is not supported: which Go error %s holds is known only where it is bound straight from a Go call's Result (a match of Err, or a binding of the call or of such a value)", ast.ExprString(e), ast.ExprString(side))
		}
		errs[i] = v.goErr
	}
	// An error the standard library made (errorMade) may wrap a sentinel at
	// run time, as json.Marshal wraps what a MarshalJSON returned in a
	// *json.MarshalerError: whether it is the sentinel is then not known,
	// and is left to the solver as any Bool. That Bool is one symbol: in a
	// function given to map, filter or fold, said once for every element, it
	// would make every element's answer the same, which Go's need not be.
	if isSentinelErr(errs[0]) && isSentinelErr(errs[1]) {
		// Two sentinels are one exactly when they are the same one.
		term := fmt.Sprintf("(= (goerr_id %s) (goerr_id %s))", errs[0], errs[1])
		if e.Op == token.NEQ {
			term = "(not " + term + ")"
		}
		return val{term: term, sort: boolSort}, nil
	}
	if t.perElement > 0 {
		return val{}, unsup("%s in a function given to map, filter or fold is not supported: whether an error the standard library made wraps a sentinel is left open once, not for each element", ast.ExprString(e))
	}
	t.unsaid = true
	open := t.declare("error_is", boolSort).term
	made := bvLit(errorMade, sort{bits: 32})
	same := func(a, b string) string {
		return fmt.Sprintf("(ite (or (= (goerr_id %s) %s) (= (goerr_id %s) %s)) %s (= (goerr_id %s) (goerr_id %s)))", a, made, b, made, open, a, b)
	}
	term := same(errs[0], errs[1])
	if e.Op == token.NEQ {
		term = "(not " + term + ")"
	}
	return val{term: term, sort: boolSort}, nil
}

// sentinelsOf are the sentinels f and what it calls name, each once.
func sentinelsOf(f *goreader.Func) []*goreader.Sentinel {
	var out []*goreader.Sentinel
	seen := map[*goreader.Sentinel]bool{}
	for _, g := range append([]*goreader.Func{f}, f.Reached()...) {
		for _, s := range g.Sentinels {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// byteAt is the byte at index i, a 64-bit integer, of the string x.
func (t *translator) byteAt(x, i string) string {
	t.declareByteAt()
	t.tieBytes(x)
	return fmt.Sprintf("(byte_at %s %s)", x, i)
}

// declareByteAt declares byte_at, once.
func (t *translator) declareByteAt() {
	if !t.declared["byte_at"] {
		t.declared["byte_at"] = true
		t.funs = append(t.funs, "(declare-fun byte_at (String (_ BitVec 64)) (_ BitVec 8))")
	}
}

// tieBytes says what the first bytes of the string x are, once for each x
// that is the same in every iteration of a loop: x does not depend on a
// loop's index (see loopDependent).
func (t *translator) tieBytes(x string) {
	key := "byte_at " + x
	if t.declared[key] {
		return
	}
	if t.loopDependent(x) {
		t.byteLoopRead = true
		return
	}
	t.declared[key] = true
	t.byteRoots = append(t.byteRoots, x)
	for j := 0; j < bytesUnrolled; j++ {
		t.assumptions = append(t.assumptions, fmt.Sprintf("(=> (> (str.len %s) %d) (= (byte_at %s (_ bv%d 64)) ((_ int2bv 8) (str.to_code (str.at %s %d)))))", x, j, x, j, x, j))
	}
}

// loopDependent says whether the term x changes with the index of a Go loop
// that is open: it names the index, or a symbol defined (see define) as a term
// that does, as a local of the loop's body is (tail := s[i:]).
func (t *translator) loopDependent(x string) bool {
	return t.dependsOn(x, t.goLoopVars)
}

// dependsOn says whether the term x names one of syms, or a symbol defined
// (see define) as a term that does.
func (t *translator) dependsOn(x string, syms []string) bool {
	if len(syms) == 0 {
		return false
	}
	defs := make(map[string]string, len(t.defRecs))
	for _, d := range t.defRecs {
		defs[d.name] = d.term
	}
	seen := map[string]bool{}
	var dep func(term string) bool
	dep = func(term string) bool {
		for _, sym := range strings.FieldsFunc(term, func(r rune) bool { return r == '(' || r == ')' || unicode.IsSpace(r) }) {
			if slices.Contains(syms, sym) {
				return true
			}
			if body, ok := defs[sym]; ok && !seen[sym] {
				seen[sym] = true
				if dep(body) {
					return true
				}
			}
		}
		return false
	}
	return dep(x)
}

// byteFilterLemma says of a filter of the bytes of the string x, res, by step,
// that it keeps none exactly when no byte of x at an index in range passes.
// It is what ties a filter of toBytes to what Go reads of the string with
// s[i] (byte_at), and is stated only when the script reads a byte that way.
func byteFilterLemma(x, step, res, empty, length string) string {
	return fmt.Sprintf("(= (= %s %s) (forall ((k (_ BitVec 64))) (=> (and (bvsge k (_ bv0 64)) (bvslt k %s)) (not (%s ((_ zero_extend 56) (byte_at %s k)))))))",
		res, empty, length, step, x)
}

// goSentinel is the sentinel error the member e names, if it names one.
func (t *translator) goSentinel(e *ast.MemberExpr) (types.GoMember, bool) {
	if t.info == nil {
		return types.GoMember{}, false
	}
	m, ok := t.info.GoSentinels[e]
	return m, ok
}

// goBuild is the struct of the datatype s with the fields fields: what the
// model keeps beside a slice field is whether it is nil, as the field's value
// says (a choice of the solver's where it does not), and no elements past its
// length.
func (t *translator) goBuild(s sort, fields []val) string {
	v := s.data.variants[0]
	terms := make([]string, len(v.fields))
	for i, f := range v.fields {
		switch {
		case !f.hidden:
			terms[i] = fields[i].term
		case f.sort.isBool:
			terms[i] = t.nilOf(fields[f.of])
		default:
			terms[i] = nilOf(f.sort)
		}
	}
	return v.build(terms)
}

// nilOf is whether the Go slice v is nil: a choice of the solver's where the
// model does not know.
func (t *translator) nilOf(v val) string {
	if v.isNil != "" {
		return v.isNil
	}
	return t.declare("go_nil", boolSort).term
}

// hiddenSel is the selector of the hidden field of s that keeps what of
// (nil or tail) of the field at index i, or "".
func hiddenSel(s sort, i int, what string) string {
	if s.data == nil {
		return ""
	}
	for _, f := range s.data.variants[0].fields {
		if f.hidden && f.of == i && strings.HasSuffix(f.name, "$"+what) {
			return f.sel
		}
	}
	return ""
}
