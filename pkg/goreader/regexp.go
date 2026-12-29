package goreader

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math/big"
	"regexp/syntax"
	"strconv"
)

// Of the regexp package, matching with a pattern that is a constant is read,
// and verify models it (see pkg/verify/regexp.go): the pattern is parsed with
// regexp/syntax, as regexp.Compile parses it, when the code is read. A call
// gives a Std of the package regexp, named MatchString or Match, with the
// pattern in Pattern and the string or the bytes in Args.
//
// A *regexp.Regexp is not a value that is read. Where one is matched with, it
// is traced back to the pattern it was compiled from:
//
//   - regexp.MustCompile(`...`).MatchString(s), compiled where it is used;
//   - a local variable set once, by re := regexp.MustCompile(`...`), var re =
//     regexp.MustCompile(`...`), or re, err := regexp.Compile(`...`), and
//     never assigned again;
//   - a package variable of the module declared var re =
//     regexp.MustCompile(`...`), which nothing in the module assigns, as a
//     sentinel error is read (see sentinel.go).
//
// A pattern that does not compile is read only in the statement re :=
// regexp.MustCompile(`...`) of a function, as the panic that it is: the error
// regexp.Compile gives for one is not a sentinel error, which is all an error
// is read as, and a package variable initialized so panics before main.

// regexpMatchers are the methods of *regexp.Regexp, and the functions of
// regexp, that are read: they report whether a pattern matches.
var regexpMatchers = map[string]bool{"MatchString": true, "Match": true}

// regexpCompile is how the pattern expr compiles, as regexp.Compile compiles
// it: nil, or the error it gives.
func regexpCompile(expr string) error {
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return err
	}
	_, err = syntax.Compile(re.Simplify())
	return err
}

// regexpPanic is the message regexp.MustCompile panics with for expr, which
// does not compile with the error err.
func regexpPanic(expr string, err error) string {
	q := strconv.Quote(expr)
	if strconv.CanBackquote(expr) {
		q = "`" + expr + "`"
	}
	return "regexp: Compile(" + q + "): " + err.Error()
}

// regexpCall reads a call of the function, or with recv the method, fo of the
// package regexp.
func (t *fn) regexpCall(e *ast.CallExpr, fo *types.Func, recv ast.Expr) Expr {
	name := fo.Name()
	if recv == nil {
		switch name {
		case "MatchString", "Match":
			if len(e.Args) != 2 {
				t.reject(e.Pos(), "passing the results of a call as arguments is not read")
			}
			pattern := t.regexpPattern(e.Args[0], "regexp."+name)
			if err := regexpCompile(pattern); err != nil {
				t.reject(e.Pos(), "the pattern %q does not compile (%v): the error regexp.%s gives is not a sentinel error, and is not read", pattern, err, name)
			}
			return t.regexpMatch(e, fo, pattern, e.Args[1:])
		case "MustCompile", "Compile":
			t.reject(e.Pos(), "regexp.%s is read only where a new variable is set to it once (re := regexp.%s(`...`)), in a package variable so declared, or as what MatchString or Match is called on", name, name)
		case "CompilePOSIX", "MustCompilePOSIX":
			t.reject(e.Pos(), "a call of regexp.%s is not read: a POSIX pattern, which matches leftmost-longest, is not modeled", name)
		}
		t.reject(e.Pos(), "a call of regexp.%s is not read: of regexp, only matching with a pattern that is a constant is modeled (MustCompile, Compile, MatchString, Match)", name)
	}
	if !regexpMatchers[name] {
		t.reject(e.Pos(), "a call of regexp.Regexp.%s is not read: of a Regexp, only MatchString and Match are modeled", name)
	}
	pattern := t.regexpOf(recv)
	return t.regexpMatch(e, fo, pattern, e.Args)
}

