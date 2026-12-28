package leanexport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
)

// The types a program declares, and the predeclared Option and Result, are
// written as Lean's: a struct as a `structure` of its fields, a new type as a
// `structure` of one field, value, and a sum type as an `inductive` with a
// constructor per variant, each taking the variant's fields. Option is Lean's
// own Option, some and none; Result an `inductive` of the file's, Ok and Err,
// not Lean's Except, which says where a program stops (see except.go). Each
// derives DecidableEq, so == compares field by field as the program does, and
// Repr. A generic type is a type of Lean's with parameters.
//
// A type is declared ahead of the definitions when a definition or a theorem
// written uses it, after the types it holds. A type that contains itself is not
// written yet, nor one that holds a Float (whose == Lean cannot decide), a
// Rune or a function: a function that uses one is left out, with a
// reason that names the type and the field. A type that holds a dict is written
// (see dict.go), and derives no DecidableEq.

// dataKind says what a type of the program is.
type dataKind int

const (
	recordKind dataKind = iota // a struct
	sumKind                    // a sum type, Option and Result among them
	newKind                    // a new type, a struct of one field, value
)

// dataType is a struct, a sum type or a new type of the program, or the
// predeclared Option or Result, as the file writes it.
type dataType struct {
	key    string // its name as the checker has it: Verdict, __Option
	kind   dataKind
	params []types.TypeVar
	// variants holds a sum type's variants, and the one constructor of a
	// struct or a new type, under the type's own name.
	variants []types.VariantType
	// why says why the type is not written, "" when it is.
	why string
	// argsWhy holds what argsWhy said of the type with each set of type
	// arguments it was asked about, by argsKey, and parts what dataParts
	// counted.
	argsWhy map[string]string
	parts   map[string]int
}

// leanCoreNames are the names of Lean's own that the file writes: a type of
// the program of one of these names would hide Lean's inside the namespace.
var leanCoreNames = map[string]bool{}

// structureNames are the names Lean gives a structure itself, which a field
// cannot have.
var structureNames = map[string]bool{}

func init() {
	for w := range strings.FieldsSeq(`Int Nat Bool Float List Option Except Char String Unit Prod Pure Repr
		DecidableEq Inhabited True False UInt8 UInt16 UInt32 UInt64 Int8 Int16 Int32 Int64`) {
		leanCoreNames[w] = true
	}
	for w := range strings.FieldsSeq(`mk rec recOn casesOn noConfusion noConfusionType ctorIdx`) {
		structureNames[w] = true
	}
}

// reasonRecursive is what is said of a type that contains itself: an
// inductive that holds itself is the Lean follow-up of #187.
const reasonRecursive = "it contains itself, and a recursive type is left to the Lean follow-up of #187"

// reasonRunsTypeClause is said of a theorem left out though everything it is
// written with can be said: a clause of a function it calls, which is no part
// of that function's definition, makes a value of a type with clauses, and can
// stop on them.
const reasonRunsTypeClause = "it runs a clause that makes a value of a type with requires clauses, which export lean does not read yet"

// dataKey answers the declared type a type of the checker's names, with its
// type arguments: a variant's struct is its sum's. ok is false for any other
// type.
func (e *exporter) dataKey(t types.Type) (key string, args []types.Type, ok bool) {
	switch tt := types.Unwrap(t).(type) {
	case types.StructType:
		if sum, isVariant := e.info.VariantSum[tt.Name]; isVariant {
			return sum, tt.Args, true
		}
		return tt.Name, tt.Args, true
	case types.SumType:
		return tt.Name, tt.Args, true
	case types.NewType:
		return tt.Name, nil, true
	}
	return "", nil, false
}

