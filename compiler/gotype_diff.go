package compiler

import (
	"fmt"
	gotypes "go/types"
	"maps"
	"slices"

	"github.com/135yshr/whisker/pkg/types"
)

// GoTypeDiff says how the type of the Go package path, which the program calls
// written, is not in newGP what it was in oldGP, and "" when it is. Both are
// what GoPackages answered, and an alias is followed to what it stands for.
//
// A type is what it was when it holds the values it held: a field or a method
// added is no change, as a field added to a type of Whisker's is none, and int
// and int64, and uint and uint64, are the same, as a program reads them.
// Whatever else differs is one, since whether a promise about the values is
// weaker for it cannot be told. With input, a promise is asked of the values
// of the type, and a method added to an interface is a change too: fewer
// values are of it.
func GoTypeDiff(oldGP, newGP types.GoPackages, path, written string, input bool) string {
	was, ok1 := oldGP.(*goPackages)
	now, ok2 := newGP.(*goPackages)
	if !ok1 || !ok2 {
		return ""
	}
	a, name := was.typeNamed(path, written)
	if a == nil {
		return "" // it was no type then
	}
	b, _ := now.typeNamed(path, name)
	if b == nil {
		return "it is no longer there"
	}
	c := &goTypeCompare{seen: map[[2]*gotypes.Named]bool{}, input: input}
	d := c.diff(a, b)
	if c.in != "" {
		return c.in + ": " + d
	}
	return d
}

// typeNamed is the type the program calls written in the package path, and the
// name Go gives it, or nil when the package declares none.
func (g *goPackages) typeNamed(path, written string) (t gotypes.Type, name string) {
	m, err := g.Member(path, written)
	if err != nil || m.Kind != types.GoTypeMember {
		return nil, ""
	}
	pkg, err := g.types(path)
	if err != nil {
		return nil, ""
	}
	obj, ok := pkg.Scope().Lookup(m.Name).(*gotypes.TypeName)
	if !ok {
		return nil, ""
	}
	return obj.Type(), m.Name
}

// goTypeCompare compares a type as it was with the type there is now. The two
// are read apart, so nothing of one is identical to anything of the other.
type goTypeCompare struct {
	// seen are the named types being compared: one that holds itself is not
	// compared again.
	seen map[[2]*gotypes.Named]bool
	// in is the named type nearest the difference found, "" when it is in
	// none. Those around it are not said: a type can be many deep.
	in string
	// input is GoTypeDiff's.
	input bool
}

// diff says the first difference between was and now, "" when there is none.
func (c *goTypeCompare) diff(was, now gotypes.Type) string {
	was, now = gotypes.Unalias(was), gotypes.Unalias(now)
	other := func() string { return fmt.Sprintf("%s is now %s", goTypeText(was), goTypeText(now)) }
	switch a := was.(type) {
	case *gotypes.Basic:
		if b, ok := now.(*gotypes.Basic); ok && basicName(a) == basicName(b) {
			return ""
		}
		return other()
	case *gotypes.Named:
		b, ok := now.(*gotypes.Named)
		if !ok || goTypeText(a) != goTypeText(b) {
			return other()
		}
		key := [2]*gotypes.Named{a, b}
		if c.seen[key] {
			return ""
		}
		c.seen[key] = true
		d := c.diff(a.Underlying(), b.Underlying())
		if d != "" && c.in == "" {
			c.in = goTypeText(a)
		}
		return d
	case *gotypes.Pointer:
		if b, ok := now.(*gotypes.Pointer); ok {
			return c.diff(a.Elem(), b.Elem())
		}
	case *gotypes.Slice:
		if b, ok := now.(*gotypes.Slice); ok {
			return c.diff(a.Elem(), b.Elem())
		}
	case *gotypes.Array:
		if b, ok := now.(*gotypes.Array); ok && a.Len() == b.Len() {
			return c.diff(a.Elem(), b.Elem())
		}
	case *gotypes.Map:
		if b, ok := now.(*gotypes.Map); ok {
			if d := c.diff(a.Key(), b.Key()); d != "" {
				return d
			}
			return c.diff(a.Elem(), b.Elem())
		}
	case *gotypes.Chan:
		if b, ok := now.(*gotypes.Chan); ok && a.Dir() == b.Dir() {
			return c.diff(a.Elem(), b.Elem())
		}
	case *gotypes.Struct:
		if b, ok := now.(*gotypes.Struct); ok {
			return c.structDiff(a, b)
		}
	case *gotypes.Signature:
		if b, ok := now.(*gotypes.Signature); ok && a.Variadic() == b.Variadic() &&
			a.Params().Len() == b.Params().Len() && a.Results().Len() == b.Results().Len() {
			for _, p := range [][2]*gotypes.Tuple{{a.Params(), b.Params()}, {a.Results(), b.Results()}} {
				for i := range p[0].Len() {
					if d := c.diff(p[0].At(i).Type(), p[1].At(i).Type()); d != "" {
						return d
					}
				}
			}
			return ""
		}
	case *gotypes.Interface:
		if b, ok := now.(*gotypes.Interface); ok {
			return c.interfaceDiff(a, b)
		}
	default:
		if goTypeText(was) == goTypeText(now) {
			return ""
		}
	}
	return other()
}