// regexpPattern reads the pattern e given to q: a constant string.
func (t *fn) regexpPattern(e ast.Expr, q string) string {
	tv := t.p.info.Types[e]
	if tv.Value == nil || tv.Value.Kind() != constant.String {
		t.reject(e.Pos(), "the pattern given to %s is read only as a constant: a pattern made as the program runs is not modeled", q)
	}
	return constant.StringVal(tv.Value)
}

// regexpMatch makes the Std of fo, MatchString or Match, given args, with the
// pattern: a Call of a Func of its own, as stdCall makes.
func (t *fn) regexpMatch(e *ast.CallExpr, fo *types.Func, pattern string, args []ast.Expr) Expr {
	at := t.pos(e.Pos())
	sig := fo.Type().(*types.Signature)
	params := sig.Params()
	if sig.Recv() == nil {
		// The pattern is the first parameter, and is not a value of the
		// model.
		params = types.NewTuple(params.At(1))
	}
	if len(args) != params.Len() {
		t.reject(e.Pos(), "passing the results of a call as arguments is not read")
	}
	q := "regexp." + fo.Name()
	if sig.Recv() != nil {
		q = "regexp.Regexp." + fo.Name()
	}
	std := &Std{Pkg: "regexp", Name: fo.Name(), Pattern: pattern, At: at}
	// The Func is named after its pattern, so that two patterns are two
	// functions.
	g := &Func{Pkg: "regexp", Name: fo.Name() + "." + strconv.Quote(pattern), Qualified: q, At: at}
	var vals []Expr
	for i, a := range args {
		ty := t.noBytes(a.Pos(), params.At(i).Type())
		p := Param{Name: fmt.Sprintf("a%d", i), Type: ty}
		g.Params = append(g.Params, p)
		std.Args = append(std.Args, &Var{Name: p.Name, T: ty, At: at})
		vals = append(vals, t.valueFor(a, ty))
	}
	for i := range sig.Results().Len() {
		ty := t.noBytes(e.Pos(), sig.Results().At(i).Type())
		std.T = append(std.T, ty)
		g.Results = append(g.Results, Param{Type: ty})
	}
	g.Body = []Stmt{&Return{Values: []Expr{std}, At: at}}
	return &Call{Func: g, Args: vals, Results: std.T, At: at}
}

// regexpOf is the pattern of the *regexp.Regexp x, what MatchString or Match
// is called on.
func (t *fn) regexpOf(x ast.Expr) string {
	x = ast.Unparen(x)
	if call, ok := x.(*ast.CallExpr); ok {
		fo := t.regexpFunc(call)
		if fo != nil && fo.Name() != "MustCompile" {
			// CompilePOSIX, say, refused for what it is.
			t.regexpCall(call, fo, nil)
		}
		if fo != nil && len(call.Args) == 1 {
			pattern := t.regexpPattern(call.Args[0], "regexp.MustCompile")
			if err := regexpCompile(pattern); err != nil {
				t.reject(call.Pos(), "the pattern %q does not compile (%v): regexp.MustCompile panics on it, which is read only in the statement re := regexp.MustCompile(`...`)", pattern, err)
			}
			return pattern
		}
	}
	var v *types.Var
	switch x := x.(type) {
	case *ast.Ident:
		v, _ = t.p.info.Uses[x].(*types.Var)
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			if _, isPkg := t.p.info.Uses[id].(*types.PkgName); isPkg {
				v, _ = t.p.info.Uses[x.Sel].(*types.Var)
			}
		}
	}
	if v != nil {
		if pattern, ok := t.regexps[v]; ok {
			return pattern
		}
		if v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			return t.regexpVar(x.Pos(), v)
		}
	}
	t.reject(x.Pos(), "a Regexp is read only as regexp.MustCompile or regexp.Compile of a constant pattern, set once to a new variable or to a package variable")
	return ""
}

// regexpFunc is the function of the package regexp call calls, or nil.
func (t *fn) regexpFunc(call *ast.CallExpr) *types.Func {
	return regexpFuncIn(t.p.info, call)
}

