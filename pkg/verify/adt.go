package verify

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// Structs and sum types, the built-in Option and Result among them, are
// algebraic datatypes of the solver. A struct is a datatype with one
// constructor, a sum type one with a constructor per variant, and a field is a
// selector. So a field access is a selector, a record update is a constructor
// applied to the selectors of the fields it keeps, a constructor call is the
// constructor, and a constructor pattern in a match is a tester for the variant
// and the selectors for what it names.
//
// Every field has to be of a sort that is translated. A type that contains
// itself, directly or through other types, is a recursive datatype of the
// solver's: it is declared in one declare-datatypes with the types it takes
// round with it (see need). One no value of which is finite (every variant
// holds the type again) is refused, as the solver has no such datatype.

// dataSort describes one datatype: a struct, or a sum type with its type
// arguments filled in.
type dataSort struct {
	name     string // the SMT-LIB sort
	same     string // the type with its arguments, signedness included (see sort.same)
	base     string // the type's name in the AST (__Option for Option)
	show     string // the type's name in a counterexample
	isStruct bool
	variants []variantSort
	// finite is a variant a value of which can be built from values built
	// before it (see uninhabited), which is what a counterexample writes for
	// a value the solver left out.
	finite int
}

type variantSort struct {
	name   string // the variant's name in the AST
	show   string // as a counterexample writes it
	ctor   string // the SMT-LIB constructor
	fields []fieldSort
}

type fieldSort struct {
	name string
	sel  string // the SMT-LIB selector
	sort sort
	// hidden is set for a field of a Go struct's datatype that is no field
	// of the struct: what the model keeps of a slice field beside its
	// elements (see goData), of the field at the index of.
	hidden bool
	of     int
}

// equalUnder says that two datatypes are the same: the one declaration, with
// fields of the same sorts (an Option[Int] and an Option[UInt] share a
// declaration, but are not the same type). The pairs of seen are taken to be:
// two types that contain themselves are the same unless a difference is found
// on the way round.
func (d *dataSort) equalUnder(b *dataSort, seen map[[2]*dataSort]bool) bool {
	if d == b || seen[[2]*dataSort{d, b}] {
		return true
	}
	if d == nil || b == nil {
		return false
	}
	if d.name != b.name || len(d.variants) != len(b.variants) {
		return false
	}
	seen[[2]*dataSort{d, b}] = true
	for i, v := range d.variants {
		w := b.variants[i]
		if v.ctor != w.ctor || len(v.fields) != len(w.fields) {
			return false
		}
		for j, f := range v.fields {
			if !f.sort.equalUnder(w.fields[j].sort, seen) {
				return false
			}
		}
	}
	return true
}

// variant finds the variant the AST names.
func (d *dataSort) variant(name string) (variantSort, bool) {
	for _, v := range d.variants {
		if v.name == name {
			return v, true
		}
	}
	return variantSort{}, false
}

func (d *dataSort) tester(v variantSort, term string) string {
	return fmt.Sprintf("((_ is %s) %s)", v.ctor, term)
}

// build applies the constructor of v to its fields.
func (v variantSort) build(fields []string) string {
	if len(fields) == 0 {
		return v.ctor
	}
	return fmt.Sprintf("(%s %s)", v.ctor, strings.Join(fields, " "))
}

func (v variantSort) field(name string) (fieldSort, bool) {
	for _, f := range v.fields {
		if f.name == name {
			return f, true
		}
	}
	return fieldSort{}, false
}

// shown is a name as a counterexample writes it: the predeclared types by
// their own words (Option, not __Option).
func shown(name string) string {
	if word, ok := strings.CutPrefix(name, prelude.Prefix); ok && prelude.IsInternal(name) {
		return word
	}
	return name
}

