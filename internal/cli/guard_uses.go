package cli

import (
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/desugar"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/verify"
)

// A clause says what it says through the names it uses: `ensures small(result)`
// promises less once small answers true more often, though the clause reads the
// same. So what the clauses kept since the revision use, directly or through
// others, is compared too, and every change to it is reported, as a rewritten
// clause is: whether it makes the promise weaker cannot be told.

// promise is something a person approved, that a proof or a run holds the
// program to: the contract of a function, the clauses of a type, an invariant
// of a Go loop, or a property. It is as it was at the revision.
type promise struct {
	what string // as shown: "the contract of clamp"
	// says is what states it, and own the names that are its own there: the
	// parameters, or the fields.
	says []any
	own  map[string]bool
	// inputs are the types of the values it is asked of, and others those of
	// the values it is about besides: the result, or the fields.
	inputs, others []any
	property       bool
	invariant      bool
	// about says how what it is about is not what it was, though what it
	// says reads the same: each is a whole line but for the file.
	about []string
	// was and now are the names bound around it, when it is of a function
	// declared inside another.
	was, now map[string][]ast.Stmt
}

// promisesOf lists the promises of oldProg that newProg still makes: one that
// is gone is reported as such.
func promisesOf(oldProg, newProg *ast.Program) []promise {
	var out []promise
	oldFns, order := guardFuncs(oldProg)
	newFns, newOrder := guardFuncs(newProg)
	oldIn, newIn := nestedIn(oldProg), nestedIn(newProg)
	renames := guardRenames(oldFns, order, newFns, newOrder, nil)
	for _, name := range order {
		fn, now := oldFns[name], newFns[name]
		property := verify.IsProperty(fn)
		if now == nil {
			to := renames[name].to
			if property {
				to = renamedProperty(fn, oldFns, newFns, newOrder)
			}
			if now = newFns[to]; now == nil {
				continue
			}
		}
		p := promise{what: "the contract of " + name, own: nameSet(paramNames(fn.TypeParams, fn.Params))}
		for _, param := range fn.Params {
			p.inputs = append(p.inputs, param.TypeAnn)
		}
		switch {
		case property:
			p.what, p.property = "the property "+name, true
			p.says = append(p.says, fn.Body)
		case hasContract(fn):
			for _, change := range signatureChanges(fn, now) {
				p.about = append(p.about, fmt.Sprintf("%s: %s, which its contract is about", name, change))
			}
			kept := append(keptClauses(fn.Requires, now.Requires), keptClauses(fn.Ensures, now.Ensures)...)
			for _, change := range ownChanges(kept, p.own, nameSet(paramNames(now.TypeParams, now.Params)), "parameter") {
				p.about = append(p.about, fmt.Sprintf("%s: %s, which its contract is about", name, change))
			}
			// What it says of itself, as in result == f(y, x), it says of
			// whatever its body is.
			p.own[fn.Name] = true
			p.says = append(p.says, fn.Requires, fn.Ensures)
			p.others = append(p.others, fn.ReturnType)
		default:
			continue
		}
		if stmt := oldIn[fn]; stmt != nil {
			p.was = bindingsAround(stmt, fn)
			if stmt = newIn[now]; stmt != nil {
				p.now = bindingsAround(stmt, now)
			}
		}
		out = append(out, p)
	}
	oldTypes, typeOrder := guardStructs(oldProg)
	newTypes, _ := guardStructs(newProg)
	for _, name := range typeOrder {
		s, now := oldTypes[name], newTypes[name]
		if len(s.Requires) == 0 || now == nil {
			continue
		}
		p := promise{what: "the clauses of " + name, says: []any{s.Requires}, own: fieldNames(s)}
		kept := keptClauses(s.Requires, now.Requires)
		for _, change := range ownChanges(kept, p.own, fieldNames(now), "field") {
			p.about = append(p.about, fmt.Sprintf("%s: %s, which its clauses are about", name, change))
		}
		used := nameSet(freeNames(kept, nil))
		for _, f := range s.Fields {
			if !used[f.Name] {
				continue
			}
			p.others = append(p.others, f.TypeAnn)
			i := slices.IndexFunc(now.Fields, func(g ast.StructField) bool { return g.Name == f.Name })
			if i >= 0 && typeText(f.TypeAnn) != typeText(now.Fields[i].TypeAnn) {
				p.about = append(p.about, fmt.Sprintf("%s: the type of field %s changed, which its clauses are about", name, f.Name))
			}
		}
		out = append(out, p)
	}
	for _, s := range oldProg.Stmts {
		if inv, ok := s.(*ast.InvariantStmt); ok {
			out = append(out, promise{what: "the invariant of " + inv.Target(), says: []any{inv}, invariant: true})
		}
	}
	return out
}

