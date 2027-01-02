package compiler

import (
	"errors"
	"fmt"
	"go/constant"
	"go/importer"
	"go/token"
	gotypes "go/types"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/135yshr/whisker/pkg/goeffect"
	"github.com/135yshr/whisker/pkg/gopkg"
	"github.com/135yshr/whisker/pkg/goreader"
	"github.com/135yshr/whisker/pkg/types"
)

// goPackages is the types.GoPackages the compiler hands the checker. The names
// a package exports, and the matching of a written name against them, come
// from a gopkg.Source, the same one the generator reads, so a package is listed
// once for both. The types come from load, and are read once per package.
type goPackages struct {
	src  gopkg.Source
	load func(importPath string) (*gotypes.Package, error)
	// reader reads the functions of the user's own module. It is nil when the
	// program has no such module, and then no Go function is pure.
	reader *goreader.Reader
	// effects judges the functions of the build's modules that are not read.
	// It is nil where nothing is built.
	effects *goeffect.Analyzer
	// buildDir is the build directory the packages are read in, and goCmd
	// runs a go command there, for verify to build the functions read in
	// (see BuildDir). buildDir is "" when they are not read in one.
	buildDir string
	goCmd    func(dir string, args ...string) *exec.Cmd
	// modules are the modules the packages are read from (see GoModulesRead).
	modules []GoModule
	// deps are the packages they are built from (see GoDeps).
	deps map[string]string

	mu    sync.Mutex
	cache map[string]typesResult
	// named are the members the program names, in the order they were asked for.
	named []goMember
}

type goMember struct{ path, name string }

type typesResult struct {
	pkg *gotypes.Package
	err error
}

// newGoPackages makes the GoPackages that reads names from src and types from
// load. Nothing is read until a member is asked for.
func newGoPackages(src gopkg.Source, load func(importPath string) (*gotypes.Package, error)) types.GoPackages {
	return &goPackages{src: src, load: load, cache: make(map[string]typesResult)}
}

// ModelInterface implements types.GoModelReader.
func (g *goPackages) ModelInterface(key string) {
	if g.reader != nil {
		g.reader.Model(key)
	}
}

// Pure implements types.GoPurity: a function of the user's own module that the
// reader reads completely is pure. Anything else, the standard library and
// other modules included, is not, and says nothing more.
func (g *goPackages) Pure(path, name string) (pure bool, why string) {
	if g.reader != nil && goreader.IsStd(path, name) {
		if _, rej := g.reader.Read(path, name); rej != nil {
			return false, rej.Error()
		}
		return true, ""
	}
	if g.reader == nil || !g.reader.InModule(path) {
		return false, ""
	}
	if _, rej := g.reader.Read(path, name); rej != nil {
		return false, rej.Error()
	}
	// What it gives is converted by the program, which runs methods of it that
	// were not read.
	if g.effects != nil {
		if effect := g.effects.Converted(path, name); effect != nil {
			return false, effect.Error()
		}
	}
	return true, ""
}

// NoEffect implements types.GoEffects, for a function of any module of the
// build: those of the standard library are pure when verify models them, and
// otherwise have effects, as documented.
func (g *goPackages) NoEffect(path, name string) (free bool, why string) {
	if _, effect, looked := g.judge(path, name); !looked {
		return false, ""
	} else if effect != nil {
		return false, effect.Error()
	}
	return true, ""
}

// GoRunSource answers a digest of the source that a call of the function name of
// the package path runs, as goeffect.Judgment.Source, or "" when it is not one
// that is known to have no side effects.
func (g *goPackages) GoRunSource(path, name string) string {
	if j, effect, looked := g.judge(path, name); looked && effect == nil {
		return j.Source
	}
	return ""
}

// judge is what effects says of a function, where it is asked about it.
func (g *goPackages) judge(path, name string) (j *goeffect.Judgment, effect *goeffect.Effect, looked bool) {
	if g.effects == nil || g.effects.IsStd(path) {
		return nil, nil, false
	}
	j, effect = g.effects.Func(path, name)
	return j, effect, true
}

