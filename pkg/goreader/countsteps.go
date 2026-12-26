package goreader

import (
	"bytes"
	"cmp"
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

// CountSteps writes, into dir, the files of the user's Go that the packages
// roots link, each function and loop of them made to call Step of the package
// stepsPath as it starts and as it turns, and Size of what it copies there, and answers which file each is to be
// built in the place of, for the overlay of a build. The user's own files are
// left as they are.
//
// goCmd and in are as for FindInitCode. The Go of a published module is not
// counted, since the go command takes no overlay of its cache, nor is the
// standard library's: what a run does there has only a time to stop it.
func CountSteps(goCmd func(dir string, args ...string) *exec.Cmd, in string, roots []string, stepsPath, dir string) (map[string]string, error) {
	cmd := goCmd(in, append([]string{"list", "-deps", "-json=ImportPath,Dir,Module,GoFiles,Standard"}, roots...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("error: go list failed while looking for the Go to count the steps of: %w\n%s", err, strings.TrimSpace(errs.String()))
	}
	overlay := map[string]string{}
	for dec := json.NewDecoder(&out); ; {
		var p struct {
			ImportPath, Dir string
			Module          *struct {
				Path    string
				Replace *struct{ Version string }
			}
			GoFiles  []string
			Standard bool
		}
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return overlay, nil
		} else if err != nil {
			return nil, fmt.Errorf("error: go list gave what is not a package while looking for the Go to count the steps of: %w", err)
		}
		// The user's module, and any other in a directory of its own, takes
		// the place of the one the build requires; the build's own packages
		// are the program, which counts its steps itself.
		if p.Standard || p.Module == nil || p.Module.Replace == nil || p.Module.Replace.Version != "" || p.ImportPath == stepsPath ||
			p.Module.Path == runtimeModule {
			continue
		}
		// The name of the import is one no file of the package has, since what
		// one declares they all see.
		srcs, name := make([][]byte, len(p.GoFiles)), "whiskerSteps"
		for i, base := range p.GoFiles {
			var err error
			if srcs[i], err = os.ReadFile(filepath.Join(p.Dir, base)); err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
		}
		for slices.ContainsFunc(srcs, func(src []byte) bool { return bytes.Contains(src, []byte(name)) }) {
			name += "X"
		}
		own, err := redeclared(srcs)
		if err != nil {
			return nil, fmt.Errorf("error: %s: %w", p.Dir, err)
		}
		for i, src := range srcs {
			file := filepath.Join(p.Dir, p.GoFiles[i])
			counted, err := countSteps(file, src, name, stepsPath, own)
			if err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
			if counted == nil {
				continue
			}
			to := filepath.Join(dir, fmt.Sprintf("counted%d.go.txt", len(overlay)))
			if err := os.WriteFile(to, counted, 0o644); err != nil {
				return nil, fmt.Errorf("error: %w", err)
			}
			overlay[file] = to
		}
	}
}

// runtimeModule is the module of Whisker's runtime, whose steps are those of
// the program that calls it.
const runtimeModule = "github.com/135yshr/whisker"

// countSteps is src, a Go file, with the calls of Step and Size in it, of the
// package stepsPath imported as name, or nil when it has no function to count.
// Every line stays the line it was. own is what its package redeclares: where
// that is string or append, it has no calls of Size, which might not compile,
// or not count what they are to.
func countSteps(file string, src []byte, name, stepsPath string, own map[string]bool) ([]byte, error) {
	sizes := !own["string"] && !own["append"]
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	offset := func(p token.Pos) int { return fset.PositionFor(p, false).Offset }
	type insert struct {
		at   int
		text string
	}
	var at []insert
	step := " " + name + ".Step();"
	body := func(b *ast.BlockStmt) {
		if b != nil {
			at = append(at, insert{offset(b.Lbrace) + 1, step})
		}
	}
	// A function that calls itself can be given a string longer each time, or
	// answer one.
	texts := func(t *ast.FuncType, b *ast.BlockStmt) {
		if b == nil || !sizes {
			return
		}
		if isString(t.Results) {
			for _, sum := range returnedSums(b) {
				at = append(at, insert{offset(sum.Pos()), name + ".Text("}, insert{offset(sum.End()), ")"})
			}
		}
		for _, p := range t.Params.List {
			if typ, ok := p.Type.(*ast.Ident); !ok || typ.Name != "string" {
				continue
			}
			for _, n := range p.Names {
				if n.Name != "_" {
					at = append(at, insert{offset(b.Lbrace) + 1, " " + name + ".Size(" + n.Name + ");"})
				}
			}
		}
	}
	copied := func(stmts []ast.Stmt) {
		if !sizes {
			return
		}
		for _, s := range stmts {
			switch x, made := copies(s, own); {
			case x == nil:
			case made:
				at = append(at, insert{offset(s.End()), "; " + name + ".Size(" + string(src[offset(x.Pos()):offset(x.End())]) + ")"})
			default:
				// Before it: the statement may declare another x.
				at = append(at, insert{offset(s.Pos()), name + ".Size(" + string(src[offset(x.Pos()):offset(x.End())]) + "); "})
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			body(n.Body)
			texts(n.Type, n.Body)
		case *ast.FuncLit:
			body(n.Body)
			texts(n.Type, n.Body)
		case *ast.BlockStmt:
			copied(n.List)
		case *ast.CaseClause:
			copied(n.Body)
		case *ast.CommClause:
			copied(n.Body)
		case *ast.ForStmt:
			body(n.Body)
		case *ast.RangeStmt:
			body(n.Body)
		case *ast.BranchStmt:
			// A loop made with goto.
			if n.Tok == token.GOTO {
				at = append(at, insert{offset(n.Pos()), step})
			}
		}
		return true
	})
	if len(at) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(at, func(a, b insert) int { return cmp.Compare(a.at, b.at) })
	var out bytes.Buffer
	from := offset(f.Name.End())
	out.Write(src[:from])
	out.WriteString("; import " + name + " " + strconv.Quote(stepsPath))
	for _, i := range at {
		out.Write(src[from:i.at])
		out.WriteString(i.text)
		from = i.at
	}
	out.Write(src[from:])
	return out.Bytes(), nil
}

// redeclared is which of the names countSteps goes by do not mean everywhere
// what Go gives them in a package of the files srcs: one may declare a type
// string, or a variable append, of its own.
func redeclared(srcs [][]byte) (map[string]bool, error) {
	own := map[string]bool{}
	named := func(exprs ...ast.Expr) {
		for _, e := range exprs {
			if n, ok := e.(*ast.Ident); ok {
				if slices.Contains([]string{"string", "append", "len", "min", "max"}, n.Name) {
					own[n.Name] = true
				}
			}
		}
	}
	idents := func(names []*ast.Ident) {
		for _, n := range names {
			named(n)
		}
	}
	fields := func(lists ...*ast.FieldList) {
		for _, l := range lists {
			if l != nil {
				for _, f := range l.List {
					idents(f.Names)
				}
			}
		}
	}
	for _, src := range srcs {
		f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ImportSpec:
				if n.Name != nil {
					named(n.Name)
				}
			case *ast.TypeSpec:
				named(n.Name)
				fields(n.TypeParams)
			case *ast.ValueSpec:
				idents(n.Names)
			case *ast.FuncDecl:
				fields(n.Recv)
				if n.Recv == nil {
					named(n.Name)
					break
				}
				// The type parameters a method names again.
				for _, r := range n.Recv.List {
					ast.Inspect(r.Type, func(n ast.Node) bool {
						switch n := n.(type) {
						case *ast.IndexExpr:
							named(n.Index)
						case *ast.IndexListExpr:
							named(n.Indices...)
						}
						return true
					})
				}
			case *ast.FuncType:
				fields(n.TypeParams, n.Params, n.Results)
			case *ast.AssignStmt:
				if n.Tok == token.DEFINE {
					named(n.Lhs...)
				}
			case *ast.RangeStmt:
				if n.Tok == token.DEFINE {
					named(n.Key, n.Value)
				}
			}
			return true
		})
	}
	return own, nil
}

