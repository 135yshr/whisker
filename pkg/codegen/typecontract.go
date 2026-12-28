package codegen

import (
	"fmt"
	"strings"

	"github.com/135yshr/whisker/pkg/ast"
	"github.com/135yshr/whisker/pkg/dialect"
)

// A struct with requires clauses has one function that checks them on a value
// just made, and everything that makes one passes the value through it: a call
// of the constructor, the constructor handed on as a function, a record update,
// and in a package written for Go the conversion of a Go struct. A value read,
// matched or passed on is not checked again. A type with no clauses has none of
// this.

// checkName is the Go function that checks the clauses of the type called name.
// No name a program writes has an underscore, so it can take nothing's.
func checkName(name string) string {
	return "__check_" + strings.ReplaceAll(name, dialect.LabelSep, "__")
}

// updateCheck is the Go function a record update passes its value through, in a
// program that has a type with clauses: the type of the value is known for
// certain only when it runs.
const updateCheck = "__checkUpdate"

// hasClauses reports whether making a value of the struct called name checks
// anything.
func (g *Generator) hasClauses(name string) bool { return g.clauseTypes[name] != nil }

// genTypeChecks writes the check of every struct that has clauses.
func (g *Generator) genTypeChecks(prog *ast.Program) {
	var names []string
	for _, stmt := range prog.Stmts {
		if ks, ok := stmt.(*ast.StructStmt); ok && g.hasClauses(ks.Name) {
			g.funcs = append(g.funcs, g.genTypeCheck(ks))
			names = append(names, ks.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(__pos string, __v rt.Value) rt.Value {\n", updateCheck)
	b.WriteString("\tif __s, __ok := __v.(*rt.Struct); __ok {\n\t\tswitch __s.TypeName {\n")
	for _, name := range names {
		fmt.Fprintf(&b, "\t\tcase %q:\n\t\t\treturn %s(rt.Site[rt.Value](__pos, __v))\n", name, checkName(name))
	}
	b.WriteString("\t\t}\n\t}\n\treturn __v\n}")
	g.funcs = append(g.funcs, b.String())
}

// genTypeCheck writes the check of one struct: its fields bound under their
// names, and then the clauses, as the preconditions of a function are written.
func (g *Generator) genTypeCheck(ks *ast.StructStmt) string {
	fn := ks.ClauseFunc()
	names := make([]string, len(ks.Fields))
	for i, f := range ks.Fields {
		names[i] = f.Name
	}
	defer g.enterBoxedScope(names...)()
	var b strings.Builder
	fmt.Fprintf(&b, "func %s(__v rt.Value) rt.Value {\n", checkName(ks.Name))
	b.WriteString("\t__s, __ok := __v.(*rt.Struct)\n\tif !__ok {\n\t\treturn __v\n\t}\n\t_ = __s\n")
	for _, name := range names {
		fmt.Fprintf(&b, "\t%s := __s.Fields[%q]\n\t_ = %s\n", goIdent(name), name, goIdent(name))
	}
	b.WriteString(g.boxedRequires(fn))
	b.WriteString("\treturn __v\n}")
	return b.String()
}

// checked passes made, the Go code that makes a value of the struct called
// name, through the type's check when it has one.
func (g *Generator) checked(name, made string) string {
	if !g.hasClauses(name) {
		return made
	}
	return fmt.Sprintf("%s(%s)", checkName(name), made)
}

// genConstructCall writes a call of a struct's or a variant's constructor. A
// type with clauses notes where the call is written, once its arguments are
// worked out, as a call of a function with a precondition does.
func (g *Generator) genConstructCall(ident *ast.Ident, ks *ast.StructStmt, argStr string) string {
	made := g.genConstruct(ks, argStr)
	if !g.hasClauses(ks.Name) {
		return made
	}
	return g.checked(ks.Name, fmt.Sprintf("rt.Site[rt.Value](%q, %s)", ident.Pos().String(), made))
}

// genCtorValue answers a struct's or a new type's constructor named rather than
// called: the function that builds a value.
func (g *Generator) genCtorValue(name string) string {
	if _, ok := g.newTypeDefs[name]; ok {
		return fmt.Sprintf("rt.NewFuncWithArity(%q, 1, func(args ...rt.Value) rt.Value { return %s })",
			name, genNewType(name, "args..."))
	}
	ks := g.structDefs[name]
	return fmt.Sprintf("rt.NewFuncWithArity(%q, %d, func(args ...rt.Value) rt.Value { return %s })",
		name, len(ks.Fields), g.checked(name, g.genConstruct(ks, "args...")))
}

// genNewType writes the value of the new type called name that holds value.
func genNewType(name, value string) string {
	return fmt.Sprintf("rt.NewStruct(%q, []string{\"value\"}, %s)", name, value)
}

// isCtorRef reports whether an identifier names a struct's or a new type's
// constructor where it is written, as a value.
func (g *Generator) isCtorRef(e *ast.Ident) bool {
	if g.typeInfo == nil || !g.typeInfo.CtorRefs[e] {
		return false
	}
	if _, ok := g.newTypeDefs[e.Name]; ok {
		return true
	}
	_, ok := g.structDefs[e.Name]
	return ok
}
