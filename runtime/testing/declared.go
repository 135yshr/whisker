package rttesting

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/135yshr/whisker/runtime/rt"
)

// MaxDepth is how many declared types deep a generated value goes freely. Past
// it, a list or a Dict is empty and a sum takes only the variants that lead,
// type by type, to a value with no more of them, so a recursive type ends.
const MaxDepth = 4

// Field is a field of a declared record, or of a variant of a declared sum:
// its name, and the name of the generator of its type, as GenFor takes one.
type Field struct {
	Name string
	Type string
}

// Variant is one variant of a declared sum: its name, as its values carry it,
// and its fields, none for a variant such as None.
type Variant struct {
	Name   string
	Fields []Field
}

// TypeDecl describes a type a program declares, so that its values can be
// generated: the runtime does not know a program's types, and the code
// generator says what they are with Declare before a property is run.
type TypeDecl struct {
	// Name is how a type name refers to it: the type's name, with its type
	// arguments when it has some, "Tree[int]", "__Option[string]".
	Name string
	// Type is the name its values carry, "Tree", "__Option".
	Type string
	// Fields are a record's fields; a new type (type Age Int) is a record of
	// one field, value.
	Fields []Field
	// Variants are a sum's variants. A record has none.
	Variants []Variant
	// Check is set on a record with requires clauses: it panics as making the
	// value does when one of them does not hold.
	Check func(rt.Value)
	// goType is set on a struct a Go package declares (see GoStruct), and then
	// nothing but Name is.
	goType reflect.Type
}

func (d TypeDecl) isSum() bool { return d.Variants != nil }

var (
	declMu   sync.Mutex
	declared = map[string]TypeDecl{}
	// ranks are the ranks of the declared types (see rankTypes), worked out
	// again after each Declare.
	ranks map[string]int
)

// Declare tells the generators about types a program declares. A type name
// that GenFor does not know otherwise is looked up among them; declaring a
// name again replaces it.
func Declare(decls ...TypeDecl) {
	declMu.Lock()
	defer declMu.Unlock()
	for _, d := range decls {
		declared[d.Name] = d
	}
	ranks = nil
}

// CanGenerate reports whether GenFor would make a generator of typeName were
// decls the types declared, without declaring them: it is false for a type
// that has no value that ends, and for one that holds such a type where a
// value has to.
func CanGenerate(decls []TypeDecl, typeName string) bool {
	table := make(map[string]TypeDecl, len(decls))
	for _, d := range decls {
		table[d.Name] = d
	}
	_, ok := buildGen(table, rankTypes(table), typeName)
	return ok
}

// typeNode is a type name taken apart.
type typeNode struct {
	// kind is a scalar's name (int, string, unit, ...), list, dict, tuple, or
	// named for a declared type.
	kind string
	// name is a named type's declared Name.
	name  string
	elems []*typeNode
}

// parseType takes a type name apart: a scalar, list (of int), list[T],
// dict[T], a tuple (A, B), or else the Name of a declared type, which has no
// rank, and so no generator, when nothing declares it.
func parseType(s string) (*typeNode, bool) {
	s = strings.TrimSpace(s)
	switch s {
	case "int", "uint", "rune", "anyrune", "float", "bool", "string", "unit":
		return &typeNode{kind: s}, true
	case "list":
		return &typeNode{kind: "list", elems: []*typeNode{{kind: "int"}}}, true
	}
	if inner, ok := cutWrapped(s, "(", ")"); ok {
		parts, ok := splitTop(inner)
		if !ok || len(parts) < 2 {
			return nil, false
		}
		n := &typeNode{kind: "tuple"}
		for _, p := range parts {
			e, ok := parseType(p)
			if !ok {
				return nil, false
			}
			n.elems = append(n.elems, e)
		}
		return n, true
	}
	for _, kind := range []string{"list", "dict"} {
		inner, ok := cutWrapped(s, kind+"[", "]")
		if !ok {
			continue
		}
		parts, ok := splitTop(inner)
		if !ok || len(parts) != 1 {
			return nil, false
		}
		e, ok := parseType(parts[0])
		if !ok {
			return nil, false
		}
		return &typeNode{kind: kind, elems: []*typeNode{e}}, true
	}
	if s == "" {
		return nil, false
	}
	return &typeNode{kind: "named", name: s}, true
}

