package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/prelude"
	"github.com/135yshr/whisker/pkg/types"
	rttesting "github.com/135yshr/whisker/runtime/testing"
)

// genDecl is a type the program declares, described to runtime/testing so that
// values of it can be generated (rttesting.TypeDecl): the runtime knows no
// program's types. A generic type is described once at each list of arguments
// it is used with, so the runtime never substitutes one.
type genDecl struct {
	// name is how a generator's type name refers to it, "Pair[int, string]".
	name string
	// typ is the name its values carry, "Pair".
	typ string
	// fields are a record's, or a new type's one field, value.
	fields []genField
	// variants are a sum's; nil for a record.
	variants []genVariant
	// check is the Go function that checks a record's requires clauses, "" for
	// a type with none.
	check string
	// goRef is how the generated Go writes a struct of the Go package imported
	// as goPkg, "" for a type of the program's: it has none of the rest.
	goRef, goPkg string
}

type genField struct {
	name string
	typ  string
}

type genVariant struct {
	name   string
	fields []genField
}

// typeNamer names the generators of types, collecting the declared types they
// reach. Nothing it collects is kept until the whole type can be generated.
type typeNamer struct {
	g       *Generator
	pending map[string]*genDecl
	order   []*genDecl
	// expanding holds, for each declared type whose fields are being named,
	// the names it is being described at, the outermost first.
	expanding map[ast.Stmt][]string
	// aliases are the aliases being expanded since the fields of the last
	// declared type were entered: one met again among them holds itself.
	aliases map[*ast.AliasStmt]bool
	// done are the declared types whose fields have all been named, in the
	// order they were finished: a type comes after those it holds.
	done []doneType
}

// doneType is a declared type the naming finished: its generator's name, and
// the type as the program writes it.
type doneType struct {
	name, word string
}

// genTypeName names the generator of a type, as rttesting.GenFor reads it, and
// records the declared types it reaches for the program to describe. When the
// type cannot be generated, culprit is the part of it that cannot be, written
// as the program writes it. typeParams are those of the function the type is
// written in: each is a type of no known kind, whatever the program declares
// under the same name.
func (g *Generator) genTypeName(texpr ast.TypeExpr, typeParams []ast.TypeParam) (name, culprit string) {
	n := &typeNamer{
		g:         g,
		pending:   map[string]*genDecl{},
		expanding: map[ast.Stmt][]string{},
		aliases:   map[*ast.AliasStmt]bool{},
	}
	env := make(map[string]string, len(typeParams))
	for _, p := range typeParams {
		env[p.Name] = ""
	}
	name, culprit = n.name(texpr, env)
	if culprit != "" {
		return "", culprit
	}
	if decls := n.typeDecls(); !rttesting.CanGenerate(decls, name) {
		return "", n.noEnd(texpr, decls)
	}
	if g.genDeclared == nil {
		g.genDeclared = map[string]bool{}
	}
	for _, d := range n.order {
		if !g.genDeclared[d.name] {
			g.genDeclared[d.name] = true
			g.genDecls = append(g.genDecls, d)
			if d.goRef != "" { // declareCall names it, once the imports are written
				g.markPackageUsed(d.goPkg)
			}
		}
	}
	return name, ""
}

// typeDecls are the declared types the naming reached, as runtime/testing
// takes them.
func (n *typeNamer) typeDecls() []rttesting.TypeDecl {
	decls := make([]rttesting.TypeDecl, 0, len(n.order))
	for _, d := range n.order {
		decls = append(decls, d.typeDecl())
	}
	return decls
}

// noEnd names the part of texpr that has no value that ends, the first type
// the naming finished that cannot be generated: one finished before those
// that hold it.
func (n *typeNamer) noEnd(texpr ast.TypeExpr, decls []rttesting.TypeDecl) string {
	const why = ", a type with no value that ends"
	for _, d := range n.done {
		if !rttesting.CanGenerate(decls, d.name) {
			return d.word + why
		}
	}
	return typeWord(texpr) + why
}