// dataOf answers the declared type of a key, worked out once.
func (e *exporter) dataOf(key string) *dataType {
	if d, ok := e.data[key]; ok {
		return d
	}
	d := &dataType{key: key}
	if st, ok := e.info.SumTypes[key]; ok {
		d.kind, d.params, d.variants = sumKind, st.Params, st.Variants
	} else if nt, ok := e.info.NewTypes[key]; ok {
		d.kind = newKind
		d.variants = []types.VariantType{{Name: key, Fields: []types.StructFieldType{{Name: "value", Type: nt.Underlying}}}}
	} else if st, ok := e.info.StructTypes[key]; ok {
		d.kind, d.params = recordKind, st.Params
		d.variants = []types.VariantType{{Name: key, Fields: st.Fields}}
	} else {
		d.why = fmt.Sprintf("the type %s is not known", prelude.Shared(key))
	}
	e.data[key] = d
	if d.why == "" {
		// What the type holds is read with nothing recorded as used: only a
		// type that is written is declared.
		using := e.using
		e.using = nil
		d.why = e.dataWhy(d)
		e.using = using
	}
	return d
}

// dataWhy says why a declared type is not written, or "".
func (e *exporter) dataWhy(d *dataType) string {
	shown := prelude.Shared(d.key)
	if !prelude.IsInternal(d.key) && (leanCoreNames[d.key] || d.key == e.lang) {
		return fmt.Sprintf("the type %s is not written: it has the name of a type of Lean's that the file uses", shown)
	}
	// TYPE CLAUSES: a structure written without the type's requires clauses
	// would have values the program cannot make, so it is not written.
	if e.info.ClauseTypes[d.key] {
		return fmt.Sprintf("the type %s is not written: it has requires clauses, which export lean does not read yet", shown)
	}
	if e.reaches(d.key, d.key) {
		return fmt.Sprintf("the type %s is not written: %s", shown, reasonRecursive)
	}
	for _, v := range d.variants {
		for _, f := range v.Fields {
			if d.kind == recordKind && structureNames[f.Name] {
				return fmt.Sprintf("the type %s is not written: its field %s has a name Lean gives a structure itself", shown, f.Name)
			}
			if why := e.fieldWhy(shown, f, d.params); why != "" {
				return why
			}
		}
	}
	return ""
}

// fieldWhy says why a field of the type shown cannot be written, or "".
// params are the type's own parameters, which a field may be of.
func (e *exporter) fieldWhy(shown string, f types.StructFieldType, params []types.TypeVar) string {
	field := func(what string, args ...any) string {
		return fmt.Sprintf("the type %s is not written: its field %s ", shown, f.Name) + fmt.Sprintf(what, args...)
	}
	var walk func(t types.Type) string
	walk = func(t types.Type) string {
		switch tt := types.Unwrap(t).(type) {
		case nil, types.AnyType:
			return field("has no type")
		case types.TypeVar:
			if _, declaring := e.typeParams[tt.ID]; declaring || slices.ContainsFunc(params, func(p types.TypeVar) bool { return p.ID == tt.ID }) {
				return ""
			}
			return field("has a type that is not known")
		case types.FloatType:
			return field("holds a Float, whose == Lean cannot decide")
		case types.RuneType:
			return field("holds a Rune: %s", reasonRune)
		case types.MapType:
			if _, why := e.dictLean(tt.Val); why != "" && (!e.library || tt.Val == nil || types.IsAny(types.Unwrap(tt.Val)) || types.IsHeldError(tt.Val)) {
				return field("holds a dict (%s): %s", types.Spell(tt), why)
			}
			return walk(tt.Val)
		case types.FuncType:
			return field("holds a function (%s)", types.Spell(tt))
		case types.ListType:
			return walk(tt.Elem)
		case types.TupleType:
			for _, el := range tt.Elems {
				if why := walk(el); why != "" {
					return why
				}
			}
			return ""
		case types.StructType, types.SumType, types.NewType:
			// A type that does not contain itself holds no type that
			// contains it, so this goes no deeper than the types are nested.
			key, args, _ := e.dataKey(tt)
			if why := e.dataOf(key).why; why != "" {
				return why
			}
			for _, a := range args {
				if why := walk(a); why != "" {
					return why
				}
			}
			return e.argsWhy(key, args, params)
		}
		if _, why := e.leanType(t); why != "" {
			return field("%s", why)
		}
		return ""
	}
	return walk(f.Type)
}

