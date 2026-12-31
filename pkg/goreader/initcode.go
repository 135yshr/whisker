package goreader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// InitCode is code of a package that runs when a program that links it
// starts: a func init, or a package-level variable whose value is computed.
// Verify reads what a function does, not what its package does before it is
// called, so it does not run a program that would run such code.
type InitCode struct {
	// Pkg is the package's import path, and At the file, from the root of
	// its module, and the line.
	Pkg, At string
	// Why is what of it is not accepted, and where, for who asks for it: "" where
	// that is not known.
	Why string
}

func (c *InitCode) Error() string {
	return fmt.Sprintf("%s (%s) has initialization code, which verify does not run", c.Pkg, c.At)
}

// Trusted is a module FindInitCode does not look in: the module of Path,
// where the build takes it from Dir, a replacement of it with that directory;
// with no Dir, where the build takes it as required, replaced by nothing. The
// same module from anywhere else is looked in.
type Trusted struct {
	Path, Dir string
}

// trusts reports whether t is the module of path, at moduleDir, replaced or
// not as replaced says.
func (t Trusted) trusts(path, moduleDir string, replaced bool) bool {
	if path == "" || path != t.Path || replaced != (t.Dir != "") {
		return false
	}
	return !replaced || sameDir(moduleDir, t.Dir)
}

// sameDir says whether a and b name one directory. The go command names it by
// the path it found it by, which on macOS is under /private where the
// temporary folder is named without it.
func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// FindInitCode lists the packages roots import, themselves included, with a
// go command made by goCmd to run in dir, and looks for initialization code
// in each but those of the standard library and of the modules in trusted.
// Published modules the module requires are looked in as the module is: a
// program that links one would run its initialization code too. It answers
// the first found, or nil. harmless, when it is not nil, is asked about a
// package that has some, and what it answers for is passed over.
func FindInitCode(goCmd func(dir string, args ...string) *exec.Cmd, dir string, roots []string, trusted []Trusted, harmless func(importPath string) bool) (*InitCode, error) {
	// JSON, which holds any path as it is: a tab or a comma in the name of
	// a directory or a file does not hide a package.
	const fields = "ImportPath,Dir,Module,GoFiles,CgoFiles,Standard"
	cmd := goCmd(dir, append([]string{"list", "-deps", "-json=" + fields}, roots...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed while looking for initialization code: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	type listedModule struct {
		Path, Dir string
		Replace   *struct{}
	}
	type listedPkg struct {
		ImportPath, Dir   string
		Module            *listedModule
		GoFiles, CgoFiles []string
		Standard          bool
	}
	type listed struct {
		path, module, moduleDir, dir string
		goFiles, cgoFiles            []string
		replaced, standard           bool
	}
	var pkgs []listed
	for dec := json.NewDecoder(&out); ; {
		var lp listedPkg
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, fmt.Errorf("error: go list gave what is not a package while looking for initialization code: %w", err)
		}
		p := listed{path: lp.ImportPath, dir: lp.Dir, goFiles: lp.GoFiles, cgoFiles: lp.CgoFiles, standard: lp.Standard}
		if lp.Module != nil {
			p.module, p.moduleDir, p.replaced = lp.Module.Path, lp.Module.Dir, lp.Module.Replace != nil
		}
		pkgs = append(pkgs, p)
	}
	for _, p := range pkgs {
		if p.standard || slices.ContainsFunc(trusted, func(t Trusted) bool { return t.trusts(p.module, p.moduleDir, p.replaced) }) {
			continue
		}
		at := func(file string, line int) string {
			rel, err := filepath.Rel(p.moduleDir, filepath.Join(p.dir, file))
			if err != nil {
				rel = filepath.Join(p.dir, file)
			}
			return fmt.Sprintf("%s:%d", filepath.ToSlash(rel), line)
		}
		if len(p.cgoFiles) > 0 {
			// C has initialization of its own, which is not read at all.
			return &InitCode{Pkg: p.path, At: at(p.cgoFiles[0], 1)}, nil
		}
		fset := token.NewFileSet()
		files := make([]*ast.File, len(p.goFiles))
		for i, name := range p.goFiles {
			file, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, fmt.Errorf("error: %s: %w", at(name, 1), err)
			}
			files[i] = file
		}
		// A name the package declares hides the basic type of that name in
		// every file of the package: int(1) may then call a function.
		declared := map[string]bool{}
		for _, file := range files {
			declaredIn(file, declared)
		}
		// The line is the one in the file, not one a //line directive names.
		for i, file := range files {
			if pos, ok := initCodeIn(file, declared); ok {
				if harmless != nil && harmless(p.path) {
					break
				}
				return &InitCode{Pkg: p.path, At: at(p.goFiles[i], fset.PositionFor(pos, false).Line)}, nil
			}
		}
	}
	return nil, nil
}

