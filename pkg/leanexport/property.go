package leanexport

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A property, a propXxx function, is written as a theorem and as no
// definition: for every value of its parameters, what a run of it does gives
// `.ok ()`. Its body is one term of an Except: an assertion that does not hold
// gives .error, as a division by zero or an overflow does, each on the path the
// run takes to it. So the theorem is true only when no input fails the
// property. What the model does not say as a run does skips the property, with
// the reason: it is never written as a weaker theorem.

// propertySuffix ends the name of the theorem of a property.
const propertySuffix = "_holds"

// isProperty reports whether fn is written as a property.
func isProperty(fn *ast.FuncStmt) bool {
	return !fn.Effect && len(fn.TypeParams) == 0 && dialect.HasPrefix(fn.Name, dialect.Whisker.Prefixes.Prop)
}

// property writes the theorem of fn, a property, or says why none is written.
// used gathers the types of the program it uses.
func (e *exporter) property(prog *ast.Program, fn *ast.FuncStmt, bodies map[string]*body, taken, used map[string]bool) (thm theorem, reason string) {
	switch {
	case len(fn.Requires) > 0 || len(fn.Ensures) > 0:
		return thm, "it carries a contract, which a property cannot"
	case len(fn.Params) == 0:
		return thm, "it takes no parameters, so whisker test refuses it"
	case e.info.UsesModel(fn) != nil:
		return thm, modelReason(e.info.UsesModel(fn))
	case e.info.GoPackages != nil:
		return thm, "its program imports Go, and a property of such a program is not written yet"
	}
	reached, why := e.propertyReaches(fn)
	if why != "" {
		return thm, why
	}
	ft, ok := e.info.FuncTypes[fn.Name]
	if !ok {
		return thm, "its type is unknown"
	}

	mine := map[string]bool{}
	e.using = mine
	defer func() { e.using = nil }()

	t := e.newTranslator(fn, map[string]string{}, "")
	t.property = true
	t.monadic = true
	t.st.oneLine = true
	boundNames(fn.Body, t.locals)
	var params []param
	local := map[string]bool{}
	var binders strings.Builder
	for i, p := range fn.Params {
		if p.TypeAnn == nil {
			return thm, fmt.Sprintf("parameter %s has no type", p.Name)
		}
		lt, unsaid := e.leanType(ft.Params[i])
		if unsaid != "" {
			return thm, fmt.Sprintf("parameter %s: %s", p.Name, unsaid)
		}
		params = append(params, param{p.Name, lt, ft.Params[i]})
		t.vars[p.Name] = lt
		local[p.Name] = true
		fmt.Fprintf(&binders, " (%s : %s)", varName(p.Name), lt)
	}
	term, err := t.propBlock(fn.Body)
	if err != nil {
		return thm, err.reason
	}
	for _, c := range slices.Sorted(maps.Keys(t.b.calls)) {
		if _, ok := bodies[c]; !ok && !e.modelOK(c) {
			return thm, fmt.Sprintf("it calls %s, which cannot be exported", e.modelName(c))
		}
	}

	// A Float is nowhere in what the theorem reads: assertEq compares what a
	// run prints, where a NaN is itself and -0.0 is not 0.0, and Lean's == of
	// two Floats does neither.
	read := []string{binders.String(), term}
	for n := range reached {
		if b, ok := bodies[n]; ok {
			read = append(read, e.def(n, b))
			maps.Copy(mine, b.types)
		}
	}
	read = append(read, e.declarations(prog, mine)...)
	if slices.ContainsFunc(identifiers(strings.Join(read, "\n")), func(w string) bool { return strings.HasPrefix(w, "Float") }) {
		return thm, reasonFloat
	}

	hyps, why := e.bounds(params, local, taken)
	if why != "" {
		return thm, why
	}
	// A property is written of a program that imports no Go.
	hyps = strings.ReplaceAll(hyps, lengthMark, e.fullBound())
	tn := fn.Name + propertySuffix
	for taken[tn] || e.idNames[tn] {
		tn += "_"
	}
	taken[tn] = true
	maps.Copy(used, mine)

	names := make([]string, len(params))
	for i, p := range params {
		names[i] = p.name
	}
	thm.Theorem = Theorem{Name: name(tn), Func: fn, Property: true}
	thm.text = fmt.Sprintf("-- %s: for every %s, no assertion fails and nothing stops the run.\ntheorem %s%s%s : ((%s) : Except %s Unit) = .ok () := by sorry\n",
		fn.Name, strings.Join(names, ", "), name(tn), binders.String(), hyps, flat(e.fromNamespace(term, params, "", t.b.calls)), e.defect)
	return thm, ""
}

