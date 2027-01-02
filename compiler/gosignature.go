package compiler

import (
	gotypes "go/types"
	"slices"
	"strconv"
	"strings"
)

// signatureOf is the types of what fn takes and gives, without the names of any
// parameter or result, and with its type parameters named by their place: two
// that are written so alike are called alike.
func signatureOf(fn *gotypes.Func) string {
	sig := fn.Signature()
	w := typeWriter{}
	lists := []*gotypes.TypeParamList{sig.RecvTypeParams(), sig.TypeParams()}
	for _, list := range lists {
		for tp := range list.TypeParams() {
			w[tp] = "$" + strconv.Itoa(len(w))
		}
	}
	out := "func" + w.signature(sig)
	if recv := sig.Recv(); recv != nil {
		if _, pointer := gotypes.Unalias(recv.Type()).(*gotypes.Pointer); pointer {
			out = "(*) " + out
		}
	}
	if len(w) == 0 {
		return out
	}
	params := ""
	for _, list := range lists {
		for tp := range list.TypeParams() {
			params += " " + w[tp] + " " + w.typ(tp.Constraint()) + ";"
		}
	}
	return "[" + params + "] " + out
}

// typeWriter writes types as Go does, but for what makes two that are identical
// look different: the names of parameters, of aliases and of type parameters,
// which it holds the place of.
type typeWriter map[*gotypes.TypeParam]string

func (w typeWriter) typ(t gotypes.Type) string {
	switch t := gotypes.Unalias(t).(type) {
	case *gotypes.Basic:
		return gotypes.Typ[t.Kind()].Name() // byte is uint8
	case *gotypes.TypeParam:
		if at, ok := w[t]; ok {
			return at
		}
	case *gotypes.Named:
		name := t.Obj().Name()
		if p := t.Obj().Pkg(); p != nil {
			name = p.Path() + "." + name
		}
		var args []string
		for arg := range t.TypeArgs().Types() {
			args = append(args, w.typ(arg))
		}
		if len(args) > 0 {
			name += "[" + strings.Join(args, ",") + "]"
		}
		return name
	case *gotypes.Pointer:
		return "*" + w.typ(t.Elem())
	case *gotypes.Slice:
		return "[]" + w.typ(t.Elem())
	case *gotypes.Array:
		return "[" + strconv.FormatInt(t.Len(), 10) + "]" + w.typ(t.Elem())
	case *gotypes.Map:
		return "map[" + w.typ(t.Key()) + "]" + w.typ(t.Elem())
	case *gotypes.Chan:
		// A channel of channels to receive from is told from one to receive from.
		return map[gotypes.ChanDir]string{gotypes.SendRecv: "chan ", gotypes.SendOnly: "chan<- ", gotypes.RecvOnly: "<-chan "}[t.Dir()] + "(" + w.typ(t.Elem()) + ")"
	case *gotypes.Signature:
		return "func" + w.signature(t)
	case *gotypes.Struct:
		var fields []string
		for i := range t.NumFields() {
			f := t.Field(i)
			field := f.Name() + " " + w.typ(f.Type())
			if f.Embedded() {
				// Its name is that of the alias it is written by, where it is one.
				field = "+" + field
			}
			if !f.Exported() && f.Pkg() != nil {
				field = f.Pkg().Path() + "." + field
			}
			if tag := t.Tag(i); tag != "" {
				field += " " + strconv.Quote(tag)
			}
			fields = append(fields, field)
		}
		return "struct{" + strings.Join(fields, "; ") + "}"
	case *gotypes.Union:
		var terms []string
		for term := range t.Terms() {
			tilde := ""
			if term.Tilde() {
				tilde = "~"
			}
			terms = append(terms, tilde+w.typ(term.Type()))
		}
		slices.Sort(terms)
		return strings.Join(terms, " | ")
	case *gotypes.Interface:
		return w.iface(t)
	}
	return gotypes.TypeString(t, func(p *gotypes.Package) string { return p.Path() })
}

// iface writes the methods t has in all and what else it asks for, in one order.
func (w typeWriter) iface(t *gotypes.Interface) string {
	var parts []string
	for m := range t.Methods() {
		name := m.Name()
		if !m.Exported() && m.Pkg() != nil {
			name = m.Pkg().Path() + "." + name
		}
		parts = append(parts, name+w.signature(m.Signature()))
	}
	// One may be reached by very many ways, and adds the same each time.
	seen := map[*gotypes.Interface]bool{}
	var embeds func(t *gotypes.Interface)
	embeds = func(t *gotypes.Interface) {
		if seen[t] {
			return
		}
		seen[t] = true
		for e := range t.EmbeddedTypes() {
			switch i, ok := e.Underlying().(*gotypes.Interface); {
			case !ok, gotypes.Identical(e, gotypes.Universe.Lookup("comparable").Type()):
				parts = append(parts, w.typ(e))
			default: // its methods are among those of t
				embeds(i)
			}
		}
	}
	embeds(t)
	if len(parts) == 0 {
		return "any"
	}
	slices.Sort(parts)
	return "interface{" + strings.Join(slices.Compact(parts), "; ") + "}"
}

func (w typeWriter) signature(sig *gotypes.Signature) string {
	list := func(vars *gotypes.Tuple) (out []string) {
		for v := range vars.Variables() {
			out = append(out, w.typ(v.Type()))
		}
		return out
	}
	params, results := list(sig.Params()), list(sig.Results())
	if sig.Variadic() {
		last := &params[len(params)-1]
		*last = "..." + strings.TrimPrefix(*last, "[]")
	}
	out := "(" + strings.Join(params, ", ") + ")"
	switch len(results) {
	case 0:
		return out
	case 1:
		return out + " " + results[0]
	}
	return out + " (" + strings.Join(results, ", ") + ")"
}