// data is the sort of a struct or a sum type, with the sorts of every field.
// path holds the datatypes being read, to find one that contains itself.
func (r *sortReader) data(t types.Type, path []string) (s sort, reason string) {
	info := r.info
	var (
		name   string
		params []types.TypeVar
		args   []types.Type
		defs   []variantSort
		fields [][]types.StructFieldType
		isStr  bool
	)
	switch t := t.(type) {
	case types.StructType:
		if info != nil {
			if k, ok := info.StructTypes[t.Name]; ok {
				t.Fields, t.Params = k.Fields, k.Params
			}
		}
		name, params, args, isStr = t.Name, t.Params, t.Args, true
		defs = []variantSort{{name: t.Name}}
		fields = [][]types.StructFieldType{t.Fields}
	case types.SumType:
		if info != nil {
			if st, ok := info.SumTypes[t.Name]; ok {
				t.Variants, t.Params = st.Variants, st.Params
			}
		}
		name, params, args = t.Name, t.Params, t.Args
		if len(t.Variants) == 0 {
			return sort{}, fmt.Sprintf("the type %s is not supported: it has no variants that are known", spellType(t))
		}
		for _, v := range t.Variants {
			defs = append(defs, variantSort{name: v.Name})
			fields = append(fields, v.Fields)
		}
	}
	subst := map[int]types.Type{}
	if len(params) > 0 {
		if len(args) != len(params) {
			return sort{}, fmt.Sprintf("the type %s is not supported: its type arguments are not known", spellType(t))
		}
		for i, p := range params {
			subst[p.ID] = args[i]
		}
	}
	// key names the datatype in the script; same tells it apart from another
	// with the same key. Int and UInt share a bit vector, and so a declaration,
	// but not the signedness of a field: a datatype is kept under same, read
	// from its arguments' sorts so that an alias is what it stands for.
	key, same := "T_"+name, name
	for _, a := range args {
		as, why := r.of(a, path)
		if why != "" {
			return sort{}, fmt.Sprintf("the type %s is not supported: %s", spellType(t), why)
		}
		key += "$" + as.tag()
		same += "$" + as.same()
	}
	if s, ok := r.built[same]; ok {
		return s, ""
	}
	// A type met again inside itself is the datatype being built, whose
	// variants are filled in by the time anything reads them.
	if d, ok := r.building[same]; ok && contains(path, key) {
		return sort{data: d}, ""
	}
	// A type that holds itself with other arguments each time round (a
	// Nest[T] that holds a Nest[List[T]]) is no datatype of the solver's.
	again := 0
	for _, p := range path {
		if p == "T_"+name || strings.HasPrefix(p, "T_"+name+"$") {
			again++
		}
	}
	if again >= maxNested {
		return sort{}, fmt.Sprintf("the type %s is not supported: it contains itself with other type arguments each time round", spellType(t))
	}
	inner := append(slices.Clone(path), key)
	data := &dataSort{name: key, same: same, base: name, show: shown(name), isStruct: isStr}
	// What is built while this one is may hold it, so it is all forgotten
	// when this one is refused.
	mark := len(r.order)
	outer, wasBuilding := r.building[same]
	r.building[same] = data
	done := false
	defer func() {
		if wasBuilding {
			r.building[same] = outer
		} else {
			delete(r.building, same)
		}
		if !done {
			r.forget(mark)
		}
	}()
	for i, def := range defs {
		def.show = shown(def.name)
		def.ctor = key + "." + def.name
		for _, f := range fields[i] {
			fs, why := r.of(types.Subst(f.Type, subst), inner)
			if why == "" && fs.isTuple() {
				why = "a tuple is not something a field can hold yet"
			}
			if why == "" && fs.isFloat {
				// The solver's = on a datatype compares its fields as bit
				// patterns, where a program's == on a NaN is false.
				why = "a Float is not something a field can hold yet"
			}
			if why != "" {
				return sort{}, fmt.Sprintf("the type %s is not supported: its field %s: %s", spellType(t), f.Name, why)
			}
			def.fields = append(def.fields, fieldSort{name: f.Name, sel: def.ctor + "." + f.Name, sort: fs})
		}
		data.variants = append(data.variants, def)
	}
	// Whether every type has a finite value is known once the outermost of
	// the types being built is. Each built on the way is asked of, since one
	// that only a type argument names is in no field of data's.
	if len(r.building) == 1 && !wasBuilding {
		built := []*dataSort{data}
		for _, s := range r.order[mark:] {
			built = append(built, r.built[s].data)
		}
		for _, d := range built {
			if bad := uninhabited(d); bad != nil {
				return sort{}, fmt.Sprintf("the type %s is not supported: the type %s contains itself in every variant, so no value of it is finite", spellType(t), bad.show)
			}
			// What is refused of a value that holds a dict is told by its
			// sort, which for a type that contains itself is known only now.
			if (sort{data: d}).holdsDict() && containsItself(d) {
				return sort{}, fmt.Sprintf("the type %s is not supported: the type %s contains itself and holds a dict, which is not something a contract can say yet", spellType(t), d.show)
			}
		}
	}
	done = true
	r.built[same] = sort{data: data}
	r.order = append(r.order, same)
	return r.built[same], ""
}

