package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/prelude"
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
}

// genTypeName names the generator of a type, as rttesting.GenFor reads it, and
// records the declared types it reaches for the program to describe. When the
// type cannot be generated, culprit is the part of it that cannot be, written
// as the program writes it.
func (g *Generator) genTypeName(texpr ast.TypeExpr) (name, culprit string) {
	n := &typeNamer{g: g, pending: map[string]*genDecl{}}
	name, culprit = n.name(texpr, nil)
	if culprit != "" {
		return "", culprit
	}
	if g.genDeclared == nil {
		g.genDeclared = map[string]bool{}
	}
	for _, d := range n.order {
		if !g.genDeclared[d.name] {
			g.genDeclared[d.name] = true
			g.genDecls = append(g.genDecls, d)
		}
	}
	return name, ""
}

// cannotGenerate says which type cannot be generated: texpr as written, and
// the part of it that cannot be when that is another.
func cannotGenerate(texpr ast.TypeExpr, culprit string) string {
	what := typeWord(texpr)
	if culprit != what {
		what += ", which holds " + culprit
	}
	return what
}

// name names the generator of texpr, with env giving the generator's name of
// each type parameter in scope.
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
			break
		}
		if param, ok := env[t.Name]; ok && len(t.Args) == 0 {
			return param, ""
		}
		if decl := n.g.typeDeclNamed(t.Name); decl != nil {
			return n.declared(t, decl, env)
		}
	}
	return "", typeWord(texpr)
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
		return n.name(a.Original, inner)
	}
	name = t.Name
	if len(args) > 0 {
		name += "[" + strings.Join(args, ", ") + "]"
	}
	if n.g.genDeclared[name] || n.pending[name] != nil {
		return name, ""
	}
	gd := &genDecl{name: name}
	n.pending[name] = gd
	n.order = append(n.order, gd)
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
		b.WriteString("},\n")
	}
	b.WriteString("\t)")
	return b.String()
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