const reasonFloat = "it uses a Float, whose model in Lean does not do all that a run does"

// propertyReaches answers the functions a run of the property fn can reach,
// or why no theorem would say what a run of it does: a definition does not
// check the ensures of what it calls, so a property may call a function with
// a contract only itself, where the clauses are written out around the call.
func (e *exporter) propertyReaches(fn *ast.FuncStmt) (reached map[string]bool, reason string) {
	contracted := func(f *ast.FuncStmt) bool { return len(f.Requires) > 0 || len(f.Ensures) > 0 }
	reached = map[string]bool{}
	var queue []*ast.FuncStmt
	// visit reads one statement or clause of from.
	visit := func(from *ast.FuncStmt, root ast.Node) string {
		called := map[*ast.Ident]bool{}
		for n := range ast.Preorder(root) {
			switch n := n.(type) {
			case *ast.CallExpr:
				if id, ok := n.Fn.(*ast.Ident); ok {
					called[id] = true
				}
			case *ast.FloatLit:
				return reasonFloat
			case *ast.Ident:
				callee, ok := e.funcs[n.Name]
				if !ok || !e.info.FuncRefs[n] {
					continue // what is written there took the function's name over
				}
				switch {
				case !contracted(callee):
				case from != fn:
					return fmt.Sprintf("it reaches %s, which has a contract, through %s, where the contract is not checked", callee.Name, from.Name)
				case !called[n]:
					return fmt.Sprintf("it uses %s, which has a contract, as a value", callee.Name)
				}
				if !reached[n.Name] {
					reached[n.Name] = true
					queue = append(queue, callee)
				}
			}
		}
		return ""
	}
	read := func(from *ast.FuncStmt) string {
		for _, s := range from.Body {
			if why := visit(from, s); why != "" {
				return why
			}
		}
		for _, c := range slices.Concat(from.Requires, from.Ensures) {
			// A clause of what the property calls is read with that function,
			// and what it calls is not checked there either.
			if why := visit(from, &ast.ExprStmt{Expr: c}); why != "" {
				return why
			}
		}
		return ""
	}
	if why := read(fn); why != "" {
		return nil, why
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		if why := read(f); why != "" {
			return nil, why
		}
	}
	return reached, ""
}

// propBlock writes the statements of a property as a term of an Except that
// gives .ok () where a run goes through them all.
func (t *fnTranslator) propBlock(stmts []ast.Stmt) (string, *unsupported) {
	done := t.st.pureName() + " ()"
	if len(stmts) == 0 {
		return done, nil
	}
	stmt, rest := stmts[0], stmts[1:]
	// after writes what follows a statement that binds nothing.
	after := func(pre []step, m string) (string, *unsupported) {
		next, err := t.propBlock(rest)
		if err != nil {
			return "", err
		}
		switch {
		case m == done:
			m = next
		case next != done:
			m = fmt.Sprintf("((%s) : Except %s Unit) >>= fun _ => %s", m, t.e.defect, next)
		}
		return t.st.wrap(pre, m), nil
	}
	switch s := stmt.(type) {
	case *ast.VarStmt:
		v, vt, err := t.expr(s.Value, 0)
		if err != nil {
			return "", err
		}
		pre := t.st.take()
		if s.Name == "_" {
			return after(pre, done)
		}
		ty, written := t.e.info.BindingTypes[s]
		if !written {
			ty = t.e.info.ExprTypes[s.Value]
		}
		if ty != nil {
			if lt, why := t.e.leanType(ty); why == "" {
				if serr := t.sink(s.Value, vt, lt); serr != nil {
					return "", serr
				}
				vt = lt
			} else if vt == "" && !written && unknownArgs(ty) {
				return "", unsup("the type of the binding %s is not known in full, as %s does not say it: write the type on the binding", s.Name, shown(s.Value))
			}
		}
		prev, had := t.vars[s.Name]
		t.vars[s.Name] = vt
		next, err := t.propBlock(rest)
		if had {
			t.vars[s.Name] = prev
		} else {
			delete(t.vars, s.Name)
		}
		if err != nil {
			return "", err
		}
		decl := varName(s.Name)
		if vt != "" {
			decl += " : " + vt
		}
		return t.st.wrap(pre, fmt.Sprintf("let %s := %s; %s", decl, v, next)), nil
	case *ast.IfStmt:
		pre, m, err := t.propIf(s)
		if err != nil {
			return "", err
		}
		return after(pre, m)
	case *ast.ReturnStmt:
		// What a block ends in, which the parser's desugaring returns.
		if !s.Synthetic || s.Value == nil || len(rest) > 0 {
			return "", unsup("it returns early (return), which is not supported in a property")
		}
		pre, m, err := t.propExpr(s.Value)
		if err != nil {
			return "", err
		}
		return after(pre, m)
	case *ast.ExprStmt:
		// seed(...) lists examples for the run; the run does not call it.
		if t.isSeed(s) {
			return t.propBlock(rest)
		}
		pre, m, err := t.propExpr(s.Expr)
		if err != nil {
			return "", err
		}
		return after(pre, m)
	}
	return "", unsup("it has a statement (%T) that is not supported in a property", stmt)
}