// argsWhy says why a generic type cannot be written with the arguments args,
// as one of its fields would hold what Lean cannot say, or "". An argument
// may be one of params, the parameters of a type that holds this one.
func (e *exporter) argsWhy(key string, args []types.Type, params []types.TypeVar) string {
	d := e.dataOf(key)
	if len(d.params) == 0 {
		return ""
	}
	shown := prelude.Shared(key)
	for _, a := range args {
		if a == nil || types.IsAny(a) {
			return fmt.Sprintf("the type arguments of %s are not known", shown)
		}
	}
	if len(args) != len(d.params) {
		return fmt.Sprintf("the type arguments of %s are not known", shown)
	}
	// A type is reached by as many paths as the types that hold it hold it,
	// which may be exponentially many: what is said of it is kept for each
	// set of arguments, a parameter among them known by its ID and by
	// whether a field may be of it here.
	k := e.argsKey(args, params)
	if why, ok := d.argsWhy[k]; ok {
		return why
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = types.Spell(a)
	}
	shown += "[" + strings.Join(parts, ", ") + "]"
	why := ""
fields:
	for i := range d.variants {
		for _, f := range e.fieldsOf(d, i, args) {
			if why = e.fieldWhy(shown, f, params); why != "" {
				break fields
			}
		}
	}
	if d.argsWhy == nil {
		d.argsWhy = map[string]string{}
	}
	d.argsWhy[k] = why
	return why
}

// argsKey writes a type's arguments for argsWhy to keep what it said of them,
// so that no two sets of arguments are written alike: a type by its kind and
// its own name, Option as __Option where a program may declare an Option of
// its own, and a parameter by its ID, marked where a field may not be of it
// here.
func (e *exporter) argsKey(args []types.Type, params []types.TypeVar) string {
	var b strings.Builder
	var write func(ts []types.Type)
	write = func(ts []types.Type) {
		b.WriteString("[")
		for i, t := range ts {
			if i > 0 {
				b.WriteString(", ")
			}
			switch tt := types.Unwrap(t).(type) {
			case nil:
				b.WriteString("nil")
			case types.TypeVar:
				fmt.Fprintf(&b, "#%d", tt.ID)
				if _, declaring := e.typeParams[tt.ID]; !declaring && !slices.ContainsFunc(params, func(p types.TypeVar) bool { return p.ID == tt.ID }) {
					b.WriteString("?")
				}
			case types.ListType:
				b.WriteString("List")
				write([]types.Type{tt.Elem})
			case types.MapType:
				b.WriteString("Dict")
				write([]types.Type{tt.Val})
			case types.DecoderType:
				b.WriteString("Decoder")
				write([]types.Type{tt.Elem})
			case types.TupleType:
				b.WriteString("Tuple")
				write(tt.Elems)
			case types.FuncType:
				fmt.Fprintf(&b, "Func%v", tt.Effect)
				write(append(slices.Clone(tt.Params), tt.Return))
			case types.StructType:
				b.WriteString("Struct " + tt.Name)
				write(tt.Args)
			case types.SumType:
				b.WriteString("Sum " + tt.Name)
				write(tt.Args)
			default:
				fmt.Fprintf(&b, "%T %s", tt, types.Spell(tt))
			}
		}
		b.WriteString("]")
	}
	write(args)
	return b.String()
}

// reaches reports whether a declared type holds the type target, at any depth:
// in a field, in a list, a tuple or the arguments of a type in one, or in a
// type one holds.
func (e *exporter) reaches(from, target string) bool {
	seen := map[string]bool{}
	queue := []string{from}
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		var fields []types.StructFieldType
		if st, ok := e.info.SumTypes[key]; ok {
			for _, v := range st.Variants {
				fields = append(fields, v.Fields...)
			}
		} else if nt, ok := e.info.NewTypes[key]; ok {
			fields = []types.StructFieldType{{Type: nt.Underlying}}
		} else if st, ok := e.info.StructTypes[key]; ok {
			fields = st.Fields
		}
		for _, f := range fields {
			for _, k := range e.heldKeys(f.Type) {
				if k == target {
					return true
				}
				if !seen[k] {
					seen[k] = true
					queue = append(queue, k)
				}
			}
		}
	}
	return false
}