func cutWrapped(s, opening, closing string) (string, bool) {
	inner, ok := strings.CutPrefix(s, opening)
	if !ok {
		return "", false
	}
	return strings.CutSuffix(inner, closing)
}

// splitTop splits s at the commas that are not inside brackets or
// parentheses. It fails when they do not balance.
func splitTop(s string) ([]string, bool) {
	var parts []string
	depth, start := 0, 0
	for i, c := range s {
		switch c {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
			if depth < 0 {
				return nil, false
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil, false
	}
	return append(parts, strings.TrimSpace(s[start:])), true
}

// rankTypes works out the ranks of the types of decls: for each that has a
// value that ends, how many steps that value is from types that hold no
// declared one, a record's fields and the variant a sum ends by being of lower
// rank. A type is given rank k in the k-th round when its fields (a record's
// all, or a sum's variant's) are of types of lower rank; a type never given
// one has no value that ends.
func rankTypes(decls map[string]TypeDecl) map[string]int {
	ranked := map[string]int{}
	for round := 1; ; round++ {
		found := map[string]int{}
		for name, d := range decls {
			if _, done := ranked[name]; done {
				continue
			}
			if d.isSum() {
				for _, v := range d.Variants {
					if _, ok := fieldsRank(v.Fields, ranked); ok {
						found[name] = round
						break
					}
				}
			} else if _, ok := fieldsRank(d.Fields, ranked); ok {
				found[name] = round
			}
		}
		if len(found) == 0 {
			return ranked
		}
		for name, r := range found {
			ranked[name] = r
		}
	}
}

// fieldsRank is the highest rank among the types of fields, or false when one
// of them has none.
func fieldsRank(fields []Field, ranks map[string]int) (int, bool) {
	top := 0
	for _, f := range fields {
		n, ok := parseType(f.Type)
		if !ok {
			return 0, false
		}
		r, ok := nodeRank(n, ranks)
		if !ok {
			return 0, false
		}
		top = max(top, r)
	}
	return top, true
}

// nodeRank is the rank of a type: 0 for a scalar and for a list or a Dict,
// which can be empty, the highest of its elements' for a tuple, and a declared
// type's own.
func nodeRank(n *typeNode, ranks map[string]int) (int, bool) {
	switch n.kind {
	case "named":
		r, ok := ranks[n.name]
		return r, ok
	case "tuple":
		top := 0
		for _, e := range n.elems {
			r, ok := nodeRank(e, ranks)
			if !ok {
				return 0, false
			}
			top = max(top, r)
		}
		return top, true
	}
	return 0, true
}

// declaredGen is the generator of a type name GenFor has no rule of its own
// for: a Dict, a tuple, a type the program declared, or one made of these.
func declaredGen(typeName string) (Gen, bool) {
	declMu.Lock()
	defer declMu.Unlock()
	if ranks == nil {
		ranks = rankTypes(declared)
	}
	return buildGen(declared, ranks, typeName)
}

// GenOf is the generator GenFor would give typeName in a program that had
// declared decls: for one that draws the values of another program's types.
func GenOf(decls []TypeDecl, typeName string) (Gen, bool) {
	byName := make(map[string]TypeDecl, len(decls))
	for _, d := range decls {
		byName[d.Name] = d
	}
	return buildGen(byName, rankTypes(byName), typeName)
}

// buildGen is the generator of typeName, with decls the declared types and
// ranks theirs.
func buildGen(decls map[string]TypeDecl, ranks map[string]int, typeName string) (Gen, bool) {
	n, ok := parseType(typeName)
	if !ok {
		return Gen{}, false
	}
	b := &genBuilder{decls: decls, ranks: ranks, memo: map[genKey]*Gen{}, finished: map[genKey]bool{}}
	return b.gen(n, MaxDepth)
}

type genKey struct {
	name  string
	depth int
}

// genBuilder makes the generators of declared types, each once for each
// depth it is wanted at.
type genBuilder struct {
	decls map[string]TypeDecl
	ranks map[string]int
	memo  map[genKey]*Gen
	// finished holds the generators of memo that are made, as against those
	// still being made.
	finished map[genKey]bool
}

// gen is the generator of n at depth d: a declared type's fields are made at
// d-1, and at 0 or below every value is one that ends.
func (b *genBuilder) gen(n *typeNode, d int) (Gen, bool) {
	if _, ok := nodeRank(n, b.ranks); !ok {
		return Gen{}, false
	}
	switch n.kind {
	case "list", "dict":
		if d <= 0 {
			// An element is not made, but its type still has to be one.
			if !b.valid(n.elems[0], map[string]bool{}) {
				return Gen{}, false
			}
			return emptyGen(n.kind), true
		}
		eg, ok := b.gen(n.elems[0], d)
		if !ok {
			return Gen{}, false
		}
		if n.kind == "dict" {
			return DictGen(eg), true
		}
		return ListGen(eg), true
	case "tuple":
		gens := make([]Gen, len(n.elems))
		for i, e := range n.elems {
			g, ok := b.gen(e, d)
			if !ok {
				return Gen{}, false
			}
			gens[i] = g
		}
		return TupleGen(gens...), true
	case "named":
		return b.named(n.name, d)
	}
	return scalarGen(n.kind)
}

// scalarGen is the generator of a type with no parts.
func scalarGen(kind string) (Gen, bool) {
	switch kind {
	case "int":
		return IntGen(), true
	case "uint":
		return UIntGen(), true
	case "rune":
		return RuneGen(), true
	case "anyrune":
		return AnyRuneGen(), true
	case "float":
		return FloatGen(), true
	case "bool":
		return BoolGen(), true
	case "string":
		return StringGen(), true
	case "unit":
		return unitGen(), true
	}
	return Gen{}, false
}

// valid reports whether every type n reaches is one a value can be made of.
func (b *genBuilder) valid(n *typeNode, seen map[string]bool) bool {
	switch n.kind {
	case "list", "dict", "tuple":
		for _, e := range n.elems {
			if !b.valid(e, seen) {
				return false
			}
		}
		return true
	case "named":
		if _, ok := b.ranks[n.name]; !ok {
			return false
		}
		if seen[n.name] {
			return true
		}
		seen[n.name] = true
		for _, f := range allFields(b.decls[n.name]) {
			fn, ok := parseType(f.Type)
			if !ok || !b.valid(fn, seen) {
				return false
			}
		}
	}
	return true
}

// named is the generator of a declared type at depth d.
func (b *genBuilder) named(name string, d int) (Gen, bool) {
	d = max(d, 0)
	key := genKey{name, d}
	if g, ok := b.memo[key]; ok {
		if b.finished[key] {
			return *g, true
		}
		// Met again while it is being made: reached through the pointer, it
		// is the finished one by the time a value is wanted. How many edges
		// it has is not known yet.
		return Gen{
			Name:     name,
			Generate: func(r *rand.Rand, i int) rt.Value { return g.Generate(r, i) },
			Shrink:   func(v rt.Value) []rt.Value { return g.Shrink(v) },
		}, true
	}
	decl := b.decls[name]
	g := &Gen{Name: name}
	b.memo[key] = g
	var ok bool
	switch {
	case decl.goType != nil:
		ok = goRecord(g, decl.goType)
	case decl.isSum():
		ok = b.sum(g, decl, d)
	default:
		ok = b.record(g, decl, d)
	}
	if !ok {
		delete(b.memo, key)
		return Gen{}, false
	}
	b.finished[key] = true
	return *g, true
}

// fields makes the generators of fields at depth d.
func (b *genBuilder) fields(fields []Field, d int) ([]Gen, bool) {
	gens := make([]Gen, len(fields))
	for i, f := range fields {
		n, ok := parseType(f.Type)
		if !ok {
			return nil, false
		}
		g, ok := b.gen(n, d)
		if !ok {
			return nil, false
		}
		gens[i] = g
	}
	return gens, true
}

func fieldNames(fields []Field) []string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	return names
}

// record fills in g as the generator of a record: each field by its own
// generator, field j of the i-th value at index i+j, so that the edges of
// different fields are paired rather than one edge with itself.
func (b *genBuilder) record(g *Gen, decl TypeDecl, d int) bool {
	gens, made := b.fields(decl.Fields, d-1)
	if !made {
		return false
	}
	names := fieldNames(decl.Fields)
	g.Edges = edgesOf(gens)
	g.Generate = func(r *rand.Rand, i int) rt.Value {
		vals := make([]rt.Value, len(gens))
		for j, fg := range gens {
			vals[j] = fg.Generate(r, i+j)
		}
		return rt.NewStruct(decl.Type, names, vals...)
	}
	g.Shrink = func(v rt.Value) []rt.Value {
		k, ok := v.(*rt.Struct)
		if !ok || k.Sum != "" || k.TypeName != decl.Type {
			return nil
		}
		return shrinkFields(k, gens, func(vals []rt.Value) rt.Value {
			return rt.NewStruct(decl.Type, names, vals...)
		})
	}
	if decl.Check != nil {
		onlyMet(g, decl)
	}
	return true
}

// shrinkFields lists k with one field at a time made simpler, field by field.
func shrinkFields(k *rt.Struct, gens []Gen, build func([]rt.Value) rt.Value) []rt.Value {
	vals := make([]rt.Value, len(k.FieldNames))
	for j, name := range k.FieldNames {
		vals[j] = k.Fields[name]
	}
	var out []rt.Value
	for j := range vals {
		if j >= len(gens) {
			break
		}
		for _, c := range gens[j].Shrink(vals[j]) {
			next := slices.Clone(vals)
			next[j] = c
			out = append(out, build(next))
		}
	}
	return out
}

// variantGen is a variant and the generators of its fields.
type variantGen struct {
	Variant
	names []string
	gens  []Gen
	// recurs is set on a variant whose fields reach the sum itself.
	recurs bool
	// rounds is how many rounds of edges the variant is made in: as many as
	// the most edges a field has, so that each field meets each of its own.
	rounds int
}

// drawn is the round of a value of a sum that is not one of its edges.
const drawn = -1

// index is the index field j of a value of v is made at in round round: in
// the rounds of edges each field walks through every edge from its own place
// on, wrapping around, and past them each is drawn.
func (v *variantGen) index(round, j int) int {
	if round == drawn {
		return edgeSkip + j
	}
	return (round + j) % v.rounds
}

// sum fills in g as the generator of a sum: a variant, then its values. The
// variants that do not recurse come first, then those with fewer values, so
// the first value of a run is the simplest. At depth 0 only the variants that
// end are made.
func (b *genBuilder) sum(g *Gen, decl TypeDecl, d int) bool {
	own := b.ranks[decl.Name]
	var all []*variantGen
	for _, v := range decl.Variants {
		r, ok := fieldsRank(v.Fields, b.ranks)
		if !ok || d <= 0 && r >= own {
			// A variant with no value that ends is never made; past the
			// depth, neither is one that does not lead to an end.
			continue
		}
		gens, ok := b.fields(v.Fields, d-1)
		if !ok {
			return false
		}
		all = append(all, &variantGen{
			Variant: v, names: fieldNames(v.Fields), gens: gens,
			recurs: recurs(v, decl.Name, b.decls), rounds: edgesOf(gens),
		})
	}
	if len(all) == 0 {
		return false
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].recurs != all[j].recurs {
			return !all[i].recurs
		}
		return len(all[i].Fields) < len(all[j].Fields)
	})
	build := func(v *variantGen, vals []rt.Value) rt.Value {
		return rt.NewVariant(decl.Type, v.Name, v.names, vals...)
	}
	makeVariant := func(v *variantGen, r *rand.Rand, round int) rt.Value {
		vals := make([]rt.Value, len(v.gens))
		for j, fg := range v.gens {
			vals[j] = fg.Generate(r, v.index(round, j))
		}
		return build(v, vals)
	}
	for _, v := range all {
		g.Edges += v.rounds
	}
	g.Generate = func(r *rand.Rand, i int) rt.Value {
		if v, round, ok := sumEdge(all, i); ok {
			return makeVariant(v, r, round)
		}
		return makeVariant(all[r.IntN(len(all))], r, drawn)
	}
	g.Shrink = func(v rt.Value) []rt.Value {
		k, ok := v.(*rt.Struct)
		if !ok || k.Sum != decl.Type {
			return nil
		}
		var out []rt.Value
		// Toward a variant with fewer values, as simple as it comes.
		for _, other := range all {
			if len(other.Fields) < len(k.FieldNames) {
				// One whose values could not be drawn to meet their clauses is
				// not offered.
				made, unmet, fail := drawInput(func() []rt.Value {
					return []rt.Value{makeVariant(other, NewRand(0), 0)}
				})
				if unmet == "" && fail == nil {
					out = append(out, made[0])
				}
			}
		}
		// To a value of the same type it holds.
		var cur *variantGen
		for _, vg := range all {
			if vg.Name == k.TypeName {
				cur = vg
			}
		}
		for _, vd := range decl.Variants {
			if vd.Name != k.TypeName {
				continue
			}
			for _, f := range vd.Fields {
				if f.Type == decl.Name {
					out = append(out, k.Fields[f.Name])
				}
			}
		}
		// Its own values, one at a time.
		if cur != nil {
			out = append(out, shrinkFields(k, cur.gens, func(vals []rt.Value) rt.Value { return build(cur, vals) })...)
		}
		return out
	}
	return true
}

