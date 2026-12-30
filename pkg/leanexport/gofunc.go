package leanexport

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/token"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go function of the user's module that the checker found read whole
// (goreader) is written as a definition too, named as Go names it (lib.Clamp),
// of Go's own types: its integers are Lean's of the same width and sign, which
// wrap around as Go's do, a string is its bytes (Whisker.Bytes, as a Whisker
// string is), s[i] its byte at i and s[i:j] its bytes from i up to j, a struct
// of the module a structure, a pointer an Option, a slice or an array a List,
// a map from strings an Option of its sorted entries (see goslice.go), and an
// error nil or a sentinel error of the module (see goerror.go), as several
// results are their product and a method a definition that takes its receiver
// first. A loop is a recursive definition of its own (see goloop.go). What Go
// panics on (a division by zero, a negative shift count, a nil pointer, an
// index out of range, a write to a nil map, a panic) gives .error with the
// kind of defect (see except.go), so a proof speaks of every run, the panics
// included.
// A Whisker int handed to a Go integer it does not fit gives .error .overflow,
// as the bridge stops the program there.

const noteGo = "-- The Go functions are written as Go runs them: each integer has its Go width and wraps around as Go's does.\n" +
	"-- A Whisker integer handed to a narrower Go one gives `.error .overflow` where it does not fit, as the\n" +
	"-- program stops there."

// goSource is what the Go packages a program was checked with offer when they
// read the module's functions: each as it was read.
type goSource interface {
	ReadGo(path, name string) (*goreader.Func, *goreader.Rejection)
}

// goFunc is a Go function the file may define: what was read, its name in
// Lean, and why it cannot be written when it cannot.
type goFunc struct {
	f    *goreader.Func
	name string
	why  string
	// key is what a call of it is told apart by: its name, but for a model,
	// which is the model's name and what it is handed that is not a value
	// (see stdcall.go); model is set for a model.
	key   string
	model *stdModelFunc
}

// goStruct is a struct of the module a Go function was read with: its name
// in Lean, the type that was read, and why it cannot be written when it
// cannot.
type goStruct struct {
	name string
	t    goreader.Type
	why  string
}

// goPackages registers, before anything is translated, every Go function a
// pure function of the program calls or its contract does, and every one
// those reach, so that each is translated once and in the order it is met.
func (e *exporter) goPackages(prog *ast.Program) {
	e.goByMember = map[*ast.MemberExpr]*goFunc{}
	e.goByFunc = map[*goreader.Func]*goFunc{}
	e.goPkgNames = map[string]string{}
	e.goPkgClash = map[string]string{}
	e.goStructs = map[string]*goStruct{}
	e.modelsUsed = map[string]bool{}
	e.stricterModels = map[string]bool{}
	src, _ := e.info.GoPackages.(goSource)
	for _, s := range prog.Stmts {
		fn, ok := s.(*ast.FuncStmt)
		if !ok || fn.Effect || len(fn.TypeParams) > 0 {
			continue
		}
		// The contracts are not in what Preorder walks of a function.
		e.goReadMembers(src, fn)
		for _, c := range slices.Concat(fn.Requires, fn.Ensures) {
			e.goReadMembers(src, c)
		}
	}
}

// goReadMembers registers each Go function, or method, a member of the node
// calls.
func (e *exporter) goReadMembers(src goSource, root ast.Node) {
	for n := range ast.Preorder(root) {
		m, ok := n.(*ast.MemberExpr)
		if !ok {
			continue
		}
		member, ok := e.info.GoReadFuncs[m]
		if !ok {
			member, ok = e.info.GoReadMethods[m]
		}
		if !ok {
			continue
		}
		if src == nil || member.Func == nil {
			e.goByMember[m] = &goFunc{why: "the Go function was read, but what was read is not at hand"}
			continue
		}
		f, rej := src.ReadGo(member.Path, member.Name)
		if rej != nil {
			e.goByMember[m] = &goFunc{why: rej.Error()}
			continue
		}
		e.goByMember[m] = e.goRegister(f)
		for _, c := range f.Reached() {
			e.goRegister(c)
		}
	}
}

// goName names something a Go package declares in Lean: the package's name, a
// dot, and its own. Two packages of one name, which Lean would not tell
// apart, are refused: both, as goTranslate leaves out what the first gave.
func (e *exporter) goName(pkgName, path, n string) (full, why string) {
	full = goIdent(pkgName) + "." + goIdent(n)
	if other, ok := e.goPkgNames[pkgName]; ok && other != path {
		why = fmt.Sprintf("the Go packages %s and %s are both named %s", other, path, pkgName)
		e.goPkgClash[pkgName] = why
		return full, why
	}
	e.goPkgNames[pkgName] = path
	return full, ""
}

// goRegister gives a Go function its Lean name, once. A method is named
// inside its type, as Go names it: lib.Point.Norm, for a pointer receiver
// too.
func (e *exporter) goRegister(f *goreader.Func) *goFunc {
	if g, ok := e.goByFunc[f]; ok {
		return g
	}
	if std, ok := goreader.Model(f); ok {
		return e.goRegisterModel(f, std)
	}
	pkg, _, _ := strings.Cut(f.Qualified, ".")
	g := &goFunc{f: f}
	if f.Recv == nil {
		g.name, g.why = e.goName(pkg, f.Pkg, f.Name)
	} else {
		typ, method, _ := strings.Cut(f.Name, ".")
		g.name, g.why = e.goName(pkg, f.Pkg, typ)
		g.name += "." + goIdent(method)
		switch {
		case g.why != "":
		case f.WritesRecv:
			g.why = fmt.Sprintf("%s writes what its receiver points at, which is not supported", f.Qualified)
		case structureNames[method]:
			// The structure of the type declares it.
			g.why = fmt.Sprintf("the method %s has a name Lean gives a structure itself", method)
		}
	}
	g.key = g.name
	e.goByFunc[f] = g
	e.goOrder = append(e.goOrder, g)
	return g
}

// goStructOf registers a struct of the module, after the structs it holds, and
// answers it.
func (e *exporter) goStructOf(t goreader.Type) *goStruct {
	if s, ok := e.goStructs[t.Key]; ok {
		return s
	}
	s := &goStruct{t: t}
	e.goStructs[t.Key] = s
	// The key is the type with its full import path, example.com/app/lib.Point,
	// and Go spells it with the name its package declares, geom.Point, which
	// names its functions too; a struct with no name has neither.
	dot := strings.LastIndex(t.Key, ".")
	slash := strings.LastIndex(t.Key, "/")
	pkgName, _, named := strings.Cut(t.Go, ".")
	if strings.HasPrefix(t.Key, "struct{") || dot < slash || dot < 0 || !named {
		s.why = fmt.Sprintf("the Go type %s is a struct with no name", t.Go)
		return s
	}
	s.name, s.why = e.goName(pkgName, t.Key[:dot], t.Key[dot+1:])
	for _, f := range t.Fields {
		if _, err := e.goType(f.Type); err != nil && s.why == "" {
			s.why = fmt.Sprintf("its field %s: %s", f.Name, err.reason)
		}
	}
	e.goStructOrder = append(e.goStructOrder, s)
	return s
}

