package verify

import (
	"fmt"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/checker"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A property, a propXxx function, is proved by asking of each assertion in it
// whether some input reaches it and breaks it. Its body is read statement by
// statement: a binding, an `if`, a `match` and a block as in a function, each
// under the condition of its path, and `assert`, `assertNot` and `assertEq`
// as obligations. What comes after an assertion on its path assumes it held,
// as what comes after a division assumes its divisor was not zero: a run that
// failed it stopped there. So a property is proved only when every obligation
// of it is, the ones of the divisions, the arithmetic, the indexes and the
// requires of what it calls among them.
//
// What the run of a property does that is not read is refused, never passed
// over: an assertion anywhere but as a statement, a function that has effects,
// `?`, `return`, a loop or an assignment.

// assertKind is the obligation an assertion makes.
const assertKind = "assert"

// IsProperty reports whether fn is a property: a function `whisker test` runs
// on generated inputs.
func IsProperty(fn *ast.FuncStmt) bool {
	return dialect.HasPrefix(fn.Name, dialect.Whisker.Prefixes.Prop)
}

// isTestName reports whether name is that of a function the test runner calls.
func isTestName(name string) bool {
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Prop, p.Fuzz, p.Output} {
		if prefix != "" && dialect.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// isAssertion reports whether name is one of the assertions a property is
// proved by.
func isAssertion(name string) bool {
	return name == "assert" || name == "assertNot" || name == "assertEq"
}

// TranslateProperty writes the verification conditions of the property fn, a
// function of prog that the checker has accepted: prog is the program under
// test and its test file, joined. It returns an *Unsupported for a property
// outside what is translated.
func TranslateProperty(prog *ast.Program, info *checker.TypeInfo, fn *ast.FuncStmt) (*Verification, error) {
	t := newTranslator(prog, info, fn, false, 0, nil, -1, false)
	t.property = true
	return t.run()
}

// propertyRefusal is why the property cannot be proved whatever its body
// holds, or "": `whisker test` refuses to run these.
func propertyRefusal(fn *ast.FuncStmt) string {
	switch {
	case len(fn.Requires) > 0 || len(fn.Ensures) > 0:
		return "it carries a contract, which a property cannot"
	case len(fn.Params) == 0:
		return "it takes no parameters, so whisker test refuses it"
	}
	// An assertion inside a function literal runs when that function is
	// called, which may be never, once or for each element of a list.
	refusal := ""
	for _, stmt := range fn.Body {
		for n := range ast.Preorder(stmt) {
			switch n := n.(type) {
			case *ast.LambdaExpr:
				for m := range ast.Preorder(n) {
					if id, ok := m.(*ast.Ident); ok && isAssertion(id.Name) {
						refusal = "it asserts inside a function literal (" + id.Name + ")"
					}
				}
			case *ast.TryExpr:
				refusal = "it uses ?"
			case *ast.MatchExpr:
				if n.Try != nil {
					refusal = "it uses ?"
				}
			}
		}
	}
	return refusal
}

// constantFloat reports whether e is arithmetic over literals alone that holds a
// Float literal, or -0.0 as written. The Go a program is compiled to works such
// an expression out as an untyped constant, exactly and with no -0.0, so
// -1.0 * 0.0 is 0.0 there and -0.0 to the solver, and assertEq tells the two
// apart.
func constantFloat(e ast.Expr) bool {
	var constant, float func(ast.Expr) bool
	constant = func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.IntLit, *ast.UIntLit, *ast.FloatLit:
			return true
		case *ast.UnaryExpr:
			return constant(e.Right)
		case *ast.BinaryExpr:
			return constant(e.Left) && constant(e.Right)
		}
		return false
	}
	float = func(e ast.Expr) bool {
		switch e := e.(type) {
		case *ast.FloatLit:
			return true
		case *ast.UnaryExpr:
			return float(e.Right)
		case *ast.BinaryExpr:
			return float(e.Left) || float(e.Right)
		}
		return false
	}
	switch e := e.(type) {
	case *ast.UnaryExpr:
		lit, ok := e.Right.(*ast.FloatLit)
		return constant(e) && float(e) && (!ok || lit.Value == 0)
	case *ast.BinaryExpr:
		return constant(e) && float(e)
	}
	return false
}