// isSeed reports whether s is a call of seed in the property's own body.
func (t *fnTranslator) isSeed(s *ast.ExprStmt) bool {
	call, ok := s.Expr.(*ast.CallExpr)
	if !ok || !slices.Contains(t.fn.Body, ast.Stmt(s)) {
		return false
	}
	id, ok := call.Fn.(*ast.Ident)
	return ok && id.Name == "seed"
}

// propExpr writes an expression that stands as a statement: the steps ahead
// of it, and what it does after them.
func (t *fnTranslator) propExpr(x ast.Expr) (pre []step, m string, err *unsupported) {
	done := t.st.pureName() + " ()"
	switch x := x.(type) {
	case *ast.IfStmt:
		return t.propIf(x)
	case *ast.BlockExpr:
		m, err = t.propBlock(x.Stmts)
		return nil, m, err
	case *ast.MatchExpr:
		return nil, "", unsup("a match that stands as a statement of a property is not supported")
	case *ast.UnitLit:
		return nil, done, nil
	case *ast.CallExpr:
		id, ok := x.Fn.(*ast.Ident)
		if ok && !t.e.info.FuncRefs[id] && !t.e.info.TakenByBinding[id] {
			if _, bound := t.vars[id.Name]; !bound {
				switch id.Name {
				case "assert", "assertNot", "assertEq":
					if err := t.assertion(id.Name, x); err != nil {
						return nil, "", err
					}
					return t.st.take(), done, nil
				}
			}
		}
	}
	// Its value is not used, and what in it can stop still stops the run.
	if _, _, err := t.expr(x, 0); err != nil {
		return nil, "", err
	}
	return t.st.take(), done, nil
}

// propIf writes an `if` of a property: each branch under its side of the
// condition.
func (t *fnTranslator) propIf(s *ast.IfStmt) (pre []step, m string, err *unsupported) {
	cond, ct, err := t.expr(s.Condition, 0)
	if err == nil {
		err = t.boolCond(s.Condition, ct)
	}
	if err != nil {
		return nil, "", err
	}
	pre = t.st.take()
	then, err := t.propBlock(s.Body)
	if err != nil {
		return nil, "", err
	}
	otherwise, err := t.propBlock(s.ElseBody)
	if err != nil {
		return nil, "", err
	}
	return pre, t.st.branch(cond, then, otherwise), nil
}