// sumEdge is the i-th edge value of a sum: in the first round each variant
// with its values at their first edges, in each later round, in the same
// order, each variant that has as many rounds. A variant is in as many rounds
// as the most edges one of its values has, so the edges of a sum are as many
// as its variants' rounds together, not every edge of a value with every edge
// of another. It reports false past the last.
func sumEdge(all []*variantGen, i int) (v *variantGen, round int, ok bool) {
	for r := 0; ; r++ {
		more := false
		for _, vg := range all {
			if r >= vg.rounds {
				continue
			}
			more = true
			if i == 0 {
				return vg, r, true
			}
			i--
		}
		if !more {
			return nil, 0, false
		}
	}
}

// edgesOf is how many rounds of edges the values made by gens walk through
// together: the most edges one of them has, and at least one.
func edgesOf(gens []Gen) int {
	n := 1
	for _, g := range gens {
		n = max(n, g.Edges)
	}
	return n
}

// recurs reports whether one of v's fields reaches the type named sum, with
// decls the declared types.
func recurs(v Variant, sum string, decls map[string]TypeDecl) bool {
	r := reacher{decls: decls, target: sum, seen: map[string]bool{}}
	return slices.ContainsFunc(v.Fields, func(f Field) bool { return r.reaches(f.Type) })
}

