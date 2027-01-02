package compiler

import (
	goast "go/ast"
	"go/parser"
	"go/printer"
	gotoken "go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// declared are the declarations of one version of a package, as they are
// written without their comments, to tell whether what a call runs is written
// alike in another.
type declared struct {
	// written is the text of each declaration by its name, a method by its
	// type, a dot and its name, and used the names it uses.
	written map[string]string
	used    map[string][]string
	// named are the methods of each name.
	named map[string][]string
	// waits are the declarations that start a goroutine or send or receive on
	// a channel, and types those of types.
	waits, types map[string]bool
}

// packageDir is the directory of the package in its module.
func (v *GoVersion) packageDir() string {
	return filepath.Join(v.moduleDir, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(v.Package.Path, v.Module), "/")))
}

func (v *GoVersion) declarations() *declared {
	if v.decls != nil {
		return v.decls
	}
	d := &declared{
		written: map[string]string{}, used: map[string][]string{}, named: map[string][]string{},
		waits: map[string]bool{}, types: map[string]bool{},
	}
	v.decls = d
	entries, err := os.ReadDir(v.packageDir())
	if err != nil {
		return d
	}
	fset := gotoken.NewFileSet()
	// A constant is what it comes to too: what it is written with may be that of
	// the one before it, and where it stands.
	constant := func(names []string, group *goast.GenDecl) {
		for _, name := range names {
			if c, ok := v.types.Scope().Lookup(name).(*gotypes.Const); ok {
				d.written[name] += "= " + c.Val().ExactString() + "\n"
				continue
			}
			var b strings.Builder
			if printer.Fprint(&b, fset, group) == nil {
				d.written[name] += b.String() + "\n"
			}
		}
	}
	add := func(name string, n goast.Node) {
		var b strings.Builder
		if printer.Fprint(&b, fset, n) != nil {
			return
		}
		// One name may be declared in a file for each system.
		d.written[name] += b.String() + "\n"
		goast.Inspect(n, func(n goast.Node) bool {
			switch x := n.(type) {
			case *goast.Ident:
				d.used[name] = append(d.used[name], x.Name)
			case *goast.GoStmt, *goast.SelectStmt, *goast.SendStmt:
				d.waits[name] = true
			case *goast.UnaryExpr:
				if x.Op == gotoken.ARROW {
					d.waits[name] = true
				}
			}
			return true
		})
	}
	for _, e := range entries {
		if name := e.Name(); !e.Type().IsRegular() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(v.packageDir(), e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			switch x := decl.(type) {
			case *goast.FuncDecl:
				bare := *x
				bare.Doc = nil
				name := x.Name.Name
				if x.Recv != nil && len(x.Recv.List) == 1 {
					t := x.Recv.List[0].Type
					if p, ok := t.(*goast.StarExpr); ok {
						t = p.X
					}
					if i, ok := t.(*goast.IndexExpr); ok {
						t = i.X
					}
					if i, ok := t.(*goast.IndexListExpr); ok {
						t = i.X
					}
					if id, ok := t.(*goast.Ident); ok {
						name = id.Name + "." + name
						d.named[x.Name.Name] = append(d.named[x.Name.Name], name)
					}
				}
				add(name, &bare)
			case *goast.GenDecl:
				for _, spec := range x.Specs {
					switch s := spec.(type) {
					case *goast.ValueSpec:
						var names []string
						for _, n := range s.Names {
							add(n.Name, s)
							names = append(names, n.Name)
						}
						if x.Tok == gotoken.CONST {
							constant(names, x)
						}
					case *goast.TypeSpec:
						d.types[s.Name.Name] = true
						add(s.Name.Name, s)
					}
				}
			}
		}
	}
	return d
}

// code is the text of what a call of the function key may run in its package:
// its declaration and those of all that is named in it, a method being any of
// that name.
func (v *GoVersion) code(key string) string { return v.written(key, true) }

// does is code without the declarations of types: what a method does with what
// a value holds, however that is laid out.
func (v *GoVersion) does(key string) string {
	if v.declarations().written[key] == "" {
		return ""
	}
	return v.written(key, false)
}

// waits reports whether a call of key may start a goroutine, or send or receive
// on a channel, and so may not end or may leave something running.
func (v *GoVersion) waits(key string) bool {
	d := v.declarations()
	return slices.ContainsFunc(v.reached(key), func(name string) bool { return d.waits[name] })
}

func (v *GoVersion) written(key string, types bool) string {
	d := v.declarations()
	var b strings.Builder
	for _, name := range v.reached(key) {
		if types || !d.types[name] {
			b.WriteString(d.written[name])
		}
	}
	return b.String()
}

// reached are the declarations a call of key may run, by their names.
func (v *GoVersion) reached(key string) []string {
	d := v.declarations()
	seen := map[string]bool{}
	work := []string{key}
	for len(work) > 0 {
		name := work[0]
		work = work[1:]
		if seen[name] || d.written[name] == "" {
			continue
		}
		seen[name] = true
		for _, used := range d.used[name] {
			work = append(append(work, used), d.named[used]...)
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