// RunEnv is the environment verify runs a program that links the module in:
// the PATH and the temporary directory the process has, and home as HOME.
// Nothing else of the environment, a secret held in a variable among it, is
// handed on.
func RunEnv(home string) []string {
	return runEnvFrom(home, os.LookupEnv)
}

// runEnvFrom is RunEnv of the environment lookup reads, as os.LookupEnv
// does: a test hands one in rather than setting the process's own.
func runEnvFrom(home string, lookup func(string) (string, bool)) []string {
	env := []string{"HOME=" + home}
	for _, name := range []string{"PATH", "TMPDIR", "SYSTEMROOT"} {
		if v, ok := lookup(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// declaredIn adds the names file declares at package level to names.
func declaredIn(file *ast.File, names map[string]bool) {
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					for _, n := range spec.Names {
						names[n.Name] = true
					}
				case *ast.TypeSpec:
					names[spec.Name.Name] = true
				}
			}
		}
	}
}

// initCodeIn finds a func init in file, or a package-level variable whose
// value is not plain (see initJudge.plain), and answers where it is. declared are
// the names the package declares.
func initCodeIn(file *ast.File, declared map[string]bool) (token.Pos, bool) {
	// The name each import takes in the file, for the package it names.
	// A package-level name cannot be one of them: Go refuses a name declared
	// both in the file block and in the package block.
	imports := map[string]string{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name != "_" && name != "." {
			imports[name] = path
		}
	}
	plain := initJudge{declared: declared, imports: imports}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				return d.Pos(), true
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR {
				continue
			}
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, v := range vs.Values {
					if !plain.plain(v) {
						return v.Pos(), true
					}
				}
			}
		}
	}
	return token.NoPos, false
}

// basicTypes are the types a conversion to which runs no code.
var basicTypes = []string{
	"bool", "string", "byte", "rune", "uintptr",
	"int", "int8", "int16", "int32", "int64",
	"uint", "uint8", "uint16", "uint32", "uint64",
	"float32", "float64", "complex64", "complex128",
}

// pureCalls are the functions of the standard library, by import path and
// name, that a package-level variable may call: each touches nothing but the
// value it makes, and calls no method of what it is given when its arguments
// are as the function asks. A string argument runs no code however it is
// computed, so a plain one is enough; Errorf calls the Error, String or Format
// method of any other argument that has one, so those must be literals.
var pureCalls = map[string]func(args []ast.Expr, plain func(ast.Expr) bool) bool{
	"errors.New":              oneString,
	"regexp.MustCompile":      oneString,
	"regexp.MustCompilePOSIX": oneString,
	"fmt.Errorf":              formatOfLiterals,
}

func oneString(args []ast.Expr, plain func(ast.Expr) bool) bool {
	return len(args) == 1 && plain(args[0])
}

func formatOfLiterals(args []ast.Expr, plain func(ast.Expr) bool) bool {
	if len(args) == 0 || !plain(args[0]) {
		return false
	}
	for _, a := range args[1:] {
		if _, ok := a.(*ast.BasicLit); !ok {
			return false
		}
	}
	return true
}

// initJudge judges the values of a file's package-level variables. declared
// are the names the package declares, and imports the packages the file
// imports, by the name each takes in the file.
type initJudge struct {
	declared map[string]bool
	imports  map[string]string
}

// plain reports whether the value of a package-level variable is computed
// without running code no one read: literals, names, operators, a conversion
// to a basic type, a call of a function of pureCalls, and composite literals
// and function literals made of those. Any other kind of expression, any
// other call above all, is not plain. A conversion is to a basic type only
// when the package declares no name of that type.
func (j initJudge) plain(e ast.Expr) bool {
	plain := j.plain
	switch e := e.(type) {
	case *ast.BasicLit, *ast.Ident, *ast.FuncLit:
		return true
	case *ast.SelectorExpr:
		return plain(e.X)
	case *ast.ParenExpr:
		return plain(e.X)
	case *ast.UnaryExpr:
		return e.Op != token.ARROW && plain(e.X)
	case *ast.BinaryExpr:
		return plain(e.X) && plain(e.Y)
	case *ast.KeyValueExpr:
		return plain(e.Key) && plain(e.Value)
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			if !plain(el) {
				return false
			}
		}
		return true
	case *ast.CallExpr:
		if e.Ellipsis.IsValid() {
			return false
		}
		switch fun := e.Fun.(type) {
		case *ast.Ident:
			return slices.Contains(basicTypes, fun.Name) && !j.declared[fun.Name] && len(e.Args) == 1 && plain(e.Args[0])
		case *ast.SelectorExpr:
			pkg, ok := fun.X.(*ast.Ident)
			if !ok {
				return false
			}
			path, ok := j.imports[pkg.Name]
			if !ok {
				return false
			}
			args, ok := pureCalls[path+"."+fun.Sel.Name]
			return ok && args(e.Args, plain)
		}
	}
	return false
}
