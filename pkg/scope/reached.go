package scope

import (
	"reflect"

	"github.com/135yshr/whisker/pkg/ast"
)

// Reached says of a statement of prog whether it is wanted: each of the file
// itself is, and of the functions and bindings imported the ones it reaches, so
// that a function nobody here calls does not stop the proofs of the file. A name
// is taken to be of what is imported whatever binds it.
func Reached(prog *ast.Program) func(ast.Stmt) bool {
	byName := map[string][]ast.Stmt{}
	var from []ast.Stmt
	for _, s := range prog.Stmts {
		if prog.Imported[s] {
			switch s := s.(type) {
			case *ast.FuncStmt:
				byName[s.Name] = append(byName[s.Name], s)
				continue
			case *ast.VarStmt:
				byName[s.Name] = append(byName[s.Name], s)
				continue
			case *ast.DestructStmt:
				for _, b := range ast.PatternBindings(s.Pattern) {
					byName[b.Name] = append(byName[b.Name], s)
				}
				continue
			}
		}
		from = append(from, s)
	}
	reached := map[ast.Stmt]bool{}
	for _, s := range from {
		reached[s] = true
	}
	reach := func(name string) {
		for _, s := range byName[name] {
			if !reached[s] {
				reached[s] = true
				from = append(from, s)
			}
		}
	}
	for len(from) > 0 {
		s := from[0]
		from = from[1:]
		if m, ok := s.(*ast.ModelStmt); ok {
			for _, method := range m.Methods {
				reach(method.Func)
			}
		}
		EachNode(reflect.ValueOf(s), func(id *ast.Ident) bool { reach(id.Name); return true })
	}
	return func(s ast.Stmt) bool { return reached[s] }
}
