package codegen

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
	"github.com/135yshr/whisker/pkg/types"
)

// A Go package written from a Whisker file, for a Go module to import.
//
// The program is generated as it always is, its functions under their own
// names and holding values as the runtime does (rt.Value, or native Go values
// in a function whose types are all native), and every pure top-level
// function is then exported under its name with the first letter upper-cased,
// converting at its boundary: what Go hands in becomes a Whisker value, and
// what Whisker answers becomes a Go one. An effect fn is not exported, since
// effects stay in the Go service, and what is exported is what can be proved;
// nor is a generic function, whose type parameter is no one Go type, or a
// test. Each is still in the package, for the exported functions to call.
// The bindings of the top level run in func init, in order; one with side
// effects is refused, and every other statement of the top level left out.
//
// A record becomes a Go struct with its fields upper-cased, a sum type an
// interface with an unexported method and one struct per variant, a tuple
// Tuple2 to Tuple8, a new type a Go named type, and a Result[T, E] returned by
// an exported function (T, error), whose error is an *Error[E] holding the E.
// Unit is written as Go writes it: a Result[Unit, E] is just an error, a Unit
// result is none, and a Unit inside a value is struct{}. A defect panics with
// a *rt.Defect, as a Whisker program stops there.

// PackageOptions says how GeneratePackage writes a package.
type PackageOptions struct {
	// Name is the Go package name.
	Name string
	// From is the file the package is written from, as its header names it.
	From string
	// Requirement is the module requirement of the runtime the package
	// imports, "github.com/135yshr/whisker v1.2.3", or "" when none is known.
	Requirement string
}

// Package is a Go package written from a Whisker file.
type Package struct {
	// Source is the Go source of the package, one file.
	Source string
	// Skipped is what was left out of it, in the order of the file.
	Skipped []Skipped
}

// Skipped is a part of the file a package leaves out, and why.
type Skipped struct {
	// What is a function's name, or the line of a statement.
	What string
	// Reason is why it was left out.
	Reason string
}

// ExportError is a file that cannot be written as a Go package: each problem
// names the function or the type it is about.
type ExportError struct {
	Problems []string
}

func (e *ExportError) Error() string { return strings.Join(e.Problems, "\n") }

// maxTuple is the widest tuple a package hands to Go, as Tuple8.
const maxTuple = 8

// GeneratePackage writes prog as a Go package that exports its pure top-level
// functions.
func (g *Generator) GeneratePackage(prog *ast.Program, opts PackageOptions) (*Package, error) {
	if err := g.prepare(prog); err != nil {
		return nil, err
	}

	pkg := &Package{}
	// skipped holds what is left out by the statement it is, so that it is
	// reported in the order of the file, functions among the rest.
	skipped := map[ast.Stmt]Skipped{}
	var fns []*ast.FuncStmt
	var effects []string
	for _, stmt := range prog.Stmts {
		switch s := stmt.(type) {
		case *ast.StructStmt, *ast.AliasStmt, *ast.NewTypeStmt, *ast.InvariantStmt, *ast.ModelStmt:
			continue
		case *ast.FuncStmt:
			g.funcs = append(g.funcs, g.genFuncDecl(s))
			fns = append(fns, s)
			continue
		case *ast.VarStmt, *ast.DestructStmt, *ast.FetchStmt:
			// The bindings are what the functions may read, and run as the
			// package is loaded; an import is what they may call. A binding
			// whose value has side effects would have them in the Go service
			// as it imports the package, where effects are the service's own.
			if what, ok := g.typeInfo.TopLevelEffects[stmt]; ok {
				effects = append(effects, fmt.Sprintf("%s: error: Cannot export the binding %s to Go: it is run as the package is loaded, and it would %s; effects stay in the Go service",
					stmt.Pos(), bindingNames(stmt), what))
				continue
			}
			code, err := g.genTopLevelStmt(stmt)
			if err != nil {
				return nil, err
			}
			if code != "" {
				g.topLevel = append(g.topLevel, code)
			}
			continue
		}
		skipped[stmt] = Skipped{
			What:   fmt.Sprintf("the statement at line %d", stmt.Pos().Line),
			Reason: "a package runs only the bindings of the top level, when it is loaded",
		}
	}

	x := newExporter(g, opts)
	file := fileOf(prog)
	x.said = func(text string) string { return prog.Shown(file, text) }
	x.typePrefixes = typePrefixes(prog, file)
	x.problems = effects
	x.claimInternalNames(fns)
	for _, fn := range fns {
		if prog.Imported[fn] {
			continue // the package of its own file exports it
		}
		ft, ok := g.typeInfo.FuncTypes[fn.Name]
		// What is not exported is still in the package, unexported, for the
		// exported functions to call.
		var reason string
		switch {
		case isTestFunc(fn.Name):
			reason = "is a test, which a package does not run"
		case fn.Effect || (ok && ft.Effect):
			reason = "has side effects, which stay in the Go service"
		case len(fn.TypeParams) > 0:
			reason = fmt.Sprintf("is generic, and its type parameter %s is no one Go type", fn.TypeParams[0].Name)
		case len(ft.TypeParams) > 0:
			reason = fmt.Sprintf("is generic, and its type parameter %s is no one Go type", ft.TypeParams[0].Name)
		default:
			x.export(fn, ft)
			continue
		}
		skipped[fn] = Skipped{What: fn.Name, Reason: reason}
	}
	for _, stmt := range prog.Stmts {
		if s, ok := skipped[stmt]; ok {
			pkg.Skipped = append(pkg.Skipped, s)
		}
	}
	if len(x.problems) > 0 {
		return nil, &ExportError{Problems: x.problems}
	}
	pkg.Source = x.emit()
	return pkg, nil
}

