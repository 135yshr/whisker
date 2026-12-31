package goreader

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Files are the Go source files of one package: the directory and the names of
// the files in it that belong to the build (no tests).
type Files struct {
	Dir   string
	Names []string
}

// ErrOtherModule is what Locate wraps when a package whose path is under the
// module's belongs to another module, one with a go.mod of its own. Such a
// package is type checked from Import, as any package outside the module is,
// and none of its functions is read.
var ErrOtherModule = errors.New("another module")

// errCgo is why a package with a file that imports "C" is not read. What C
// declares is known only to cgo, which the reader does not run: go/types told
// to take C as known still folds constants, such as unsafe.Sizeof of a struct
// with a C field, to values the build does not have. So no function of the
// package is read, and a package that imports it does not type check.
var errCgo = errors.New("the package uses cgo, which is not read")

// Config tells a Reader where the user's module is and how to find what it
// does not read itself.
type Config struct {
	// Module is the module path of the user's module. Only packages at or
	// below it are read.
	Module string
	// GOARCH is the architecture the module is built for, which says how wide
	// int and uint are. When it is not one Go knows, what depends on that
	// width is not read.
	GOARCH string
	// GOOS is the operating system the module is built for, which with
	// GOARCH says how much Go allocates at most (see mostMake).
	GOOS string
	// GoVersion is the version of the Go toolchain that builds the module,
	// as go env GOVERSION says it (go1.27.5). What encoding/json does with
	// the tag option string on a string changed in Go 1.27.1: with no
	// version, or one before 1.27 or past it, that is not read.
	GoVersion string
	// GOEXPERIMENT is the build's, as go env GOEXPERIMENT says it. With
	// nojsonv2 (or none), encoding/json is the one of Go 1.24, whose errors
	// and edge cases the model does not follow: then no call of it is read.
	GOEXPERIMENT string
	// Locate finds the files of a package of the module by its import path.
	Locate func(importPath string) (Files, error)
	// Import gives the types of a package outside the module, which the
	// module's packages import, the standard library included. Nothing in
	// such a package is read; it is only what type checking needs.
	Import func(importPath string) (*types.Package, error)
	// Std finds the files of a package of the standard library that the build
	// compiles, to read where a sentinel error of it is declared (see
	// stdsentinel.go). With none given, none is taken for a sentinel.
	Std func(importPath string) (Files, error)
	// Packages lists the import paths of every package of the module, for
	// what has to hold of all of them: that none assigns an exported
	// sentinel error (see Sentinel). With none given, an exported variable
	// is not taken for a sentinel.
	Packages func() ([]string, error)
}

// Reader reads functions of the packages of one module. It reads and checks a
// package once, and a function once. It is safe for concurrent use.
type Reader struct {
	// modeled are the interfaces that have a model (see Model).
	modeled map[string]bool

	cfg Config
	fs  *token.FileSet
	// sizes and word are the target's: word is the width of int in bits, 0 when
	// the target is not known.
	sizes types.Sizes
	word  int

	mu    sync.Mutex
	pkgs  map[string]*pkgData
	funcs map[string]result
	// active are the functions being read, by key, to find recursion, and
	// stack the keys in the order they were begun. waiting are the functions
	// read in full that call one still being read, which a rejection of that
	// one takes back (see read).
	active  map[string]*Func
	stack   []string
	waiting []waiter
	// shown is the name a parsed file is shown by.
	shown map[string]string
	// sentinels are the package variables asked about as sentinel errors,
	// and ids how many have been numbered.
	sentinels map[*types.Var]sentinelResult
	ids       int
	// stdSentinels are the variables of the standard library asked about as
	// sentinel errors, by package and name.
	stdSentinels map[string]sentinelResult
	// writes are the parameters each function writes through (see written).
	writes map[*types.Func][]bool
	// tables are the package variables asked about as tables (see table.go).
	tables map[*types.Var]tableResult
	// parsed are the files of other packages of the module, parsed but not
	// checked, to look for assignments to a sentinel; listed are the module's
	// packages, once listed.
	parsed map[string][]*ast.File
	listed *listedPackages
}

type sentinelResult struct {
	s   *Sentinel
	why string
	at  Pos
}