// reacher looks for the declared type target among decls. seen holds the
// declared types already looked into.
type reacher struct {
	decls  map[string]TypeDecl
	target string
	seen   map[string]bool
}

// reaches reports whether the type named typeName is, or holds, the target.
func (r reacher) reaches(typeName string) bool {
	n, ok := parseType(typeName)
	return ok && r.nodeReaches(n)
}

func (r reacher) nodeReaches(n *typeNode) bool {
	if n.kind != "named" {
		return slices.ContainsFunc(n.elems, r.nodeReaches)
	}
	if n.name == r.target {
		return true
	}
	if r.seen[n.name] {
		return false
	}
	r.seen[n.name] = true
	return slices.ContainsFunc(allFields(r.decls[n.name]), func(f Field) bool { return r.reaches(f.Type) })
}

// allFields are the fields of a record, or of every variant of a sum.
func allFields(d TypeDecl) []Field {
	fields := slices.Clone(d.Fields)
	for _, v := range d.Variants {
		fields = append(fields, v.Fields...)
	}
	return fields
}

// TupleGen generates tuples, each element by its own generator, element j of
// the i-th tuple at index i+j; a tuple shrinks element by element.
func TupleGen(elems ...Gen) Gen {
	return Gen{
		Name:  "tuple",
		Edges: edgesOf(elems),
		Generate: func(r *rand.Rand, i int) rt.Value {
			vals := make([]rt.Value, len(elems))
			for j, eg := range elems {
				vals[j] = eg.Generate(r, i+j)
			}
			return rt.NewTuple(vals...)
		},
		Shrink: func(v rt.Value) []rt.Value {
			t, ok := v.(*rt.Tuple)
			if !ok || len(t.Elems) != len(elems) {
				return nil
			}
			var out []rt.Value
			for j, eg := range elems {
				for _, c := range eg.Shrink(t.Elems[j]) {
					next := slices.Clone(t.Elems)
					next[j] = c
					out = append(out, rt.NewTuple(next...))
				}
			}
			return out
		},
	}
}