// floatDivisionReached answers the first function the property calls, or one
// of theirs, that divides by what may be a zero Float, or "". A run stops
// there, while a function is proved taking the quotient as an infinity, so
// nothing a property says across such a call can be taken as proved. A
// division in the property's own body is asked as an obligation instead.
func (t *translator) floatDivisionReached() string {
	seen := map[string]bool{t.fn.Name: true}
	queue := []*ast.FuncStmt{t.fn}
	found := ""
	for len(queue) > 0 && found == "" {
		fn := queue[0]
		queue = queue[1:]
		var nodes []ast.Stmt
		nodes = append(nodes, fn.Body...)
		for _, clause := range append(append([]ast.Expr{}, fn.Requires...), fn.Ensures...) {
			nodes = append(nodes, &ast.ExprStmt{Expr: clause})
		}
		for _, stmt := range nodes {
			for n := range ast.Preorder(stmt) {
				switch n := n.(type) {
				case *ast.Ident:
					if callee, ok := t.prog[n.Name]; ok && !seen[n.Name] {
						seen[n.Name] = true
						queue = append(queue, callee)
					}
				case *ast.BinaryExpr:
					if n.Op == token.SLASH && fn != t.fn && found == "" && !t.dividesSafely(n) {
						found = fn.Name
					}
				}
			}
		}
	}
	return found
}

// dividesSafely reports whether the division is of integers, whose zero
// divisor is asked about, or is by a Float literal other than zero.
func (t *translator) dividesSafely(e *ast.BinaryExpr) bool {
	if lit, ok := e.Right.(*ast.FloatLit); ok {
		return lit.Value != 0
	}
	for _, x := range []ast.Expr{e, e.Left, e.Right} {
		switch types.Unwrap(t.info.ExprTypes[x]).(type) {
		case types.IntType, types.UIntType:
			return true
		}
	}
	return false
}

// propBlock reads the statements of a property, each on the path the
// translator is on.
func (t *translator) propBlock(stmts []ast.Stmt, env scope) error {
	for i, stmt := range stmts {
		switch s := stmt.(type) {
		case *ast.VarStmt, *ast.DestructStmt:
			var err error
			if env, err = t.bind(stmt, env); err != nil {
				return err
			}
		case *ast.IfStmt:
			if err := t.propIf(s, env); err != nil {
				return err
			}
		case *ast.ExprStmt:
			// seed(...) lists examples for the run; the run does not call it.
			if isSeed(s.Expr) && t.topLevel(stmt) {
				continue
			}
			if err := t.propExpr(s.Expr, env); err != nil {
				return err
			}
		case *ast.ReturnStmt:
			// The value the parser's desugaring returns is what the block
			// ends in. Nothing else makes one: return is not of the language.
			if !s.Synthetic || s.Value == nil || i != len(stmts)-1 {
				return unsup("it returns early (return), which is not supported in a property")
			}
			if err := t.propExpr(s.Value, env); err != nil {
				return err
			}
		default:
			return unsup("it has a statement (%T) that is not supported", stmt)
		}
	}
	return nil
}

// topLevel reports whether stmt is a statement of the property's own body,
// not of a block in it: only there does a run leave a seed out.
func (t *translator) topLevel(stmt ast.Stmt) bool {
	for _, s := range t.fn.Body {
		if s == stmt {
			return true
		}
	}
	return false
}

// isSeed reports whether e is a call of seed, as the generator recognizes one.
func isSeed(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fn.(*ast.Ident)
	return ok && id.Name == "seed"
}

// propExpr reads an expression that stands as a statement of a property.
func (t *translator) propExpr(e ast.Expr, env scope) error {
	if name, args, ok := t.assertionOf(e, env); ok {
		return t.assertion(name, args, e, env)
	}
	switch e := e.(type) {
	case *ast.IfStmt:
		return t.propIf(e, env)
	case *ast.BlockExpr:
		return t.propBlock(e.Stmts, env)
	case *ast.MatchExpr:
		return t.propMatch(e, env)
	case *ast.UnitLit:
		return nil
	}
	_, err := t.expr(e, env, nil)
	return err
}