func nameSet(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

func fieldNames(s *ast.StructStmt) map[string]bool {
	out := nameSet(paramNames(s.TypeParams, nil))
	for _, f := range s.Fields {
		out[f.Name] = true
	}
	return out
}

// keptClauses are the clauses of was that now has word for word.
func keptClauses(was, now []ast.Expr) []any {
	have := map[string]bool{}
	for _, e := range now {
		have[ast.ExprStringSpelled(e)] = true
	}
	var out []any
	for _, e := range was {
		if have[ast.ExprStringSpelled(e)] {
			out = append(out, e)
		}
	}
	return out
}

// ownChanges says which names the clauses kept use that were the function's or
// the type's own and are not now, or the other way round: such a clause reads
// the same and is about something else. kind is what a name of its own is.
func ownChanges(kept []any, was, now map[string]bool, kind string) []string {
	var out []string
	for _, name := range freeNames(kept, nil) {
		switch {
		case was[name] && !now[name]:
			out = append(out, fmt.Sprintf("%s is no longer a %s", name, kind))
		case !was[name] && now[name]:
			out = append(out, fmt.Sprintf("%s is a %s now", name, kind))
		}
	}
	return out
}

// nestedIn answers, for each function declared inside a statement of the top
// level of p, at any depth, that statement.
func nestedIn(p *ast.Program) map[*ast.FuncStmt]ast.Stmt {
	out := map[*ast.FuncStmt]ast.Stmt{}
	for _, s := range p.Stmts {
		eachNode(reflect.ValueOf(s), func(fn *ast.FuncStmt) bool {
			if fn != s {
				out[fn] = s
			}
			return true
		})
	}
	return out
}

// topNames is what the top level of a program declares: see topDefs.
type topNames struct {
	defs map[string][]ast.Stmt
	sums map[string][]string
	// uses are the names each definition uses, read when it is first asked
	// for: many promises may rest on one.
	uses map[string][]string
	// up is what the names are declared inside of, nil at the top level.
	up *topNames
}

// inside is t with defs, the names bound around a function that is declared
// inside another.
func (t *topNames) inside(defs map[string][]ast.Stmt) *topNames {
	return &topNames{defs: defs, uses: map[string][]string{}, up: t}
}

// def are the definitions of name, wherever t is.
func (t *topNames) def(name string) []ast.Stmt {
	if t.up == nil {
		return t.defs[name]
	}
	return slices.Concat(t.defs[name], t.up.def(name))
}

// sum are the sum types that name is a variant of.
func (t *topNames) sum(name string) []string {
	if t.up == nil {
		return t.sums[name]
	}
	return t.up.sum(name)
}

func (t *topNames) declared(name string) bool {
	return t.def(name) != nil || t.sum(name) != nil
}

// usedBy are the names that the definitions of name use, and the sum types
// that name is a variant of.
func (t *topNames) usedBy(name string) []string {
	if t.up != nil && t.defs[name] == nil {
		return t.up.usedBy(name)
	}
	if used, ok := t.uses[name]; ok {
		return used
	}
	used := slices.Clone(t.sum(name))
	for _, s := range t.def(name) {
		used = append(used, freeNames(s, nil)...)
	}
	t.uses[name] = used
	return used
}

// reachedFrom answers the names that says uses, directly or through the
// definitions of t it names. One for which stop answers true is not gone into,
// nor answered.
func (t *topNames) reachedFrom(says []any, own map[string]bool, stop func(string) bool) map[string]bool {
	seen := map[string]bool{}
	left := freeNames(says, own)
	for len(left) > 0 {
		name := left[len(left)-1]
		left = left[:len(left)-1]
		if seen[name] || stop != nil && stop(name) {
			continue
		}
		seen[name] = true
		left = append(left, t.usedBy(name)...)
	}
	return seen
}

// topNamesOf is topDefs of p, and the packages p imports by the name it calls
// them, so that a clause that calls a package's function is of that package.
func topNamesOf(p *ast.Program) *topNames {
	defs, sums := topDefs(p)
	for _, s := range p.Stmts {
		switch s := s.(type) {
		case *ast.FetchStmt:
			defs[s.Name()] = append(defs[s.Name()], s)
		case *ast.StructStmt:
			// The functions made for the values of the variants say what
			// the type says.
			if s.HasValues() && len(s.TypeParams) == 0 {
				code, from := desugar.ValueFuncs(s.Name)
				sums[code] = append(sums[code], s.Name)
				sums[from] = append(sums[from], s.Name)
			}
		}
	}
	return &topNames{defs: defs, sums: sums, uses: map[string][]string{}}
}

// guardUses reports what the promises of oldProg, a file, that newProg still
// makes are about or rest on and that is not now as it was: the parameters and
// the result, or the fields; a function, a binding or a type that they use; a
// type of their values; and a name that the program did not declare, such as a
// builtin's, and does now. oldTested and newTested are the file it tests, nil
// for one that is no test file.
//
// What a property uses of the file it tests is what it tests, whose body is
// free to change, so only what the test file itself declares is compared.
func guardUses(file string, oldProg, newProg, oldTested, newTested *ast.Program) []string {
	join := func(tested, prog *ast.Program) *ast.Program {
		if tested == nil {
			return prog
		}
		return joinTest(tested, prog)
	}
	newAll := join(newTested, newProg)
	// A type under another name is the same type, so the old program is read
	// as if it had the new names.
	// One is found once those it holds have theirs.
	for {
		renames := renamedTypes(join(oldTested, oldProg), newAll)
		if len(renames) == 0 {
			break
		}
		oldProg = copyProgram(oldProg)
		renameTypes(oldProg, renames)
		if oldTested != nil {
			oldTested = copyProgram(oldTested)
			renameTypes(oldTested, renames)
		}
	}
	wasTop, nowTop, tested := topNamesOf(join(oldTested, oldProg)), topNamesOf(newAll), topNamesOf(&ast.Program{})
	if oldTested != nil {
		tested = topNamesOf(oldTested)
	}

	var out []string
	users := map[string][]string{}  // what uses each definition that changed
	narrow := map[string][]string{} // what takes each type with fewer values
	why := map[string]string{}
	changedTop := map[string]bool{}
	for _, p := range promisesOf(oldProg, newProg) {
		for _, line := range p.about {
			out = append(out, file+": "+line)
		}
		was, now := wasTop, nowTop
		if p.was != nil {
			was, now = was.inside(p.was), now.inside(p.now)
		}
		// theirs reports whether name is declared by what a property tests.
		// One in the file it tests cannot be told from what it tests.
		theirs := func(name string) bool {
			return p.property && was.declared(name) && (oldTested == nil || tested.declared(name))
		}
		uses := func(name string) {
			// The names of an invariant are mostly those of Go.
			if p.invariant && !was.declared(name) && !builtins.Known(name) {
				return
			}
			changed, asked := changedTop[name]
			if p.was != nil && (p.was[name] != nil || p.now[name] != nil) {
				changed = usedDefChanged(was, now, name)
			} else if !asked {
				changed = usedDefChanged(was, now, name)
				changedTop[name] = changed
			}
			if changed && !slices.Contains(users[name], p.what) {
				users[name] = append(users[name], p.what)
			}
		}
		for name := range was.reachedFrom(p.says, p.own, theirs) {
			uses(name)
		}
		onlyTypes := func(name string) bool { return was.declared(name) && !namesTypes(was.def(name)) }
		for name := range was.reachedFrom(slices.Concat(p.inputs, p.others), p.own, onlyTypes) {
			if !theirs(name) {
				uses(name)
			}
		}
		for name := range was.reachedFrom(p.inputs, p.own, onlyTypes) {
			if _, asked := why[name]; !asked {
				why[name] = addedClauses(wasTop.defs[name], nowTop.defs[name])
			}
			if why[name] != "" {
				narrow[name] = append(narrow[name], p.what)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(users)) {
		out = append(out, fmt.Sprintf("%s: %s changed, which is used by %s", file, name, shortList(users[name])))
	}
	for _, name := range slices.Sorted(maps.Keys(narrow)) {
		out = append(out, fmt.Sprintf("%s: %s: requires added: %s, which may leave fewer inputs to %s", file, name, why[name], shortList(narrow[name])))
	}
	return out
}

// usedDefChanged reports whether what name stands for is not what it was. A
// name the program did not declare is the language's: it changed when the
// program declares it now.
func usedDefChanged(was, now *topNames, name string) bool {
	before, after := was.def(name), now.def(name)
	if !slices.Equal(was.sum(name), now.sum(name)) {
		return true
	}
	if len(before) == 1 && len(after) == 1 {
		if a, ok := before[0].(*ast.StructStmt); ok {
			if b, ok := after[0].(*ast.StructStmt); ok {
				return structChanged(a, b)
			}
		}
	}
	return shape(withoutIDs(before)) != shape(withoutIDs(after))
}

// withoutIDs is stmts with no requirement ID, which is no part of what a
// clause says.
func withoutIDs(stmts []ast.Stmt) []ast.Stmt {
	out := slices.Clone(stmts)
	for i, s := range out {
		if fn, ok := s.(*ast.FuncStmt); ok {
			bare := *fn
			bare.RequiresIDs, bare.EnsuresIDs = nil, nil
			out[i] = &bare
		}
	}
	return out
}

// structChanged reports whether what was said of the values of a type may not
// be what it says now: a field has another type or place, or a variant is
// gone, or a field is, which == no longer compares. A field or a variant added
// is not looked at, and neither are the clauses.
func structChanged(was, now *ast.StructStmt) bool {
	if was.IsSum() != now.IsSum() || shape(was.TypeParams) != shape(now.TypeParams) {
		return true
	}
	at := 0
	for _, f := range was.Fields {
		i := slices.IndexFunc(now.Fields, func(g ast.StructField) bool { return g.Name == f.Name })
		if i < at || typeText(f.TypeAnn) != typeText(now.Fields[i].TypeAnn) {
			return true
		}
		at = i
	}
	for _, v := range was.Variants {
		if !slices.ContainsFunc(now.Variants, func(w ast.StructVariant) bool { return shape(w) == shape(v) }) {
			return true
		}
	}
	return false
}

// addedClauses are the clauses that a type has now and did not, "" when none: a
// function promises what it does only of the values its parameters have. One
// rewritten or removed is reported by itself.
func addedClauses(was, now []ast.Stmt) string {
	if len(was) != 1 || len(now) != 1 {
		return ""
	}
	a, isStruct := was[0].(*ast.StructStmt)
	b, still := now[0].(*ast.StructStmt)
	if !isStruct || !still || len(lostClauses(a.Requires, b.Requires)) > 0 {
		return ""
	}
	return strings.Join(lostClauses(b.Requires, a.Requires), "; ")
}

// namesTypes reports whether defs declare a type, or import a package, which a
// type can be of.
func namesTypes(defs []ast.Stmt) bool {
	return slices.ContainsFunc(defs, func(s ast.Stmt) bool {
		switch s.(type) {
		case *ast.StructStmt, *ast.AliasStmt, *ast.NewTypeStmt, *ast.FetchStmt:
			return true
		}
		return false
	})
}

// signatureChanges says how the parameters or the result of a function with a
// contract changed so that its clauses, reading the same, are about other
// values. A parameter added or removed changes only a clause that uses its name:
// see ownChanges.
func signatureChanges(was, now *ast.FuncStmt) []string {
	var out []string
	if shape(was.TypeParams) != shape(now.TypeParams) {
		out = append(out, "its type parameters changed")
	}
	var order []string // the parameters of both, as they are in was
	at, moved := 0, false
	for _, p := range was.Params {
		i := slices.IndexFunc(now.Params, func(q ast.Param) bool { return q.Name == p.Name })
		if i < 0 {
			continue
		}
		order = append(order, p.Name)
		moved = moved || i < at
		at = i
		if typeText(p.TypeAnn) != typeText(now.Params[i].TypeAnn) {
			out = append(out, fmt.Sprintf("the type of parameter %s changed", p.Name))
		}
	}
	if moved {
		var after []string
		for _, q := range now.Params {
			if slices.Contains(order, q.Name) {
				after = append(after, q.Name)
			}
		}
		out = append(out, fmt.Sprintf("parameters reordered: %s, now %s", strings.Join(order, ", "), strings.Join(after, ", ")))
	}
	if len(was.Ensures) > 0 && typeText(was.ReturnType) != typeText(now.ReturnType) {
		out = append(out, "the type of its result changed")
	}
	return out
}

// goNames are the members written in what each promise of own uses, a file of
// the program all, by the promise. As for what the file itself declares, a
// property is left out: the Go it names is what it tests.
func goNames(own, all *ast.Program) map[*ast.MemberExpr][]string {
	defs := topNamesOf(all)
	inDef := map[string][]*ast.MemberExpr{}
	members := func(node any) []*ast.MemberExpr {
		var out []*ast.MemberExpr
		eachNode(reflect.ValueOf(node), func(m *ast.MemberExpr) bool {
			out = append(out, m)
			return true
		})
		return out
	}
	uses := map[*ast.MemberExpr][]string{}
	for _, p := range promisesOf(own, own) {
		if p.property {
			continue
		}
		in := defs
		if p.was != nil {
			in = defs.inside(p.was)
		}
		found := members(p.says)
		for name := range in.reachedFrom(p.says, p.own, nil) {
			if p.was[name] != nil {
				found = append(found, members(p.was[name])...)
			}
			if _, asked := inDef[name]; !asked {
				inDef[name] = members(defs.defs[name])
			}
			found = append(found, inDef[name]...)
		}
		for _, m := range found {
			if !slices.Contains(uses[m], p.what) {
				uses[m] = append(uses[m], p.what)
			}
		}
	}
	return uses
}

// changedGo names the first Go function, of was and those it calls, that does
// not do now what it did, "" when none: a change of its comments, or of where
// it is written, is none.
func changedGo(was, now *goreader.Func) string {
	after := map[string]string{}
	for _, f := range append([]*goreader.Func{now}, now.Reached()...) {
		after[f.Pkg+"."+f.Name] = goShape(f)
	}
	for _, f := range append([]*goreader.Func{was}, was.Reached()...) {
		if after[f.Pkg+"."+f.Name] != goShape(f) {
			return f.Qualified
		}
	}
	return ""
}

// goShape writes a Go function as it was read, without its positions and with
// each function it calls by name.
func goShape(f *goreader.Func) string {
	var b strings.Builder
	var write func(v reflect.Value)
	write = func(v reflect.Value) {
		if !v.IsValid() {
			b.WriteString("-")
			return
		}
		switch v.Type() {
		case reflect.TypeFor[goreader.Pos]():
			return
		case reflect.TypeFor[*big.Int]():
			fmt.Fprint(&b, v.Interface())
			return
		case reflect.TypeFor[*goreader.Func]():
			if !v.IsNil() {
				g := v.Interface().(*goreader.Func)
				fmt.Fprintf(&b, "func %s.%s", g.Pkg, g.Name)
			}
			return
		case reflect.TypeFor[*goreader.Sentinel]():
			// Its ID is the order it was read in.
			if !v.IsNil() {
				s := v.Interface().(*goreader.Sentinel)
				fmt.Fprintf(&b, "sentinel %s.%s %q", s.Pkg, s.Name, s.Message)
			}
			return
		case reflect.TypeFor[goreader.Lit]():
			l := v.Interface().(goreader.Lit)
			if l.Sentinel != nil {
				write(reflect.ValueOf(l.Sentinel))
				return
			}
		}
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				b.WriteString("-")
				return
			}
			write(v.Elem())
		case reflect.Struct:
			b.WriteString(v.Type().Name() + "{")
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					write(v.Field(i))
					b.WriteString(",")
				}
			}
			b.WriteString("}")
		case reflect.Slice, reflect.Array:
			b.WriteString("[")
			for i := range v.Len() {
				write(v.Index(i))
				b.WriteString(",")
			}
			b.WriteString("]")
		case reflect.String:
			fmt.Fprintf(&b, "%q", v.String())
		default:
			fmt.Fprint(&b, v.Interface())
		}
	}
	write(reflect.ValueOf(*f))
	return b.String()
}