// heldKeys lists the declared types a type names, at any depth.
func (e *exporter) heldKeys(t types.Type) []string {
	var out []string
	var walk func(t types.Type)
	walk = func(t types.Type) {
		switch tt := types.Unwrap(t).(type) {
		case types.ListType:
			walk(tt.Elem)
		case types.MapType:
			walk(tt.Val)
		case types.TupleType:
			for _, el := range tt.Elems {
				walk(el)
			}
		case types.FuncType:
			for _, p := range tt.Params {
				walk(p)
			}
			walk(tt.Return)
		case types.StructType, types.SumType, types.NewType:
			key, args, _ := e.dataKey(tt)
			out = append(out, key)
			for _, a := range args {
				walk(a)
			}
		}
	}
	walk(t)
	return out
}

// fieldsOf answers the fields of a variant of a type, with its type arguments
// put in for its parameters.
func (e *exporter) fieldsOf(d *dataType, variant int, args []types.Type) []types.StructFieldType {
	fields := d.variants[variant].Fields
	if len(d.params) == 0 || len(args) != len(d.params) {
		return fields
	}
	subst := map[int]types.Type{}
	for i, p := range d.params {
		subst[p.ID] = args[i]
	}
	out := make([]types.StructFieldType, len(fields))
	for i, f := range fields {
		out[i] = types.StructFieldType{Name: f.Name, Type: types.Subst(f.Type, subst)}
	}
	return out
}

// dataLean writes a declared type as Lean's: its name, and its type arguments.
func (e *exporter) dataLean(t types.Type) (lean, reason string) {
	key, args, _ := e.dataKey(t)
	d := e.dataOf(key)
	if d.why != "" {
		return "", d.why
	}
	if why := e.argsWhy(key, args, nil); why != "" {
		return "", why
	}
	parts := []string{e.typeName(key)}
	for _, a := range args {
		lt, why := e.leanType(a)
		if why != "" {
			return "", why
		}
		parts = append(parts, atom(lt))
	}
	if e.using != nil {
		e.using[key] = true
	}
	return strings.Join(parts, " "), ""
}

// typeName is a declared type's name in Lean: Option is Lean's own, and
// Result the one the file declares, under the name it was given.
func (e *exporter) typeName(key string) string {
	switch key {
	case prelude.Option:
		return "Option"
	case prelude.Result:
		return e.resultName
	}
	return name(key)
}

// ctorName is the Lean name of the constructor of a variant of a type, or of
// a struct or a new type: Verdict.Allow, Option.some, Point.mk.
func (e *exporter) ctorName(d *dataType, variant string) string {
	if d.kind != sumKind {
		return e.typeName(d.key) + ".mk"
	}
	switch variant {
	case prelude.Some:
		return "Option.some"
	case prelude.None:
		return "Option.none"
	}
	return e.typeName(d.key) + "." + name(dialect.SharedWord(variant))
}

// ctorOf answers the type a constructor's name builds, and which of its
// variants it is: a variant of a sum type, a struct or a new type. ok is false
// for a name that is none of them.
func (e *exporter) ctorOf(n string) (d *dataType, variant int, ok bool) {
	key := n
	if sum, isVariant := e.info.VariantSum[n]; isVariant {
		key = sum
	} else if _, isNew := e.info.NewTypes[n]; !isNew {
		if _, isStruct := e.info.StructTypes[n]; !isStruct {
			return nil, 0, false
		}
	}
	d = e.dataOf(key)
	for i, v := range d.variants {
		if v.Name == n {
			return d, i, true
		}
	}
	return nil, 0, false
}

// paramLetters are the names a generic type's parameters are given, as Lean
// names them: the Greek small letters but λ, which is a word of Lean's.
var paramLetters = []rune("αβγδεζηθικμνξοπρστυφχψω")

// paramName is the name of the i-th parameter of a generic type in Lean, not
// the program's: a parameter the program calls Nat would hide the Nat a UInt
// is written as, and one called Whisker the Whisker.Bytes of a String. A
// letter the file declares a name as is passed over, and so is one a field of
// the type, of any of its variants, has as its name, which would hide the
// parameter in the fields after it; past ω a letter is numbered with
// subscript digits, which no name of a program has.
func (e *exporter) paramName(d *dataType, i int) string {
	field := func(n string) bool {
		for _, v := range d.variants {
			if slices.ContainsFunc(v.Fields, func(f types.StructFieldType) bool { return name(f.Name) == n }) {
				return true
			}
		}
		return false
	}
	for k := 0; ; k++ {
		n := string(paramLetters[k%len(paramLetters)])
		if round := k / len(paramLetters); round > 0 {
			for _, r := range fmt.Sprint(round) {
				n += string('₀' + r - '0')
			}
		}
		if e.nameDeclared(n) || n == e.lang || n == e.resultName || field(n) {
			continue
		}
		if i == 0 {
			return n
		}
		i--
	}
}