// fileOf is the name of the file that prog, one of several files, is run from.
func fileOf(prog *ast.Program) string {
	for _, s := range prog.Stmts {
		file := s.Pos().File
		// What the language declares is of no file.
		if _, isFile := prog.Calls[file]; isFile && !prog.Imported[s] {
			return file
		}
	}
	return ""
}

// isTestFunc reports whether a function's name marks it as one the test
// runner calls: a test, a property, a fuzz target or an example.
func isTestFunc(name string) bool {
	p := dialect.Whisker.Prefixes
	for _, prefix := range []string{p.Test, p.Prop, p.Fuzz, p.Output} {
		if prefix != "" && dialect.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// bindingNames names a binding of the top level: by the name it binds, or
// by its line when it takes a value apart.
func bindingNames(stmt ast.Stmt) string {
	if s, ok := stmt.(*ast.VarStmt); ok {
		return s.Name
	}
	return fmt.Sprintf("at line %d", stmt.Pos().Line)
}

// exporter writes the exported side of a package: the Go types, the
// conversions between them and Whisker's values, and the exported functions.
type exporter struct {
	g    *Generator
	opts PackageOptions
	// said is a text with the names of the program as its file writes them.
	said func(string) string
	// typePrefixes is what the Go name of a type starts with, by the label of the
	// file that declares it.
	typePrefixes map[string]string
	// decls are the Go type declarations, in the order first reached, and
	// declared the Whisker types they were made for, with what in a type the
	// bridge cannot hand to Go when it has such a part (nil when not).
	decls    []string
	declared map[string]types.Type
	tuples   map[int]bool
	// helpers are the conversion functions, by what they convert: "to " or
	// "from " and the Go type. helperCode holds them in the order made.
	helpers    map[string]string
	helperCode []string
	mismatch   bool
	errorType  bool
	wrappers   []string
	// claims holds what each package-level Go name was given to, so that two
	// things are never given one name.
	claims   map[string]string
	problems []string
}

func newExporter(g *Generator, opts PackageOptions) *exporter {
	return &exporter{
		g:        g,
		opts:     opts,
		declared: make(map[string]types.Type),
		tuples:   make(map[int]bool),
		helpers:  make(map[string]string),
		claims:   make(map[string]string),
	}
}

// claimInternalNames gives the names the program's own code is declared
// under to what they are, so that an exported name or a type cannot take one.
func (x *exporter) claimInternalNames(fns []*ast.FuncStmt) {
	for _, fn := range fns {
		x.claims[goIdent(fn.Name)] = "fn " + fn.Name
	}
	for _, name := range x.g.globalVars {
		x.claims[goIdent(name)] = "the binding " + name
	}
}

// claim gives a Go name to what, reporting a name already given to something
// else.
func (x *exporter) claim(name, what string) bool {
	if had, ok := x.claims[name]; ok {
		if had != what {
			x.problem("error: Cannot export to Go: %s and %s would both be %s in Go", had, what, name)
		}
		return had == what
	}
	x.claims[name] = what
	return true
}

func (x *exporter) problem(format string, args ...any) {
	x.problems = append(x.problems, x.said(fmt.Sprintf(format, args...)))
}

// exportedName is a Whisker name with its first letter upper-cased, which is
// how Go exports it; ok is false for a name Go cannot export.
func exportedName(name string) (string, bool) {
	r, size := utf8.DecodeRuneInString(name)
	up := unicode.ToUpper(r)
	return string(up) + name[size:], unicode.IsUpper(up)
}

// typeName is the name a program writes a type or variant with: its own for
// one the program declares, Option for the predeclared __Option.
func typeName(name string) string {
	return strings.TrimPrefix(name, "__")
}

// goTypeName is the Go name of a type or variant: the name a program writes
// it with, renamed as goIdent renames a function when Go or the package
// itself already has it. A record rt would otherwise take the name of the
// runtime the package imports as rt, and one named int64 the Go type its
// fields are written with. One of an imported file has the path of the file
// before its own (MoneyPrice for money.Price), so that it is the same whatever
// else is declared or imported.
func (x *exporter) goTypeName(name string) string {
	if label, own, ok := strings.Cut(name, dialect.LabelSep); ok {
		return goIdent(x.typePrefixes[label] + own)
	}
	return goIdent(typeName(name))
}

// typePrefixes is, by the label of each file of prog, what the Go names of its
// types start with: nothing for file itself, and the path from it for one it
// imports, BillingMoney for billing/money and UpMoney for ../money.
func typePrefixes(prog *ast.Program, file string) map[string]string {
	out, taken := map[string]string{}, map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(prog.Labels)) {
		label := prog.Labels[name]
		if name == file {
			out[label] = ""
			continue
		}
		rel, err := filepath.Rel(filepath.Dir(filepath.FromSlash(file)), filepath.FromSlash(name))
		if err != nil {
			rel = name
		}
		var b strings.Builder
		for word := range strings.FieldsFuncSeq(strings.ReplaceAll(strings.TrimSuffix(rel, dialect.Whisker.Ext), "..", "up"), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			word, _ = exportedName(word)
			b.WriteString(word)
		}
		prefix := b.String()
		if _, ok := exportedName(prefix); !ok {
			prefix = "File" + prefix // Go exports no name that starts with 税
		}
		only := prefix
		for n := 2; taken[only]; n++ {
			only = fmt.Sprint(prefix, n) // billing/money and billingMoney
		}
		out[label], taken[only] = only, true
	}
	return out
}

// export writes the exported function for fn, or reports why it cannot be.
func (x *exporter) export(fn *ast.FuncStmt, ft types.FuncType) {
	at := fmt.Sprintf("%s: error: Cannot export %s to Go", fn.Pos(), fn.Name)
	goName, ok := exportedName(dialect.Unqualified(fn.Name))
	if !ok {
		x.problem("%s: Go exports only a name that starts with an upper-case letter, and %s has none", at, fn.Name)
		return
	}
	if len(ft.Params) != len(fn.Params) {
		x.problem("%s: its type is not known", at)
		return
	}

	paramTypes := make([]string, len(fn.Params))
	ok = true
	for i, p := range fn.Params {
		gt, bad := x.goType(ft.Params[i], nil)
		if bad != nil {
			x.cannotHand(at, "its parameter "+p.Name, ft.Params[i], bad)
			ok = false
			continue
		}
		paramTypes[i] = gt
	}
	// A Result is not declared as the sum it is elsewhere: what Go gets is
	// its two arguments, and of a Result[Unit, E] only the error. A Unit
	// result is no result at all.
	result, isResult := resultOf(ft.Return)
	var gt string
	var bad types.Type
	switch {
	case isResult:
		var value string
		value, bad = x.goType(result.Args[0], nil)
		if bad == nil {
			_, bad = x.goType(result.Args[1], nil)
		}
		gt = fmt.Sprintf("(%s, error)", value)
		if isUnit(result.Args[0]) {
			gt = "error"
		}
	case isUnit(ft.Return):
	default:
		gt, bad = x.goType(ft.Return, nil)
	}
	if bad != nil {
		x.cannotHand(at, "its result", ft.Return, bad)
		ok = false
	}
	results := gt
	if !ok || !x.claim(goName, "fn "+fn.Name) {
		return
	}
	// The types are declared by now, so the names they take are claimed.
	names := x.paramNames(fn)
	params := make([]string, len(fn.Params))
	for i := range fn.Params {
		params[i] = names[i] + " " + paramTypes[i]
	}

	var b strings.Builder
	fmt.Fprintf(&b, "// %s is %s of %s.\n", goName, dialect.Unqualified(fn.Name), x.opts.From)
	if hasContract(fn) {
		b.WriteString("//\n// It checks, on every call, that\n//\n")
		for _, e := range fn.Requires {
			fmt.Fprintf(&b, "//\trequires %s\n", x.said(ast.ExprStringSpelled(e)))
		}
		for _, e := range fn.Ensures {
			fmt.Fprintf(&b, "//\tensures %s\n", x.said(ast.ExprStringSpelled(e)))
		}
		b.WriteString("//\n// and panics with a *rt.Defect when a clause does not hold.\n")
	}
	if results != "" {
		results = " " + results
	}
	fmt.Fprintf(&b, "func %s(%s)%s {\n", goName, strings.Join(params, ", "), results)
	b.WriteString(x.body(fn, ft, names, result, isResult))
	b.WriteString("}")
	x.wrappers = append(x.wrappers, b.String())
}

// paramNames are the names an exported function's parameters go by in Go:
// their own, but for one that has a name the package gives to something else.
// The exported function calls the Whisker function by its name, and writes
// the types it converts to (var __zero order) by theirs, so a parameter named
// as the function or as a type the package declares (type order, or type rt,
// which is rt_kw_rt as the parameter rt is) would hide it.
func (x *exporter) paramNames(fn *ast.FuncStmt) []string {
	names := make([]string, len(fn.Params))
	for i, p := range fn.Params {
		names[i] = goIdent(p.Name)
		if _, taken := x.claims[names[i]]; taken || names[i] == goIdent(fn.Name) {
			names[i] = fmt.Sprintf("__p%d", i)
		}
	}
	return names
}

// body is what an exported function does: note the line of Go that called it,
// convert what Go hands in, call the Whisker function, and convert what it
// answers.
func (x *exporter) body(fn *ast.FuncStmt, ft types.FuncType, names []string, result types.SumType, isResult bool) string {
	native := x.g.isFullyTypedFunc(fn)
	args := make([]string, len(fn.Params))
	for i := range fn.Params {
		args[i] = names[i]
		if !native {
			args[i] = x.toWhisker(ft.Params[i], args[i])
		}
	}
	var b strings.Builder
	// The position is the Go caller's until the Whisker function runs, so
	// that a defect raised converting an argument, or a broken requires,
	// names the line of Go that made the call.
	b.WriteString("\trt.EnterFromGo()\n")
	call := fmt.Sprintf("%s(%s)", goIdent(fn.Name), strings.Join(args, ", "))
	switch {
	case native:
		fmt.Fprintf(&b, "\treturn %s\n", call)
	case isResult:
		if !x.errorType {
			x.errorType = true
			x.claim("Error", "the error type of a Result")
		}
		errType, _ := x.goType(result.Args[1], nil)
		fmt.Fprintf(&b, "\t__r := %s\n", call)
		b.WriteString("\tif rt.IsErr(__r) {\n")
		b.WriteString("\t\t__e := rt.TryError(__r)\n")
		failed := fmt.Sprintf("&Error[%s]{Value: %s, text: __e.String()}", errType, x.toGo(result.Args[1], "__e"))
		if isUnit(result.Args[0]) {
			fmt.Fprintf(&b, "\t\treturn %s\n\t}\n\treturn nil\n", failed)
			break
		}
		value, _ := x.goType(result.Args[0], nil)
		fmt.Fprintf(&b, "\t\tvar __zero %s\n", value)
		fmt.Fprintf(&b, "\t\treturn __zero, %s\n", failed)
		b.WriteString("\t}\n")
		fmt.Fprintf(&b, "\treturn %s, nil\n", x.toGo(result.Args[0], "rt.TryValue(__r)"))
	case isUnit(ft.Return):
		fmt.Fprintf(&b, "\t%s\n", call)
	default:
		fmt.Fprintf(&b, "\treturn %s\n", x.toGo(ft.Return, call))
	}
	return b.String()
}

// isUnit reports whether t is Unit, which an exported function's result
// leaves out, as Go writes a function with nothing to give.
func isUnit(t types.Type) bool {
	_, ok := types.Unwrap(t).(types.UnitType)
	return ok
}

// resultOf reads t as the predeclared Result, with both of its arguments.
func resultOf(t types.Type) (types.SumType, bool) {
	s, ok := types.Unwrap(t).(types.SumType)
	return s, ok && s.Name == "__Result" && len(s.Args) == 2
}

// cannotHand reports a parameter or result whose type, or a part of it, the
// bridge cannot hand to Go.
func (x *exporter) cannotHand(at, where string, whole, bad types.Type) {
	if types.Spell(whole) == types.Spell(bad) {
		x.problem("%s: %s is %s, which Go cannot be handed", at, where, types.Spell(whole))
		return
	}
	x.problem("%s: %s is %s, and Go cannot be handed %s", at, where, types.Spell(whole), types.Spell(bad))
}

// goType is the Go type a Whisker type is handed to Go as, declaring the
// types it needs. vars names the type parameters of the declaration being
// written, by ID. bad is the part of t the bridge cannot hand to Go, if any.
func (x *exporter) goType(t types.Type, vars map[int]string) (gt string, bad types.Type) {
	switch t := types.Unwrap(t).(type) {
	case types.IntType:
		return "int64", nil
	case types.UIntType:
		return "uint64", nil
	case types.FloatType:
		return "float64", nil
	case types.StringType:
		return "string", nil
	case types.BoolType:
		return "bool", nil
	case types.RuneType:
		return "rune", nil
	case types.UnitType:
		return "struct{}", nil
	case types.ListType:
		elem, bad := x.goType(t.Elem, vars)
		return "[]" + elem, bad
	case types.MapType:
		val, bad := x.goType(t.Val, vars)
		return "map[string]" + val, bad
	case types.TupleType:
		if len(t.Elems) > maxTuple {
			return "", t
		}
		elems, bad := x.goTypes(t.Elems, vars)
		if bad != nil {
			return "", bad
		}
		if !x.tuples[len(t.Elems)] {
			x.tuples[len(t.Elems)] = true
			x.claim(fmt.Sprintf("Tuple%d", len(t.Elems)), fmt.Sprintf("the tuple of %d", len(t.Elems)))
		}
		return fmt.Sprintf("Tuple%d[%s]", len(t.Elems), strings.Join(elems, ", ")), nil
	case types.TypeVar:
		if name, ok := vars[t.ID]; ok {
			return name, nil
		}
		return "", t
	case types.StructType:
		if _, variant := x.g.typeInfo.VariantSum[t.Name]; variant {
			return "", t
		}
		if bad := x.declareRecord(t.Name); bad != nil {
			return "", bad
		}
		return x.instance(x.goTypeName(t.Name), t.Args, vars)
	case types.SumType:
		if bad := x.declareSum(t.Name); bad != nil {
			return "", bad
		}
		return x.instance(x.goTypeName(t.Name), t.Args, vars)
	case types.NewType:
		if bad := x.declareNewType(t.Name); bad != nil {
			return "", bad
		}
		return x.goTypeName(t.Name), nil
	}
	return "", t
}

func (x *exporter) goTypes(ts []types.Type, vars map[int]string) ([]string, types.Type) {
	out := make([]string, len(ts))
	for i, t := range ts {
		gt, bad := x.goType(t, vars)
		if bad != nil {
			return nil, bad
		}
		out[i] = gt
	}
	return out, nil
}

// instance writes a declared type with its type arguments.
func (x *exporter) instance(name string, args []types.Type, vars map[int]string) (string, types.Type) {
	if len(args) == 0 {
		return name, nil
	}
	gargs, bad := x.goTypes(args, vars)
	if bad != nil {
		return "", bad
	}
	return name + "[" + strings.Join(gargs, ", ") + "]", nil
}

// typeParams writes a declaration's type parameters as Go does, [A any, B
// any], with the names they go by in it; both are empty for a type that has
// none. A name Go predeclares is renamed as goIdent renames it, so that a
// parameter any is not its own constraint, nor one named int64 the type of a
// field that is an Int.
func typeParams(params []types.TypeVar) (decl, use string, vars map[int]string) {
	if len(params) == 0 {
		return "", "", nil
	}
	vars = make(map[int]string, len(params))
	decls := make([]string, len(params))
	uses := make([]string, len(params))
	for i, p := range params {
		// A fresh name, as the generator's temporaries are: the program's own
		// (any, int64, Tuple2) could hide a Go type or one the package
		// declares, and a field written with it would mean the parameter.
		name := fmt.Sprintf("__T%d", i+1)
		vars[p.ID] = name
		decls[i] = name + " any"
		uses[i] = name
	}
	return "[" + strings.Join(decls, ", ") + "]", "[" + strings.Join(uses, ", ") + "]", vars
}

// fieldList writes the fields of a record or a variant as Go struct fields,
// upper-cased so that another package can read them.
func (x *exporter) fieldList(owner string, fields []types.StructFieldType, vars map[int]string) (string, types.Type) {
	var b strings.Builder
	seen := make(map[string]string, len(fields))
	for _, f := range fields {
		gt, bad := x.goType(f.Type, vars)
		if bad != nil {
			return "", bad
		}
		name, ok := exportedName(f.Name)
		if !ok {
			x.problem("error: Cannot export %s to Go: Go exports only a field whose name starts with an upper-case letter, and %s has none", owner, f.Name)
			continue
		}
		if had, dup := seen[name]; dup {
			x.problem("error: Cannot export %s to Go: its fields %s and %s would both be %s", owner, had, f.Name, name)
			continue
		}
		seen[name] = f.Name
		fmt.Fprintf(&b, "\t%s %s\n", name, gt)
	}
	return b.String(), nil
}

// declareRecord declares the Go struct for a record the program declares.
func (x *exporter) declareRecord(name string) types.Type {
	if bad, ok := x.declared[name]; ok {
		return bad
	}
	x.declared[name] = nil
	decl := x.g.typeInfo.StructTypes[name]
	goName := x.goTypeName(name)
	tdecl, _, vars := typeParams(decl.Params)
	fields, bad := x.fieldList(name, decl.Fields, vars)
	if bad != nil {
		x.declared[name] = bad
		return bad
	}
	x.claim(goName, "type "+name)
	var checks strings.Builder
	if k := x.g.clauseTypes[name]; k != nil {
		checks.WriteString("//\n// A value handed to the package is checked, to\n//\n")
		for _, e := range k.Requires {
			fmt.Fprintf(&checks, "//\trequires %s\n", x.said(ast.ExprStringSpelled(e)))
		}
		checks.WriteString("//\n// and the call panics with a *rt.Defect when a clause does not hold.\n")
	}
	x.decls = append(x.decls, fmt.Sprintf("// %s is the record %s of %s.\n%stype %s%s struct {\n%s}",
		goName, x.said(name), x.opts.From, checks.String(), goName, tdecl, fields))
	return nil
}

// declareSum declares the Go interface for a sum type, with the struct of each
// of its variants. The interface's one method is unexported, so that only the
// variants are values of it.
func (x *exporter) declareSum(name string) types.Type {
	if bad, ok := x.declared[name]; ok {
		return bad
	}
	x.declared[name] = nil
	decl := x.g.typeInfo.SumTypes[name]
	goName := x.goTypeName(name)
	tdecl, tuse, vars := typeParams(decl.Params)
	marker := "is" + goName
	markerArgs := strings.Trim(tuse, "[]")

	var b strings.Builder
	fmt.Fprintf(&b, "// %s is the sum type %s of %s: one of", goName, x.said(typeName(name)), x.opts.From)
	for i, v := range decl.Variants {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(" " + x.goTypeName(v.Name))
	}
	fmt.Fprintf(&b, ".\ntype %s%s interface {\n\t%s(%s)\n}", goName, tdecl, marker, markerArgs)
	for _, v := range decl.Variants {
		vname := x.goTypeName(v.Name)
		fields, bad := x.fieldList(v.Name, v.Fields, vars)
		if bad != nil {
			x.declared[name] = bad
			return bad
		}
		x.claim(vname, "variant "+typeName(v.Name)+" of "+typeName(name))
		fmt.Fprintf(&b, "\n\n// %s is the variant %s of %s.\ntype %s%s struct {\n%s}", vname, x.said(typeName(v.Name)), goName, vname, tdecl, fields)
		fmt.Fprintf(&b, "\n\nfunc (%s%s) %s(%s) {}", vname, tuse, marker, markerArgs)
	}
	x.claim(goName, "type "+typeName(name))
	x.decls = append(x.decls, b.String())
	return nil
}

// declareNewType declares the Go named type for a new type.
func (x *exporter) declareNewType(name string) types.Type {
	if bad, ok := x.declared[name]; ok {
		return bad
	}
	x.declared[name] = nil
	under, bad := x.goType(x.g.typeInfo.NewTypes[name].Underlying, nil)
	if bad != nil {
		x.declared[name] = bad
		return bad
	}
	goName := x.goTypeName(name)
	x.claim(goName, "type "+name)
	x.decls = append(x.decls, fmt.Sprintf("// %s is the new type %s of %s.\ntype %s %s", goName, x.said(name), x.opts.From, goName, under))
	return nil
}

// fieldsOf is the fields of a record or a variant at the type arguments it is
// used with.
func fieldsOf(fields []types.StructFieldType, params []types.TypeVar, args []types.Type) []types.StructFieldType {
	if len(params) == 0 || len(params) != len(args) {
		return fields
	}
	m := make(map[int]types.Type, len(params))
	for i, p := range params {
		m[p.ID] = args[i]
	}
	out := make([]types.StructFieldType, len(fields))
	for i, f := range fields {
		out[i] = types.StructFieldType{Name: f.Name, Type: types.Subst(f.Type, m)}
	}
	return out
}

// toWhisker writes the conversion of expr, a Go value of the Go type t is
// handed as, to a Whisker value.
func (x *exporter) toWhisker(t types.Type, expr string) string {
	switch types.Unwrap(t).(type) {
	case types.IntType:
		return "rt.NewInt(" + expr + ")"
	case types.UIntType:
		return "rt.NewUInt(" + expr + ")"
	case types.FloatType:
		return "rt.NewFloat(" + expr + ")"
	case types.StringType:
		return "rt.NewString(" + expr + ")"
	case types.BoolType:
		return "rt.NewBool(" + expr + ")"
	case types.RuneType:
		return "rt.NewRune(" + expr + ")"
	case types.UnitType:
		return "rt.NewUnit()"
	}
	return x.helper("to", t) + "(" + expr + ")"
}

// toGo writes the conversion of expr, a Whisker value, to the Go value of type
// t.
func (x *exporter) toGo(t types.Type, expr string) string {
	switch types.Unwrap(t).(type) {
	case types.IntType:
		return "rt.AsInt(" + expr + ")"
	case types.UIntType:
		return "rt.AsUInt(" + expr + ")"
	case types.FloatType:
		return "rt.AsFloat(" + expr + ")"
	case types.StringType:
		return "rt.AsString(" + expr + ")"
	case types.BoolType:
		return "rt.AsBool(" + expr + ")"
	case types.RuneType:
		return "rt.AsRune(" + expr + ")"
	case types.UnitType:
		return "struct{}{}"
	}
	return x.helper("from", t) + "(" + expr + ")"
}

// helper is the name of the function that converts a value of a composite
// type one way, written the first time it is asked for. It is named before
// its body is written, so that a recursive type's conversion can call itself.
func (x *exporter) helper(dir string, t types.Type) string {
	gt, _ := x.goType(t, nil)
	key := dir + " " + gt
	if name, ok := x.helpers[key]; ok {
		return name
	}
	name := fmt.Sprintf("__toWhisker%d", len(x.helpers)+1)
	if dir == "from" {
		name = fmt.Sprintf("__toGo%d", len(x.helpers)+1)
	}
	x.helpers[key] = name
	var body string
	if dir == "to" {
		body = fmt.Sprintf("func %s(v %s) rt.Value {\n%s}", name, gt, x.toWhiskerBody(t))
	} else {
		body = fmt.Sprintf("func %s(v rt.Value) %s {\n%s}", name, gt, x.toGoBody(t, gt))
	}
	x.helperCode = append(x.helperCode, body)
	return name
}

// toWhiskerBody is the body of the function that converts v, a Go value, to a
// Whisker one.
func (x *exporter) toWhiskerBody(t types.Type) string {
	var b strings.Builder
	switch t := types.Unwrap(t).(type) {
	case types.ListType:
		b.WriteString("\titems := make([]rt.Value, len(v))\n")
		fmt.Fprintf(&b, "\t%s {\n\t\titems[i] = %s\n\t}\n", rangeOver("i", "v", t.Elem), x.toWhisker(t.Elem, "e"))
		b.WriteString("\treturn rt.NewList(items...)\n")
	case types.MapType:
		b.WriteString("\titems := make(map[string]rt.Value, len(v))\n")
		fmt.Fprintf(&b, "\t%s {\n\t\titems[k] = %s\n\t}\n", rangeOver("k", "v", t.Val), x.toWhisker(t.Val, "e"))
		b.WriteString("\treturn rt.NewMap(items)\n")
	case types.TupleType:
		elems := make([]string, len(t.Elems))
		for i, e := range t.Elems {
			elems[i] = x.toWhisker(e, fmt.Sprintf("v.V%d", i))
		}
		fmt.Fprintf(&b, "\treturn rt.NewTuple(%s)\n", strings.Join(elems, ", "))
	case types.StructType:
		decl := x.g.typeInfo.StructTypes[t.Name]
		names, vals := x.fieldConversions(fieldsOf(decl.Fields, decl.Params, t.Args), "v.")
		made := fmt.Sprintf("rt.NewStruct(%q, []string{%s}%s)", t.Name, names, vals)
		// What Go hands in is a value made here, so it is checked here: a
		// clause that does not hold panics as a broken requires of the
		// function would, at the line of Go that made the call.
		fmt.Fprintf(&b, "\treturn %s\n", x.g.checked(t.Name, made))
	case types.NewType:
		under, _ := x.goType(t.Underlying, nil)
		fmt.Fprintf(&b, "\treturn rt.NewStruct(%q, []string{\"value\"}, %s)\n", t.Name, x.toWhisker(t.Underlying, under+"(v)"))
	case types.SumType:
		decl := x.g.typeInfo.SumTypes[t.Name]
		self := x.helper("to", t)
		b.WriteString("\tswitch v := v.(type) {\n")
		for _, variant := range decl.Variants {
			vt, _ := x.instance(x.goTypeName(variant.Name), t.Args, nil)
			names, vals := x.fieldConversions(fieldsOf(variant.Fields, decl.Params, t.Args), "v.")
			fmt.Fprintf(&b, "\tcase %s:\n\t\treturn rt.NewVariant(%q, %q, []string{%s}%s)\n", vt, t.Name, variant.Name, names, vals)
			fmt.Fprintf(&b, "\tcase *%s:\n\t\tif v != nil {\n\t\t\treturn %s(*v)\n\t\t}\n", vt, self)
		}
		b.WriteString("\t}\n")
		fmt.Fprintf(&b, "\treturn rt.Defectf(\"error: %s was given %%T, which is none of its variants\", v)\n", types.Spell(t))
	}
	return b.String()
}

// rangeOver writes the head of a loop over coll, by key and as e, an element
// of type elem: an element that is a Unit is converted without being read,
// so the loop takes only the key.
func rangeOver(key, coll string, elem types.Type) string {
	if isUnit(elem) {
		return fmt.Sprintf("for %s := range %s", key, coll)
	}
	return fmt.Sprintf("for %s, e := range %s", key, coll)
}

// fieldConversions writes the names of fields, quoted, and their values read
// from a Go struct as Whisker values, each after a comma.
func (x *exporter) fieldConversions(fields []types.StructFieldType, recv string) (names, vals string) {
	quoted := make([]string, len(fields))
	var b strings.Builder
	for i, f := range fields {
		quoted[i] = fmt.Sprintf("%q", f.Name)
		goName, _ := exportedName(f.Name)
		b.WriteString(", " + x.toWhisker(f.Type, recv+goName))
	}
	return strings.Join(quoted, ", "), b.String()
}

// toGoBody is the body of the function that converts v, a Whisker value, to
// the Go value of type gt.
func (x *exporter) toGoBody(t types.Type, gt string) string {
	x.mismatch = true
	var b strings.Builder
	expect := func(goType, what string) {
		fmt.Fprintf(&b, "\tw, ok := v.(%s)\n\tif !ok {\n\t\tpanic(__mismatch(%q, v))\n\t}\n", goType, what)
	}
	switch t := types.Unwrap(t).(type) {
	case types.ListType:
		expect("*rt.List", types.Spell(t))
		fmt.Fprintf(&b, "\tout := make(%s, len(w.Items))\n", gt)
		fmt.Fprintf(&b, "\t%s {\n\t\tout[i] = %s\n\t}\n\treturn out\n", rangeOver("i", "w.Items", t.Elem), x.toGo(t.Elem, "e"))
	case types.MapType:
		expect("*rt.Map", types.Spell(t))
		fmt.Fprintf(&b, "\tout := make(%s, w.Len())\n", gt)
		fmt.Fprintf(&b, "\t%s {\n\t\tout[k] = %s\n\t}\n\treturn out\n", rangeOver("k", "w.All()", t.Val), x.toGo(t.Val, "e"))
	case types.TupleType:
		expect("*rt.Tuple", types.Spell(t))
		fmt.Fprintf(&b, "\tif len(w.Elems) != %d {\n\t\tpanic(__mismatch(%q, v))\n\t}\n", len(t.Elems), types.Spell(t))
		elems := make([]string, len(t.Elems))
		for i, e := range t.Elems {
			elems[i] = fmt.Sprintf("V%d: %s", i, x.toGo(e, fmt.Sprintf("w.Elems[%d]", i)))
		}
		fmt.Fprintf(&b, "\treturn %s{%s}\n", gt, strings.Join(elems, ", "))
	case types.StructType:
		expect("*rt.Struct", types.Spell(t))
		decl := x.g.typeInfo.StructTypes[t.Name]
		fields := x.fieldValues(fieldsOf(decl.Fields, decl.Params, t.Args))
		if !strings.Contains(fields, "w.") {
			// Every field is a Unit, which is struct{} whatever w holds.
			b.WriteString("\t_ = w\n")
		}
		fmt.Fprintf(&b, "\treturn %s{%s}\n", gt, fields)
	case types.NewType:
		expect("*rt.Struct", types.Spell(t))
		under := x.toGo(t.Underlying, `w.Fields["value"]`)
		if !strings.Contains(under, "w.") {
			// A new type over Unit is struct{} whatever w holds.
			b.WriteString("\t_ = w\n")
		}
		fmt.Fprintf(&b, "\treturn %s(%s)\n", gt, under)
	case types.SumType:
		expect("*rt.Struct", types.Spell(t))
		decl := x.g.typeInfo.SumTypes[t.Name]
		b.WriteString("\tswitch w.TypeName {\n")
		for _, variant := range decl.Variants {
			vt, _ := x.instance(x.goTypeName(variant.Name), t.Args, nil)
			fmt.Fprintf(&b, "\tcase %q:\n\t\treturn %s{%s}\n", variant.Name, vt, x.fieldValues(fieldsOf(variant.Fields, decl.Params, t.Args)))
		}
		fmt.Fprintf(&b, "\t}\n\tpanic(__mismatch(%q, v))\n", types.Spell(t))
	}
	return b.String()
}

// fieldValues writes the fields of a Go struct literal from the fields of w, a
// Whisker struct.
func (x *exporter) fieldValues(fields []types.StructFieldType) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		goName, _ := exportedName(f.Name)
		parts[i] = fmt.Sprintf("%s: %s", goName, x.toGo(f.Type, fmt.Sprintf("w.Fields[%q]", f.Name)))
	}
	return strings.Join(parts, ", ")
}

