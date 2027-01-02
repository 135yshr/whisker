// Package goeffect judges whether a call of a Go function has effects, without
// reading what it computes: package goreader reads a function completely, for a
// proof, and refuses most of what a library does; this package follows the same
// source, that of the modules the function's module requires included, and only
// asks whether running it could do anything but give its result.
//
// A function it answers is free of effects: it reads no file, clock, network or
// random number, starts no goroutine, writes no variable that outlives the call
// and nothing its arguments point at, and gives the same result for the same
// arguments. Whisker lets a pure function call one, and checks the contract of
// that function by running it, never by a proof.
//
// It answers yes only for what it can show. Of the standard library it knows a
// list of functions (see std.go); a call of anything else of it, assembly, cgo
// and unsafe are refused, as is a range over a map, whose order differs from run
// to run. A call through an interface or a function value is followed into every
// function it could reach. What it does not see is a package variable changed
// by another package that is not reached, one that assigns it or writes to what it
// leads to; a program that calls such a function calls one with effects.
package goeffect

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
)

// Package is what the go command says of a package.
type Package struct {
	Dir string
	// Files are the names of the Go files the build compiles, in Dir.
	Files []string
	// Std says that the package is of the standard library, and Cgo that some
	// of Files import C.
	Std, Cgo bool
	// Assembly and Headers are the names of the assembly files the build
	// assembles, and of the C headers beside them.
	Assembly, Headers []string
	// GoVersion is the version of Go the package's module says it is written
	// in, as "1.21", and "" where it says none.
	GoVersion string
	// Shown is the directory a position in the package is shown under.
	Shown string
	Err   string
}

// Config is what an Analyzer reads packages through.
type Config struct {
	// Packages answers the packages of the build, dependencies included, by
	// import path. It is asked once, when the first function is judged.
	Packages func() (map[string]Package, error)
	// Import reads the types of a package of the standard library.
	Import func(path string) (*types.Package, error)
	// GOARCH is the architecture built for.
	GOARCH string
}

// Effect is why a function may have effects: what it does, and where.
type Effect struct {
	At, What string
}

func (e *Effect) Error() string {
	if e.At == "" {
		return e.What
	}
	return e.At + ": " + e.What
}

// Judgment is that a function has no effects, with what its source mentions:
// the values its branches are likely to turn on.
type Judgment struct {
	// Strings, Runes and Ints are the literals of the functions reached, each
	// once and in order.
	Strings []string
	Runes   []rune
	Ints    []int64
	// Source is a digest of the source of the functions and the variables
	// reached, comments left out, and of the types and the constants they
	// name: two builds that answer one digest run the same code of modules.
	Source string
	// Unsafe is the first use of package unsafe, of what Reach answers for.
	Unsafe *Effect
	// Varies is where it reads the clock or a random number, of what Reach
	// answers for, and Seeded where what the packages do as the program starts
	// does: what it gives may then differ from one time to the next.
	Varies, Seeded *Effect
	// Prints says that it may write to a standard stream.
	Prints bool
}

// Analyzer judges the functions of one build. It is not safe for use by more
// than one goroutine.
type Analyzer struct {
	cfg    Config
	listed map[string]Package
	err    error
	pkgs   map[string]*pkg
	judged map[string]result
	// roots are what Reach found of the packages it was asked about.
	roots map[*pkg]*within
	// tied says that a package read has a linkname, for which loose, whose
	// tying is set, is asked instead (see wide).
	tied, tying bool
	loose       *Analyzer
}

type result struct {
	judgment *Judgment
	effect   *Effect
}

// New makes an Analyzer. Nothing is read until a function is judged.
func New(cfg Config) *Analyzer {
	return &Analyzer{cfg: cfg, pkgs: map[string]*pkg{}, judged: map[string]result{}}
}

// pkg is a package read from its source.
type pkg struct {
	// language is Package.GoVersion.
	language string
	path     string
	types    *types.Package
	fset     *token.FileSet
	files    []*ast.File
	info     *types.Info
	shown    string
	// decls are the functions declared, and values where each package
	// variable is given its value.
	decls  map[*types.Func]*ast.FuncDecl
	values map[*types.Var]*ast.ValueSpec
	inits  []*ast.FuncDecl
	// written says where the package changes a package variable, its own or
	// another's, or takes its address, outside a func init; byInit are those of
	// its own an init changes.
	written map[*types.Var]*Effect
	byInit  map[*types.Var]bool
	// writes are those the functions of the package may make, and what they
	// call, of memory not made there: see changedBy.
	writes *walk
	// typed is what wrote answered.
	typed *typesWritten
	// changed is what changedBy answered of each variable.
	changed map[*types.Var]*Effect
	// tied is its first linkname, and links what each that names another
	// ties to.
	tied  *Effect
	links map[types.Object]string
	// asm is what assembly answered.
	asm *assembly
	err error
}

