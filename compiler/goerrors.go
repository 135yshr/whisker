package compiler

import (
	"fmt"
	gotypes "go/types"
	"slices"
	"strconv"
	"strings"
)

// ErrorNames are what can be asked of an error in both versions of a package:
// the exported error variables and types of the package and of what it imports.
type ErrorNames struct {
	// paths are the packages a variable is of, and sentinels the variables, by
	// the place of their package and their name.
	paths     []string
	sentinels []sentinelName
	types     map[string]string
	opened    []string
}

type sentinelName struct {
	path      int
	pkg, name string
}

var errorInterface = gotypes.Universe.Lookup("error").Type().Underlying().(*gotypes.Interface)

// errorsOf are pkg and what it imports that another package may import, by
// path.
func errorsOf(pkg *gotypes.Package) map[string]*gotypes.Package {
	out := map[string]*gotypes.Package{pkg.Path(): pkg}
	for _, p := range pkg.Imports() {
		if path := "/" + p.Path() + "/"; !strings.Contains(path, "/internal/") && !strings.Contains(path, "/vendor/") {
			out[p.Path()] = p
		}
	}
	return out
}

func isError(t gotypes.Type) bool { return gotypes.Implements(t, errorInterface) }

// SharedErrors are the error variables and types that older and newer both have.
func SharedErrors(older, newer *GoVersion) ErrorNames {
	out := ErrorNames{types: map[string]string{}}
	theirs := errorsOf(newer.types)
	mine := errorsOf(older.types)
	paths := make([]string, 0, len(mine))
	for path := range mine {
		if theirs[path] != nil {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		p, q := mine[path], theirs[path]
		used := -1
		for _, name := range p.Scope().Names() {
			x, y := p.Scope().Lookup(name), q.Scope().Lookup(name)
			if !x.Exported() || y == nil {
				continue
			}
			switch x := x.(type) {
			case *gotypes.Var:
				if v, ok := y.(*gotypes.Var); !ok || !isError(x.Type()) || !isError(v.Type()) {
					continue
				}
				if used < 0 {
					used = len(out.paths)
					out.paths = append(out.paths, path)
				}
				out.sentinels = append(out.sentinels, sentinelName{used, p.Name(), name})
			case *gotypes.TypeName:
				_, ok := y.(*gotypes.TypeName)
				if !ok || x.IsAlias() || gotypes.IsInterface(x.Type()) ||
					!isError(x.Type()) && !isError(gotypes.NewPointer(x.Type())) {
					continue
				}
				key := path + "." + name
				out.types[key] = p.Name() + "." + name
				if path == older.Package.Path && older.opens(newer, name) {
					out.opened = append(out.opened, key)
				}
			}
		}
	}
	return out
}

// opens reports whether the methods by which errors.Is looks into an error of
// the type name stay in the memory of the program in both versions.
func (v *GoVersion) opens(newer *GoVersion, name string) bool {
	for _, m := range []string{"Is", "Unwrap"} {
		key := name + "." + m
		has, gets := v.object(key) != nil, newer.object(key) != nil
		if has && v.Effect(key) != "" || gets && newer.Effect(key) != "" {
			return false
		}
	}
	return true
}

func (n ErrorNames) imports() string {
	var b strings.Builder
	for i, path := range n.paths {
		fmt.Fprintf(&b, "\te%d %q\n", i, path)
	}
	return b.String()
}

func (n ErrorNames) expr() string {
	var b strings.Builder
	b.WriteString("observe.Errors{Sentinels: []observe.Sentinel{")
	for _, s := range n.sentinels {
		fmt.Fprintf(&b, "{%s, e%d.%s}, ", strconv.Quote(s.pkg+"."+s.name), s.path, s.name)
	}
	fmt.Fprintf(&b, "}, Types: %#v, Opened: %#v}", n.types, n.opened)
	return b.String()
}