// assertion adds the checks of an assertion: what its arguments do, all of
// them first, as a run evaluates them before it asserts, and then that it
// holds.
func (t *fnTranslator) assertion(builtin string, call *ast.CallExpr) *unsupported {
	n := 1
	if builtin == "assertEq" {
		n = 2
	}
	if len(call.Args) < n {
		return unsup("the call %s is not fully applied", shown(call))
	}
	var holds string
	var err *unsupported
	if builtin == "assertEq" {
		holds, err = t.printedSame(call)
	} else {
		var typ string
		holds, typ, err = t.expr(call.Args[0], 0)
		if err == nil && typ != "Bool" {
			err = unsup("the condition of %s is not a bool", shown(call))
		}
		holds = fmt.Sprintf("(%s : Bool)", holds)
		if builtin == "assertNot" {
			holds = "(!" + holds + ")"
		}
	}
	if err != nil {
		return err
	}
	for _, a := range call.Args[n:] {
		// A message is evaluated too, and can stop the run.
		if _, _, err := t.expr(a, 0); err != nil {
			return err
		}
	}
	t.st.check("!"+holds, "panic")
	return nil
}

// printedSame writes what assertEq asks. The run does not compare the two
// values: it compares what each prints. Two values of one type that are equal
// print alike, where no Float is among them; an Int and a UInt that are one
// number print alike and are of two types, so the two sides must be of one.
// Two values that differ can print alike too (["a, b"] and ["a", "b"]): there
// the theorem asks more than the run, so a proof of it still holds of the run.
func (t *fnTranslator) printedSame(call *ast.CallExpr) (string, *unsupported) {
	left, right := call.Args[0], call.Args[1]
	lt, rt := t.e.info.ExprTypes[left], t.e.info.ExprTypes[right]
	if lt == nil || rt == nil || !lt.Equals(rt) {
		return "", unsup("%s compares values that may not be of one type, which assertEq compares by what they print", shown(call))
	}
	if _, fn := types.Unwrap(lt).(types.FuncType); fn {
		return "", unsup("%s compares functions", shown(call))
	}
	if _, why := t.e.leanType(lt); why != "" {
		return "", unsup("%s compares values Lean cannot say: %s", shown(call), why)
	}
	same := &ast.BinaryExpr{Token: token.Token{Type: token.EQ}, Op: token.EQ, Left: left, Right: right}
	term, _, err := t.expr(same, 0)
	if err != nil {
		return "", err
	}
	return "(" + term + " : Bool)", nil
}

// contractedCall writes a call, in a property, of a function with a contract:
// its requires clauses checked on the arguments, the call, and its ensures
// clauses checked on what it gives, as a run checks them. Each clause is a fun
// of the function's parameters, so that nothing in the property can be taken
// for a name of the clause.
func (t *fnTranslator) contractedCall(callee *ast.FuncStmt, args []string, rt string) (term, typ string, err *unsupported) {
	ft := t.e.info.FuncTypes[callee.Name]
	vars := map[string]string{}
	var binders []string
	for i, p := range callee.Params {
		lt, why := t.e.leanType(ft.Params[i])
		if why != "" {
			return "", "", unsup("parameter %s of %s: %s", p.Name, callee.Name, why)
		}
		vars[p.Name] = lt
		binders = append(binders, fmt.Sprintf("(%s : %s)", varName(p.Name), lt))
	}
	bound := map[string]bool{}
	for _, c := range callee.Ensures {
		maps.Copy(bound, clauseBinds(c))
	}
	result := "result"
	for _, taken := vars[result]; taken || bound[result] || t.nameTaken(result); _, taken = vars[result] {
		result += "_"
	}
	// check writes one clause applied to the values, and that it is true.
	check := func(x ast.Expr, resultName string, binders, values []string) *unsupported {
		c := t.e.newTranslator(callee, maps.Clone(vars), resultName)
		c.st.oneLine = true
		c.st.taken = c.nameTaken
		maps.Copy(c.locals, clauseBinds(x))
		s, _, err := c.expr(x, 0)
		if err != nil {
			return unsup("the contract of %s: %s", callee.Name, err.reason)
		}
		// The clause is read where the function is declared, and written here
		// among the names of the property: one it binds would be taken for
		// what the clause calls (for strings, the package of a model, too).
		for _, called := range slices.Sorted(maps.Keys(c.b.calls)) {
			head, _, _ := strings.Cut(called, ".")
			if _, bound := t.vars[head]; bound || t.locals[head] {
				return unsup("it binds %s, which the contract of %s reads as another thing: rename it", head, callee.Name)
			}
		}
		maps.Copy(t.b.calls, c.b.calls)
		m := fmt.Sprintf("((%s) : Except %s Bool)", flat(c.st.finish(c.st.take(), s)), t.e.defect)
		if len(binders) > 0 {
			m = fmt.Sprintf("(fun %s => %s) %s", strings.Join(binders, " "), m, strings.Join(values, " "))
		}
		v := t.st.bind(m, "Bool")
		t.st.check("!"+v, "panic")
		return nil
	}
	for _, r := range callee.Requires {
		if err := check(r, "", binders, args); err != nil {
			return "", "", err
		}
	}
	call := strings.Join(append([]string{name(callee.Name)}, args...), " ")
	if !t.e.stops[callee.Name] {
		call = t.st.pureName() + " (" + call + ")"
	}
	got := t.st.bind(call, rt)
	for _, en := range callee.Ensures {
		all := append(slices.Clone(binders), fmt.Sprintf("(%s : %s)", result, rt))
		if err := check(en, result, all, append(slices.Clone(args), got)); err != nil {
			return "", "", err
		}
	}
	return got, rt, nil
}