// structure writes a struct as a Lean structure. It derives what a proof needs
// of one: equality to decide, a default, which get! and panic! give, and a
// way to show it.
func (e *exporter) structure(s *goStruct) string {
	var b strings.Builder
	fmt.Fprintf(&b, "structure %s where\n", s.name)
	// A field hides Lean's name from those after it.
	hidden := e.hiddenIn(s.name + ".")
	var fields []string
	bound := map[string]bool{}
	for _, f := range s.t.Fields {
		ty, _ := e.goType(f.Type)
		n := goIdent(f.Name)
		fmt.Fprintf(&b, "  %s : %s\n", n, e.rooted(e.typeAfter(ty, bound), hidden))
		bound[n] = true
		if e.fromRoot(n) != "" {
			hidden[n] = true
		}
		fields = append(fields, s.name+"."+n)
	}
	for _, f := range append(fields, s.name) {
		e.declared[f] = true
	}
	b.WriteString("  deriving Repr, Inhabited, DecidableEq\n")
	return b.String()
}

// goIdent writes a Go name as a Lean identifier: in «guillemets» when Lean
// reserves it or it has a character Lean's names do not (x#2, the name the
// reader gives a second x).
func goIdent(n string) string {
	for _, r := range n {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "«" + n + "»"
		}
	}
	return name(n)
}

// goType writes a Go type as Lean's.
func (e *exporter) goType(t goreader.Type) (string, *unsupported) {
	switch t.Kind {
	case goreader.Int:
		if t.Signed {
			return fmt.Sprintf("Int%d", t.Bits), nil
		}
		return fmt.Sprintf("UInt%d", t.Bits), nil
	case goreader.UInt:
		return "UInt64", nil
	case goreader.Bool:
		return "Bool", nil
	case goreader.String:
		if t.Bytes {
			return "", unsup("the Go type %s, a slice of bytes, is not supported", t.Go)
		}
		// Its bytes, as a Whisker string is (see bytesDecl): a Go string
		// holds any bytes, where Lean's String holds only valid UTF-8.
		return e.bytes, nil
	case goreader.Struct:
		s := e.goStructOf(t)
		if s.why != "" {
			return "", unsup("%s", s.why)
		}
		return s.name, nil
	case goreader.Error:
		// nil or a sentinel error of the module (see goerror.go).
		return e.goError, nil
	case goreader.PointerKind:
		// nil is none; what a pointer points at is a value of its own, as
		// the reader reads it, so the pointer is the value or nothing.
		el, err := e.goType(*t.Elem)
		if err != nil {
			return "", err
		}
		return "Option " + atom(el), nil
	case goreader.SliceKind, goreader.ArrayKind:
		// A list of its elements (see goslice.go).
		el, err := e.goType(*t.Elem)
		if err != nil {
			return "", err
		}
		return "List " + atom(el), nil
	case goreader.MapKind:
		// nil, or its entries sorted by key (see goslice.go).
		el, err := e.goType(*t.Elem)
		if err != nil {
			return "", err
		}
		return "Option (List (" + e.bytes + " × " + el + "))", nil
	}
	return "", unsup("the Go type %s is not supported", t.Go)
}

func isGoInt(t goreader.Type) bool { return t.Kind == goreader.Int || t.Kind == goreader.UInt }

// goNonZero reports whether a divisor is a constant other than 0, which
// cannot panic.
func goNonZero(x goreader.Expr) bool {
	lit, ok := x.(*goreader.Lit)
	return ok && lit.Int != nil && lit.Int.Sign() != 0
}

func isGoSigned(t goreader.Type) bool { return t.Kind == goreader.Int && t.Signed }

// goBits is the width of an integer type.
func goBits(t goreader.Type) int {
	if t.Kind == goreader.UInt {
		return 64
	}
	return t.Bits
}

// convertInt writes x, of the Lean integer type from (signed or not), as one
// of the type to, keeping the low bits or extending the sign, as Go converts.
// x is an atom.
func convertInt(x, from string, fromSigned bool, to string) string {
	if from == to {
		return x
	}
	// Through Int from a signed type and Nat from an unsigned one; ofInt and
	// ofNat keep the low bits.
	if fromSigned {
		return fmt.Sprintf("%s.ofInt %s.toInt", to, x)
	}
	return fmt.Sprintf("%s.ofNat %s.toNat", to, x)
}

// atom parenthesizes a term that is not one: that has a space outside its
// brackets, or is a negation, which an application would read as a
// subtraction (`pure -a`), or a complement, which is no argument to Lean
// (`pure ~~~a`).
func atom(s string) string {
	if !topLevelSpace(s) && !strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "~~~") {
		return s
	}
	return "(" + s + ")"
}