// regexpFuncIn is the function of the package regexp call calls, with the
// names of info, or nil.
func regexpFuncIn(info *types.Info, call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.Ident:
		id = f
	default:
		return nil
	}
	fo, ok := info.Uses[id].(*types.Func)
	if !ok || fo.Pkg() == nil || fo.Pkg().Path() != "regexp" || fo.Type().(*types.Signature).Recv() != nil {
		return nil
	}
	return fo
}

// regexpDef reads, in the function, an assignment or a declaration that sets
// names to values, when it sets a variable to a Regexp compiled there: it
// answers what it is read as, and true. A variable so set is never assigned
// again in the function.
func (t *fn) regexpDef(pos token.Pos, names []*ast.Ident, values []ast.Expr) ([]Stmt, bool) {
	if len(values) != 1 {
		return nil, false
	}
	call, ok := ast.Unparen(values[0]).(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	fo := t.regexpFunc(call)
	if fo == nil || fo.Name() != "MustCompile" && fo.Name() != "Compile" {
		return nil, false
	}
	at := t.pos(pos)
	want := 1
	if fo.Name() == "Compile" {
		want = 2
	}
	if len(names) != want || len(call.Args) != 1 {
		t.reject(pos, "regexp.%s is read only where a new variable is set to it (re := regexp.%s(`...`))", fo.Name(), fo.Name())
	}
	pattern := t.regexpPattern(call.Args[0], "regexp."+fo.Name())
	var out []Stmt
	if err := regexpCompile(pattern); err != nil {
		if fo.Name() == "Compile" {
			t.reject(call.Pos(), "the pattern %q does not compile (%v): the error regexp.Compile gives is not a sentinel error, and is not read", pattern, err)
		}
		out = append(out, &Panic{Message: regexpPanic(pattern, err), At: at})
	}
	if id := names[0]; id.Name != "_" {
		v, ok := t.p.info.Defs[id].(*types.Var)
		if !ok {
			t.reject(pos, "regexp.%s is read only where a new variable is set to it", fo.Name())
		}
		if where, found := t.writtenAgain(v); found {
			t.reject(where, "%s is set to a Regexp and assigned again, which is not read: a Regexp is read only when it is set once", v.Name())
		}
		if t.regexps == nil {
			t.regexps = map[*types.Var]string{}
		}
		t.regexps[v] = pattern
	}
	if want == 2 && names[1].Name != "_" {
		// The pattern compiles, so the error is nil.
		out = append(out, &Assign{Targets: []string{t.target(names[1])}, Values: []Expr{&Lit{Int: big.NewInt(0), T: Type{Kind: Error, Go: "error"}, At: at}}, At: at})
	}
	return out, true
}

// writtenAgain finds where, in the function, the local variable v is
// assigned other than where it is declared, has its address taken, or is
// ranged into.
func (t *fn) writtenAgain(v *types.Var) (token.Pos, bool) {
	var at token.Pos
	found := false
	ast.Inspect(t.decl.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		var targets []ast.Expr
		switch s := n.(type) {
		case *ast.AssignStmt:
			targets = s.Lhs
		case *ast.IncDecStmt:
			targets = []ast.Expr{s.X}
		case *ast.RangeStmt:
			targets = []ast.Expr{s.Key, s.Value}
		case *ast.UnaryExpr:
			if s.Op == token.AND {
				targets = []ast.Expr{s.X}
			}
		}
		for _, e := range targets {
			if e == nil {
				continue
			}
			id, ok := ast.Unparen(e).(*ast.Ident)
			if !ok || id.Pos() == v.Pos() {
				continue
			}
			if t.p.info.Uses[id] == v || t.p.info.Defs[id] == v {
				at, found = id.Pos(), true
				return false
			}
		}
		return true
	})
	return at, found
}