type listedPackages struct {
	paths []string
	err   error
}

type result struct {
	f   *Func
	rej *Rejection
	// low is the lowest place on the stack of a function the read reached
	// while that one was still being read: below the function's own place,
	// it is in a cycle of calls with the functions from there up.
	low int
}

// waiter is a function read in full, key, whose read reached the one at place
// low on the stack while that one was still being read.
type waiter struct {
	key string
	low int
}

// New makes a Reader.
func New(cfg Config) *Reader {
	sizes := types.SizesFor("gc", cfg.GOARCH)
	word := 0
	if sizes != nil {
		word = int(sizes.Sizeof(types.Typ[types.Int])) * 8
	}
	return &Reader{
		sizes:  sizes,
		word:   word,
		cfg:    cfg,
		fs:     token.NewFileSet(),
		pkgs:   make(map[string]*pkgData),
		funcs:  make(map[string]result),
		active: make(map[string]*Func),
		shown:  make(map[string]string),

		sentinels:    make(map[*types.Var]sentinelResult),
		stdSentinels: make(map[string]sentinelResult),
		tables:       make(map[*types.Var]tableResult),
		writes:       make(map[*types.Func][]bool),
		parsed:       make(map[string][]*ast.File),
	}
}

// InModule reports whether the import path is a package of the module.
func (r *Reader) InModule(importPath string) bool {
	m := r.cfg.Module
	return m != "" && (importPath == m || strings.HasPrefix(importPath, m+"/"))
}

// Read reads the function name of the package importPath. Exactly one of the
// results is not nil: the function, read completely and everything it calls
// too, or the reason it was not.
func (r *Reader) Read(importPath, name string) (*Func, *Rejection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if IsStd(importPath, name) {
		return r.readStd(importPath, name)
	}
	if !r.InModule(importPath) {
		return nil, &Rejection{Reason: fmt.Sprintf("%s is outside the module, and only the module is read", importPath), Via: []string{path.Base(importPath) + "." + name}}
	}
	res := r.read(importPath, name)
	if res.f != nil {
		if len(res.f.InOut) > 0 {
			what := "it writes through the pointer %s it is given, and a Whisker value is not written"
			// A pointer to a buffer counts as written whatever is done with it.
			if slices.ContainsFunc(res.f.InOut, func(i int) bool { return isBufferName(res.f.Params[i].Type.Go) }) {
				what = "it takes the pointer to a buffer %s, which a Whisker value cannot be"
			}
			return nil, &Rejection{At: res.f.At, Reason: fmt.Sprintf(what+": it is read only where Go calls it", outNames(res.f)), Via: []string{res.f.Qualified}}
		}
		for _, p := range append(slices.Clone(res.f.Params), res.f.Results...) {
			if holdsBytes(p.Type) {
				return nil, &Rejection{At: res.f.At, Reason: "a slice of bytes is not read where Whisker hands one to Go or Go one to Whisker, which does not tell a nil one from an empty one as Go does", Via: []string{res.f.Qualified}}
			}
		}
	}
	return res.f, res.rej
}

// holdsBytes reports whether a value of ty is a slice of bytes or holds one.
func holdsBytes(ty Type) bool {
	switch {
	case ty.Kind == String:
		return ty.Bytes
	case ty.Elem != nil:
		return holdsBytes(*ty.Elem)
	}
	for _, f := range ty.Fields {
		if holdsBytes(f.Type) {
			return true
		}
	}
	return false
}

// ReadMethod reads the method method of the type typeName of the package
// importPath, as Read reads a function: its receiver is its first parameter.
func (r *Reader) ReadMethod(importPath, typeName, method string) (*Func, *Rejection) {
	return r.Read(importPath, typeName+"."+method)
}

// pkgData is a package of the module, parsed and type checked.
type pkgData struct {
	types *types.Package
	info  *types.Info
	// decls are the top-level functions by name, and the methods by the name
	// of their type, a dot, and theirs.
	decls map[string]*ast.FuncDecl
	// files are the package's files, parsed and checked.
	files []*ast.File
	// err is why the package could not be read at all, and at where.
	err error
	at  Pos
	// dot is where a file of the package has a dot import, which refuses the
	// package's own functions; a package that only imports it is not touched.
	dot *Pos
}