// declaration writes a type as Lean declares it.
func (e *exporter) declaration(d *dataType) string {
	var b strings.Builder
	kw := "inductive"
	if d.kind != sumKind {
		kw = "structure"
	}
	fmt.Fprintf(&b, "%s %s", kw, e.typeName(d.key))
	e.typeParams = map[int]string{}
	defer func() { e.typeParams = nil }()
	for i, p := range d.params {
		n := e.paramName(d, i)
		fmt.Fprintf(&b, " (%s : Type)", n)
		e.typeParams[p.ID] = n
	}
	b.WriteString(" where\n")
	for _, v := range d.variants {
		if d.kind == sumKind {
			b.WriteString("  | " + name(dialect.SharedWord(v.Name)))
		}
		for _, f := range v.Fields {
			ty, _ := e.leanType(f.Type)
			if d.kind == sumKind {
				fmt.Fprintf(&b, " (%s : %s)", name(f.Name), ty)
			} else {
				fmt.Fprintf(&b, "  %s : %s\n", name(f.Name), ty)
			}
		}
		if d.kind == sumKind {
			b.WriteString("\n")
		}
	}
	// A dict has no ==, so a type that holds one, at any depth, has none.
	holds := slices.ContainsFunc(d.variants, func(v types.VariantType) bool {
		return slices.ContainsFunc(v.Fields, func(f types.StructFieldType) bool { return e.holdsDict(f.Type) })
	})
	if holds {
		b.WriteString("  deriving Repr\n")
	} else {
		b.WriteString("  deriving Repr, DecidableEq\n")
	}
	return b.String()
}

// declarations writes the types used, each after those it holds, in the order
// the program declares them otherwise. Option is Lean's own and is not
// declared.
func (e *exporter) declarations(prog *ast.Program, used map[string]bool) []string {
	var out []string
	done := map[string]bool{prelude.Option: true}
	var visit func(key string)
	visit = func(key string) {
		if done[key] {
			return
		}
		done[key] = true
		d := e.dataOf(key)
		for _, v := range d.variants {
			for _, f := range v.Fields {
				for _, k := range e.heldKeys(f.Type) {
					visit(k)
				}
			}
		}
		out = append(out, e.declaration(d))
	}
	for _, s := range prog.Stmts {
		var key string
		switch s := s.(type) {
		case *ast.StructStmt:
			key = s.Name
		case *ast.NewTypeStmt:
			key = s.Name
		}
		if used[key] {
			visit(key)
		}
	}
	return out
}

// dataBound is rangeBound of a value of a declared type: each integer and
// string in its fields is in its range. A struct is bounded field by field
// (v.x), an Option by `∀ e ∈ v`, and any other sum type by a match on its
// variants, in which a variant that holds nothing bounded is True.
func (e *exporter) dataBound(t types.Type, v, maxStr string, fresh func() string, depth int) (bound string, signed bool) {
	key, args, _ := e.dataKey(t)
	d := e.dataOf(key)
	// A type that holds nothing bounded is not gone through, which a type
	// that holds another more than once makes take exponentially long.
	if d.why != "" || e.dataParts(t) == 0 {
		return "", false
	}
	if d.kind != sumKind {
		var parts []string
		for _, f := range e.fieldsOf(d, 0, args) {
			b, s := e.rangeBound(f.Type, v+"."+name(f.Name), maxStr, fresh, depth)
			if b != "" {
				parts = append(parts, b)
				signed = signed || s
			}
		}
		return conjoin(parts), signed
	}
	primes := strings.Repeat("'", depth)
	if key == prelude.Option {
		x := fresh() + primes
		if b, s := e.rangeBound(e.fieldsOf(d, 0, args)[0].Type, x, maxStr, fresh, depth+1); b != "" {
			return fmt.Sprintf("∀ %s ∈ %s, %s", x, v, b), s
		}
		return "", false
	}
	var arms []string
	bounded := false
	for i, vr := range d.variants {
		pat := []string{e.ctorName(d, vr.Name)}
		var parts []string
		for j, f := range e.fieldsOf(d, i, args) {
			x := fmt.Sprintf("%s%d%s", fresh(), j+1, primes)
			b, s := e.rangeBound(f.Type, x, maxStr, fresh, depth+1)
			if b == "" {
				pat = append(pat, "_")
				continue
			}
			pat = append(pat, x)
			parts = append(parts, b)
			signed = signed || s
		}
		body := "True"
		if len(parts) > 0 {
			bounded = true
			body = conjoin(parts)
			if strings.Contains(body, "∀") {
				body = "(" + body + ")"
			}
		}
		arms = append(arms, fmt.Sprintf("| %s => %s", strings.Join(pat, " "), body))
	}
	if !bounded {
		return "", false
	}
	return fmt.Sprintf("(match %s with %s)", v, strings.Join(arms, " ")), signed
}