// topLevelSpace reports whether s has a space or a line break outside its
// brackets and its string and character literals.
func topLevelSpace(s string) bool {
	depth := 0
	var quote rune
	escaped := false
	named := false // the character before is of a name, and so is a ' after it
	for _, r := range s {
		inName := named
		named = quote == 0 && identRune(r) && (inName || r != '\'')
		switch {
		case named:
		case escaped:
			escaped = false
		case quote != 0 && r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(' || r == '[' || r == '{':
			depth++
		case r == ')' || r == ']' || r == '}':
			depth--
		case (r == ' ' || r == '\n') && depth == 0:
			return true
		}
	}
	return false
}

// goTranslate writes every registered Go function, or says why it cannot be.
func (e *exporter) goTranslate(bodies map[string]*body, reasons map[string]string) {
	e.goLoops = map[string][]string{}
	e.openLoops = map[string]bool{}
	// A call registers what it calls, which goPackages registered already.
	for i := 0; i < len(e.goOrder); i++ {
		g := e.goOrder[i]
		if g.why != "" {
			reasons[g.name] = g.why
			continue
		}
		b, loops, err := e.goBody(g)
		if err != nil {
			reasons[g.name] = err.reason
			continue
		}
		bodies[g.name] = b
		for _, l := range loops {
			bodies[l.name] = l.b
			e.goLoops[g.name] = append(e.goLoops[g.name], l.name)
			if l.b.recursive && l.b.measure == "" && !l.b.run {
				e.openLoops[l.name] = true
			}
		}
	}
	// A function of a package whose name another has too was written under
	// a name a call of the other's would take for it.
	for _, g := range e.goOrder {
		pkg, _, _ := strings.Cut(g.f.Qualified, ".")
		if why, clash := e.goPkgClash[pkg]; clash {
			delete(bodies, g.name)
			reasons[g.name] = why
		}
	}
	e.modelReasons(reasons)
}

// isGoLoop says whether n is the definition of a Go function's loop.
func (e *exporter) isGoLoop(n string) bool {
	for _, loops := range e.goLoops {
		if slices.Contains(loops, n) {
			return true
		}
	}
	return false
}

// goTranslator writes one Go function. st gathers what the expressions of a
// statement do before it, and monadic says the function is written into an
// Except (see except.go). names holds the names the function binds, which a
// name made up is none of.
//
// scope holds the variables bound so far, which a loop's definition takes
// as parameters when its body reads them (see goloop.go), and loops the
// definitions of the loops written, by the loop. A translator of a loop's
// body has loop set, and gathers in reads the names the body reads.
type goTranslator struct {
	e       *exporter
	g       *goFunc
	b       *body
	st      *steps
	monadic bool
	names   map[string]bool
	scope   []param
	loops   map[*goreader.For]*goLoopDef
	whiles  map[*goreader.While]*goLoopDef
	order   []*goLoopDef
	// numbered is how many loops have been given a name; a translator of a
	// loop's body keeps loops, order and numbered in its function's (root).
	numbered int
	root     *goTranslator
	loop     *goLoop
	reads    map[string]bool
	// needsRun, on the function's translator, says that one of its loops is
	// one only a Run writes (see run.go). hidden holds, in a loop's body, the
	// models that a name in scope there would hide if the loop's definition
	// bound it.
	needsRun bool
	hidden   []string
	// results is the number of results of the function.
	results int
	// early holds the nodes of the index of a write that gc computes before
	// the value, and earlySteps their steps (see goorder.go).
	early      map[goreader.Expr]bool
	earlySteps []step
}

func (e *exporter) goBody(g *goFunc) (*body, []*goLoopDef, *unsupported) {
	t := &goTranslator{e: e, g: g, b: &body{calls: map[string]bool{}, goDef: true}, names: map[string]bool{}}
	t.monadic = e.stops[g.name]
	t.b.monadic = t.monadic
	t.b.run = e.run[g.name]
	for _, p := range g.f.Params {
		t.names[goVar(p.Name)] = true
	}
	goNames(g.f.Body, t.names)
	if t.b.run {
		if why := e.runHidden(t.names["Run"]); why != "" {
			return nil, nil, unsup("%s", why)
		}
	}
	t.st = &steps{taken: t.taken, once: true, inRun: t.b.run}
	for _, p := range g.f.Params {
		lt, err := e.goType(p.Type)
		if err != nil {
			return nil, nil, unsup("parameter %s: %s", p.Name, err.reason)
		}
		t.b.params = append(t.b.params, param{name: goVar(p.Name), typ: lt})
	}
	t.scope = slices.Clone(t.b.params)
	// GoError holds every sentinel error the function can return: those it
	// names and those of the functions it calls.
	for _, s := range g.f.Sentinels {
		if _, err := e.goSentinel(s); err != nil {
			return nil, nil, err
		}
	}
	rs := make([]goreader.Type, len(g.f.Results))
	for i, r := range g.f.Results {
		rs[i] = r.Type
	}
	ret, err := e.goResults(rs)
	if err != nil {
		return nil, nil, unsup("its result: %s", err.reason)
	}
	t.b.ret = ret
	t.results = len(rs)
	term, err := t.stmts(g.f.Body)
	if err != nil {
		return nil, nil, err
	}
	t.b.term = term
	t.b.own = t.st.checks > 0
	t.b.needsRun = t.needsRun
	return t.b, t.order, nil
}

// taken reports whether n is a name the function binds, or one made up
// already.
func (t *goTranslator) taken(n string) bool { return t.names[n] }

// goNames gathers the names the statements bind, at any depth.
func goNames(list []goreader.Stmt, into map[string]bool) {
	for _, s := range list {
		switch s := s.(type) {
		case *goreader.Assign:
			for _, n := range s.Targets {
				into[goVar(n)] = true
			}
		case *goreader.If:
			goNames(s.Then, into)
			goNames(s.Else, into)
		case *goreader.For:
			into[goVar(s.Var)] = true
			goNames(s.Body, into)
		case *goreader.While:
			goNames(s.Body, into)
		}
	}
}

// kept reports whether the assignment keeps what it gives its i-th target: a
// target that is not _, and not assigned again later in the same assignment.
// In Go x, x = a, b leaves x holding b, and Lean does not take a pattern that
// binds a name twice, so the earlier place binds nothing.
func kept(targets []string, i int) bool {
	return targets[i] != "_" && !slices.Contains(targets[i+1:], targets[i])
}

// assigned writes the values an assignment gives its targets, and their
// types: one for each, or the two `v, ok := m[k]` gives.
func (t *goTranslator) assigned(s *goreader.Assign) (vals, typs []string, bad *unsupported) {
	if l, ok := s.Values[0].(*goreader.Lookup); ok && len(s.Values) == 1 && len(s.Targets) == 2 {
		get, has, ty, err := t.lookup(l)
		if err != nil {
			return nil, nil, err
		}
		return []string{get, has}, []string{ty, "Bool"}, nil
	}
	if len(s.Targets) != len(s.Values) {
		return nil, nil, unsup("%s: it takes apart the results of a call, and a Go function of several results is not supported", s.At)
	}
	for _, x := range s.Values {
		v, _, err := t.expr(x, 0)
		if err != nil {
			return nil, nil, err
		}
		ty, err := t.e.goType(x.Type())
		if err != nil {
			return nil, nil, unsup("%s: %s", s.At, err.reason)
		}
		vals, typs = append(vals, v), append(typs, ty)
	}
	return vals, typs, nil
}

// pure writes a term the function returns: as it is, or into an Except with
// what is done before it.
func (t *goTranslator) pure(pre []step, term string) string {
	if !t.monadic {
		return term
	}
	return t.st.finish(pre, term)
}

// lines writes, in a function written into an Except, what is done before a
// statement.
func (t *goTranslator) lines(pre []step) string {
	if !t.monadic {
		return ""
	}
	return t.st.lines(pre)
}

// maxGoTerm bounds a definition: an if whose branches run on is written with
// what follows it in each, which doubles that much.
const maxGoTerm = 1 << 20

// stmts writes a run of statements as one term. An if is written with the
// statements after it in each branch, as a branch that does not return runs on
// into them.
func (t *goTranslator) stmts(list []goreader.Stmt) (string, *unsupported) {
	for i, s := range list {
		rest := list[i+1:]
		switch s := s.(type) {
		case *goreader.Return:
			x, err := t.returned(s)
			if err != nil {
				return "", err
			}
			if t.loop != nil {
				// A return in a search ends the loop with what it returns,
				// and so does one in a loop with only a condition that also
				// carries variables (gowhile.go).
				switch {
				case t.loop.sum:
					return t.pure(t.st.take(), "Sum.inl "+atom(x)), nil
				case t.loop.direct:
					// The loop ends only where it returns, with what the
					// function returns.
					return t.pure(t.st.take(), x), nil
				}
				return t.pure(t.st.take(), "some "+atom(x)), nil
			}
			return t.pure(t.st.take(), x), nil
		case *goreader.Panic:
			// Reaching a panic stops the function: it can stop, so it is
			// written into an Except.
			t.st.checks++
			return t.st.lift(".error .panic", false), nil
		case *goreader.Assign:
			if len(s.Targets) != len(s.Values) {
				if _, ok := s.Values[0].(*goreader.Lookup); !ok {
					// The results of a call taken apart (v, ok := m[k] is
					// read by assigned).
					return t.takeApart(s, rest)
				}
			}
			values, kinds, err := t.assigned(s)
			if err != nil {
				return "", err
			}
			var names, typs, vals []string
			for j, target := range s.Targets {
				v, ty := values[j], kinds[j]
				if !kept(s.Targets, j) {
					// A discarded value binds nothing, and changes nothing a
					// Go function returns when it returns.
					continue
				}
				names = append(names, goVar(target))
				typs = append(typs, ty)
				vals = append(vals, v)
			}
			pre := t.lines(t.st.take())
			// What a condition settled of a name assigned here no longer
			// holds after it.
			outer := t.st.unsettle(names)
			t.settleMaps(s, outer)
			inScope := len(t.scope)
			for j, n := range names {
				t.scope = append(t.scope, param{name: n, typ: typs[j]})
			}
			after, err := t.stmts(rest)
			t.scope = t.scope[:inScope]
			t.st.settled = outer
			if err != nil {
				return "", err
			}
			switch len(names) {
			case 0:
				return pre + after, nil
			case 1:
				return fmt.Sprintf("%slet %s : %s := %s\n%s", pre, names[0], typs[0], vals[0], afterLet(after)), nil
			}
			return fmt.Sprintf("%slet (%s) : %s := (%s)\n%s", pre, strings.Join(names, ", "), strings.Join(typs, " × "), strings.Join(vals, ", "), afterLet(after)), nil
		case *goreader.If:
			cond, _, err := t.expr(s.Cond, 0)
			if err != nil {
				return "", err
			}
			pre := t.lines(t.st.take())
			var then, other string
			t.st.assuming(t.settles(s.Cond, true), func() { then, err = t.stmts(slices.Concat(s.Then, rest)) })
			if err != nil {
				return "", err
			}
			t.st.assuming(t.settles(s.Cond, false), func() { other, err = t.stmts(slices.Concat(s.Else, rest)) })
			if err != nil {
				return "", err
			}
			out := fmt.Sprintf("%sif %s then\n%s\nelse\n%s", pre, cond, indent(then), indent(other))
			if len(out) > maxGoTerm {
				return "", unsup("%s: it has too many branches that run on to be written out", s.At)
			}
			return out, nil
		case *goreader.For:
			return t.forLoop(s, rest)
		case *goreader.While:
			return t.whileLoop(s, rest)
		case *goreader.Continue:
			// A continue ends the iteration: the next one starts from what
			// the loop carries here, and the statements after it are not
			// reached.
			if t.loop == nil {
				return "", unsup("%s: a continue outside a loop is not supported", s.At)
			}
			return t.next(), nil
		case *goreader.Break:
			// A break ends the loop: a fold gives what it carries here, and
			// a search gives none, as if it had run to its end.
			if t.loop == nil {
				return "", unsup("%s: a break outside a loop is not supported", s.At)
			}
			return t.pure(t.st.take(), t.loop.end()), nil
		default:
			return "", unsup("it has a statement (%T) that is not supported", s)
		}
	}
	if t.loop != nil {
		return t.next(), nil
	}
	return "", unsup("a path through it ends without returning")
}

// Lean's precedences, for the operators written here. A bitwise operator is
// given one just above the comparisons, below Lean's own for it, and its
// operands are parenthesized whenever they are operators, as Go's and Lean's
// precedences of them differ.
var goBinOps = map[string]struct {
	lean string
	prec int
}{
	"||": {"||", 30}, "&&": {"&&", 35},
	"==": {"==", precCompare}, "!=": {"!=", precCompare}, "<": {"<", precCompare},
	"<=": {"<=", precCompare}, ">": {">", precCompare}, ">=": {">=", precCompare},
	"+": {"+", 65}, "-": {"-", 65}, "*": {"*", 70}, "/": {"/", 70}, "%": {"%", 70},
	"&": {"&&&", precBits}, "|": {"|||", precBits}, "^": {"^^^", precBits}, "&^": {"&&&", precBits},
}

const precBits = 51

// selectable writes x so that a field can be read off it with a dot: a name,
// or a field or what a pointer points at read off one, as it is, and
// anything else in parentheses.
func selectable(x goreader.Expr, term string) string {
	_, isVar := x.(*goreader.Var)
	_, isSelect := x.(*goreader.Select)
	_, isDeref := x.(*goreader.Deref)
	if isVar || isSelect || isDeref {
		return term
	}
	return "(" + term + ")"
}

// expr writes an expression; parent is the precedence of where it stands.
// The steps of one gc moves out are made where it is met, ahead of what is
// left of the expression around it (see goorder.go).
func (t *goTranslator) expr(x goreader.Expr, parent int) (term, typ string, err *unsupported) {
	if t.early[x] {
		delete(t.early, x)
		moved, rest := t.st.apart(func() { term, typ, err = t.expr(x, parent) })
		t.st.moved = append(t.st.moved, moved...)
		t.earlySteps = append(t.earlySteps, rest...)
		return term, typ, err
	}
	if !goHoisted(x) {
		return t.node(x, parent)
	}
	t.whole(func() { term, typ, err = t.node(x, parent) })
	return term, typ, err
}

// node is expr of x where it stands.
func (t *goTranslator) node(x goreader.Expr, parent int) (term, typ string, err *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	if term, typ, err, ok := t.collection(x, parent); ok {
		return term, typ, err
	}
	ty, terr := t.e.goType(x.Type())
	switch x := x.(type) {
	case *goreader.Lit:
		switch {
		case x.T.Kind == goreader.Bool:
			return fmt.Sprint(x.Bool), "Bool", nil
		case x.T.Kind == goreader.String && !x.T.Bytes:
			return t.e.bytesLit(x.Str), t.e.bytes, nil
		case isGoInt(x.T) && x.Int != nil:
			s := x.Int.String()
			if x.Int.Sign() < 0 {
				s = "(" + s + ")"
			}
			return s, ty, nil
		case x.T.Kind == goreader.Error && x.Sentinel == nil:
			return t.e.goError + ".nil", t.e.goError, nil
		case x.T.Kind == goreader.Error:
			c, err := t.e.goSentinel(x.Sentinel)
			return c, t.e.goError, err
		}
		return "", "", unsup("%s: the constant %s is not supported", x.At, x.T.Go)
	case *goreader.TableRef:
		return t.table(x)
	case *goreader.Var:
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		if t.reads != nil {
			t.reads[goVar(x.Name)] = true
		}
		return varRef(goVar(x.Name)), ty, nil
	case *goreader.Unary:
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		op := map[string]string{"-": "-", "^": "~~~", "!": "!"}[x.Op]
		if op == "" {
			return "", "", unsup("%s: the operator %s is not supported", x.At, x.Op)
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if strings.HasPrefix(v, "-") {
			v = "(" + v + ")"
		}
		return wrap(op+v, 1000), ty, nil
	case *goreader.Binary:
		return t.binary(x, parent)
	case *goreader.Convert:
		from, err := t.e.goType(x.X.Type())
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if from == ty || !isGoInt(x.T) {
			return v, ty, nil
		}
		return wrap(convertInt(v, from, isGoSigned(x.X.Type()), ty), precApp), ty, nil
	case *goreader.Call:
		callee := t.e.goRegister(x.Func)
		if callee.model != nil {
			term, stops, err := t.modelCall(callee, x)
			if err != nil {
				return "", "", err
			}
			rt, rerr := t.e.goResults(x.Results)
			if rerr != nil {
				return "", "", unsup("%s: %s", x.At, rerr.reason)
			}
			if stops {
				return t.st.place(t.st.lift(term, false), rt), rt, nil
			}
			return wrap(term, precApp), rt, nil
		}
		if t.loop != nil && (callee == t.g || slices.Contains(x.Func.Reached(), t.g.f)) {
			// The loop's definition and the function's call each other,
			// which only definitions of Run do (see run.go).
			t.rootOf().needsRun = true
		}
		t.b.calls[callee.name] = true
		if callee == t.g && t.loop == nil {
			t.b.recursive = true
		}
		parts := []string{callee.name}
		for _, a := range x.Args {
			s, _, err := t.expr(a, precAtom)
			if err != nil {
				return "", "", err
			}
			parts = append(parts, s)
		}
		// A call of several results gives their product.
		rt, err := t.e.goResults(x.Results)
		if err != nil {
			return "", "", unsup("%s: %s", x.At, err.reason)
		}
		if t.e.stops[callee.name] {
			return t.st.bind(t.st.lift(strings.Join(parts, " "), t.e.run[callee.name]), rt), rt, nil
		}
		return wrap(strings.Join(parts, " "), precApp), rt, nil
	case *goreader.Len:
		v, vt, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if vt != t.e.bytes {
			return "", "", unsup("%s: the length of a %s is not supported", x.At, x.X.Type().Go)
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		// Go's len of a string is the number of its bytes, an int of the
		// module. A string is shorter than the largest int, as a theorem
		// assumes of each string parameter, so ofNat does not wrap: below
		// 2^63 bytes, or 2^31 where an int is 32 bits, which is recorded here.
		if w := goBits(x.Type()); w > 0 && w < 64 && (t.e.wordBits == 0 || w < t.e.wordBits) {
			t.e.wordBits = w
		}
		return wrap(fmt.Sprintf("%s.ofNat %s.length", ty, atom(v)), precApp), ty, nil
	case *goreader.Index:
		if x.X.Type().Kind == goreader.String && !x.X.Type().Bytes {
			return t.at(x)
		}
	case *goreader.Slice:
		if x.X.Type().Kind == goreader.String && !x.X.Type().Bytes {
			return t.bytesPart(x, parent)
		}
	case *goreader.Runes:
		// []rune(s): its runes as Go reads them (see utf8.runes).
		return t.utf8Call("utf8.runes", x.X, x.At, ty, terr, parent)
	case *goreader.RunesString:
		// string(rs); of one rune, as WriteRune writes it, that rune's.
		if c, ok := x.X.(*goreader.Composite); ok && c.T.Kind == goreader.SliceKind && len(c.Fields) == 1 {
			return t.utf8Call("utf8.encode", c.Fields[0], x.At, ty, terr, parent)
		}
		return t.utf8Call("utf8.encodeRunes", x.X, x.At, ty, terr, parent)
	case *goreader.RuneWidth:
		return t.runeWidth(x, ty, terr, parent)
	case *goreader.ByteString:
		v, _, err := t.expr(x.X, 0)
		if err != nil {
			return "", "", err
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		return fmt.Sprintf("([%s] : %s)", v, ty), ty, nil
	case *goreader.Composite:
		if x.T.Kind != goreader.Struct {
			break
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		parts := make([]string, len(x.Fields))
		for i, f := range x.Fields {
			v, _, err := t.expr(f, 0)
			if err != nil {
				return "", "", err
			}
			parts[i] = goIdent(x.T.Fields[i].Name) + " := " + v
		}
		return "{ " + strings.Join(parts, ", ") + " : " + ty + " }", ty, nil
	case *goreader.Select:
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		return selectable(x.X, v) + "." + goIdent(x.X.Type().Fields[x.Field].Name), ty, nil
	case *goreader.Ref:
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		return wrap("some "+v, precApp), ty, nil
	case *goreader.Deref:
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		// Go panics on a nil pointer: the function stops there, and past it
		// get! reads what the pointer points at.
		p := selectable(x.X, v)
		t.st.check(p+".isNone", "nil")
		return p + ".get!", ty, nil
	case *goreader.Nil:
		if x.T.Kind != goreader.PointerKind && x.T.Kind != goreader.MapKind {
			break
		}
		if terr != nil {
			return "", "", unsup("%s: %s", x.At, terr.reason)
		}
		return "none", ty, nil
	case *goreader.IsNil:
		if x.X.Type().Kind != goreader.PointerKind && x.X.Type().Kind != goreader.MapKind {
			break
		}
		v, _, err := t.expr(x.X, precAtom)
		if err != nil {
			return "", "", err
		}
		return selectable(x.X, v) + ".isNone", "Bool", nil
	}
	return "", "", unsup("%s: the Go expression %s is not supported", x.Pos(), goExprKind(x))
}

// utf8Call writes what Go does with runes as the model n of Whisker's Lean
// library applied to x, giving a value of the Lean type ty.
func (t *goTranslator) utf8Call(n string, x goreader.Expr, at goreader.Pos, ty string, terr *unsupported, parent int) (term, typ string, bad *unsupported) {
	v, _, err := t.expr(x, precAtom)
	if err != nil {
		return "", "", err
	}
	if terr != nil {
		return "", "", unsup("%s: %s", at, terr.reason)
	}
	if why := t.useModel(n); why != "" {
		return "", "", unsup("%s: %s", at, why)
	}
	return wrapAt(n+" "+atom(v), parent), ty, nil
}

// runeWidth writes the width of the rune at a byte of a string, in a range
// over it: what utf8.decode takes there. The byte is below the length of the
// string, so it is not negative.
func (t *goTranslator) runeWidth(x *goreader.RuneWidth, ty string, terr *unsupported, parent int) (term, typ string, bad *unsupported) {
	s, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	i, _, err := t.expr(x.At, precAtom)
	if err != nil {
		return "", "", err
	}
	if terr != nil {
		return "", "", unsup("%s: %s", x.Loc, terr.reason)
	}
	if why := t.useModel("utf8.decode"); why != "" {
		return "", "", unsup("%s: %s", x.Loc, why)
	}
	return wrapAt(fmt.Sprintf("%s.ofNat (utf8.decode (%s.drop %s.toInt.toNat)).2", ty, atom(s), atom(i)), parent), ty, nil
}

// goExprKind says what an expression that is not written is.
func goExprKind(x goreader.Expr) string {
	switch x := x.(type) {
	case *goreader.Composite:
		return "of a " + x.T.Go + " written out"
	case *goreader.Index:
		return "indexing a " + x.X.Type().Go
	case *goreader.Slice:
		return "slicing a " + x.X.Type().Go
	case *goreader.Append:
		return "append"
	case *goreader.Make:
		return "make"
	case *goreader.Update:
		return "writing an element of a " + x.X.Type().Go
	case *goreader.Lookup, *goreader.Delete:
		return "on a map"
	case *goreader.Nil, *goreader.IsNil:
		return "nil of a " + x.Type().Go
	}
	return fmt.Sprintf("(%T)", x)
}

// binary writes x op y. A shift is written as Go makes it: by a count of the
// width or more, a left shift and an unsigned right shift are 0, and a signed
// right shift is -1 or 0 by the sign, where Lean takes the count modulo the
// width.
func (t *goTranslator) binary(x *goreader.Binary, parent int) (term, typ string, bad *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	ty, err := t.e.goType(x.T)
	if err != nil {
		return "", "", unsup("%s: %s", x.At, err.reason)
	}
	if x.Op == "<<" || x.Op == ">>" {
		return t.shift(x, ty, parent)
	}
	op, ok := goBinOps[x.Op]
	if !ok {
		return "", "", unsup("%s: the operator %s is not supported", x.At, x.Op)
	}
	lp, rp := operandPrecs(op.prec)
	if op.prec == precBits {
		lp, rp = precAtom, precAtom
	}
	logical := x.Op == "&&" || x.Op == "||"
	var l string
	// The left side of && and || is done with before the right is come to.
	var left []step
	if logical {
		left = t.whole(func() { l, _, err = t.expr(x.X, lp) })
	} else {
		l, _, err = t.expr(x.X, lp)
	}
	if err != nil {
		return "", "", err
	}
	// The right side of && and || runs only when the left does not settle
	// the answer, so what can stop in it stops only then.
	var r string
	var settled []string
	switch x.Op {
	case "&&":
		settled = t.settles(x.X, true)
	case "||":
		settled = t.settles(x.X, false)
	}
	// The right side runs after the left, whose checks have then not
	// stopped it: s[i] < 0x21 || s[i] > 0x7e checks i once.
	for _, st := range left {
		if st.m == "" {
			settled = append(settled, st.cond)
		}
	}
	// Its steps are gathered apart for && and ||, which may not run them;
	// any other operand's join the left's.
	var rpre []step
	right := func() {
		t.st.assuming(settled, func() { r, _, err = t.expr(x.Y, rp) })
	}
	if logical {
		rpre = t.st.aside(right)
	} else {
		right()
	}
	if err != nil {
		return "", "", err
	}
	if len(rpre) > 0 {
		sub := t.st.monadic(rpre, r)
		m := t.st.branch(l, sub, t.st.pureName()+" false")
		if x.Op == "||" {
			m = t.st.branch(l, t.st.pureName()+" true", sub)
		}
		return t.st.bind(m, "Bool"), "Bool", nil
	}
	if (x.Op == "/" || x.Op == "%") && isGoInt(x.T) && !goNonZero(x.Y) {
		t.st.check(r+" == 0", "divByZero")
	}
	if x.Op == "&^" {
		r = "~~~" + r
	}
	if x.Op == "+" && x.T.Kind == goreader.String {
		return wrap(l+" ++ "+r, op.prec), ty, nil
	}
	return wrap(l+" "+op.lean+" "+r, op.prec), ty, nil
}

// settles answers the conditions of checks that are false where cond gives
// holds: that the pointer p is nil, where `p == nil` is false or
// `p != nil` true, and that the count n is negative, where `n < 0` is false or
// `n >= 0` true, through !, && (where it is true) and || (where it is false).
// Each is written as the check writes it, so that check finds it.
func (t *goTranslator) settles(cond goreader.Expr, holds bool) []string {
	switch c := cond.(type) {
	case *goreader.Unary:
		if c.Op == "!" {
			return t.settles(c.X, !holds)
		}
	case *goreader.IsNil:
		if k := c.X.Type().Kind; !holds && (k == goreader.PointerKind || k == goreader.MapKind) {
			if p, ok := t.plain(c.X); ok {
				return []string{selectable(c.X, p) + ".isNone"}
			}
		}
	case *goreader.Binary:
		switch {
		case c.Op == "&&" && holds, c.Op == "||" && !holds:
			return slices.Concat(t.settles(c.X, holds), t.settles(c.Y, holds))
		case c.Op == "<" && !holds, c.Op == ">=" && holds:
			n, okN := t.plain(c.X)
			zero, okZ := c.Y.(*goreader.Lit)
			if okN && okZ && zero.Int != nil && zero.Int.Sign() == 0 && isGoSigned(c.X.Type()) {
				return []string{n + " < 0"}
			}
		}
	}
	return nil
}

// plain writes x when it is a variable or a field read off one, which has no
// check of its own and whose value only an assignment to the variable
// changes.
func (t *goTranslator) plain(x goreader.Expr) (string, bool) {
	switch v := x.(type) {
	case *goreader.Var:
	case *goreader.Select:
		if _, ok := t.plain(v.X); !ok {
			return "", false
		}
	default:
		return "", false
	}
	var s string
	var err *unsupported
	if pre := t.st.aside(func() { s, _, err = t.expr(x, precAtom) }); err != nil || len(pre) > 0 {
		return "", false
	}
	return s, true
}

func (t *goTranslator) shift(x *goreader.Binary, ty string, parent int) (term, typ string, bad *unsupported) {
	wrap := func(s string, prec int) string {
		if parent > prec {
			return "(" + s + ")"
		}
		return s
	}
	op := "<<<"
	if x.Op == ">>" {
		op = ">>>"
	}
	v, _, err := t.expr(x.X, precAtom)
	if err != nil {
		return "", "", err
	}
	w := goBits(x.T)
	// What a count of the width or more makes.
	over := "0"
	if x.Op == ">>" && isGoSigned(x.T) {
		over = fmt.Sprintf("if %s < 0 then -1 else 0", v)
	}
	if lit, ok := x.Y.(*goreader.Lit); ok && lit.Int != nil {
		if lit.Int.Sign() < 0 {
			return "", "", unsup("%s: a shift by a negative count", x.At)
		}
		if lit.Int.IsInt64() && lit.Int.Int64() < int64(w) {
			return wrap(v+" "+op+" "+lit.Int.String(), precBits), ty, nil
		}
		return wrap(over, 0), ty, nil
	}
	if !isGoInt(x.Y.Type()) {
		return "", "", unsup("%s: a shift by a count of the type %s", x.At, x.Y.Type().Go)
	}
	c, _, err := t.expr(x.Y, precAtom)
	if err != nil {
		return "", "", err
	}
	n := c + ".toNat"
	if isGoSigned(x.Y.Type()) {
		// A negative count panics in Go.
		t.st.check(c+" < 0", "shift")
		n = c + ".toInt.toNat"
	}
	return wrap(fmt.Sprintf("if %s < %d then %s %s %s.ofNat %s else %s", n, w, v, op, ty, n, over), 0), ty, nil
}

// goCall writes a call, in a Whisker function, of the Go function the member
// m names, or of the method when method is set, on the value m is read off:
// the receiver and each argument as the Go parameter's type, as the bridge
// hands it over, and the results as the Whisker type they come back as (see
// fromGoResults).
func (t *fnTranslator) goCall(e *ast.CallExpr, m *ast.MemberExpr, method bool, parent int) (term, typ string, bad *unsupported) {
	written := shown(e.Fn)
	g := t.e.goByMember[m]
	if g == nil || g.f == nil {
		why := "it was not read"
		if g != nil {
			why = g.why
		}
		return "", "", unsup("a call of %s is not supported: %s", written, why)
	}
	f := g.f
	params := f.Params
	parts := []string{g.written()}
	var recv string
	if method {
		// The receiver is the method's first parameter: a struct, handed
		// over as a pointer to it where the receiver is one.
		r, rt, err := t.expr(m.Object, precAtom)
		if err != nil {
			return "", "", err
		}
		recv = r
		if len(params) == 0 {
			return "", "", unsup("the method %s has no receiver", written)
		}
		gs, err := t.toGo(recv, rt, params[0].Type)
		if err != nil {
			return "", "", unsup("the receiver of %s: %s", written, err.reason)
		}
		parts = append(parts, atom(gs))
		params = params[1:]
	}
	if len(e.Args) != len(params) {
		return "", "", unsup("the call %s is not fully applied", shown(e))
	}
	t.b.calls[g.key] = true
	if g.model != nil {
		if _, bound := t.vars[modelHead(g.name)]; bound {
			return "", "", unsup("%s", hides(modelHead(g.name)))
		}
	}
	// Every argument is worked out before the bridge converts any.
	args := make([]struct{ s, at string }, len(e.Args))
	for i, a := range e.Args {
		s, at, err := t.expr(a, precAtom)
		if err != nil {
			return "", "", err
		}
		if t.untyped(a) {
			return "", "", unsup("the type of %s, handed to %s, is not known", shown(a), written)
		}
		args[i].s, args[i].at = s, at
	}
	for i, a := range e.Args {
		s, at := args[i].s, args[i].at
		if goLiteralFits(a, params[i].Type) {
			// A literal the Go type holds is a constant of that type, which
			// asks nothing.
			parts = append(parts, s)
			continue
		}
		wt := at
		if ty, ok := t.e.info.ExprTypes[a]; ok {
			if lt, why := t.e.leanType(ty); why == "" {
				wt = lt
			}
		}
		if at == "" && wt != "" {
			// A literal has no type Lean sees until it is told.
			s = fmt.Sprintf("(%s : %s)", s, wt)
		}
		gs, err := t.toGo(s, wt, params[i].Type)
		if err != nil {
			return "", "", unsup("parameter %s of %s: %s", params[i].Name, written, err.reason)
		}
		parts = append(parts, atom(gs))
	}
	call := strings.Join(parts, " ")
	if g.model != nil && g.model.model.stops {
		rs := make([]goreader.Type, len(f.Results))
		for i, r := range f.Results {
			rs[i] = r.Type
		}
		rt, _ := t.e.goResults(rs)
		call = t.st.place(t.st.lift(call, false), rt)
	} else if t.e.stops[g.name] {
		rs := make([]goreader.Type, len(f.Results))
		for i, r := range f.Results {
			rs[i] = r.Type
		}
		rt, _ := t.e.goResults(rs)
		call = t.st.bind(t.st.lift(call, t.e.run[g.name]), rt)
	}
	out, err := t.fromGoResults(call, f, t.e.info.ExprTypes[e], recv)
	if err != nil {
		return "", "", unsup("the result of %s: %s", written, err.reason)
	}
	rt, _ := t.e.leanType(t.e.info.ExprTypes[e])
	if parent > precApp && topLevelSpace(out) {
		return "(" + out + ")", rt, nil
	}
	return out, rt, nil
}

// goField writes a Whisker program's read of a field of a Go struct, under
// the name it writes, as the checker found the field: the Whisker value the
// bridge makes of it.
func (t *fnTranslator) goField(e *ast.MemberExpr, parent int) (term, typ string, bad *unsupported, ok bool) {
	gt, isGo := types.Peel(t.e.info.ExprTypes[e.Object]).(types.GoType)
	if !isGo {
		return "", "", nil, false
	}
	s, known := t.e.goStructs[gt.Pkg+"."+gt.Name]
	if !known || s.why != "" {
		return "", "", unsup("the field %s of the Go type %s, which is not a struct a Go function written here was read with", shown(e), gt.Name), true
	}
	var names []string
	for _, f := range s.t.Fields {
		if f.Exported {
			names = append(names, f.Name)
		}
	}
	pick, _ := gopkg.Match(e.Member, names)
	i := slices.IndexFunc(s.t.Fields, func(f goreader.Field) bool { return f.Name == pick })
	if pick == "" || i < 0 {
		return "", "", unsup("the Go struct %s has no field %s", s.name, e.Member), true
	}
	if s.t.Fields[i].Type.Kind == goreader.SliceKind {
		return "", "", unsup("the field %s is a Go slice: a nil one crosses to Whisker as (), which a List does not tell from an empty one", shown(e)), true
	}
	obj, _, err := t.expr(e.Object, precAtom)
	if err != nil {
		return "", "", err, true
	}
	if c, isCall := e.Object.(*ast.CallExpr); isCall && len(c.Args) == 0 {
		// A definition with no parameters is a name, which a dot would go
		// on with.
		obj = "(" + obj + ")"
	}
	out, err := t.fromGo(obj+"."+goIdent(pick), s.t.Fields[i].Type, t.e.info.ExprTypes[e])
	if err != nil {
		return "", "", unsup("the field %s: %s", shown(e), err.reason), true
	}
	rt, _ := t.e.leanType(t.e.info.ExprTypes[e])
	// Widened, the field is an application.
	if parent > precApp && topLevelSpace(out) {
		out = "(" + out + ")"
	}
	return out, rt, nil, true
}

// goLiteralFits reports whether a Whisker argument is an integer literal that
// the Go integer type gt holds.
func goLiteralFits(a ast.Expr, gt goreader.Type) bool {
	if !isGoInt(gt) {
		return false
	}
	var v int64
	switch a := a.(type) {
	case *ast.IntLit:
		v = a.Value
	case *ast.UnaryExpr:
		lit, ok := a.Right.(*ast.IntLit)
		if !ok || a.Op != token.MINUS {
			return false
		}
		v = -lit.Value
	default:
		return false
	}
	bits := goBits(gt)
	if isGoSigned(gt) {
		return bits == 64 || (v >= -(1<<(bits-1)) && v < 1<<(bits-1))
	}
	return v >= 0 && (bits == 64 || v < 1<<bits)
}

// toGo writes the Whisker value s, of the Lean type wt, as the bridge hands
// it to a Go parameter of the type gt: an int as the Go integer, after
// .error .overflow where it does not fit, as the bridge stops the program
// there; a struct a pointer is wanted for handed over as one.
func (t *fnTranslator) toGo(s, wt string, gt goreader.Type) (string, *unsupported) {
	lt, err := t.e.goType(gt)
	if err != nil {
		return "", err
	}
	if goHolds(gt, goreader.ArrayKind) {
		// The bridge makes an array only of a list of its length, and
		// refuses any other, which is no defect.
		return "", unsup("a list handed to the Go array %s has to be of its length, which is not written", gt.Go)
	}
	if goHolds(gt, goreader.MapKind) {
		return "", unsup("a Dict is not handed to Go as a map")
	}
	switch {
	case wt == lt:
		return s, nil
	case wt == "List Int" && lt == "List Int64":
		// A list of ints is handed to a []int64 as it is: each is in the
		// range of an Int64 already.
		return atom(s) + ".map Int64.ofInt", nil
	case wt == "Int" && isGoInt(gt):
		s = atom(s)
		bits := goBits(gt)
		if isGoSigned(gt) {
			// An Int is in the range of an Int64 already.
			if bits < 64 {
				t.st.check(fmt.Sprintf("%s < -2 ^ %d || %s >= 2 ^ %d", s, bits-1, s, bits-1), "overflow")
			}
			return fmt.Sprintf("%s.ofInt %s", lt, s), nil
		}
		if bits < 64 {
			t.st.check(fmt.Sprintf("%s < 0 || %s >= 2 ^ %d", s, s, bits), "overflow")
		} else {
			t.st.check(s+" < 0", "overflow")
		}
		return fmt.Sprintf("%s.ofNat %s.toNat", lt, s), nil
	case wt == "Nat" && lt == "UInt64":
		return "UInt64.ofNat " + atom(s), nil
	case gt.Kind == goreader.PointerKind && gt.Elem.Kind == goreader.Struct && lt == "Option "+atom(wt):
		return "some " + atom(s), nil
	}
	return "", unsup("a %s is handed to a Go %s", wt, gt.Go)
}

// fromGo writes the Go value x, of the Go type gt, as the Whisker value of
// the type wt the bridge makes of it: an integer is the same number, after
// .error .overflow where a uint64 is above what an int holds, and a pointer
// to a struct the struct, after .error .nil where it is nil, as verify asks
// that it is not.
func (t *fnTranslator) fromGo(x string, gt goreader.Type, w types.Type) (string, *unsupported) {
	wt, why := t.e.leanType(w)
	if why != "" {
		return "", unsup("%s", why)
	}
	lt, err := t.e.goType(gt)
	if err != nil {
		return "", err
	}
	if gt.Kind == goreader.SliceKind || (gt.Kind == goreader.ArrayKind && goHolds(*gt.Elem, goreader.SliceKind)) {
		// A nil slice comes back as (), which a List does not tell from an
		// empty one; a struct that holds one crosses whole.
		return "", unsup("a Go %s holds a slice, which is not supported: a nil slice comes back to Whisker as (), not as an empty list", gt.Go)
	}
	switch {
	case gt.Kind == goreader.MapKind && strings.HasPrefix(wt, t.e.dictType()+" "):
		return "", unsup("a Go %s does not come back as a Dict", gt.Go)
	case wt == lt:
		return x, nil
	case gt.Kind == goreader.ArrayKind && wt == "List Int" && isGoInt(*gt.Elem) && isGoSigned(*gt.Elem):
		// An array crosses as a list of its length, each integer the same
		// number.
		return atom(x) + ".map (·.toInt)", nil
	case gt.Kind == goreader.ArrayKind && wt == "List Int" && isGoInt(*gt.Elem) && goBits(*gt.Elem) < 64:
		return atom(x) + ".map (fun e => Int.ofNat e.toNat)", nil
	case wt == "Int" && isGoSigned(gt):
		return atom(x) + ".toInt", nil
	case wt == "Int" && isGoInt(gt):
		if goBits(gt) == 64 {
			t.st.check(atom(x)+".toNat >= 2 ^ 63", "overflow")
		}
		return "Int.ofNat " + atom(x) + ".toNat", nil
	case wt == "Nat" && isGoInt(gt) && !isGoSigned(gt):
		return atom(x) + ".toNat", nil
	case gt.Kind == goreader.PointerKind && gt.Elem.Kind == goreader.Struct && lt == "Option "+atom(wt):
		t.st.check(atom(x)+".isNone", "nil")
		return atom(x) + ".get!", nil
	}
	return "", unsup("a Go %s comes back as a %s", gt.Go, wt)
}

// goHolds reports whether a value of the Go type t is of the kind k, or holds
// one in a slice, an array or a pointer, but not in a struct, which crosses
// whole.
func goHolds(t goreader.Type, k goreader.Kind) bool {
	if t.Kind == k {
		return true
	}
	switch t.Kind {
	case goreader.SliceKind, goreader.ArrayKind, goreader.PointerKind, goreader.MapKind:
		return goHolds(*t.Elem, k)
	}
	return false
}

// goMember answers the member a call names when it is a Go function of the
// user's module that was read, or a method of a value of a type of the
// module, read too, when method is set.
func (t *fnTranslator) goMember(e *ast.CallExpr) (m *ast.MemberExpr, method, ok bool) {
	m, ok = e.Fn.(*ast.MemberExpr)
	if !ok {
		return nil, false, false
	}
	if _, ok = t.e.info.GoReadFuncs[m]; ok {
		return m, false, true
	}
	_, ok = t.e.info.GoReadMethods[m]
	return m, ok, ok
}
