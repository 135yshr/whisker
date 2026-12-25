package cli

import (
	"fmt"
	"maps"
	"math/big"
	"path"
	"reflect"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/builtins"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/types"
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
	// says is what states it, and locals the names that are its own there:
	// the parameters, the fields, and result.
	says   []any
	locals map[string]bool
	// inputs are the types of its parameters.
	inputs []ast.TypeExpr
	// property is set for a property, whose names are mostly those of the
	// code it tests.
	property bool
}

// promisesOf lists the promises of oldProg that newProg still makes: one that
// is gone is reported as such.
func promisesOf(oldProg, newProg *ast.Program) []promise {
	var out []promise
	oldFns, order := guardFuncs(oldProg)
	newFns, newOrder := guardFuncs(newProg)
	renames := guardRenames(oldFns, order, newFns, newOrder, nil)
	for _, name := range order {
		fn := oldFns[name]
		if _, kept := newFns[name]; !kept && renames[name].to == "" {
			continue
		}
		p := promise{what: "the contract of " + name, locals: map[string]bool{"result": true}}
		for _, param := range fn.Params {
			p.locals[param.Name] = true
			p.inputs = append(p.inputs, param.TypeAnn)
		}
		switch {
		case verify.IsProperty(fn):
			p.what, p.property = "the property "+name, true
			p.says = append(p.says, fn.Body)
		case hasContract(fn):
			// What it says of itself, as in result == f(y, x), it says of
			// whatever its body is.
			p.locals[fn.Name] = true
			p.says = append(p.says, fn.Requires, fn.Ensures)
		default:
			continue
		}
		out = append(out, p)
	}
	oldTypes, typeOrder := guardStructs(oldProg)
	newTypes, newTypeOrder := guardStructs(newProg)
	typeRenames := guardTypeRenames(oldTypes, typeOrder, newTypes, newTypeOrder, guardTypeNames(newProg))
	for _, name := range typeOrder {
		s := oldTypes[name]
		if len(s.Requires) == 0 || newTypes[name] == nil && typeRenames[name].to == "" {
			continue
		}
		p := promise{what: "the clauses of " + name, says: []any{s.Requires}, locals: map[string]bool{}}
		for _, f := range s.Fields {
			p.locals[f.Name] = true
		}
		out = append(out, p)
	}
	for _, s := range oldProg.Stmts {
		if inv, ok := s.(*ast.InvariantStmt); ok {
			out = append(out, promise{what: "the invariant of " + inv.Target(), says: []any{inv.Cond}})
		}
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
}

// usedBy are the names that the definition of name uses, but for its own
// parameters, and the sum types that name is a variant of.
func (t topNames) usedBy(name string) []string {
	if used, ok := t.uses[name]; ok {
		return used
	}
	used := slices.Clone(t.sums[name])
	for _, s := range t.defs[name] {
		own := map[string]bool{}
		if fn, ok := s.(*ast.FuncStmt); ok {
			for _, p := range fn.Params {
				own[p.Name] = true
			}
		}
		used = append(used, namesIn(s, own)...)
	}
	t.uses[name] = used
	return used
}

// namesIn are the names node uses, once each, but for those that are its own.
func namesIn(node any, own map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	eachName(reflect.ValueOf(node), func(name string) {
		if !own[name] && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	})
	return out
}

// reachedFrom answers the names that says uses, directly or through the
// definitions of t it names. One for which stop answers true is not gone into,
// nor answered.
func (t topNames) reachedFrom(says []any, own map[string]bool, stop func(string) bool) map[string]bool {
	seen := map[string]bool{}
	left := namesIn(says, own)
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
func topNamesOf(p *ast.Program) topNames {
	defs, sums := topDefs(p)
	for _, s := range p.Stmts {
		if f, ok := s.(*ast.FetchStmt); ok {
			name := f.Alias
			if name == "" {
				name = path.Base(f.Path)
			}
			defs[name] = append(defs[name], s)
		}
	}
	return topNames{defs: defs, sums: sums, uses: map[string][]string{}}
}

// guardUses reports what the promises of oldProg, a file, that newProg still
// makes rest on and that is not now as it was: a function, a top-level binding
// or a type that they use; a type of their parameters that has fewer values;
// and a builtin they use that the program now has a function of its own for.
// oldAll and newAll are what the file is a program with: itself, or, for a
// test file, the file it tests and itself.
//
// What a property uses of the file it tests is what it tests, whose body is
// free to change, so only what the test file itself declares is compared.
func guardUses(file string, oldProg, newProg, oldAll, newAll *ast.Program) []string {
	was, now, here := topNamesOf(oldAll), topNamesOf(newAll), topNamesOf(oldProg)
	users := map[string][]string{}  // what uses each definition that changed
	narrow := map[string][]string{} // what takes each type with fewer values
	why := map[string]string{}
	changed := map[string]bool{}
	for _, p := range promisesOf(oldProg, newProg) {
		var stop func(string) bool
		if p.property {
			// In a test file oldAll is more than oldProg; in any other the
			// property and what it tests are declared together, and cannot
			// be told apart.
			stop = func(name string) bool {
				declared := was.defs[name] != nil || was.sums[name] != nil
				return declared && (oldAll == oldProg || here.defs[name] == nil && here.sums[name] == nil)
			}
		}
		for name := range was.reachedFrom(p.says, p.locals, stop) {
			if _, asked := changed[name]; !asked {
				changed[name] = usedDefChanged(was, now, name)
			}
			if changed[name] {
				users[name] = append(users[name], p.what)
			}
		}
		inputs := make([]any, len(p.inputs))
		for i, t := range p.inputs {
			inputs[i] = t
		}
		onlyTypes := func(name string) bool { return !isTypeDef(was.defs[name]) }
		for name := range was.reachedFrom(inputs, nil, onlyTypes) {
			if _, asked := why[name]; !asked {
				why[name] = narrowed(was.defs[name], now.defs[name])
			}
			if why[name] != "" {
				narrow[name] = append(narrow[name], p.what)
			}
		}
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(users)) {
		out = append(out, fmt.Sprintf("%s: %s changed, which is used by %s", file, name, shortList(users[name])))
	}
	for _, name := range slices.Sorted(maps.Keys(narrow)) {
		out = append(out, fmt.Sprintf("%s: %s: %s, which may leave fewer inputs to %s", file, name, why[name], shortList(narrow[name])))
	}
	return out
}

// usedDefChanged reports whether what name stands for is not what it was. A
// name the program did not declare is a builtin's, or a local one: it changed
// when it is a builtin and the program declares it now.
func usedDefChanged(was, now topNames, name string) bool {
	before, after := was.defs[name], now.defs[name]
	if before == nil {
		return after != nil && builtins.Known(name)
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
// gone. A field or a variant added or a field removed changes nothing that a
// clause which reads the same says. The clauses are not looked at.
func structChanged(was, now *ast.StructStmt) bool {
	if was.IsSum() != now.IsSum() || shape(was.TypeParams) != shape(now.TypeParams) {
		return true
	}
	at := 0
	for _, f := range was.Fields {
		i := slices.IndexFunc(now.Fields, func(g ast.StructField) bool { return g.Name == f.Name })
		if i < 0 {
			continue
		}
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

// addedClauses are the clauses of now that was did not have, unless one was
// rewritten or removed, which is reported by itself.
func addedClauses(was, now *ast.StructStmt) []string {
	if len(lostClauses(was.Requires, now.Requires)) > 0 {
		return nil
	}
	return lostClauses(now.Requires, was.Requires)
}

// isTypeDef reports whether defs declare a type.
func isTypeDef(defs []ast.Stmt) bool {
	return slices.ContainsFunc(defs, func(s ast.Stmt) bool {
		switch s.(type) {
		case *ast.StructStmt, *ast.AliasStmt, *ast.NewTypeStmt:
			return true
		}
		return false
	})
}

// narrowed says how a type may have fewer values than it had, "" when it does
// not: a function promises what it does only of the values its parameters have.
func narrowed(was, now []ast.Stmt) string {
	if len(was) == 1 && len(now) == 1 {
		a, isStruct := was[0].(*ast.StructStmt)
		b, still := now[0].(*ast.StructStmt)
		if isStruct && still {
			if added := addedClauses(a, b); len(added) > 0 {
				return "requires added: " + strings.Join(added, "; ")
			}
			if structChanged(a, b) {
				return "changed"
			}
			return ""
		}
	}
	if shape(was) != shape(now) {
		return "changed"
	}
	return ""
}

// signatureChanges says how the parameters or the result of a function with a
// contract changed so that its clauses, reading the same, are about other
// values. A parameter added or removed changes nothing they say.
func signatureChanges(was, now *ast.FuncStmt) []string {
	var out []string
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

// goUses lists the Go functions of its module that the promises of prog use,
// by what uses them. info is what the checker says of prog. As for what the
// file itself declares, a property is left out: the Go it names is what it
// tests.
func goUses(prog *ast.Program, info *checker.TypeInfo) map[goRead][]string {
	defs := topNamesOf(prog)
	readBy := func(node any) []goRead {
		var out []goRead
		eachMember(reflect.ValueOf(node), func(m *ast.MemberExpr) {
			for _, members := range []map[*ast.MemberExpr]types.GoMember{info.GoReadFuncs, info.GoReadMethods} {
				if g, ok := members[m]; ok {
					out = append(out, goRead{g.Path, g.Name})
				}
			}
		})
		return out
	}
	ofDef := map[string][]goRead{}
	for name, stmts := range defs.defs {
		ofDef[name] = readBy(stmts)
	}
	uses := map[goRead][]string{}
	for _, p := range promisesOf(prog, prog) {
		if p.property {
			continue
		}
		reads := readBy(p.says)
		for name := range defs.reachedFrom(p.says, p.locals, nil) {
			reads = append(reads, ofDef[name]...)
		}
		for _, r := range reads {
			if !slices.Contains(uses[r], p.what) {
				uses[r] = append(uses[r], p.what)
			}
		}
	}
	return uses
}

// eachMember calls found with each member expression of the tree, as eachName
// does with each name.
func eachMember(v reflect.Value, found func(*ast.MemberExpr)) {
	switch v.Kind() {
	case reflect.Interface:
		eachMember(v.Elem(), found)
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if m, ok := v.Interface().(*ast.MemberExpr); ok {
			found(m)
		}
		eachMember(v.Elem(), found)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				eachMember(v.Field(i), found)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			eachMember(v.Index(i), found)
		}
	}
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