// boundBudget is the most integers and strings a theorem bounds in one
// parameter: a type that holds another twice, which holds another twice, and
// so on, holds exponentially many, each bounded on a hypothesis of its own.
const boundBudget = 1000

// boundParts counts the integers, strings and lists rangeBound bounds in a value of
// type t, counting no more than one past boundBudget: a list or an Option
// counts what each element is bounded by once, and a struct of Go once. It is
// 0 just where rangeBound gives no bound.
func (e *exporter) boundParts(t types.Type) int {
	switch tt := types.Unwrap(t).(type) {
	case types.IntType, types.UIntType, types.StringType:
		return 1
	case types.TupleType:
		n := 0
		for _, el := range tt.Elems {
			n = min(n+e.boundParts(el), boundBudget+1)
		}
		return n
	case types.MapType:
		// Only its values are bounded.
		return e.boundParts(tt.Val)
	case types.ListType:
		// The list's own length, or its elements' bounds with it.
		return max(e.boundParts(tt.Elem), 1)
	case types.GoType:
		return 1
	case types.StructType, types.SumType, types.NewType:
		return e.dataParts(tt)
	}
	return 0
}

// dataParts is boundParts of a declared type, counted once for each set of
// type arguments: its fields, of all its variants.
func (e *exporter) dataParts(t types.Type) int {
	key, args, _ := e.dataKey(t)
	d := e.dataOf(key)
	if d.why != "" {
		return 0
	}
	k := e.argsKey(args, nil)
	if n, ok := d.parts[k]; ok {
		return n
	}
	n := 0
	for i := range d.variants {
		for _, f := range e.fieldsOf(d, i, args) {
			n = min(n+e.boundParts(f.Type), boundBudget+1)
		}
	}
	if d.parts == nil {
		d.parts = map[string]int{}
	}
	d.parts[k] = n
	return n
}

// conjoin writes bounds as one, each in parentheses where it is a conjunction
// or a ∀ of its own.
func conjoin(parts []string) string {
	if len(parts) > 1 {
		for i, b := range parts {
			if (strings.Contains(b, "∧") || strings.Contains(b, "∀")) && !wrapped(b) {
				parts[i] = "(" + b + ")"
			}
		}
	}
	return strings.Join(parts, " ∧ ")
}

// wrapped reports whether a term is one pair of parentheses around the rest.
func wrapped(s string) bool {
	if !strings.HasPrefix(s, "(") || !strings.HasSuffix(s, ")") {
		return false
	}
	depth := 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return true
}

// typed answers a value of a declared type, built by term, with its Lean
// type. The value of a generic type is given its type, (Option.some 1 :
// Option Int), as Lean would read a numeral in it as a Nat; where its type
// arguments are not known, Lean takes them from where the value stands.
func (t *fnTranslator) typed(term string, ty types.Type, d *dataType) (out, typ string, bad *unsupported) {
	if len(d.params) > 0 {
		_, args, _ := t.e.dataKey(ty)
		if len(args) != len(d.params) || slices.ContainsFunc(args, func(a types.Type) bool { return a == nil || types.IsAny(a) }) {
			if t.e.using != nil {
				t.e.using[d.key] = true
			}
			return term, "", nil
		}
	} else if ty == nil {
		if t.e.using != nil {
			t.e.using[d.key] = true
		}
		return term, t.e.typeName(d.key), nil
	}
	lt, why := t.e.leanType(ty)
	if why != "" {
		return "", "", unsup("%s", why)
	}
	if len(d.params) > 0 {
		return "(" + term + " : " + lt + ")", lt, nil
	}
	return term, lt, nil
}

