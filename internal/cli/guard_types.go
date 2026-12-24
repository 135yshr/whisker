package cli

import (
	"fmt"
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
)

// guardTypes reports the types whose requires clauses were loosened. A type's
// clause is a promise about every value of it, so one removed or changed is a
// promise lost, and one added is not reported. A clause is compared as source
// text, and no solver is asked: a rewritten clause counts as loosened. The
// same holds when what has the name now is a type that takes no clauses, a sum
// type, an alias or a new type, and when the type is gone, unless one new type
// with the same type parameters and fields has taken its place.
func guardTypes(file string, oldProg, newProg *ast.Program) (out, notes []string) {
	const req = "requires"
	oldTypes, order := guardStructs(oldProg)
	newTypes, newOrder := guardStructs(newProg)
	declared := guardTypeNames(newProg)
	renames := guardTypeRenames(oldTypes, order, newTypes, newOrder, declared)
	idNotes := func(name string, renamed []string) {
		for _, c := range renamed {
			notes = append(notes, fmt.Sprintf("%s: %s: %s %s", file, name, req, c))
		}
	}
	for _, name := range order {
		old := oldTypes[name]
		if len(old.Requires) == 0 {
			continue
		}
		now := newTypes[name]
		if now == nil {
			if r, found := renames[name]; found {
				if r.loosened {
					out = append(out, fmt.Sprintf("%s: %s: renamed to %s, and its contract was loosened: it had a contract that the new one does not keep",
						file, name, r.to))
				} else {
					notes = append(notes, fmt.Sprintf("%s: %s: renamed to %s", file, name, r.to))
				}
				to := newTypes[r.to]
				_, renamed := matchClauses(old.Requires, old.RequiresID, to.Requires, to.RequiresID)
				idNotes(r.to, renamed)
				continue
			}
			if !declared[name] {
				out = append(out, fmt.Sprintf("%s: %s: removed, it had a contract", file, name))
				continue
			}
			now = &ast.StructStmt{} // an alias or a new type: it has no clauses
		}
		lost, renamed := matchClauses(old.Requires, old.RequiresID, now.Requires, now.RequiresID)
		idNotes(name, renamed)
		for _, c := range lost {
			out = append(out, fmt.Sprintf("%s: %s: %s removed or changed: %s", file, name, req, c))
		}
	}
	return out, notes
}

// guardStructs answers the structs and sum types declared at the top level of
// the program by name, and the names in the order written. Only there can a
// type have clauses.
func guardStructs(p *ast.Program) (byName map[string]*ast.StructStmt, order []string) {
	byName = map[string]*ast.StructStmt{}
	for _, s := range p.Stmts {
		if k, ok := s.(*ast.StructStmt); ok {
			if _, dup := byName[k.Name]; !dup {
				order = append(order, k.Name)
			}
			byName[k.Name] = k
		}
	}
	return byName, order
}

// guardTypeNames are the names of the types of every kind declared at the top
// level.
func guardTypeNames(p *ast.Program) map[string]bool {
	names := map[string]bool{}
	for _, s := range p.Stmts {
		switch s := s.(type) {
		case *ast.StructStmt:
			names[s.Name] = true
		case *ast.AliasStmt:
			names[s.Name] = true
		case *ast.NewTypeStmt:
			names[s.Name] = true
		}
	}
	return names
}

// guardTypeRenames finds, for each type with clauses whose name no type has
// now, the one new struct with the same type parameters and fields. As for a
// function (see guardRenames), it answers a rename only when exactly one new
// struct keeps the clauses, or, when none does, exactly one has the same
// shape, which is then reported as loosened; a struct two old types claim is
// a rename of neither.
func guardTypeRenames(oldTypes map[string]*ast.StructStmt, order []string, newTypes map[string]*ast.StructStmt, newOrder []string, declared map[string]bool) map[string]guardRename {
	found := map[string]guardRename{}
	claims := map[string]int{}
	for _, name := range order {
		old := oldTypes[name]
		if declared[name] || len(old.Requires) == 0 {
			continue
		}
		// kept have the clauses and no other, more have them and others besides.
		var same, kept, more []string
		for _, cand := range newOrder {
			now := newTypes[cand]
			if _, existed := oldTypes[cand]; existed || !sameShape(old, now) {
				continue
			}
			same = append(same, cand)
			switch {
			case len(lostClauses(old.Requires, now.Requires)) > 0:
			case len(old.Requires) == len(now.Requires):
				kept = append(kept, cand)
			default:
				more = append(more, cand)
			}
		}
		if len(kept) == 0 {
			kept = more
		}
		switch {
		case len(kept) == 1:
			found[name] = guardRename{to: kept[0]}
			claims[kept[0]]++
		case len(kept) == 0 && len(same) == 1:
			found[name] = guardRename{to: same[0], loosened: true}
			claims[same[0]]++
		}
	}
	for name, r := range found {
		if claims[r.to] > 1 {
			delete(found, name)
		}
	}
	return found
}

// sameShape reports whether two structs have the same type parameters and
// fields (names and types, in order).
func sameShape(a, b *ast.StructStmt) bool {
	return !a.IsSum() && !b.IsSum() &&
		slices.EqualFunc(a.TypeParams, b.TypeParams, func(x, y ast.TypeParam) bool {
			return x.Name == y.Name && x.Constraint == y.Constraint
		}) &&
		slices.EqualFunc(a.Fields, b.Fields, func(x, y ast.StructField) bool {
			return x.Name == y.Name && typeText(x.TypeAnn) == typeText(y.TypeAnn)
		})
}