func (p *pkg) at(pos token.Pos) string {
	where := p.fset.PositionFor(pos, false)
	name := filepath.Base(where.Filename)
	if p.shown != "" && p.shown != "." {
		name = p.shown + "/" + name
	}
	return fmt.Sprintf("%s:%d", name, where.Line)
}

func (a *Analyzer) listing() (map[string]Package, error) {
	if a.listed == nil && a.err == nil {
		a.listed, a.err = a.cfg.Packages()
	}
	return a.listed, a.err
}

// IsStd reports whether path is a package of the standard library, or one the
// build does not have.
func (a *Analyzer) IsStd(path string) bool {
	listed, err := a.listing()
	info, ok := listed[path]
	return err != nil || !ok || info.Std
}

// Import implements types.Importer for the source of one package: a package of
// a module is the one read from source, so that a type is one type wherever it
// is named.
func (a *Analyzer) Import(path string) (*types.Package, error) {
	listed, err := a.listing()
	if err != nil {
		return nil, err
	}
	if path == "unsafe" {
		return types.Unsafe, nil
	}
	info, ok := listed[path]
	if !ok || info.Std {
		return a.cfg.Import(path)
	}
	p := a.load(path)
	return p.types, p.err
}

// load reads a package of a module from its source.
func (a *Analyzer) load(path string) *pkg {
	if p, ok := a.pkgs[path]; ok {
		if p.types == nil && p.err == nil {
			return &pkg{err: fmt.Errorf("%s imports itself", path)}
		}
		return p
	}
	p := &pkg{path: path}
	a.pkgs[path] = p
	p.err = a.read(p)
	return p
}

func (a *Analyzer) read(p *pkg) error {
	listed, err := a.listing()
	if err != nil {
		return err
	}
	info, ok := listed[p.path]
	switch {
	case !ok:
		return fmt.Errorf("%s is not a package of the build", p.path)
	case info.Err != "":
		return errors.New(info.Err)
	case info.Cgo:
		return fmt.Errorf("%s is built with C, which is not read", p.path)
	}
	p.shown = info.Shown
	p.fset = token.NewFileSet()
	for _, name := range info.Files {
		f, parseErr := parser.ParseFile(p.fset, filepath.Join(info.Dir, name), nil, parser.ParseComments)
		if parseErr != nil {
			return parseErr
		}
		p.files = append(p.files, f)
	}
	p.info = &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		Implicits: map[ast.Node]types.Object{}, Instances: map[*ast.Ident]types.Instance{},
		FileVersions: map[*ast.File]string{},
	}
	p.language = info.GoVersion
	conf := types.Config{Importer: a, Sizes: types.SizesFor("gc", a.cfg.GOARCH)}
	tp, err := conf.Check(p.path, p.fset, p.files, p.info)
	if err != nil {
		return err
	}
	p.types = tp
	p.decls, p.values = map[*types.Func]*ast.FuncDecl{}, map[*types.Var]*ast.ValueSpec{}
	p.written, p.byInit = map[*types.Var]*Effect{}, map[*types.Var]bool{}
	for _, f := range p.files {
		if at, ok := linked(f); ok && !a.tying {
			a.tied = true
			return fmt.Errorf("%s: a //go:linkname ties it to code that is not read", p.at(at))
		}
		// Which variable a directive is of may be some lines below it.
		embedding := slices.ContainsFunc(f.Comments, embeds)
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" {
					p.inits = append(p.inits, d)
					p.noteWrites(d, true)
					continue
				}
				if fn, ok := p.info.Defs[d.Name].(*types.Func); ok {
					p.decls[fn] = d
				}
				p.noteWrites(d, false)
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || d.Tok != token.VAR {
						continue
					}
					for _, name := range vs.Names {
						if v, ok := p.info.Defs[name].(*types.Var); ok {
							p.values[v] = vs
							if embedding && len(vs.Values) == 0 {
								p.written[v] = &Effect{At: p.at(name.Pos()), What: "gives it what a file holds (//go:embed)"}
							}
						}
					}
					for _, v := range vs.Values {
						p.noteWrites(v, false)
					}
				}
			}
		}
	}
	if a.tying {
		return p.ties()
	}
	return nil
}