// structDiff reports a field of was that now is gone, moved before one it came
// after, or of another type: == compares the fields. A field that is not
// exported is no name a program writes, so one renamed is the same field.
func (c *goTypeCompare) structDiff(was, now *gotypes.Struct) string {
	at := map[string]int{}
	for i := range now.NumFields() {
		at[now.Field(i).Name()] = i
	}
	had := map[string]bool{}
	for i := range was.NumFields() {
		had[was.Field(i).Name()] = true
	}
	last := -1
	for i := range was.NumFields() {
		f := was.Field(i)
		if f.Name() == "_" {
			continue // no value of it is compared, and there can be many
		}
		j, ok := at[f.Name()]
		if !ok && !f.Exported() {
			// The next one there that is new.
			for k := last + 1; k < now.NumFields() && !ok; k++ {
				if g := now.Field(k); !g.Exported() && g.Name() != "_" && !had[g.Name()] {
					j, ok = k, true
				}
			}
		}
		switch {
		case !ok:
			return fmt.Sprintf("field %s is removed", f.Name())
		case j < last:
			return fmt.Sprintf("field %s moved", f.Name())
		}
		last = j
		if d := c.diff(f.Type(), now.Field(j).Type()); d != "" {
			if c.in != "" {
				return d
			}
			return fmt.Sprintf("field %s: %s", f.Name(), d)
		}
	}
	return ""
}

// interfaceDiff reports a method of was that now is gone or of another type,
// and, of an input, one added.
func (c *goTypeCompare) interfaceDiff(was, now *gotypes.Interface) string {
	methods := map[string]gotypes.Type{}
	for i := range now.NumMethods() {
		methods[now.Method(i).Name()] = now.Method(i).Type()
	}
	for i := range was.NumMethods() {
		m := was.Method(i)
		after, ok := methods[m.Name()]
		if !ok {
			return fmt.Sprintf("method %s is removed", m.Name())
		}
		if d := c.diff(m.Type(), after); d != "" {
			return fmt.Sprintf("method %s: %s", m.Name(), d)
		}
		delete(methods, m.Name())
	}
	if c.input && len(methods) > 0 {
		return fmt.Sprintf("method %s is added", slices.Sorted(maps.Keys(methods))[0])
	}
	return ""
}

// basicName is the name of b, one for the names that hold the same values.
func basicName(b *gotypes.Basic) string {
	switch b.Name() {
	case "byte":
		return "uint8"
	case "int":
		return "int64"
	case "uint", "uintptr":
		return "uint64"
	}
	return b.Name()
}

// goTypeText is t as Go writes it, each package by its import path.
func goTypeText(t gotypes.Type) string {
	return gotypes.TypeString(t, nil)
}
