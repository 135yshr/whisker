package checker

import (
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/types"
)

// A struct's requires clauses are what holds of every value of the type: they
// are checked each time one is made, by a call of the constructor or by a
// record update. Each is read as a function's precondition is, over the fields.

// checkTypeClauses checks the clauses of a struct where it is declared, so that
// what they can name is what a function written there can.
func (c *Checker) checkTypeClauses(s *ast.StructStmt) {
	if len(s.Requires) == 0 {
		return
	}
	if !c.topTypes[s] {
		c.addError(s.Token.Pos, "a type with requires clauses is declared at the top level, but %s is declared inside a block", s.Name)
		return
	}
	c.info.ClauseTypes[s.Name] = true
	kt := c.info.StructTypes[s.Name]
	defer c.enterBody()()
	defer c.withTypeVars(kt.Params)()
	prevTop := c.topStmt
	c.topStmt = nil
	defer func() { c.topStmt = prevTop }()
	c.pushScope()
	defer c.popScope()
	for _, f := range kt.Fields {
		c.define(f.Name, f.Type)
	}
	fn := s.ClauseFunc()
	for _, e := range s.Requires {
		c.contractResult = "requires"
		c.checkContractExpr(fn, e, "requires")
	}
	c.contractResult = ""
}

// constructorValue is the type of a struct's or a new type's constructor named
// rather than called, which is the function that builds a value. A struct with
// no fields has no such function.
func (c *Checker) constructorValue(e *ast.Ident) (types.Type, bool) {
	if _, variant := c.info.VariantSum[e.Name]; variant || c.called[e] || !c.reachesConstructor(e.Name) {
		return nil, false
	}
	if nt, ok := c.info.NewTypes[e.Name]; ok {
		c.info.CtorRefs[e] = true
		return types.FuncType{Params: []types.Type{types.Erase(nt.Underlying)}, Return: nt}, true
	}
	kt, ok := c.info.StructTypes[e.Name]
	if !ok || len(kt.Fields) == 0 {
		return nil, false
	}
	c.info.CtorRefs[e] = true
	params := make([]types.Type, len(kt.Fields))
	for i, f := range kt.Fields {
		params[i] = types.Erase(f.Type)
	}
	kt.Args = anyArgs(len(kt.Params))
	return types.FuncType{Params: params, Return: kt}, true
}

// clauseWalk looks for what making a value of one type leads to: a clause that
// makes a value of its own type would be checked while it is being checked, and
// so for ever.
type clauseWalk struct {
	c *Checker
	// clauses are the structs with clauses, funcs the top-level functions and
	// values what each top-level binding that may hold a function is bound to.
	clauses map[string]*ast.StructStmt
	funcs   map[string]*ast.FuncStmt
	values  map[string]clauseBinding
	seen    map[string]bool
	// path is the functions and bindings gone through, outermost first.
	path []string
}

// clauseBinding is what a top-level binding is bound to. built is that the
// value was made where it was bound, so that naming it makes it no second time
// and only what it can hold is followed: the functions in a struct's fields.
type clauseBinding struct {
	value ast.Expr
	built bool
}

// newClauseWalk prepares a walk of prog, which info is of, and answers the
// structs with clauses in the order written.
func (c *Checker) newClauseWalk(prog *ast.Program) (*clauseWalk, []*ast.StructStmt) {
	w := &clauseWalk{c: c, clauses: map[string]*ast.StructStmt{}, funcs: map[string]*ast.FuncStmt{}, values: map[string]clauseBinding{}}
	var order []*ast.StructStmt
	for _, stmt := range prog.Stmts {
		switch s := stmt.(type) {
		case *ast.StructStmt:
			if len(s.Requires) > 0 {
				w.clauses[s.Name] = s
				order = append(order, s)
			}
		case *ast.FuncStmt:
			w.funcs[s.Name] = s
		case *ast.VarStmt:
			// A binding that holds a value of a plain kind holds nothing a
			// clause could call, and was made before the clause ran. The kind
			// is read off the value, not by the name, which something inside
			// a body may bind again.
			t := types.Unwrap(c.info.ExprTypes[s.Value])
			if !plainKind(t) {
				_, built := t.(types.StructType)
				w.values[s.Name] = clauseBinding{value: s.Value, built: built}
			}
		case *ast.DestructStmt:
			for _, part := range DestructParts(c.info, s) {
				if !plainKind(part.Type) {
					w.values[part.Name] = clauseBinding{value: part.Value, built: true}
				}
			}
		}
	}
	return w, order
}

// plainKind reports whether a value of t is a number, a text or a truth value,
// which holds no function.
func plainKind(t types.Type) bool {
	switch types.Unwrap(t).(type) {
	case types.IntType, types.UIntType, types.FloatType, types.RuneType, types.StringType, types.BoolType:
		return true
	}
	return false
}

// BindingPart is what one name of a binding is given: the expression its value
// comes of, and its type, nil when that is not known.
type BindingPart struct {
	Name  string
	Value ast.Expr
	Type  types.Type
}