// changedBy answers a write, by any function of the package p, of memory that
// its variable v may lead to, or nil: v then stays as it was when the program
// started, unless another package changes it.
func (a *Analyzer) changedBy(p *pkg, v *types.Var) *Effect {
	if p.writes == nil {
		w := newWalk(a, p)
		w.writesOnly = true
		p.writes = w
		fns := make([]*types.Func, 0, len(p.decls))
		for fn := range p.decls {
			fns = append(fns, fn)
		}
		slices.SortFunc(fns, func(a, b *types.Func) int { return int(a.Pos() - b.Pos()) })
		for _, fn := range fns {
			w.reach(fn)
		}
		// The functions written in the values of variables and in the inits
		// may be called later as well.
		for _, f := range p.files {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && (fd.Recv != nil || fd.Name.Name != "init") {
					continue
				}
				atOnce := p.runAtOnce(d)
				ast.Inspect(d, func(n ast.Node) bool {
					lit, ok := n.(*ast.FuncLit)
					if !ok || atOnce[lit] {
						return true
					}
					w.queue(p, lit)
					return false
				})
			}
		}
		w.follow()
		p.changed = map[*types.Var]*Effect{}
	}
	by, known := p.changed[v]
	if !known {
		by = p.changes(v)
		p.changed[v] = by
	}
	return by
}

// runAtOnce are the functions written in d, code that runs when the program
// starts, that run only then: one that is called where it is written, or by the
// name of a local variable that is only called, and not from another.
func (p *pkg) runAtOnce(d ast.Decl) map[*ast.FuncLit]bool {
	once := map[*ast.FuncLit]bool{}
	called := map[*ast.Ident]bool{}
	named := map[types.Object]*ast.FuncLit{}
	depth := 0
	var stack []ast.Node
	later := map[types.Object]bool{}
	ast.Inspect(d, func(n ast.Node) bool {
		if n == nil {
			if _, ok := stack[len(stack)-1].(*ast.FuncLit); ok {
				depth--
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *ast.FuncLit:
			depth++
		case *ast.CallExpr:
			switch fun := ast.Unparen(n.Fun).(type) {
			case *ast.FuncLit:
				once[fun] = true
			case *ast.Ident:
				called[fun] = depth == 0
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				id, isIdent := l.(*ast.Ident)
				if lit, ok := n.Rhs[min(i, len(n.Rhs)-1)].(*ast.FuncLit); ok && isIdent && n.Tok == token.DEFINE {
					if obj := p.info.Defs[id]; obj != nil {
						named[obj] = lit
					}
				}
			}
		case *ast.Ident:
			if obj := p.info.Uses[n]; obj != nil && !called[n] {
				later[obj] = true
			}
		}
		return true
	})
	for obj, lit := range named {
		if !later[obj] {
			once[lit] = true
		}
	}
	return once
}

// changes is changedBy of a variable that was not asked of yet.
func (p *pkg) changes(v *types.Var) *Effect {
	t := v.Type()
	if types.IsInterface(t) {
		if t = p.given(v); t == nil {
			t = v.Type()
		}
	}
	inside := copied(t)
	if !holds(t, isReference) && inside == nil {
		return nil
	}
	if p.writes.effect != nil {
		return p.writes.effect
	}
	var m memory
	m.add(t)
	if inside != nil {
		m.lead(inside)
	}
	return p.writes.changesOf(&m)
}

// embeds reports whether doc has a //go:embed directive.
func embeds(doc *ast.CommentGroup) bool {
	return slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return strings.HasPrefix(c.Text, "//go:embed") })
}

// linked finds a //go:linkname directive in f.
func linked(f *ast.File) (token.Pos, bool) {
	for _, g := range f.Comments {
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:linkname ") {
				return c.Pos(), true
			}
		}
	}
	return token.NoPos, false
}

const changesIt = "changes it"

