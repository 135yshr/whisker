package goreader

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
}

func (c *InitCode) Error() string {
	return fmt.Sprintf("%s (%s) has initialization code, which verify does not run", c.Pkg, c.At)
}

// FindInitCode lists the packages roots import, themselves included, with a
// go command made by goCmd to run in dir, and looks for initialization code
// in each that belongs to one of modules; with no modules, to the module of
// one of roots. Packages of any other module, the standard library and
// published modules, are left to Go. It answers the first found, or nil.
func FindInitCode(goCmd func(dir string, args ...string) *exec.Cmd, dir string, roots, modules []string) (*InitCode, error) {
	const format = "{{.ImportPath}}\t{{if .Module}}{{.Module.Path}}\t{{.Module.Dir}}{{else}}\t{{end}}\t{{.Dir}}\t{{join .GoFiles \",\"}}\t{{join .CgoFiles \",\"}}\t{{.DepOnly}}"
	cmd := goCmd(dir, append([]string{"list", "-deps", "-f", format}, roots...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed while looking for initialization code: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	type listed struct {
		path, module, moduleDir, dir string
		goFiles, cgoFiles            []string
	}
	var pkgs []listed
	mods := slices.Clone(modules)
	for line := range strings.SplitSeq(strings.TrimSpace(out.String()), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 7 {
			continue
		}
		p := listed{path: f[0], module: f[1], moduleDir: f[2], dir: f[3], goFiles: splitList(f[4]), cgoFiles: splitList(f[5])}
		pkgs = append(pkgs, p)
		if len(modules) == 0 && f[6] == "false" && p.module != "" && !slices.Contains(mods, p.module) {
			mods = append(mods, p.module)
		}
	}
	for _, p := range pkgs {
		if p.module == "" || !slices.Contains(mods, p.module) {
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
		for _, name := range p.goFiles {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, filepath.Join(p.dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				return nil, fmt.Errorf("error: %s: %w", at(name, 1), err)
			}
			if pos, ok := initCodeIn(file); ok {
				return &InitCode{Pkg: p.path, At: at(name, fset.Position(pos).Line)}, nil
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
	env := []string{"HOME=" + home}
	for _, name := range []string{"PATH", "TMPDIR", "SYSTEMROOT"} {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// splitList splits what go list joined with commas.
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// initCodeIn finds a func init in file, or a package-level variable whose
// value is not plain (see plainInit), and answers where it is.
func initCodeIn(file *ast.File) (token.Pos, bool) {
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
					if !plainInit(v) {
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

// plainInit reports whether the value of a package-level variable is computed
// without running code: literals, names, operators, a conversion to a basic
// type, and composite literals and function literals made of those. Any
// other kind of expression, a call above all, is not plain.
func plainInit(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit, *ast.Ident, *ast.FuncLit:
		return true
	case *ast.SelectorExpr:
		return plainInit(e.X)
	case *ast.ParenExpr:
		return plainInit(e.X)
	case *ast.UnaryExpr:
		return e.Op != token.ARROW && plainInit(e.X)
	case *ast.BinaryExpr:
		return plainInit(e.X) && plainInit(e.Y)
	case *ast.KeyValueExpr:
		return plainInit(e.Key) && plainInit(e.Value)
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			if !plainInit(el) {
				return false
			}
		}
		return true
	case *ast.CallExpr:
		id, ok := e.Fun.(*ast.Ident)
		return ok && slices.Contains(basicTypes, id.Name) && len(e.Args) == 1 && plainInit(e.Args[0])
	}
	return false
}