// reach is what goeffect.Analyzer.Reach says of a function: whether a call of it
// stays in the memory of the program, and otherwise what does not.
func (g *goPackages) reach(path, name string) (within bool, j *goeffect.Judgment, effect *goeffect.Effect) {
	if g.effects == nil || g.effects.IsStd(path) {
		return false, nil, &goeffect.Effect{What: "it is not a function of a module that is read"}
	}
	extent, j, effect := g.effects.Reach(path, path, name)
	return extent != goeffect.Outside, j, effect
}

// LoopScope implements types.GoLoops: the variables in scope where the loop
// starts, as the reader read the function, each of the type a Whisker value of
// it has.
func (g *goPackages) LoopScope(path, name, at string) (map[string]types.Type, error) {
	if g.reader == nil || !g.reader.InModule(path) {
		return nil, fmt.Errorf("%s is not a function of this module, whose loops are read", name)
	}
	f, rej := g.reader.Read(path, name)
	if rej != nil {
		return nil, fmt.Errorf("%s is not read: %s", name, rej.Error())
	}
	w := f.WhileAt(at)
	if w == nil {
		return nil, fmt.Errorf("no loop with only a condition or none (for cond { ... } or for { ... }) of %s starts at %s", f.Qualified, at)
	}
	scope := make(map[string]types.Type, len(w.Visible))
	for _, v := range w.Visible {
		scope[v.Go] = convertGoType(v.Var.Type())
	}
	return scope, nil
}

// ReadGo answers the function name of the package path as the reader read it,
// for verify to expand, or the reason it was not read. It is the same reader
// Pure asks, so what a proof expands is what the checker let a pure function
// call.
func (g *goPackages) ReadGo(path, name string) (*goreader.Func, *goreader.Rejection) {
	if g.reader == nil {
		return nil, &goreader.Rejection{Reason: "no module is read", Via: []string{name}}
	}
	return g.reader.Read(path, name)
}

// HardToProve implements types.GoHard.
func (g *goPackages) HardToProve(path, name string) bool {
	f, rej := g.ReadGo(path, name)
	return rej == nil && f.HardToProve()
}

// BuildDir is the directory of the build module the packages are read in, and
// a go command to run in a directory in its environment: verify builds the
// Go functions it reads there, to compare them with their model. The directory
// is there until the checker's caller releases the packages.
func (g *goPackages) BuildDir() (dir string, goCmd func(dir string, args ...string) *exec.Cmd) {
	return g.buildDir, g.goCmd
}

// StartsPlainly reports whether the package path, of a module, does nothing
// when a program that links it starts but give its variables their values: the
// judgement the trials of a contract are built under (see buildSite), which
// verify asks before it builds a program that runs Go to compare it.
func (g *goPackages) StartsPlainly(path string) bool {
	return startsPlainly(g.effects, path)
}

// Member implements types.GoPackages.
func (g *goPackages) Member(path, written string) (types.GoMember, error) {
	pkg, err := g.src.Package(path)
	if err != nil {
		return types.GoMember{}, unavailable(err)
	}
	pick, candidates := gopkg.Match(written, pkg.Exports)
	if pick == "" {
		return types.GoMember{}, &types.GoMemberError{Path: path, Written: written, Candidates: candidates}
	}
	tp, err := g.types(path)
	if err != nil {
		return types.GoMember{}, unavailable(err)
	}
	obj := tp.Scope().Lookup(pick)
	if obj == nil {
		return types.GoMember{}, unavailable(fmt.Errorf("package %s has no %s in its types", path, pick))
	}
	g.mu.Lock()
	if used := (goMember{path, pick}); !slices.Contains(g.named, used) {
		g.named = append(g.named, used)
	}
	g.mu.Unlock()
	m := types.GoMember{Path: path, Name: pick}
	switch obj := obj.(type) {
	case *gotypes.Func:
		m.Kind = types.GoFuncMember
		m.Func = convertSignature(obj.Type().(*gotypes.Signature))
	case *gotypes.Const:
		m.Kind = types.GoConstMember
		m.Value = obj.Val().ExactString()
		m.Type = convertGoType(obj.Type())
		if untypedUIntConst(obj) {
			m.Type = types.UIntType{}
		}
	case *gotypes.TypeName:
		m.Kind = types.GoTypeMember
		m.Type = convertGoType(obj.Type())
	default:
		m.Kind = types.GoVarMember
		m.Type = convertGoType(obj.Type())
		// Reading it runs what names the keys of a map it holds.
		if g.effects != nil && !g.effects.IsStd(path) && mayHoldMap(obj.Type(), map[gotypes.Type]bool{}) {
			if effect := g.effects.Converted(path, pick); effect != nil {
				m.Effect = effect.Error()
			}
		}
		// A sentinel error of the module never changes, and is read as its
		// message. Any other error variable is a value of Go's, as it was.
		if g.reader != nil && g.reader.InModule(path) && implementsError(obj.Type()) {
			if s, rej := g.reader.Sentinel(path, pick); rej == nil {
				m.Type, m.Sentinel, m.Message = types.HeldError, true, s.Message
				if s.Pkg != path || s.Name != pick {
					m.SentinelPkg, m.SentinelName = s.Pkg, s.Name
					m.SentinelPkgName, _, _ = strings.Cut(s.Qualified, ".")
				}
			}
		}
	}
	return m, nil
}