// cannotGenerate says which type cannot be generated: texpr as written, and
// the part of it that cannot be when that is another. A culprit that begins
// with texpr is texpr itself, saying why.
func cannotGenerate(texpr ast.TypeExpr, culprit string) string {
	what := typeWord(texpr)
	if culprit == what || strings.HasPrefix(culprit, what+", ") {
		return culprit
	}
	return what + ", which holds " + culprit
}

// name names the generator of texpr, with env giving the generator's name of
// each type parameter in scope, "" for one that has none.
func (n *typeNamer) name(texpr ast.TypeExpr, env map[string]string) (name, culprit string) {
	switch t := texpr.(type) {
	case *ast.BasicType:
		switch t.Name {
		case "int", "uint", "rune", "float", "string", "bool", "unit":
			return t.Name, ""
		case "List":
			if len(t.Args) != 1 {
				return "list", ""
			}
			elem, why := n.name(t.Args[0], env)
			if why != "" {
				return "", why
			}
			return "list[" + elem + "]", ""
		case "Dict":
			if len(t.Args) != 1 {
				// A bare Dict holds values of no known type.
				return "", typeWord(t)
			}
			elem, why := n.name(t.Args[0], env)
			if why != "" {
				return "", why
			}
			return "dict[" + elem + "]", ""
		}
	case *ast.TupleTypeExpr:
		elems, why := n.names(t.Elems, env)
		if why != "" {
			return "", why
		}
		return "(" + strings.Join(elems, ", ") + ")", ""
	case *ast.NamedType:
		if t.Pkg != "" {
			if goPkg, isGo := n.g.resolveGoImport(t.Pkg); isGo && n.g.goStructs && len(t.Args) == 0 {
				goName := n.g.goTypeName(goPkg, t.Name)
				if goName == "" {
					break
				}
				name := "go:" + typeWord(t)
				if n.pending[name] == nil {
					n.pending[name] = &genDecl{name: name, goRef: fmt.Sprintf("go_%s.%s", goPkg, goName), goPkg: goPkg}
					n.order = append(n.order, n.pending[name])
				}
				return name, ""
			}
			break
		}
		if param, ok := env[t.Name]; ok && len(t.Args) == 0 {
			if param == "" {
				return "", typeWord(t)
			}
			return param, ""
		}
		if decl := n.g.typeDeclNamed(t.Name); decl != nil {
			return n.declared(t, decl, env)
		}
	}
	return "", typeWord(texpr)
}

// goTypeName is the name Go gives the type written of the package imported as
// pkg, or "" for one that a value alone cannot be made of: a generic type.
func (g *Generator) goTypeName(pkg, written string) string {
	if g.typeInfo == nil || g.typeInfo.GoPackages == nil {
		return ""
	}
	m, err := g.typeInfo.GoPackages.Member(g.goImports[pkg], written)
	if err != nil || m.Kind != types.GoTypeMember {
		return ""
	}
	if gt, ok := m.Type.(types.GoType); !ok || gt.Pkg == "" {
		return ""
	}
	return m.Name
}

func (n *typeNamer) names(texprs []ast.TypeExpr, env map[string]string) (names []string, culprit string) {
	for _, te := range texprs {
		one, why := n.name(te, env)
		if why != "" {
			return nil, why
		}
		names = append(names, one)
	}
	return names, ""
}