// assertionOf answers the assertion e is, a call or a pipe into one, and its
// arguments.
func (t *translator) assertionOf(e ast.Expr, env scope) (name string, args []ast.Expr, ok bool) {
	var fn ast.Expr
	switch e := e.(type) {
	case *ast.CallExpr:
		fn, args = e.Fn, e.Args
	case *ast.PipeExpr:
		fn = e.Right
		if c, isCall := e.Right.(*ast.CallExpr); isCall {
			fn, args = c.Fn, c.Args
		}
		args = append([]ast.Expr{e.Left}, args...)
	default:
		return "", nil, false
	}
	id, isIdent := fn.(*ast.Ident)
	if !isIdent || !isAssertion(id.Name) || t.info.FuncRefs[id] || t.info.TakenByBinding[id] {
		return "", nil, false
	}
	if _, bound := env[id.Name]; bound {
		return "", nil, false
	}
	return id.Name, args, true
}

// assertion records what an assertion asks: that no input reaches it and
// breaks it. Its arguments are read first, all of them, as a run evaluates
// them before it asserts.
func (t *translator) assertion(name string, args []ast.Expr, shown ast.Expr, env scope) error {
	var holds string
	rest := args
	switch name {
	case "assert", "assertNot":
		if len(args) < 1 {
			return unsup("the call %s is not fully applied", ast.ExprString(shown))
		}
		c, err := t.expr(args[0], env, &boolSort)
		if err != nil {
			return err
		}
		if !c.sort.isBool {
			return unsup("the condition of %s is not a bool", ast.ExprString(shown))
		}
		holds, rest = c.term, args[1:]
		if name == "assertNot" {
			holds = fmt.Sprintf("(not %s)", c.term)
		}
	case "assertEq":
		if len(args) < 2 {
			return unsup("the call %s is not fully applied", ast.ExprString(shown))
		}
		same, err := t.printedSame(args[0], args[1], shown, env)
		if err != nil {
			return err
		}
		holds, rest = same, args[2:]
	}
	for _, a := range rest {
		// A message is evaluated too, and can stop the run.
		if _, err := t.expr(a, env, nil); err != nil {
			return err
		}
	}
	t.pendings = append(t.pendings, pending{
		kind: assertKind, desc: ast.ExprString(shown),
		goal:   and(t.pc, fmt.Sprintf("(not %s)", holds)),
		assume: -1, reached: len(t.reached), path: t.pc,
	})
	t.reached = append(t.reached, t.guard(holds))
	return nil
}

// printedSame is what assertEq asks. The run does not compare the two values:
// it compares what each prints (see rttesting.AssertEq), so NaN equals NaN and
// -0.0 does not equal 0.0. The term is that the solver's values are one and
// the same (`=`, never the IEEE fp.eq), which makes what they print the same.
// Two values that differ may still print alike (strings in a list, say): a
// counterexample of that kind passes its run, and is not reported.
func (t *translator) printedSame(left, right, shown ast.Expr, env scope) (string, error) {
	// A literal takes the sort of what it stands beside, as with ==.
	var l, r val
	var err error
	if takesItsSort(left) && !takesItsSort(right) {
		if r, err = t.expr(right, env, nil); err != nil {
			return "", err
		}
		if l, err = t.expr(left, env, &r.sort); err != nil {
			return "", err
		}
	} else {
		if l, err = t.expr(left, env, nil); err != nil {
			return "", err
		}
		if r, err = t.expr(right, env, &l.sort); err != nil {
			return "", err
		}
	}
	switch {
	case l.fn != nil || r.fn != nil:
		return "", unsup("%s compares functions", ast.ExprString(shown))
	case !l.sort.equal(r.sort):
		// An Int and a UInt that are one number print alike.
		return "", unsup("%s compares values of different types, which assertEq compares by what they print", ast.ExprString(shown))
	case holdsTime(l.sort) || l.sort.hasGoStruct():
		return "", unsup("%s compares values from Go, whose printed form is not modeled", ast.ExprString(shown))
	}
	// The checker does not hold the arguments of assertEq to one type, and a
	// literal is read in the sort of what it stands beside: -1 beside a UInt
	// and 18446744073709551615u beside an Int would be one value here and two
	// printed ones in a run.
	kinds := intKinds(l.sort, map[*dataSort]bool{})
	for _, side := range []ast.Expr{left, right} {
		for n := range ast.Preorder(side) {
			switch n := n.(type) {
			case *ast.UnaryExpr:
				if n.Op == token.MINUS && kinds.unsigned {
					return "", unsup("%s compares a UInt with a negative number", ast.ExprString(shown))
				}
			case *ast.UIntLit:
				if kinds.signed || kinds.narrow {
					return "", unsup("%s compares an Int with a UInt literal", ast.ExprString(shown))
				}
			case *ast.IntLit:
				if kinds.narrow {
					return "", unsup("%s compares a narrow integer with a literal", ast.ExprString(shown))
				}
			}
		}
	}
	return identical(l, r), nil
}