// variantValue writes a variant with no fields named as a value: Verdict.Allow,
// Option.none.
func (t *fnTranslator) variantValue(e *ast.Ident) (term, typ string, bad *unsupported) {
	d, i, ok := t.e.ctorOf(e.Name)
	if !ok {
		return "", "", unsup("the name %s is not a parameter or a local", prelude.Shared(e.Name))
	}
	if d.why != "" {
		return "", "", unsup("%s", d.why)
	}
	if len(d.variants[i].Fields) > 0 {
		return "", "", unsup("the constructor %s is used as a function, which is not written", prelude.Shared(e.Name))
	}
	return t.typed(t.e.ctorName(d, e.Name), t.e.info.ExprTypes[e], d)
}

// construct writes a call of a constructor, of a variant, a struct or a new
// type, as the Lean constructor applied to the fields: Action.Write area,
// Point.mk 3 7. ok is false for a call of anything else.
func (t *fnTranslator) construct(e *ast.CallExpr, id *ast.Ident, parent int) (term, typ string, bad *unsupported, ok bool) {
	if t.e.info.FuncRefs[id] || t.e.info.TakenByBinding[id] {
		return "", "", nil, false
	}
	d, i, ok := t.e.ctorOf(id.Name)
	if !ok {
		return "", "", nil, false
	}
	if d.why != "" {
		return "", "", unsup("%s", d.why), true
	}
	if len(e.Args) != len(d.variants[i].Fields) {
		return "", "", unsup("the call %s is not fully applied", shown(e)), true
	}
	parts := []string{t.e.ctorName(d, id.Name)}
	var fields []types.StructFieldType
	if t.dicts {
		var args []types.Type
		if key, a, ok := t.e.dataKey(t.e.info.ExprTypes[e]); ok && key == d.key {
			args = a
		}
		fields = t.e.fieldsOf(d, i, args)
	}
	for j, a := range e.Args {
		s, got, err := t.expr(a, precAtom)
		if err != nil {
			return "", "", err, true
		}
		if t.dicts {
			if err := t.slot(a, got, fields[j].Type); err != nil {
				return "", "", err, true
			}
		}
		parts = append(parts, s)
	}
	term, typ, bad = t.typed(strings.Join(parts, " "), t.e.info.ExprTypes[e], d)
	if bad == nil && len(e.Args) > 0 && parent > precApp && !strings.HasPrefix(term, "(") {
		term = "(" + term + ")"
	}
	return term, typ, bad, true
}

// field writes the read of a field of a value of a declared type: the
// projection, p.x, of a struct or a new type, and of a sum type, whose every
// variant has the field, a match that takes it out of each. ok is false for a
// value of any other type.
func (t *fnTranslator) field(e *ast.MemberExpr) (term, typ string, bad *unsupported, ok bool) {
	key, args, ok := t.e.dataKey(t.e.info.ExprTypes[e.Object])
	if !ok {
		return "", "", nil, false
	}
	d := t.e.dataOf(key)
	if d.why != "" {
		return "", "", unsup("%s", d.why), true
	}
	obj, _, err := t.expr(e.Object, precAtom)
	if err != nil {
		return "", "", err, true
	}
	if c, isCall := e.Object.(*ast.CallExpr); isCall && len(c.Args) == 0 {
		// A definition with no parameters is a name, which a dot would go
		// on with.
		obj = "(" + obj + ")"
	}
	typ, why := t.e.leanType(t.e.info.ExprTypes[e])
	if d.kind != sumKind {
		return obj + "." + name(e.Member), typ, nil, true
	}
	if why != "" {
		return "", "", unsup("the field %s: %s", shown(e), why), true
	}
	binder := "__x"
	for t.nameTaken(binder) {
		binder += "_"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "(match %s with", obj)
	for i, v := range d.variants {
		pat := []string{t.e.ctorName(d, v.Name)}
		found := false
		for _, f := range t.e.fieldsOf(d, i, args) {
			if f.Name == e.Member && !found {
				pat = append(pat, binder)
				found = true
				continue
			}
			pat = append(pat, "_")
		}
		if !found {
			return "", "", unsup("the field %s is not in every variant of %s", shown(e), prelude.Shared(key)), true
		}
		fmt.Fprintf(&b, " | %s => %s", strings.Join(pat, " "), binder)
	}
	b.WriteString(")")
	return b.String(), typ, nil, true
}