// DestructParts answers what each name s binds is given: its own component
// where the value is written as a tuple, and the whole value where it is not,
// with the type of the component in either case.
func DestructParts(info *TypeInfo, s *ast.DestructStmt) []BindingPart {
	var out []BindingPart
	var take func(p ast.Pattern, value ast.Expr, t types.Type)
	take = func(p ast.Pattern, value ast.Expr, t types.Type) {
		switch p := p.(type) {
		case *ast.BindPattern:
			out = append(out, BindingPart{Name: p.Name, Value: value, Type: t})
		case *ast.TuplePattern:
			lit, isLit := value.(*ast.TupleLit)
			tt, isTuple := types.Unwrap(t).(types.TupleType)
			for i, elem := range p.Elems {
				switch {
				case isLit && len(lit.Elems) == len(p.Elems):
					take(elem, lit.Elems[i], info.ExprTypes[lit.Elems[i]])
				case isTuple && len(tt.Elems) == len(p.Elems):
					take(elem, value, tt.Elems[i])
				default:
					take(elem, value, nil)
				}
			}
		default:
			for _, b := range ast.PatternBindings(p) {
				out = append(out, BindingPart{Name: b.Name, Value: value})
			}
		}
	}
	take(s.Pattern, s.Value, info.ExprTypes[s.Value])
	return out
}

// MakesClauseValue reports whether calling fn, a top-level function of prog,
// can make a value of a type that has requires clauses, and so can stop on
// one: in its body, in its own clauses, or in the body or clauses of what it
// reaches. info is what checking prog answered. It may answer true of a
// function that makes none, and not the other way about.
func MakesClauseValue(prog *ast.Program, info *TypeInfo, fn *ast.FuncStmt) bool {
	w, order := (&Checker{info: info}).newClauseWalk(prog)
	if len(order) == 0 {
		return false
	}
	w.seen = map[string]bool{}
	// No type has the empty name, so any type with clauses is what is looked
	// for.
	return w.function(fn, "")
}

// checkClauseCycles refuses a clause that makes a value of its own type,
// itself or through what it calls. It runs once every body has been checked,
// which is when what each name reaches is known.
func (c *Checker) checkClauseCycles(prog *ast.Program) {
	w, order := c.newClauseWalk(prog)
	for _, s := range order {
		w.seen, w.path = map[string]bool{}, nil
		for _, e := range s.Requires {
			if w.reaches(e, s.Name, false) {
				through := ""
				if len(w.path) > 0 {
					through = " through " + strings.Join(w.path, " and ")
				}
				c.addError(e.Pos(), "a requires clause of %s makes a value of %s%s: checking that value would check the clause again, for ever", s.Name, s.Name, through)
				break
			}
		}
	}
}

// reaches reports whether running what is written under root can make a value
// of target. built is that root was run already, when a binding was made, so
// that only what its value can hold is looked for.
func (w *clauseWalk) reaches(root ast.Node, target string, built bool) bool {
	for n := range ast.Preorder(root) {
		switch n := n.(type) {
		case *ast.Ident:
			switch {
			case w.c.info.FuncRefs[n] && w.funcs[n.Name] != nil:
				if w.function(w.funcs[n.Name], target) {
					return true
				}
			case w.c.info.CtorRefs[n]:
				if w.makes(n.Name, target) {
					return true
				}
			case !w.c.info.LocalRefs[n]:
				// A parameter, a field or a local of the same name is not the
				// top-level binding.
				b, ok := w.values[n.Name]
				if ok && w.enter("value "+n.Name, n.Name, func() bool { return w.reaches(b.value, target, b.built) }) {
					return true
				}
			}
		case *ast.FuncStmt:
			// Preorder visits a function's body and not its clauses, which
			// run when it is called all the same.
			for _, e := range slices.Concat(n.Requires, n.Ensures) {
				if w.reaches(e, target, false) {
					return true
				}
			}
		case *ast.LambdaExpr:
			// A function the value holds has still to run.
			if built && w.reaches(n, target, false) {
				return true
			}
		case *ast.CallExpr:
			if id, ok := n.Fn.(*ast.Ident); ok && !built && !w.c.info.TakenByBinding[id] && w.makes(id.Name, target) {
				return true
			}
		case *ast.PipeExpr:
			if id, ok := n.Right.(*ast.Ident); ok && !built && !w.c.info.TakenByBinding[id] && w.makes(id.Name, target) {
				return true
			}
		case *ast.UpdateExpr:
			if built {
				continue
			}
			switch t := types.Unwrap(w.c.info.ExprTypes[n.Base]).(type) {
			case types.StructType:
				if w.makes(t.Name, target) {
					return true
				}
			case nil, types.AnyType:
				// An update of a value of no known type may be of the target.
				return true
			}
		}
	}
	return false
}

// makes reports whether making a value of the struct called name is, or leads
// to, making one of target. An empty target is any type with clauses.
func (w *clauseWalk) makes(name, target string) bool {
	k := w.clauses[name]
	if k == nil {
		return false
	}
	if name == target || target == "" {
		return true
	}
	return w.enter("type "+name, name, func() bool {
		return slices.ContainsFunc(k.Requires, func(e ast.Expr) bool { return w.reaches(e, target, false) })
	})
}

func (w *clauseWalk) function(fn *ast.FuncStmt, target string) bool {
	// Its own clauses run when it is called, as its body does.
	return w.enter("func "+fn.Name, fn.Name, func() bool { return w.reaches(fn, target, false) })
}

// enter goes once through the node key, noting name on the way to a find.
func (w *clauseWalk) enter(key, name string, look func() bool) bool {
	if w.seen[key] {
		return false
	}
	w.seen[key] = true
	w.path = append(w.path, name)
	if look() {
		return true
	}
	w.path = w.path[:len(w.path)-1]
	return false
}