// ReadGoType answers the type name of the package path, a type of the user's
// module, as the reader reads a value of it, for verify; or the reason it is
// not read.
func (g *goPackages) ReadGoType(path, name string) (goreader.Type, *goreader.Rejection) {
	if g.reader == nil {
		return goreader.Type{}, &goreader.Rejection{Reason: "no module is read", Via: []string{name}}
	}
	return g.reader.Type(path, name)
}

// Sentinel answers the sentinel error name of the package path, for verify;
// or the reason it is not one.
func (g *goPackages) Sentinel(path, name string) (*goreader.Sentinel, *goreader.Rejection) {
	if g.reader == nil {
		return nil, &goreader.Rejection{Reason: "no module is read", Via: []string{name}}
	}
	return g.reader.Sentinel(path, name)
}

// untypedUIntConst says whether c is an untyped integer constant too big for
// an Int but still a UInt: past the largest int64, up to the largest uint64.
// A typed constant keeps the type Go gave it, and one past uint64 is left an
// Int, which the build then refuses in Whisker's words.
func untypedUIntConst(c *gotypes.Const) bool {
	b, ok := c.Type().(*gotypes.Basic)
	if !ok || b.Kind() != gotypes.UntypedInt {
		return false
	}
	v := constant.ToInt(c.Val())
	if _, exact := constant.Int64Val(v); exact {
		return false
	}
	_, exact := constant.Uint64Val(v)
	return exact
}

// readAll reads the names and the types of each package in paths now, rather
// than when a member is asked for, and answers the first that cannot be read.
// The types are read from the export data go list compiles, so a package that
// does not compile is an error here even when the program uses none of its
// members.
func (g *goPackages) readAll(paths []string) error {
	for _, path := range paths {
		if _, err := g.src.Package(path); err != nil {
			return fmt.Errorf("error: Go package %q could not be read: %w", path, err)
		}
		if _, err := g.types(path); err != nil {
			// The loader names the package too; it is named once here.
			why := strings.TrimSpace(strings.TrimPrefix(err.Error(), "cannot read the types of "+path+":"))
			if why == "" {
				return fmt.Errorf("error: Go package %q could not be read", path)
			}
			return fmt.Errorf("error: Go package %q could not be read: %s", path, why)
		}
	}
	return nil
}

// types reads the package's types once, failures included.
func (g *goPackages) types(path string) (*gotypes.Package, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if r, ok := g.cache[path]; ok {
		return r.pkg, r.err
	}
	pkg, err := g.load(path)
	g.cache[path] = typesResult{pkg, err}
	return pkg, err
}