// update writes a record update, { p | x: 1 }, as Lean's { p with x := 1 }:
// the base first and then the new values, in the order the program works
// them out.
func (t *fnTranslator) update(e *ast.UpdateExpr) (term, typ string, bad *unsupported) {
	key, args, ok := t.e.dataKey(t.e.info.ExprTypes[e.Base])
	if !ok {
		return "", "", unsup("the update %s of a value whose type is not known is not supported", shown(e))
	}
	d := t.e.dataOf(key)
	if d.why != "" {
		return "", "", unsup("%s", d.why)
	}
	if d.kind == sumKind {
		return "", "", unsup("the update %s of a sum type is not supported", shown(e))
	}
	base, _, err := t.expr(e.Base, precAtom)
	if err != nil {
		return "", "", err
	}
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		v, got, err := t.expr(f.Value, 0)
		if err != nil {
			return "", "", err
		}
		if t.dicts {
			for _, df := range t.e.fieldsOf(d, 0, args) {
				if df.Name == f.Name {
					if err := t.slot(f.Value, got, df.Type); err != nil {
						return "", "", err
					}
				}
			}
		}
		parts[i] = name(f.Name) + " := " + v
	}
	typ, _ = t.e.leanType(t.e.info.ExprTypes[e])
	return "{ " + base + " with " + strings.Join(parts, ", ") + " }", typ, nil
}

// variantPattern answers, when a literal pattern is a variant with no fields
// named (Allow, None), the type it is of and its Lean name.
func (t *fnTranslator) variantPattern(p *ast.LiteralPattern) (d *dataType, ctor string, ok bool) {
	id, isIdent := p.Value.(*ast.Ident)
	if !isIdent || !t.e.info.VariantRefs[id] {
		return nil, "", false
	}
	d, _, ok = t.e.ctorOf(id.Name)
	if !ok {
		return nil, "", false
	}
	return d, t.e.ctorName(d, id.Name), true
}

// constructorPattern writes a constructor pattern, Write(area) or Some(0), as
// the Lean constructor applied to the patterns of its fields, and answers the
// names it binds. ty is the type of what is matched, nil when unknown.
func (t *fnTranslator) constructorPattern(p *ast.ConstructorPattern, ty types.Type) (string, []boundVar, *unsupported) {
	d, i, ok := t.e.ctorOf(p.Name)
	if !ok {
		return "", nil, unsup("%s in a pattern is not a constructor that is written", prelude.Shared(p.Name))
	}
	if d.why != "" {
		return "", nil, unsup("%s", d.why)
	}
	var args []types.Type
	if key, a, ok := t.e.dataKey(ty); ok && key == d.key {
		args = a
	}
	fields := t.e.fieldsOf(d, i, args)
	if len(p.Args) != len(fields) {
		return "", nil, unsup("the pattern %s does not name every field", prelude.Shared(p.Name))
	}
	parts := []string{t.e.ctorName(d, p.Name)}
	var binds []boundVar
	for j, a := range p.Args {
		s, bs, err := t.leanPattern(a, fields[j].Type, false)
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, atom(s))
		binds = append(binds, bs...)
	}
	return strings.Join(parts, " "), binds, nil
}

// ctorFamily answers every constructor of the type d, with how many fields
// each has, by their Lean names.
func (e *exporter) ctorFamily(d *dataType) map[string]int {
	fam := map[string]int{}
	for _, v := range d.variants {
		fam[e.ctorName(d, v.Name)] = len(v.Fields)
	}
	return fam
}