// emit writes the package: the program's own code, then the types, the
// conversions and the exported functions.
func (x *exporter) emit() string {
	g := x.g
	tool := dialect.Whisker.Name
	var body strings.Builder
	body.WriteString(g.genGlobalDecls())
	g.writeModelDecls(&body)
	for _, fn := range g.funcs {
		body.WriteString(fn)
		body.WriteString("\n\n")
	}
	if len(g.topLevel) > 0 {
		body.WriteString("// init runs the bindings of the top level of the file, in order.\nfunc init() {\n")
		for _, line := range g.topLevel {
			body.WriteString("\t" + line + "\n")
		}
		body.WriteString("}\n\n")
	}
	if x.errorType {
		body.WriteString(errorTypeDecl)
	}
	tuples := make([]int, 0, len(x.tuples))
	for n := range x.tuples {
		tuples = append(tuples, n)
	}
	sort.Ints(tuples)
	for _, n := range tuples {
		body.WriteString(tupleDecl(n))
	}
	for _, d := range x.decls {
		body.WriteString(d + "\n\n")
	}
	for _, w := range x.wrappers {
		body.WriteString(w + "\n\n")
	}
	if x.mismatch {
		body.WriteString("func __mismatch(want string, v rt.Value) rt.Value {\n" +
			"\treturn rt.Defectf(\"error: a Go function of this package expected %s from Whisker, got %s\", want, v.Type())\n}\n\n")
	}
	for _, h := range x.helperCode {
		body.WriteString(h + "\n\n")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "// Code generated by %s export go from %s. DO NOT EDIT.\n\n", tool, x.opts.From)
	fmt.Fprintf(&b, "// Package %s is %s written as Go by %s export go. Each pure\n", x.opts.Name, x.opts.From, tool)
	b.WriteString("// function of the file is exported under its name with the first letter\n// upper-cased.\n")
	if x.opts.Requirement != "" {
		fmt.Fprintf(&b, "//\n// It imports the runtime of %s: require %s.\n", tool, x.opts.Requirement)
	}
	fmt.Fprintf(&b, "package %s\n\n", x.opts.Name)
	src := body.String()
	b.WriteString("import (\n")
	if x.errorType {
		b.WriteString("\t\"fmt\"\n")
	}
	if strings.Contains(src, "rt.") {
		b.WriteString("\trt \"github.com/135yshr/whisker/runtime/rt\"\n")
	}
	for _, name := range g.usedImports() {
		fmt.Fprintf(&b, "\trt_%s \"%s\"\n", name, g.imports[name])
	}
	b.WriteString(")\n")
	g.writeGoImports(&b)
	g.writeModelImports(&b)
	b.WriteString("\n")
	b.WriteString(src)
	return b.String()
}

