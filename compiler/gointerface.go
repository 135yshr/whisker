package compiler

import (
	"errors"
	"fmt"
	gotypes "go/types"
	"hash/fnv"
	"strings"
	"unicode"

	"github.com/135yshr/whisker/pkg/types"
)

// Interface implements types.GoInterfaces: the methods of an interface a model
// stands for, with how Go spells their types, for the Go that implements it.
func (g *goPackages) Interface(path, name string) (*types.GoInterface, error) {
	tp, err := g.types(path)
	if err != nil {
		return nil, unavailable(err)
	}
	obj, ok := tp.Scope().Lookup(name).(*gotypes.TypeName)
	if !ok {
		return nil, fmt.Errorf("%s is not a type of the package", name)
	}
	named, ok := gotypes.Unalias(obj.Type()).(*gotypes.Named)
	if !ok || !gotypes.IsInterface(named) || named.Obj().Pkg() == nil {
		return nil, errors.New("it is not an interface")
	}
	iface := named.Underlying().(*gotypes.Interface)
	switch {
	case named.TypeParams().Len() > 0:
		return nil, errors.New("it is generic, and a model of a generic interface is not supported")
	case !iface.IsMethodSet():
		return nil, errors.New("it is a constraint, not an interface a value can have")
	case iface.NumMethods() == 0:
		return nil, errors.New("it has no method for a model to stand for")
	}
	out := &types.GoInterface{
		Key:     named.Obj().Pkg().Path() + "." + named.Obj().Name(),
		Imports: map[string]string{},
	}
	for m := range iface.Methods() {
		if !m.Exported() {
			return nil, fmt.Errorf("its method %s is not exported, so only its own package can implement it", m.Name())
		}
		method, err := modelMethod(m, out.Imports)
		if err != nil {
			return nil, err
		}
		out.Methods = append(out.Methods, method)
	}
	return out, nil
}

// modelMethod reads one method of a modeled interface, noting in imports the
// packages its types are spelled with. An error says the method cannot be
// written outside its package, so no model can implement the interface;
// Unsupported says a model cannot stand for it.
func modelMethod(m *gotypes.Func, imports map[string]string) (types.GoMethod, error) {
	sig := m.Signature()
	out := types.GoMethod{Name: m.Name(), Variadic: sig.Variadic()}
	var hidden string
	spell := func(t gotypes.Type) string {
		if n, ok := gotypes.Unalias(t).(*gotypes.Named); ok && n.Obj().Pkg() != nil && !n.Obj().Exported() {
			hidden = n.Obj().Name()
		}
		return gotypes.TypeString(t, func(p *gotypes.Package) string {
			alias := modelImportName(p)
			imports[alias] = p.Path()
			return alias
		})
	}
	params := sig.Params()
	for i := range params.Len() {
		pt := params.At(i).Type()
		if i == 0 && isContext(pt) {
			out.Context = spell(pt)
			continue
		}
		if gotypes.Identical(pt, errorType) {
			out.Unsupported = "it takes an error"
		}
		out.Params = append(out.Params, convertGoType(pt))
		out.ParamGo = append(out.ParamGo, spell(pt))
	}
	results := sig.Results()
	n := results.Len()
	if n > 0 && gotypes.Identical(results.At(n-1).Type(), errorType) {
		out.Fails = true
		n--
	}
	for i := range n {
		rt := results.At(i).Type()
		if implementsError(rt) {
			out.Unsupported = "it answers an error other than as a last result of type error"
		}
		out.Results = append(out.Results, convertGoType(rt))
		out.ResultGo = append(out.ResultGo, spell(rt))
	}
	if out.Variadic {
		out.Unsupported = "it is variadic"
	}
	if hidden != "" {
		return out, fmt.Errorf("its method %s names the type %s, which is not exported", m.Name(), hidden)
	}
	return out, nil
}

// modelImportName is the name the generated Go imports p with, to spell the
// types of a modeled interface: one of its own for each path.
func modelImportName(p *gotypes.Package) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(p.Path()))
	ident := strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '_'
	}, p.Name())
	return fmt.Sprintf("model_%s_%08x", ident, h.Sum32())
}
