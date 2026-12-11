package goreader

import (
	"fmt"
	"go/ast"
	"go/parser"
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

// Config tells a Reader where the user's module is and how to find what it
// does not read itself.
type Config struct {
	// Module is the module path of the user's module. Only packages at or
	// below it are read.
	Module string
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
	return &Reader{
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
	// err is why the package could not be read at all.
	err error
}

// Import makes Reader an importer for go/types: a package of the module is
// checked from source, the others come from the configuration.
func (r *Reader) Import(importPath string) (*types.Package, error) {
	if !r.InModule(importPath) {
		if r.cfg.Import == nil {
			return nil, fmt.Errorf("cannot import %s", importPath)
		}
		return r.cfg.Import(importPath)
	}
	p := r.pkg(importPath)
	if p.err != nil {
		return nil, p.err
	}
	return p.types, nil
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
		return err
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(importPath, r.cfg.Module), "/")
	var parsed []*ast.File
	p.decls = make(map[string]*ast.FuncDecl)
	for _, name := range files.Names {
		file := filepath.Join(files.Dir, name)
		// The position keeps the name the user knows the file by.
		f, err := parser.ParseFile(r.fs, file, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		r.shown[file] = path.Join(rel, name)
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
		Importer: importerFunc(r.Import),
		Error: func(err error) {
			if first == nil {
				first = err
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
	p := r.fs.Position(pos)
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