// errorTypeDecl is the error an exported function that returns a Result gives
// for an Err: errors.As finds the E in it, by *Error[E], or by its own type
// when that is an interface.
const errorTypeDecl = `// Error is the error of an exported function whose Whisker result is a
// Result[T, E] that is an Err: Value is the E it holds. errors.As gives it
// back as an *Error[E]; when E is a sum type, an interface, also given a
// pointer to an E, as the E.
type Error[E any] struct {
	Value E
	text  string
}

// Error is the error as the Whisker program writes it.
func (e *Error[E]) Error() string {
	if e.text != "" {
		return e.text
	}
	return fmt.Sprint(e.Value)
}

// As sets target, a *E, to the E the error holds.
func (e *Error[E]) As(target any) bool {
	p, ok := target.(*E)
	if ok {
		*p = e.Value
	}
	return ok
}

`

// tupleDecl declares the Go struct a tuple of n elements is handed as.
func tupleDecl(n int) string {
	params := make([]string, n)
	fields := make([]string, n)
	for i := range n {
		params[i] = fmt.Sprintf("T%d any", i)
		fields[i] = fmt.Sprintf("\tV%d T%d\n", i, i)
	}
	return fmt.Sprintf("// Tuple%d is a tuple of %d values, in order.\ntype Tuple%d[%s] struct {\n%s}\n\n",
		n, n, n, strings.Join(params, ", "), strings.Join(fields, ""))
}