// Import makes Reader an importer for go/types: a package of the module is
// checked from source, the others come from the configuration.
func (r *Reader) Import(importPath string) (*types.Package, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.importLocked(importPath)
}

// importLocked is Import with r.mu held, which is how go/types calls it while
// a package is checked.
func (r *Reader) importLocked(importPath string) (*types.Package, error) {
	if r.InModule(importPath) {
		p := r.pkg(importPath)
		// A package of another module under the module's path is imported
		// as any package outside is.
		if !errors.Is(p.err, ErrOtherModule) {
			if p.err != nil {
				return nil, p.err
			}
			return p.types, nil
		}
	}
	if r.cfg.Import == nil {
		return nil, fmt.Errorf("cannot import %s", importPath)
	}
	return r.cfg.Import(importPath)
}

// pkg parses and checks a package of the module, once.
func (r *Reader) pkg(importPath string) *pkgData {
	if p, ok := r.pkgs[importPath]; ok {
		return p
	}
	p := &pkgData{}
	r.pkgs[importPath] = p // a cycle, which Go does not allow, ends here
	p.err = r.load(importPath, p)
	return p
}

func (r *Reader) load(importPath string, p *pkgData) error {
	if r.cfg.Locate == nil {
		return fmt.Errorf("the files of %s are not known", importPath)
	}
	files, err := r.cfg.Locate(importPath)
	if err != nil {
		p.at = Pos{File: importPath}
		return err
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(importPath, r.cfg.Module), "/")
	var parsed []*ast.File
	p.decls = make(map[string]*ast.FuncDecl)
	for _, name := range files.Names {
		file := filepath.Join(files.Dir, name)
		// A position shows the name the user knows the file by.
		r.shown[file] = path.Join(rel, name)
		f, err := parser.ParseFile(r.fs, file, nil, parser.SkipObjectResolution)
		if err != nil {
			if list, ok := err.(scanner.ErrorList); ok && len(list) > 0 {
				// Under a //line directive the position names another file:
				// the real one is the file being parsed, with no line.
				p.at = Pos{File: r.shown[file]}
				if shown, ok := r.shown[list[0].Pos.Filename]; ok {
					p.at = Pos{File: shown, Line: list[0].Pos.Line}
				}
				return errors.New(list[0].Msg)
			}
			p.at = Pos{File: r.shown[file]}
			return err
		}
		for _, imp := range f.Imports {
			if imp.Path.Value == `"C"` {
				p.at = r.display(imp.Pos())
				return errCgo
			}
			// A dot import makes the names of a package appear as if they were
			// this one's, so a package variable would look like a local.
			if imp.Name != nil && imp.Name.Name == "." && p.dot == nil {
				at := r.display(imp.Pos())
				p.dot = &at
			}
		}
		parsed = append(parsed, f)
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			switch {
			case !ok:
			case fd.Recv == nil:
				p.decls[fd.Name.Name] = fd
			case len(fd.Recv.List) == 1 && recvName(fd) != "":
				p.decls[recvName(fd)+"."+fd.Name.Name] = fd
			}
		}
	}
	if len(parsed) == 0 {
		return fmt.Errorf("package %s has no Go files", importPath)
	}
	p.info = &types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
	}
	var first error
	conf := types.Config{
		Importer: importerFunc(r.importLocked),
		Sizes:    r.sizes,
		Error: func(err error) {
			if first != nil {
				return
			}
			first = err
			if te, ok := err.(types.Error); ok {
				p.at = r.display(te.Pos)
				first = errors.New(te.Msg)
			}
		},
	}
	tp, _ := conf.Check(importPath, r.fs, parsed, p.info)
	if first != nil {
		return first
	}
	p.types, p.files = tp, parsed
	return nil
}