// identical says that two values of one sort are one and the same value: for
// a tuple, that every element is.
func identical(a, b val) string {
	if a.sort.isTuple() {
		parts := make([]string, len(a.elems))
		for i := range a.elems {
			parts[i] = identical(a.elems[i], b.elems[i])
		}
		return and(parts...)
	}
	return fmt.Sprintf("(= %s %s)", a.term, b.term)
}

// integers is which kinds of integer a sort holds somewhere in it.
type integers struct{ signed, unsigned, narrow bool }

func (a integers) with(b integers) integers {
	return integers{a.signed || b.signed, a.unsigned || b.unsigned, a.narrow || b.narrow}
}

// intKinds are the kinds of integer anywhere in the sort.
func intKinds(s sort, seen map[*dataSort]bool) integers {
	var found integers
	switch {
	case s.isInt():
		return integers{signed: s.signed, unsigned: !s.signed, narrow: s.bits != 64}
	case s.isList():
		found = intKinds(*s.elem, seen)
	case s.isDict():
		found = intKinds(*s.dict, seen)
	case s.data != nil && !seen[s.data]:
		seen[s.data] = true
		for _, v := range s.data.variants {
			for _, f := range v.fields {
				found = found.with(intKinds(f.sort, seen))
			}
		}
	}
	for _, e := range s.elems {
		found = found.with(intKinds(e, seen))
	}
	return found
}

// propIf reads an `if` of a property: each branch under its side of the
// condition.
func (t *translator) propIf(s *ast.IfStmt, env scope) error {
	cond, err := t.expr(s.Condition, env, &boolSort)
	if err != nil {
		return err
	}
	saved := t.pc
	defer func() { t.pc = saved }()
	t.pc = and(saved, cond.term)
	if err := t.propBlock(s.Body, env); err != nil {
		return err
	}
	t.pc = and(saved, fmt.Sprintf("(not %s)", cond.term))
	return t.propBlock(s.ElseBody, env)
}

// propMatch reads a `match` that stands as a statement of a property: each arm
// on the path that takes it. That some arm is taken is an obligation too,
// since a run that takes none stops.
func (t *translator) propMatch(e *ast.MatchExpr, env scope) error {
	subj, err := t.expr(e.Subject, env, nil)
	if err != nil {
		return err
	}
	var taken []string
	err = t.eachArm(subj, e.Arms, env, func(a ast.MatchArm, armEnv scope, cond string) error {
		taken = append(taken, cond)
		return t.propExpr(a.Body, armEnv)
	})
	if err != nil {
		return err
	}
	none := "true"
	for _, c := range taken {
		if c == "true" {
			return nil
		}
		none = and(none, fmt.Sprintf("(not %s)", c))
	}
	t.defect("defect", fmt.Sprintf("an arm of match %s is taken", ast.ExprString(e.Subject)), none)
	return nil
}