// copies is the expression whose value s, an assignment, copies as a whole, and
// that a loop can have made long: the string s += t makes, or s = s + t, when
// made is set, and the slice append adds to another. One append grows adds in
// place, as a rule. It is nil when there is none, or none that can be written
// once more and mean the same.
func copies(s ast.Stmt, own map[string]bool) (x ast.Expr, made bool) {
	a, ok := s.(*ast.AssignStmt)
	if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
		return nil, false
	}
	switch r := ast.Unparen(a.Rhs[0]).(type) {
	case *ast.BinaryExpr:
		made = r.Op == token.ADD
	case *ast.CallExpr:
		if fn, ok := r.Fun.(*ast.Ident); ok && fn.Name == "append" && r.Ellipsis.IsValid() {
			last := r.Args[len(r.Args)-1]
			if !isPlace(last) {
				return nil, false
			}
			// last is read before the rest of the statement, so that must not
			// change what p.xs is, or panic first with something else.
			if _, name := last.(*ast.Ident); !name {
				for _, e := range append([]ast.Expr{a.Lhs[0]}, r.Args[:len(r.Args)-1]...) {
					if _, name := e.(*ast.Ident); !name {
						return nil, false
					}
				}
			}
			return last, false
		}
	}
	if !made && a.Tok != token.ADD_ASSIGN || !isPlace(a.Lhs[0]) {
		return nil, false
	}
	// What the statement calls may change which place x.f or x[i] is.
	if _, name := a.Lhs[0].(*ast.Ident); !name && calls(a.Rhs[0], own) {
		return nil, false
	}
	return a.Lhs[0], true
}

// isPlace says that e is a variable, or a place in one, whose reading does
// nothing else, and that is the same place once a number or a string was
// assigned to it: xs[xs[0]] may be another then.
func isPlace(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name != "_"
	case *ast.SelectorExpr:
		return isPlace(e.X)
	case *ast.StarExpr:
		return isPlace(e.X)
	case *ast.ParenExpr:
		return isPlace(e.X)
	case *ast.IndexExpr:
		switch e.Index.(type) {
		case *ast.BasicLit, *ast.Ident:
			return isPlace(e.X)
		}
	}
	return false
}

// calls says that e calls a function, but for the conversion of a string and
// the like, where they are Go's and not of the package's own.
func calls(e ast.Expr, own map[string]bool) (found bool) {
	ast.Inspect(e, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			fn, ok := c.Fun.(*ast.Ident)
			found = found || !ok || !slices.Contains([]string{"string", "len", "min", "max"}, fn.Name) || own[fn.Name]
		}
		return !found
	})
	return found
}

// isString says that a function answers one string.
func isString(results *ast.FieldList) bool {
	if results.NumFields() != 1 {
		return false
	}
	typ, ok := results.List[0].Type.(*ast.Ident)
	return ok && typ.Name == "string"
}

// returnedSums is the sums that the return statements of a function whose body
// is b answer.
func returnedSums(b *ast.BlockStmt) []ast.Expr {
	var sums []ast.Expr
	ast.Inspect(b, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(n.Results) == 1 {
				if sum, ok := ast.Unparen(n.Results[0]).(*ast.BinaryExpr); ok && sum.Op == token.ADD {
					sums = append(sums, n.Results[0])
				}
			}
		}
		return true
	})
	return sums
}