// dictEntry is one key of a Dict and what it holds.
type dictEntry struct {
	key string
	val rt.Value
}

// DictGen generates Dicts of 0 to MaxLen string keys, each holding a value
// made by elem. Edges: the empty Dict, a Dict of one key. A Dict shrinks as a
// list of its entries does, in the order of its keys: entries dropped, then
// what one holds made simpler.
func DictGen(elem Gen) Gen {
	keys := StringGen()
	return Gen{
		Name:  "dict",
		Edges: 2 + edgeListWindow,
		Generate: func(r *rand.Rand, i int) rt.Value {
			n := r.IntN(MaxLen + 1)
			switch i {
			case 0:
				n = 0
			case 1:
				n = 1
			}
			items := make(map[string]rt.Value, n)
			for j := range n {
				idx := edgeSkip
				if i >= 2 && i < 2+edgeListWindow {
					idx = i - 2 + j
				}
				k := keys.Generate(r, idx).(*rt.String).Val
				items[k] = elem.Generate(r, idx)
			}
			return rt.NewMap(items)
		},
		Shrink: func(v rt.Value) []rt.Value {
			m, ok := v.(*rt.Map)
			if !ok {
				return nil
			}
			return shrinkDict(m, elem.Shrink)
		},
	}
}

func shrinkDict(m *rt.Map, shrinkVal func(rt.Value) []rt.Value) []rt.Value {
	entries := make([]dictEntry, 0, m.Len())
	for k, v := range m.All() {
		entries = append(entries, dictEntry{k, v})
	}
	var out []rt.Value
	for _, c := range shrinkSlice(entries, func(e dictEntry) []dictEntry {
		if shrinkVal == nil {
			return nil
		}
		var cs []dictEntry
		for _, v := range shrinkVal(e.val) {
			cs = append(cs, dictEntry{e.key, v})
		}
		return cs
	}) {
		items := make(map[string]rt.Value, len(c))
		for _, e := range c {
			items[e.key] = e.val
		}
		out = append(out, rt.NewMap(items))
	}
	return out
}

