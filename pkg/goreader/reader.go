package goreader

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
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
	// Locate finds the files of a package of the module by its import path.
	Locate func(importPath string) (Files, error)
	// Import gives the types of a package outside the module, which the
	// module's packages import, the standard library included. Nothing in
	// such a package is read; it is only what type checking needs.
	Import func(importPath string) (*types.Package, error)
}

// Reader reads functions of the packages of one module. It reads and checks a
// package once, and a function once. It is safe for concurrent use.
type Reader struct {
	cfg Config
	fs  *token.FileSet
	// sizes and word are the target's: word is the width of int in bits, 0 when
	// the target is not known.
	sizes types.Sizes
	word  int

	mu    sync.Mutex
	pkgs  map[string]*pkgData
	funcs map[string]result
	// active are the functions being read, to find recursion.
	active map[string]bool
	// shown is the name a parsed file is shown by.
	shown map[string]string
}

type result struct {
	f   *Func
	rej *Rejection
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
		active: make(map[string]bool),
		shown:  make(map[string]string),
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
	if !r.InModule(importPath) {
		return nil, &Rejection{Reason: fmt.Sprintf("%s is outside the module, and only the module is read", importPath), Via: []string{path.Base(importPath) + "." + name}}
	}
	res := r.read(importPath, name)
	return res.f, res.rej
}

// pkgData is a package of the module, parsed and type checked.
type pkgData struct {
	types *types.Package
	info  *types.Info
	// decls are the top-level functions by name.
	decls map[string]*ast.FuncDecl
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
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				p.decls[fd.Name.Name] = fd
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
	p.types = tp
	return nil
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

// read reads one function, once. A function already being read is recursion.
func (r *Reader) read(importPath, name string) result {
	key := importPath + "\x00" + name
	if res, ok := r.funcs[key]; ok {
		return res
	}
	res := r.readFunc(importPath, name, key)
	r.funcs[key] = res
	return res
}