// newTypesLoader returns a function that reads the types of a package from
// the export data go list builds for it, the way a program that imports it
// from the lister's directory would see it. That directory is the prepared
// build module, so a package that had to be fetched is reachable; an empty one
// reads the standard library from wherever the process is.
//
// Export data is read rather than source because go/build, which the source
// importer uses, runs go list in the process's own directory: with a package to
// fetch that would write the compiler's own go.mod.
//
// One go list names the package and everything it needs; the importer keeps
// what it read, so a loader reads each package once.
//
// The export data is that of the go command on the PATH, whose version a
// whisker built with an older Go may not read: then all is read from source, as
// target builds it.
func newTypesLoader(lister gopkg.Lister, target func() goTarget) func(importPath string) (*gotypes.Package, error) {
	l := &exportLoader{lister: lister, files: make(map[string]string), source: newSourceTypes(lister, target)}
	l.imp = importer.ForCompiler(token.NewFileSet(), "gc", l.open)
	return l.load
}

type exportLoader struct {
	lister gopkg.Lister
	imp    gotypes.Importer

	mu sync.Mutex
	// files are the export files go list has named, by import path.
	files map[string]string
	// source reads the packages from source, and does once fromSource is set:
	// the types of a package read in both ways are not the same types.
	source     *sourceTypes
	fromSource bool
	// fromExport is set once a package was read from export data.
	fromExport bool
}

func (l *exportLoader) load(path string) (*gotypes.Package, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, listed := l.files[path]; !listed {
		infos, err := gopkg.Load(l.lister, "-deps", "-export", path)
		if err != nil {
			return nil, err
		}
		for p, info := range infos {
			if info.Export != "" {
				l.files[p] = info.Export
			}
		}
		info, ok := infos[path]
		// unsafe has no export file: the importer knows it without one.
		if !ok || info.Err != "" || (info.Export == "" && path != "unsafe") {
			return nil, fmt.Errorf("cannot read the types of %s: %s", path, info.Err)
		}
	}
	if !l.fromSource {
		pkg, err := importExport(l.imp, path)
		// unsafe is known without export data.
		if err == nil && path != "unsafe" {
			l.fromExport = true
		}
		if l.fromExport || !errors.Is(err, errExportVersion) {
			if err != nil {
				return nil, fmt.Errorf("cannot read the types of %s: %w", path, err)
			}
			return pkg, nil
		}
		l.fromSource = true
	}
	pkg, err := l.source.load(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the types of %s (whisker was built with %s, and the go command on the PATH may be newer): %w", path, runtime.Version(), err)
	}
	return pkg, nil
}

// errExportVersion says that export data is of a version not known here.
var errExportVersion = errors.New("the export data is of another version of Go")

// importExport is imp.Import(path). The importer panics on export data of a
// later version than its own.
func importExport(imp gotypes.Importer, path string) (pkg *gotypes.Package, err error) {
	defer func() {
		if r := recover(); r != nil {
			pkg, err = nil, fmt.Errorf("%w: %v", errExportVersion, r)
		}
	}()
	pkg, err = imp.Import(path)
	if err != nil && strings.Contains(err.Error(), "newer version") {
		err = fmt.Errorf("%w: %w", errExportVersion, err)
	}
	return pkg, err
}

// open is the importer's lookup: the export file of a package go list named.
func (l *exportLoader) open(path string) (io.ReadCloser, error) {
	file, ok := l.files[path]
	if !ok {
		return nil, fmt.Errorf("no export data for %s", path)
	}
	return os.Open(file)
}

// unavailable marks err as a package that could not be read, keeping the cause.
func unavailable(err error) error {
	return fmt.Errorf("%w: %w", types.ErrGoUnavailable, err)
}

// mayHoldMap reports whether a value of type t may hold a map, itself or
// behind an interface.
func mayHoldMap(t gotypes.Type, seen map[gotypes.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *gotypes.Map, *gotypes.Interface:
		return true
	case *gotypes.Pointer:
		return mayHoldMap(u.Elem(), seen)
	case *gotypes.Slice:
		return mayHoldMap(u.Elem(), seen)
	case *gotypes.Array:
		return mayHoldMap(u.Elem(), seen)
	case *gotypes.Struct:
		for f := range u.Fields() {
			if f.Exported() && mayHoldMap(f.Type(), seen) {
				return true
			}
		}
	}
	return false
}