// emptyGen makes only the empty list or Dict: what a container is past
// MaxDepth. One met there all the same shrinks by dropping what it holds.
func emptyGen(kind string) Gen {
	if kind == "dict" {
		return Gen{
			Name:     "dict",
			Generate: func(*rand.Rand, int) rt.Value { return rt.NewMap(map[string]rt.Value{}) },
			Shrink: func(v rt.Value) []rt.Value {
				if m, ok := v.(*rt.Map); ok {
					return shrinkDict(m, nil)
				}
				return nil
			},
		}
	}
	return Gen{
		Name:     "list",
		Generate: func(*rand.Rand, int) rt.Value { return rt.NewList() },
		Shrink: func(v rt.Value) []rt.Value {
			l, ok := v.(*rt.List)
			if !ok {
				return nil
			}
			var out []rt.Value
			for _, c := range shrinkSlice(l.Items, func(rt.Value) []rt.Value { return nil }) {
				out = append(out, rt.NewList(c...))
			}
			return out
		},
	}
}

// unitGen makes (), the one value of Unit.
func unitGen() Gen {
	return Gen{
		Name:     "unit",
		Generate: func(*rand.Rand, int) rt.Value { return rt.NewUnit() },
		Shrink:   func(rt.Value) []rt.Value { return nil },
	}
}