// containsItself reports whether a value of root can hold another of it: in a
// field, or in a list, a tuple or a dict that a field holds.
func containsItself(root *dataSort) bool {
	seen := map[*dataSort]bool{}
	var reaches func(s sort) bool
	fields := func(d *dataSort) bool {
		for _, v := range d.variants {
			for _, f := range v.fields {
				if reaches(f.sort) {
					return true
				}
			}
		}
		return false
	}
	reaches = func(s sort) bool {
		switch {
		case s.isList():
			return reaches(*s.elem)
		case s.isDict():
			return reaches(*s.dict)
		case s.isTuple():
			return slices.ContainsFunc(s.elems, reaches)
		case s.data == root:
			return true
		case s.data != nil && !seen[s.data]:
			seen[s.data] = true
			return fields(s.data)
		}
		return false
	}
	return fields(root)
}

// maxNested caps how many times a type is read inside itself with other type
// arguments, or with arguments that differ only in signedness.
const maxNested = 64

// forget drops the datatypes built since there were mark of them.
func (r *sortReader) forget(mark int) {
	for _, same := range r.order[mark:] {
		delete(r.built, same)
	}
	r.order = r.order[:mark]
}

// uninhabited answers a datatype, among root and those its values are built
// from, that has no finite value, or nil when each has one, and notes of each
// the variant that builds one (see dataSort.finite). A list has one, the empty
// list, whatever its elements.
func uninhabited(root *dataSort) *dataSort {
	var all []*dataSort
	seen := map[*dataSort]bool{}
	var visit func(s sort)
	visit = func(s sort) {
		switch {
		case s.isList():
			visit(*s.elem)
		case s.isTuple():
			for _, e := range s.elems {
				visit(e)
			}
		case s.data != nil && !seen[s.data]:
			seen[s.data] = true
			all = append(all, s.data)
			for _, v := range s.data.variants {
				for _, f := range v.fields {
					visit(f.sort)
				}
			}
		}
	}
	visit(sort{data: root})
	has := map[*dataSort]bool{}
	var holds func(s sort) bool
	holds = func(s sort) bool {
		switch {
		case s.data != nil:
			return has[s.data]
		case s.isTuple():
			return !slices.ContainsFunc(s.elems, func(e sort) bool { return !holds(e) })
		}
		return true
	}
	for more := true; more; {
		more = false
		for _, d := range all {
			if has[d] {
				continue
			}
			for i, v := range d.variants {
				if !slices.ContainsFunc(v.fields, func(f fieldSort) bool { return !holds(f.sort) }) {
					has[d], d.finite, more = true, i, true
					break
				}
			}
		}
	}
	for _, d := range all {
		if !has[d] {
			return d
		}
	}
	return nil
}