// lengthMark stands for the bound of the lengths in the hypotheses bounds
// writes.
const lengthMark = "\x06"

// longestHeld is the bound of the length of a string, and of a list whose
// elements take memory, in a theorem that reaches Go code with a loop or a
// make: 2^47 bytes are 128 TiB, which no process has. Twice such a length and
// a little more still fits in an int, so an index stepped by two, or a make of
// twice the length, is as Go runs it.
const longestHeld = "2 ^ 47"

// fullBound is one more than the longest a Go len can say: 2^63, or 2^31
// where a Go int of the module is 32 bits.
func (e *exporter) fullBound() string {
	if e.wordBits > 0 {
		return fmt.Sprintf("2 ^ %d", e.wordBits-1)
	}
	return maxInt
}

// lengthBound is the bound the lengths of a theorem are held to, long saying
// that it reaches Go code with a loop or a make.
func (e *exporter) lengthBound(long bool) string {
	if long && e.wordBits == 0 {
		return longestHeld
	}
	return e.fullBound()
}

// propertyNote heads the theorems of the properties.
const propertyNote = "-- Each theorem states a property, propXxx_holds: for every input, no assertion fails and nothing\n" +
	"-- stops the run, which the term says as `.ok ()`: an assertion that does not hold gives `.error .panic`.\n" +
	"-- Replace each `sorry` with a proof.\n"

// bounds writes the hypotheses that hold each parameter to the values the
// program can give it, or says why they cannot be written. local are the names
// a hypothesis must not take, and it is added to.
//
// An int is an Int here, a uint a Nat and a string a List UInt8, which have no
// bounds, as a List has none: the theorem is about the values they can hold,
// so each int, wherever it sits in a parameter (in a tuple, in a list, in a
// field of a type of the program), is in the 64-bit range, named x_range, and
// each uint below 2^64, each string shorter than 2^63 bytes and each list than
// 2^63 elements, named x_lt when no int is bounded beside them. Where a Go int
// of the module is narrower, as on GOARCH=386, a string and a list are shorter
// than the largest of those: 2^31.
//
// The length of a string, and of a list whose elements take memory, is written
// as lengthMark, for the caller to say which bound the theorem has (see
// lengthBound).
func (e *exporter) bounds(params []param, local, taken map[string]bool) (hyps, reason string) {
	var b strings.Builder
	for _, p := range params {
		if e.boundParts(p.src) > boundBudget {
			return "", fmt.Sprintf("its parameter %s, of the type %s, holds more than %d integers and strings, which a theorem would bound each on its own", p.name, types.Spell(p.src), boundBudget)
		}
		bound, signed := e.rangeBound(p.src, varName(p.name), lengthMark, func() string {
			n := "e"
			for local[n] || taken[n] || n == p.name {
				n += "_"
			}
			return n
		}, 0)
		if bound == "" {
			continue
		}
		n := p.name + "_lt"
		if signed {
			n = p.name + "_range"
		}
		for local[n] || taken[n] {
			n += "_"
		}
		local[n] = true
		fmt.Fprintf(&b, " (%s : %s)", name(n), bound)
	}
	return b.String(), ""
}