// declared names the generator of t, a use of the declared type decl, and
// describes the type at the arguments t gives it.
func (n *typeNamer) declared(t *ast.NamedType, decl ast.Stmt, env map[string]string) (name, culprit string) {
	args, why := n.names(t.Args, env)
	if why != "" {
		return "", why
	}
	var params []ast.TypeParam
	switch d := decl.(type) {
	case *ast.AliasStmt:
		params = d.TypeParams
	case *ast.StructStmt:
		params = d.TypeParams
	}
	if len(args) != len(params) {
		// A generic type written bare has arguments of no known type.
		return "", typeWord(t)
	}
	inner := make(map[string]string, len(params))
	for i, p := range params {
		inner[p.Name] = args[i]
	}
	if a, ok := decl.(*ast.AliasStmt); ok {
		return n.alias(t, a, inner)
	}
	name = t.Name
	if len(args) > 0 {
		name += "[" + strings.Join(args, ", ") + "]"
	}
	// A type described for an earlier parameter is walked again all the same,
	// so that what this one reaches through it is judged as it would be were
	// it named first.
	if n.pending[name] != nil {
		return name, ""
	}
	// A type met inside its own fields at larger arguments is taken to grow
	// without end, Nest[Int] holding Nest[List[Int]] and so on: there would
	// be no last type to describe.
	for _, outer := range n.expanding[decl] {
		if len(outer) < len(name) {
			return "", typeWord(t) + ", a use of " + prelude.Shared(t.Name) + " inside itself at larger arguments"
		}
	}
	gd := &genDecl{name: name}
	n.pending[name] = gd
	n.order = append(n.order, gd)
	n.expanding[decl] = append(n.expanding[decl], name)
	aliases := n.aliases
	n.aliases = map[*ast.AliasStmt]bool{}
	defer func() {
		n.expanding[decl] = n.expanding[decl][:len(n.expanding[decl])-1]
		n.aliases = aliases
		n.done = append(n.done, doneType{gd.name, typeWord(t)})
	}()
	switch d := decl.(type) {
	case *ast.NewTypeStmt:
		gd.typ = d.Name
		wrapped, bad := n.name(d.Wrapped, inner)
		if bad != "" {
			return "", bad
		}
		gd.fields = []genField{{name: "value", typ: wrapped}}
	case *ast.StructStmt:
		gd.typ = d.Name
		if !d.IsSum() {
			if n.g.hasClauses(d.Name) {
				gd.check = checkName(d.Name)
			}
			var bad string
			if gd.fields, bad = n.fields(d.Fields, "", inner); bad != "" {
				return "", bad
			}
			break
		}
		gd.variants = []genVariant{}
		for _, v := range d.Variants {
			fields, bad := n.fields(v.Fields, v.Name, inner)
			if bad != "" {
				return "", bad
			}
			gd.variants = append(gd.variants, genVariant{name: v.Name, fields: fields})
		}
	}
	return name, ""
}

// alias names the generator of t, a use of the alias a, as that of the type it
// stands for, with env giving the alias's type parameters. An alias names no
// type of its own to stop at, so one met again before the fields of a declared
// type are entered never ends.
func (n *typeNamer) alias(t *ast.NamedType, a *ast.AliasStmt, env map[string]string) (name, culprit string) {
	if n.aliases[a] {
		return "", typeWord(t) + ", an alias that holds itself"
	}
	n.aliases[a] = true
	name, culprit = n.name(a.Original, env)
	n.aliases[a] = false
	return name, culprit
}

// fields names the generators of the fields of a record, or of the variant
// named variant.
func (n *typeNamer) fields(fields []ast.StructField, variant string, env map[string]string) (out []genField, whyNot string) {
	out = make([]genField, len(fields))
	for i, f := range fields {
		if f.TypeAnn == nil {
			return nil, fmt.Sprintf("%s of %s, a field with no type", f.Name, variant)
		}
		typ, why := n.name(f.TypeAnn, env)
		if why != "" {
			return nil, why
		}
		out[i] = genField{name: f.Name, typ: typ}
	}
	return out, ""
}

// typeDeclNamed is the declaration of the type the program, or the prelude,
// declares under name: a struct or sum, a new type or an alias. It is nil for
// a name nothing declares.
func (g *Generator) typeDeclNamed(name string) ast.Stmt {
	if d, ok := g.typeDecls[name]; ok {
		return d
	}
	if prelude.IsInternal(name) {
		// A program the checker has not seen has not had the prelude put
		// before it.
		p := &ast.Program{}
		prelude.Inject(p)
		for _, s := range p.Stmts {
			if k, ok := s.(*ast.StructStmt); ok && k.Name == name {
				return k
			}
		}
	}
	return nil
}