// resolveData is the datatype an expression builds with the constructor named:
// the checker's type when it knows every type argument, and otherwise the sort
// the expression stands in the place of, as for the None of an Option[Int].
func (t *translator) resolveData(e ast.Expr, ctor string, hint *sort) (sort, error) {
	s, why := t.sortOf(t.info.ExprTypes[e])
	if why == "" && s.data != nil {
		if _, ok := s.data.variant(ctor); ok {
			return s, nil
		}
	}
	if hint != nil && hint.data != nil {
		if _, ok := hint.data.variant(ctor); ok {
			return *hint, nil
		}
	}
	if why == "" {
		why = "it is not a struct or a sum type"
	}
	return sort{}, unsup("the type of %s is not known: %s", ast.ExprString(e), why)
}

// ident translates a name that is a variant with no fields (None, or a variant
// of a type the program declares). ok is false for any other name.
func (t *translator) ident(e *ast.Ident, hint *sort) (v val, ok bool, err error) {
	if t.info.FuncRefs[e] || t.info.BuiltinRefs[e] {
		return val{}, false, nil
	}
	if _, isStruct := t.info.StructTypes[e.Name]; !isStruct {
		return val{}, false, nil
	}
	s, err := t.resolveData(e, e.Name, hint)
	if err != nil {
		return val{}, true, err
	}
	vr, _ := s.data.variant(e.Name)
	if len(vr.fields) != 0 {
		return val{}, false, nil
	}
	v, err = t.made(val{term: vr.build(nil), sort: s}, nil, "the value "+e.Name)
	return v, true, err
}