// recvName is the name of the type a method is declared on, "" when it is
// written some way that is not a type's name.
func recvName(fd *ast.FuncDecl) string {
	t := fd.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	switch x := t.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.IndexExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.IndexListExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(p string) (*types.Package, error) { return f(p) }

// display is how a position is shown: the path of the file from the module's
// root.
func (r *Reader) display(pos token.Pos) Pos {
	// The position the file really has, whatever a //line directive says.
	p := r.fs.PositionFor(pos, false)
	return Pos{File: r.shown[p.Filename], Line: p.Line}
}

// read reads one function, once. A function already being read is recursion
// (see fn.call): its partial Func, whose body is filled in once its read ends,
// is what the call is of. A function read in full that reached one still being
// read is a waiter until that one's read ends: when it is rejected, every
// function that reached it is rejected too, as it calls what is not read.
func (r *Reader) read(importPath, name string) result {
	key := importPath + "\x00" + name
	if res, ok := r.funcs[key]; ok {
		return res
	}
	place := len(r.stack)
	r.stack = append(r.stack, key)
	res := r.readFunc(importPath, name, key, place)
	r.stack = r.stack[:place]
	kept := r.waiting[:0]
	for _, w := range r.waiting {
		switch {
		case w.low < place && res.rej == nil:
			kept = append(kept, w)
		case res.rej != nil:
			rej := *res.rej
			rej.Via = append([]string{r.funcs[w.key].f.Qualified}, rej.Via...)
			r.funcs[w.key] = result{rej: &rej, low: done}
		default:
			// What it reached is read, and none of it was rejected.
			got := r.funcs[w.key]
			got.low = done
			r.funcs[w.key] = got
		}
	}
	r.waiting = kept
	if res.rej == nil && res.low < place {
		r.waiting = append(r.waiting, waiter{key: key, low: res.low})
	} else {
		res.low = done
	}
	r.funcs[key] = res
	return res
}

// done is the low of a read that reached no function still being read.
const done = math.MaxInt

// maxMake is the longest slice of elem make is asked to make: 2^32 elements,
// or fewer where their bytes would pass what Go allocates on the target. Go
// panics on a slice whose bytes pass a limit that depends on the operating
// system as well: on a 64-bit target the least is 2^40 bytes (iOS), and on a
// 32-bit one or WebAssembly 2^31 - 1 (MIPS).
func (r *Reader) maxMake(elem types.Type) uint64 {
	const most = 1 << 32
	limit := uint64(1<<31 - 1)
	if r.word == 64 && r.cfg.GOARCH != "wasm" {
		limit = 1 << 40
	}
	size := uint64(r.sizes.Sizeof(elem))
	if size == 0 {
		return most
	}
	return min(most, limit/size)
}

// mostMake is the longest slice of elem Go makes on the target: past it make
// panics, and up to it the program allocates the memory or runs out of it. Its
// bytes are at most maxAlloc of Go's runtime/malloc.go, 2^48 on a 64-bit
// target and 2^40 on iOS; of a 32-bit target and WebAssembly they are taken to
// be at most 2^31 - 1, which the least of them allows. Elements of no size take
// no memory, so nothing but the largest int would stop a make of them: the
// model stops past 2^32 of them, sooner than Go (see also append, which export
// lean does not write of them).
func (r *Reader) mostMake(elem types.Type) uint64 {
	limit := uint64(1<<31 - 1)
	if r.word == 64 {
		switch {
		case r.cfg.GOARCH == "wasm":
		case r.cfg.GOOS == "ios" && r.cfg.GOARCH == "arm64":
			limit = 1 << 40
		default:
			limit = 1 << 48
		}
	}
	size := uint64(r.sizes.Sizeof(elem))
	if size == 0 {
		return 1 << 32
	}
	return limit / size
}

// mostGrown is the most bytes a buffer grows by: as many as make([]byte, n)
// makes, but where an int is 32 bits a page less. Growing rounds the size up
// to a whole page of 8192 bytes (roundupsize of runtime/msize.go), and a size
// within a page of 2^31 rounds to one no int holds, on which Go panics.
func (r *Reader) mostGrown() uint64 {
	most := r.mostMake(types.Typ[types.Uint8])
	if r.word == 32 {
		most -= 8192 - 1
	}
	return most
}

// isBufferName reports whether goType is a pointer to a buffer.
func isBufferName(goType string) bool {
	return goType == "*bytes.Buffer" || goType == "*strings.Builder"
}