// noteWrites notes the package variables n changes, or takes the address of:
// something may change one through that later, in an init too.
func (p *pkg) noteWrites(n ast.Node, inInit bool) {
	note := func(e ast.Expr, how string) {
		v := p.rootVar(e)
		if !isPackageVar(v) {
			return
		}
		if inInit && v.Pkg() == p.types && how == changesIt {
			p.byInit[v] = true
			return
		}
		if at := (&Effect{At: p.at(e.Pos()), What: how}); p.written[v] == nil {
			p.written[v] = at
		}
	}
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					note(l, changesIt)
				}
			}
		case *ast.IncDecStmt:
			note(n.X, changesIt)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				if n.Key != nil {
					note(n.Key, changesIt)
				}
				if n.Value != nil {
					note(n.Value, changesIt)
				}
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				note(n.X, "takes its address")
			}
		case *ast.SliceExpr:
			if _, isArray := p.info.TypeOf(n.X).Underlying().(*types.Array); isArray {
				note(n.X, "takes a slice of it")
			}
		case *ast.CallExpr:
			switch p.builtin(n) {
			case "copy", "clear", "delete":
				if len(n.Args) > 0 {
					note(n.Args[0], changesIt)
				}
			}
		case *ast.SelectorExpr:
			// A method with a pointer receiver takes the address of what it
			// is called on.
			if s := p.info.Selections[n]; s != nil && s.Kind() == types.MethodVal && takesPointer(s) && !isPointer(s.Recv()) && !s.Indirect() {
				note(n.X, "takes its address")
			}
		}
		return true
	})
}

// builtin is the name of the builtin a call is of, or "".
func (p *pkg) builtin(call *ast.CallExpr) string {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if b, ok := p.info.Uses[id].(*types.Builtin); ok {
			return b.Name()
		}
	}
	return ""
}

// rootVar is the variable an expression is a part of, through what it points
// at too, or nil.
func (p *pkg) rootVar(e ast.Expr) *types.Var {
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			if v, ok := p.info.Uses[x.Sel].(*types.Var); ok && !v.IsField() {
				return v
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.SliceExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.Ident:
			v, _ := p.info.ObjectOf(x).(*types.Var)
			return v
		default:
			return nil
		}
	}
}

func isPackageVar(v *types.Var) bool {
	return v != nil && !v.IsField() && v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
}