// construct translates a call of a constructor, and of unwrapOr over an Option
// or a Result. ok is false for a call that is neither.
func (t *translator) construct(e *ast.CallExpr, id *ast.Ident, shown ast.Expr, env scope, hint *sort) (v val, ok bool, err error) {
	if t.info.FuncRefs[id] || t.info.TakenByBinding[id] {
		return val{}, false, nil
	}
	if id.Name == "unwrapOr" {
		v, err = t.unwrapOr(e, shown, env)
		return v, true, err
	}
	if _, isStruct := t.info.StructTypes[id.Name]; !isStruct {
		return val{}, false, nil
	}
	// A call a pipe stands for (`x |> Point()`) is built here and has no type
	// of its own; the checker gave the pipe the type of the call.
	typed := ast.Expr(e)
	if _, ok := t.info.ExprTypes[e]; !ok {
		typed = shown
	}
	s, err := t.resolveData(typed, id.Name, hint)
	if err != nil {
		return val{}, true, err
	}
	vr, _ := s.data.variant(id.Name)
	if len(e.Args) != len(vr.fields) {
		return val{}, true, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	args, errs, err := t.fieldValues(e.Args, vr, env)
	if err != nil {
		return val{}, true, err
	}
	fields := make([]val, len(args))
	for i, a := range args {
		fields[i] = val{term: a, sort: vr.fields[i].sort}
	}
	v, err = t.made(val{term: vr.build(args), sort: s}, fields, "the call "+ast.ExprString(shown))
	if t.hasModels() && s.data.base == prelude.Result {
		// Which Go error the Result holds: none for an Ok.
		switch {
		case vr.name == prelude.Ok:
			t.usesStrings = true
			t.need(errorSort)
			v.goErr = nilError
		case len(errs) == 1:
			v.goErr = errs[0]
		}
	}
	return v, true, err
}

// fieldValues translates the expressions given for the fields of a variant, in
// the order the variant has them. goErrs is which Go error each holds, where
// that is known.
func (t *translator) fieldValues(exprs []ast.Expr, vr variantSort, env scope) (terms, goErrs []string, err error) {
	terms, goErrs = make([]string, len(exprs)), make([]string, len(exprs))
	for i, a := range exprs {
		fs := vr.fields[i].sort
		av, err := t.expr(a, env, &fs)
		if err != nil {
			return nil, nil, err
		}
		if !av.sort.equal(fs) {
			return nil, nil, unsup("the field %s of %s is given a value of another type", vr.fields[i].name, vr.show)
		}
		terms[i], goErrs[i] = av.term, av.goErr
	}
	return terms, goErrs, nil
}

// unwrapOr translates unwrapOr(x, fallback) of an Option or a Result: the value
// it holds, or the fallback. The fallback is evaluated whichever it is, as an
// argument is, so what it divides by or overflows on is asked about as well.
func (t *translator) unwrapOr(e *ast.CallExpr, shown ast.Expr, env scope) (val, error) {
	if len(e.Args) != 2 {
		return val{}, unsup("the call %s is not fully applied", ast.ExprString(shown))
	}
	x, err := t.expr(e.Args[0], env, nil)
	if err != nil {
		return val{}, err
	}
	if x.sort.data == nil || len(x.sort.data.variants) == 0 {
		return val{}, unsup("%s of something that is not an Option or a Result is not supported", ast.ExprString(e.Fn))
	}
	var holds string
	switch x.sort.data.base {
	case prelude.Option:
		holds = prelude.Some
	case prelude.Result:
		holds = prelude.Ok
	default:
		return val{}, unsup("%s of something that is not an Option or a Result is not supported", ast.ExprString(e.Fn))
	}
	vr, _ := x.sort.data.variant(holds)
	fs := vr.fields[0].sort
	fallback, err := t.expr(e.Args[1], env, &fs)
	if err != nil {
		return val{}, err
	}
	if !fallback.sort.equal(fs) {
		return val{}, unsup("the fallback in %s is not of the type the %s holds", ast.ExprString(shown), x.sort.data.show)
	}
	term := fmt.Sprintf("(ite %s (%s %s) %s)", x.sort.data.tester(vr, x.term), vr.fields[0].sel, x.term, fallback.term)
	return val{term: term, sort: fs}, nil
}

// isData reports whether the checker typed e as a struct or a sum type.
func (t *translator) isData(e ast.Expr) bool {
	if t.info == nil {
		return false
	}
	switch types.Unwrap(t.info.ExprTypes[e]).(type) {
	case types.StructType, types.SumType, types.GoType:
		return true
	}
	return false
}

// member translates a field of a struct to its selector.
func (t *translator) member(e *ast.MemberExpr, env scope) (val, error) {
	if m, ok := t.goSentinel(e); ok {
		if pkg, isIdent := e.Object.(*ast.Ident); isIdent {
			if _, bound := env[pkg.Name]; !bound {
				return t.sentinel(e, m)
			}
		}
	}
	if !t.isData(e.Object) {
		return val{}, notSupported(e)
	}
	obj, err := t.expr(e.Object, env, nil)
	if err != nil {
		return val{}, err
	}
	if obj.sort.data == nil || !obj.sort.data.isStruct {
		return val{}, notSupported(e)
	}
	member := e.Member
	goStruct := isGoStruct(obj.sort)
	if goStruct {
		// A field of a Go struct is found as the checker found it, by
		// gopkg.Match among its exported fields.
		var names []string
		for _, g := range obj.sort.data.variants[0].fields {
			if !g.hidden && exported(g.name) {
				names = append(names, g.name)
			}
		}
		pick, _ := gopkg.Match(e.Member, names)
		if pick == "" {
			return val{}, unsup("the Go struct %s has no field %s that is read", obj.sort.data.show, e.Member)
		}
		member = pick
	}
	f, ok := obj.sort.data.variants[0].field(member)
	if !ok {
		return val{}, unsup("the struct %s has no field %s", obj.sort.data.show, e.Member)
	}
	if goStruct {
		ws, why := t.sortOf(types.Peel(t.info.ExprTypes[e]))
		if why != "" {
			return val{}, unsup("the field %s: %s", ast.ExprString(e), why)
		}
		if !f.sort.isList() {
			return t.fromGo(val{term: fmt.Sprintf("(%s %s)", f.sel, obj.term), sort: f.sort}, ws, ast.ExprString(e), nil)
		}
		if !f.sort.equal(ws) {
			return val{}, unsup("the field %s is a Go slice of elements that are not read as the list's", ast.ExprString(e))
		}
	}
	if f.sort.isList() {
		for i, g := range obj.sort.data.variants[0].fields {
			if g.name != f.name || g.hidden {
				continue
			}
			if n := hiddenSel(obj.sort, i, "nil"); n != "" {
				// A nil slice of a Go struct crosses to Whisker as (), not
				// as an empty list: that it is not one is an obligation.
				t.requireNotNilSlice(fmt.Sprintf("(%s %s)", n, obj.term),
					fmt.Sprintf("%s is not a nil slice, which Whisker reads as (), not as an empty list", ast.ExprString(e)))
			}
		}
	}
	return val{term: fmt.Sprintf("(%s %s)", f.sel, obj.term), sort: f.sort, exists: obj.exists}, nil
}

// requireNotNilSlice says that the Go slice of which isNil says whether it is
// nil is not, as requireIndex says an index is in range.
func (t *translator) requireNotNilSlice(isNil, desc string) {
	fact := t.guard(fmt.Sprintf("(not %s)", isNil))
	if !t.inContract {
		t.pendings = append(t.pendings, pending{
			kind: "nil slice", desc: desc,
			goal:   and(t.pc, isNil),
			assume: t.assume, reached: len(t.reached),
		})
		t.reached = append(t.reached, fact)
	} else if t.expand {
		t.reached = append(t.reached, fact)
	}
}

// update translates { base | field: value } to the constructor applied to the
// base's other fields, read with their selectors, and the new values.
func (t *translator) update(e *ast.UpdateExpr, env scope, hint *sort) (val, error) {
	if !t.isData(e.Base) {
		return val{}, notSupported(e)
	}
	base, err := t.expr(e.Base, env, hint)
	if err != nil {
		return val{}, err
	}
	if base.sort.data == nil || !base.sort.data.isStruct {
		return val{}, notSupported(e)
	}
	vr := base.sort.data.variants[0]
	news := map[string]string{}
	for _, f := range e.Fields {
		fs, ok := vr.field(f.Name)
		if !ok {
			return val{}, unsup("the struct %s has no field %s", base.sort.data.show, f.Name)
		}
		nv, err := t.expr(f.Value, env, &fs.sort)
		if err != nil {
			return val{}, err
		}
		if !nv.sort.equal(fs.sort) {
			return val{}, unsup("the field %s of %s is given a value of another type", f.Name, vr.show)
		}
		news[f.Name] = nv.term
	}
	terms := make([]string, len(vr.fields))
	fields := make([]val, len(vr.fields))
	for i, f := range vr.fields {
		if n, ok := news[f.name]; ok {
			terms[i] = n
		} else {
			terms[i] = fmt.Sprintf("(%s %s)", f.sel, base.term)
		}
		fields[i] = val{term: terms[i], sort: f.sort}
	}
	return t.made(val{term: vr.build(terms), sort: base.sort}, fields, "the update "+spellUpdate(e))
}

// ctorPattern translates a constructor pattern: the value was built by the
// variant, and each field matches the pattern in its place. The selectors are
// total, so a condition on a field that the variant does not have is false by
// the tester before it matters.
func (t *translator) ctorPattern(p *ast.ConstructorPattern, v val, env scope) (string, []binding, error) {
	if v.sort.data == nil {
		return "", nil, unsup("a constructor pattern %s does not fit what is matched", p.Name)
	}
	vr, ok := v.sort.data.variant(p.Name)
	if !ok {
		return "", nil, unsup("the pattern %s is not a variant of %s", p.Name, v.sort.data.show)
	}
	if len(p.Args) != len(vr.fields) {
		return "", nil, unsup("the pattern %s has %d fields, and %s has %d", p.Name, len(p.Args), vr.show, len(vr.fields))
	}
	// A value taken apart is read, whether or not it is named.
	if err := t.read(v); err != nil {
		return "", nil, err
	}
	conds := []string{v.sort.data.tester(vr, v.term)}
	var binds []binding
	for i, a := range p.Args {
		f := vr.fields[i]
		fv := val{term: fmt.Sprintf("(%s %s)", f.sel, v.term), sort: f.sort}
		if p.Name == prelude.Err && v.goErr != "" {
			// The Err of a Go call's Result is the error it returned.
			fv.goErr = v.goErr
		}
		c, bs, err := t.subPattern(a, partOf(fv, v), env, v.exists, conds)
		if err != nil {
			return "", nil, err
		}
		conds = append(conds, c)
		binds = append(binds, bs...)
	}
	if len(v.sort.data.variants) == 1 {
		// A struct has no other constructor to test for.
		conds = conds[1:]
	}
	return and(conds...), binds, nil
}

// data says how a counterexample reads a value of the datatype.
func (r paramReader) data(s sort) *DataParam {
	if d, ok := r[s.data]; ok {
		return d
	}
	d := &DataParam{Name: s.data.show, Struct: s.data.isStruct, finite: s.data.finite}
	r[s.data] = d
	for _, v := range s.data.variants {
		vp := VariantParam{Name: v.show, Ctor: v.ctor}
		for _, f := range v.fields {
			fp := r.as(f.sort)
			fp.Name, fp.Sym = f.name, f.sel
			vp.Fields = append(vp.Fields, fp)
		}
		d.Variants = append(d.Variants, vp)
	}
	return d
}

// DataParam says how to read a struct or a sum type in a counterexample.
type DataParam struct {
	Name     string // the type's name
	Struct   bool   // whether it is a struct: one variant, shown with its fields' names
	Variants []VariantParam
	finite   int // a variant a finite value is built with (see dataSort.finite)
}

// VariantParam is one variant of a DataParam.
type VariantParam struct {
	Name   string  // as the program writes it
	Ctor   string  // as the script writes it
	Fields []Param // each with the field's name
}

// decodeData writes a value of the solver's for a struct or a sum type as the
// program prints it: Point{x: 1, y: 2}, Circle(3), None.
func decodeData(v sexp, p Param, src *sourceOut) string {
	v = unwrapAs(v)
	ctor, args := v.atom, []sexp(nil)
	if !v.isAtom() && len(v.list) > 0 {
		ctor, args = v.list[0].atom, v.list[1:]
	}
	for _, vp := range p.Data.Variants {
		if vp.Ctor != ctor || len(vp.Fields) != len(args) {
			continue
		}
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = write(a, vp.Fields[i], src)
			if p.Data.Struct && src == nil {
				parts[i] = vp.Fields[i].Name + ": " + parts[i]
			}
		}
		switch {
		case p.Data.Struct && src != nil:
			// As source a struct is constructed, which is not how it is
			// printed.
			return vp.Name + "(" + strings.Join(parts, ", ") + ")"
		case p.Data.Struct:
			return vp.Name + "{" + strings.Join(parts, ", ") + "}"
		case len(parts) == 0:
			return vp.Name
		}
		return vp.Name + "(" + strings.Join(parts, ", ") + ")"
	}
	return render(v)
}

// defaultData is a value of the datatype for a parameter the solver left out,
// since any will do: a variant that ends, with a default for each field.
func defaultData(p Param) sexp {
	vp := p.Data.Variants[p.Data.finite]
	if len(vp.Fields) == 0 {
		return sexp{atom: vp.Ctor}
	}
	list := []sexp{{atom: vp.Ctor}}
	for _, f := range vp.Fields {
		list = append(list, valueOf(nil, f))
	}
	return sexp{list: list}
}

// exported answers whether the Go name is exported: its first letter, not
// its first byte, is upper case.
func exported(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}