// regexpVar is the pattern of the package variable v, declared var re =
// regexp.MustCompile(`...`) of a pattern that compiles, which nothing in the
// module assigns.
func (t *fn) regexpVar(pos token.Pos, v *types.Var) string {
	if !t.r.InModule(v.Pkg().Path()) {
		t.reject(pos, "a package variable outside the module is not read")
	}
	p := t.p
	if v.Pkg() != t.p.types {
		p = t.r.pkg(v.Pkg().Path())
		if p.err != nil {
			t.reject(pos, "the package %s cannot be read: %v", v.Pkg().Path(), p.err)
		}
	}
	pattern, ok := regexpDecl(p, v)
	if !ok {
		t.reject(pos, "the package variable %s is read only as a Regexp declared var %s = regexp.MustCompile(`...`), of a constant pattern", v.Name(), v.Name())
	}
	if err := regexpCompile(pattern); err != nil {
		t.reject(pos, "the pattern %q of %s does not compile (%v): the package panics as it is initialized", pattern, v.Name(), err)
	}
	// A Regexp is a pointer, which can be changed where it points
	// (re.UnmarshalText, *re = ..., a copy of it changed): so it is read
	// only when the module does nothing with it but match.
	is := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			return p.info.Uses[x] == v
		case *ast.SelectorExpr:
			return p.info.Uses[x.Sel] == v
		}
		return false
	}
	if where, found := findNonMatch(p.files, is); found {
		t.reject(pos, "%s is used at %s other than to match with, and a Regexp of a package variable is read only when nothing but MatchString or Match is called on it", v.Name(), t.r.display(where))
	}
	if v.Exported() {
		where, err := t.r.foundElsewhere(p.types.Path(), p.types.Name(), v.Name(), p.types.Path(), findNonMatch)
		if err != nil {
			t.reject(pos, "%s", err.Error())
		}
		if where != "" {
			t.reject(pos, "%s is used at %s other than to match with, and a Regexp of a package variable is read only when nothing but MatchString or Match is called on it", v.Name(), where)
		}
	}
	return pattern
}

// regexpDecl finds the declaration of v and answers its pattern when it is
// regexp.MustCompile of a constant string.
func regexpDecl(p *pkgData, v *types.Var) (string, bool) {
	for _, f := range p.files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if p.info.Defs[n] != v {
						continue
					}
					if len(vs.Values) != len(vs.Names) {
						return "", false
					}
					call, ok := ast.Unparen(vs.Values[i]).(*ast.CallExpr)
					if !ok || len(call.Args) != 1 {
						return "", false
					}
					fo := regexpFuncIn(p.info, call)
					if fo == nil || fo.Name() != "MustCompile" {
						return "", false
					}
					tv := p.info.Types[call.Args[0]]
					if tv.Value == nil || tv.Value.Kind() != constant.String {
						return "", false
					}
					return constant.StringVal(tv.Value), true
				}
			}
		}
	}
	return "", false
}

// findNonMatch walks files for a use of what is says is the variable that is
// not the receiver of a call of MatchString or Match.
func findNonMatch(files []*ast.File, is func(ast.Expr) bool) (token.Pos, bool) {
	for _, f := range files {
		allowed := map[ast.Node]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && regexpMatchers[sel.Sel.Name] && is(sel.X) {
					x := ast.Unparen(sel.X)
					allowed[x] = true
					if s, ok := x.(*ast.SelectorExpr); ok {
						allowed[s.Sel] = true
					}
				}
			}
			return true
		})
		var at token.Pos
		found := false
		ast.Inspect(f, func(n ast.Node) bool {
			if found {
				return false
			}
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			switch e.(type) {
			case *ast.Ident, *ast.SelectorExpr:
				if is(e) && !allowed[e] {
					at, found = e.Pos(), true
					return false
				}
				if allowed[e] {
					return false
				}
			}
			return true
		})
		if found {
			return at, true
		}
	}
	return token.NoPos, false
}