func isPointer(t types.Type) bool {
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

// takesPointer reports whether the method of s has a pointer receiver.
func takesPointer(s *types.Selection) bool {
	recv := s.Obj().Type().(*types.Signature).Recv()
	return recv != nil && isPointer(recv.Type())
}

// Func judges the function name of the package path, "F" or "T.M" for a method
// of the type T or of a pointer to it.
func (a *Analyzer) Func(path, name string) (*Judgment, *Effect) {
	key := path + "\x00" + name
	r, ok := a.judged[key]
	if !ok {
		r.judgment, r.effect = a.judge(path, name, false)
		a.judged[key] = r
	}
	return r.judgment, r.effect
}

// Generic is Func for a caller that makes what the function is given itself,
// as `whisker compare` does: a parameter whose type is a type parameter is
// given a type with no method, where no constraint asks for one, and one of an
// empty interface, of error, of context.Context, of an interface of the
// standard library or of a function type a value that has no effect (see
// madeHarmless). A call of it then runs no code of the caller's that the walk
// does not reach.
func (a *Analyzer) Generic(path, name string) (*Judgment, *Effect) {
	key := path + "\x00" + name + "\x00generic"
	r, ok := a.judged[key]
	if !ok {
		r.judgment, r.effect = a.judge(path, name, true)
		a.judged[key] = r
	}
	return r.judgment, r.effect
}

// askForNoMethod reports whether no constraint of params asks for a method.
func askForNoMethod(params *types.TypeParamList) bool {
	for tp := range params.TypeParams() {
		if iface, ok := tp.Constraint().Underlying().(*types.Interface); !ok || iface.NumMethods() > 0 {
			return false
		}
	}
	return true
}

// madeHarmless reports whether what a caller of Generic makes for a parameter
// of the type t has no effect, whatever is done with it. It is so of the
// slices, arrays, maps and pointers of such a value too, and not of a type made
// of itself: what that holds at last is not told.
func madeHarmless(t types.Type) bool { return harmless(t, map[string]bool{}) }

// harmless is madeHarmless inside the types seen, by how each is written.
func harmless(t types.Type, seen map[string]bool) bool {
	switch n := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		if n.Obj().Pkg() == nil {
			return true // error
		}
		written := types.TypeString(n, nil)
		if seen[written] {
			return false
		}
		seen[written] = true
		switch n.Obj().Pkg().Path() + "." + n.Obj().Name() {
		case "context.Context", "io.Reader", "io.Writer", "io.ByteReader", "io.ByteWriter", "io.RuneReader",
			"io.RuneScanner", "io.ByteScanner", "io.ReadSeeker", "io.ReaderAt", "io.StringWriter", "fmt.Stringer":
			return true
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return u.NumMethods() == 0 && u.IsMethodSet()
	case *types.Signature:
		for r := range u.Results().Variables() {
			if _, basic := r.Type().Underlying().(*types.Basic); !basic && !isError(r.Type()) {
				return false
			}
		}
		return true
	case *types.Slice:
		return harmless(u.Elem(), seen)
	case *types.Array:
		return harmless(u.Elem(), seen)
	case *types.Pointer:
		return harmless(u.Elem(), seen)
	case *types.Map:
		_, key := u.Key().Underlying().(*types.Basic)
		return key && harmless(u.Elem(), seen)
	}
	return false
}

func (a *Analyzer) judge(path, name string, generic bool) (*Judgment, *Effect) {
	p := a.load(path)
	if p.err != nil {
		return nil, &Effect{What: p.err.Error()}
	}
	fn, err := p.lookup(name)
	if err != nil {
		return nil, &Effect{What: err.Error()}
	}
	w := newWalk(a, p)
	w.made = generic
	sig := fn.Type().(*types.Signature)
	if sig.TypeParams().Len() > 0 && (!generic || !askForNoMethod(sig.TypeParams())) {
		return nil, &Effect{At: p.at(fn.Pos()), What: "it has type parameters"}
	}
	for v := range sig.Params().Variables() {
		if w.made && madeHarmless(v.Type()) {
			w.roots.add(v.Type())
			continue
		}
		w.taken(v.Type(), "it takes")
	}
	if recv := sig.Recv(); recv != nil {
		w.taken(recv.Type(), "it is a method of")
	}
	for v := range sig.Results().Variables() {
		if holds(v.Type(), isFuncOrChan) {
			w.fail(p.at(fn.Pos()), "it gives a function or a channel, and what that does is not known")
		}
	}
	if w.effect != nil {
		w.effect.At = p.at(fn.Pos())
		return nil, w.effect
	}
	w.reach(fn)
	w.converted(fn)
	w.finish()
	if w.effect != nil {
		return nil, w.effect
	}
	return w.judgment(), nil
}

// Converted answers why giving what the function name of the package path
// gives to the program may have effects, or nil: the bridge runs some of its
// methods to make a Whisker value of it (see converted). Func judges this too;
// it is asked on its own of a function that is read completely, and of a
// package variable that is read.
func (a *Analyzer) Converted(path, name string) *Effect {
	p := a.load(path)
	if p.err != nil {
		return &Effect{What: p.err.Error()}
	}
	w := newWalk(a, p)
	if v, ok := p.types.Scope().Lookup(name).(*types.Var); ok {
		w.read(v.Type(), map[types.Type]bool{})
	} else {
		fn, err := p.lookup(name)
		if err != nil {
			return &Effect{What: err.Error()}
		}
		w.converted(fn)
	}
	// What is written is not asked: only what the methods run do.
	w.finish()
	return w.effect
}

// lookup finds a function, or a method by "T.M", promoted ones included.
func (p *pkg) lookup(name string) (*types.Func, error) {
	typ, method, isMethod := strings.Cut(name, ".")
	obj := p.types.Scope().Lookup(typ)
	if fn, ok := obj.(*types.Func); ok && !isMethod {
		return fn, nil
	}
	if tn, ok := obj.(*types.TypeName); ok && isMethod && !types.IsInterface(tn.Type()) {
		m, _, _ := types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, p.types, method)
		if fn, ok := m.(*types.Func); ok {
			return fn, nil
		}
	}
	return nil, fmt.Errorf("%s has no function %s that is read", p.path, name)
}

// Init judges what the package path, of a module, does when a program that
// links it starts: the values of its variables, and each func init. Those may
// change variables of the modules' packages, which nothing has read yet.
func (a *Analyzer) Init(path string) *Effect {
	p := a.load(path)
	if p.err != nil {
		return &Effect{What: p.err.Error()}
	}
	w := newWalk(a, p)
	w.starting = true
	for _, f := range p.files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
				for _, spec := range g.Specs {
					w.valueGives(p, spec.(*ast.ValueSpec))
					for _, v := range spec.(*ast.ValueSpec).Values {
						w.queue(p, v)
					}
				}
			}
		}
	}
	for _, d := range p.inits {
		w.queue(p, d)
	}
	w.finish()
	return w.effect
}

func sortedKeys[K cmp.Ordered](m map[K]bool) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