// declareCall is the call that describes the declared types the generators
// reach to runtime/testing, or "" when they reach none.
func (g *Generator) declareCall() string {
	if len(g.genDecls) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("rt_testing.Declare(\n")
	for _, d := range g.genDecls {
		if d.goRef != "" {
			fmt.Fprintf(&b, "\t\trt_testing.GoStruct[%s](%q),\n", d.goRef, d.name)
			continue
		}
		fmt.Fprintf(&b, "\t\trt_testing.TypeDecl{Name: %q, Type: %q", d.name, d.typ)
		if d.variants != nil {
			vs := make([]string, len(d.variants))
			for i, v := range d.variants {
				vs[i] = fmt.Sprintf("{Name: %q", v.name)
				if len(v.fields) > 0 {
					vs[i] += ", Fields: " + fieldsLit(v.fields)
				}
				vs[i] += "}"
			}
			b.WriteString(", Variants: []rt_testing.Variant{" + strings.Join(vs, ", ") + "}")
		} else {
			b.WriteString(", Fields: " + fieldsLit(d.fields))
		}
		if d.check != "" {
			fmt.Fprintf(&b, ", Check: func(v rt.Value) { %s(v) }", d.check)
		}
		b.WriteString("},\n")
	}
	b.WriteString("\t)")
	return b.String()
}

// typeDecl is d as runtime/testing takes it.
func (d *genDecl) typeDecl() rttesting.TypeDecl {
	td := rttesting.TypeDecl{Name: d.name, Type: d.typ, Fields: rtFields(d.fields)}
	if d.variants != nil {
		td.Variants = make([]rttesting.Variant, len(d.variants))
		for i, v := range d.variants {
			td.Variants[i] = rttesting.Variant{Name: v.name, Fields: rtFields(v.fields)}
		}
	}
	return td
}

func rtFields(fields []genField) []rttesting.Field {
	out := make([]rttesting.Field, len(fields))
	for i, f := range fields {
		out[i] = rttesting.Field{Name: f.name, Type: f.typ}
	}
	return out
}

func fieldsLit(fields []genField) string {
	fs := make([]string, len(fields))
	for i, f := range fields {
		fs[i] = fmt.Sprintf("{Name: %q, Type: %q}", f.name, f.typ)
	}
	return "[]rt_testing.Field{" + strings.Join(fs, ", ") + "}"
}

// typeWord writes a type as the program writes it: Int, List[Order],
// Option[Int], (Int, String), fn(Int) Int.
func typeWord(texpr ast.TypeExpr) string {
	switch t := texpr.(type) {
	case *ast.BasicType:
		return basicWord(t.Name) + typeArgsWord(t.Args)
	case *ast.NamedType:
		name := prelude.Shared(t.Name)
		if t.Pkg != "" {
			name = t.Pkg + "." + name
		}
		return name + typeArgsWord(t.Args)
	case *ast.TupleTypeExpr:
		return "(" + typeWords(t.Elems) + ")"
	case *ast.FuncTypeExpr:
		s := "fn(" + typeWords(t.Params) + ")"
		if t.Effect {
			s = "effect " + s
		}
		if t.Return != nil {
			s += " " + typeWord(t.Return)
		}
		return s
	}
	return "a type left unwritten"
}

func typeArgsWord(args []ast.TypeExpr) string {
	if len(args) == 0 {
		return ""
	}
	return "[" + typeWords(args) + "]"
}

func typeWords(texprs []ast.TypeExpr) string {
	ws := make([]string, len(texprs))
	for i, te := range texprs {
		ws[i] = typeWord(te)
	}
	return strings.Join(ws, ", ")
}
