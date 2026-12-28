package checker

import (
	"cmp"
	"maps"
	"slices"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// Mentions is what a function of a program names, its clauses and the
// functions of the program it names included, and those they name.
type Mentions struct {
	// GoRun are the Go functions that only a run tells anything of, each once
	// and in order: those of TypeInfo.GoRun and, in a function that takes a
	// struct of a Go package, those that are read, since a caller may give it
	// one that is not.
	GoRun []types.GoMember
	// Strings, Runes and Ints are the literals, each once and in order.
	Strings []string
	Runes   []rune
	Ints    []int64
	// Effect says that running it may do something that has side effects, as
	// TypeInfo.Effects and TypeInfo.Unshown say.
	Effect bool
}

// MentionsOf answers what each top-level function of prog, by its name, names.
func (info *TypeInfo) MentionsOf(prog *ast.Program) map[string]Mentions {
	type own struct {
		goRun   map[string]types.GoMember
		strings map[string]bool
		runes   map[rune]bool
		ints    map[int64]bool
		funcs   map[string]bool
		effect  bool
	}
	owns := map[string]*own{}
	for _, stmt := range prog.Stmts {
		if fn, ok := stmt.(*ast.FuncStmt); ok {
			owns[fn.Name] = &own{map[string]types.GoMember{}, map[string]bool{}, map[rune]bool{}, map[int64]bool{}, map[string]bool{},
				info.Effects[fn.Name] != "" || info.Unshown[fn.Name] != ""}
		}
	}
	for _, stmt := range prog.Stmts {
		fn, ok := stmt.(*ast.FuncStmt)
		if !ok {
			continue
		}
		o := owns[fn.Name]
		takesGo := info.takesGoStruct(fn.Name)
		note := func(m *ast.MemberExpr) {
			member, runs := info.GoRun[m]
			if !runs && takesGo {
				if member, runs = info.GoReadFuncs[m]; !runs {
					member, runs = info.GoReadMethods[m]
				}
			}
			if runs {
				o.goRun[member.Path+"\x00"+member.Name] = member
			}
		}
		look := func(n ast.Node) {
			for n := range ast.Preorder(n) {
				switch n := n.(type) {
				case *ast.MemberExpr:
					note(n)
				case *ast.Ident:
					if info.FuncRefs[n] && owns[n.Name] != nil {
						o.funcs[n.Name] = true
					}
				case *ast.StringLit:
					o.strings[n.Value] = true
				case *ast.RuneLit:
					o.runes[n.Value] = true
				case *ast.IntLit:
					o.ints[n.Value] = true
				case *ast.FuncStmt:
					// A function declared inside: its clauses are not part of
					// its body.
					for _, c := range slices.Concat(n.Requires, n.Ensures) {
						for m := range ast.Preorder(c) {
							if id, ok := m.(*ast.Ident); ok && info.FuncRefs[id] && owns[id.Name] != nil {
								o.funcs[id.Name] = true
							} else if me, ok := m.(*ast.MemberExpr); ok {
								note(me)
							}
						}
					}
				}
			}
		}
		look(fn)
		for _, c := range slices.Concat(fn.Requires, fn.Ensures) {
			look(c)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, name := range slices.Sorted(maps.Keys(owns)) {
			o := owns[name]
			for _, callee := range slices.Sorted(maps.Keys(o.funcs)) {
				c := owns[callee]
				before := len(o.goRun) + len(o.strings) + len(o.runes) + len(o.ints)
				maps.Copy(o.goRun, c.goRun)
				maps.Copy(o.strings, c.strings)
				maps.Copy(o.runes, c.runes)
				maps.Copy(o.ints, c.ints)
				if c.effect && !o.effect {
					o.effect, changed = true, true
				}
				changed = changed || before != len(o.goRun)+len(o.strings)+len(o.runes)+len(o.ints)
			}
		}
	}
	out := make(map[string]Mentions, len(owns))
	for name, o := range owns {
		m := Mentions{Strings: sorted(o.strings), Runes: sorted(o.runes), Ints: sorted(o.ints), Effect: o.effect}
		for _, key := range slices.Sorted(maps.Keys(o.goRun)) {
			m.GoRun = append(m.GoRun, o.goRun[key])
		}
		out[name] = m
	}
	return out
}

// NotRead says that the Go function member, one of GoRun, is Go that is not
// read, and why, with the file and the line, where that is known.
func (info *TypeInfo) NotRead(member types.GoMember) string {
	if purity, ok := info.GoPackages.(types.GoPurity); ok {
		if _, why := purity.Pure(member.Path, member.Name); why != "" {
			return "Go that is not read: " + why
		}
	}
	return "Go that is not read"
}

// takesGoStruct reports whether the top-level function name has a parameter that
// is a struct of a Go package.
func (info *TypeInfo) takesGoStruct(name string) bool {
	return slices.ContainsFunc(info.FuncTypes[name].Params, func(t types.Type) bool {
		gt, ok := types.Unwrap(t).(types.GoType)
		return ok && gt.Pkg != "" && gt.Repr == nil && gt.Pointee == nil
	})
}

func sorted[K cmp.Ordered](set map[K]bool) []K { return slices.Sorted(maps.Keys(set)) }
